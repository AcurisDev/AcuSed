package asr

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/acurisdev/acused/internal/audio"
	"github.com/acurisdev/acused/internal/msg"
	"github.com/acurisdev/acused/internal/rt"
)

// StageParams는 ASR 스테이지 파라미터다. 대응: run_asr_thread 인자.
type StageParams struct {
	Config            Config
	PreprocessConfig  PreprocessConfig
	SampleRateHz      int
	ThreadName        string
	OnSystemEvent     func(rt.SystemEvent)
	MaxTranscriptions int            // >0이면 그만큼 처리 후 종료(smoke). <=0 무제한.
	TriggerActive     func() bool    // 선택: 쿨다운 후 큐 비었을 때 ClassFSM ACTIVE 여부(nil=Python get_trigger_active=None).
	Clock             func() float64 // 선택: monotonic 초 시계(테스트 주입). nil=기본.

	// OnStatus는 상태 전이 시 호출되는 **관측용** 훅이다(nil 허용, GD-067). 상태/구간만 알리고
	// 파이프라인 동작·parity에는 영향이 없다(메시지 스키마도 불변 — asr_result만 발행).
	// ASR은 collect_timeout(2.5s)+tail_margin(0.5s) 동안 의도적으로 대기하는데, 그 사이 detect가
	// 상태 전이를 안 내면 콘솔이 완전히 조용해져 "멈춘 것처럼" 보인다 — 이 훅이 그 구간을 보이게 한다.
	// ASR goroutine에서 호출되므로 sink는 goroutine-safe여야 한다(cmd는 log.Print 사용).
	OnStatus func(state State, segStartTs, segLatestTs float64)
}

// RunStage는 asr_trigger를 소비해 오디오 구간을 수집·전처리·추론하고 asr_result를 발행한다.
// 대응: run_asr_thread(IDLE→COLLECTING→PREPROCESSING→PROCESSING→IDLE). 상태 전이·구간 경계·쿨다운은
// 순수 Machine이, I/O(큐/링/sleep/transcribe)는 이 루프가 담당한다. detect/speech/segment.RunStage와
// 동일 폴링/취소/panic→THREAD_DIED 관용구. 반환: 처리한 transcription 수.
func RunStage(
	ctx context.Context,
	in *rt.Queue[msg.Message],
	rb *audio.RingBuffer,
	model AsrModel,
	prep Preprocessor,
	out *rt.Queue[msg.Message],
	p StageParams,
) (int, error) {
	cfg := p.Config
	m := NewMachine(cfg, p.Clock)

	transcribed := 0
	wavCounter := 0
	var pcm []float32
	var segEnd float64
	prevState := m.State() // 관측용(OnStatus): 전이 시에만 알린다.

	for {
		if err := ctx.Err(); err != nil {
			return transcribed, err
		}

		if st := m.State(); st != prevState {
			prevState = st
			if p.OnStatus != nil {
				segStart, segLatest := m.Segment()
				p.OnStatus(st, segStart, segLatest)
			}
		}

		switch m.State() {
		// ── IDLE ──────────────────────────────────────────────
		case Idle:
			if m.ConsumeReentry() {
				// 쿨다운 대기 → 큐 드레인해 최신 ACTIVE 재수집.
				if rem := m.CooldownRemaining(); rem > 0 {
					if sleepSeconds(ctx, rem) {
						return transcribed, ctx.Err()
					}
				}
				latest, hasActive, drained := drainForLatestActive(in)
				if hasActive {
					ns, ts, _ := triggerFields(latest)
					m.HandleIdleTrigger(ns, ts) // 쿨다운 지났으니 COLLECTING 진입.
					continue
				}
				if drained > 0 {
					continue // DECAY/IDLE만 있었음 → 음성 종료.
				}
				// 큐 비었음 → ClassFSM이 아직 ACTIVE면 링 최신 지점으로 재진입.
				// 단 **링이 직전 처리 구간을 충분히 지났을 때만** — 아니면 같은 오디오를
				// 반복 인식한다(GD-075, 실측에서 동일 구간 16회 중복).
				if p.TriggerActive != nil && p.TriggerActive() {
					if _, newest, ok := rb.AvailableWindow(); ok && newest > 0 && m.ShouldReenterFromRing(newest) {
						m.BeginReentryFromRing(newest)
						continue
					}
				}
				continue // 정상 IDLE 폴링으로.
			}

			tm, ok := in.TryGet()
			if !ok {
				if sleepSeconds(ctx, cfg.PollTimeoutS) {
					return transcribed, ctx.Err()
				}
				continue
			}
			if ns, ts, valid := triggerFields(tm); valid {
				m.HandleIdleTrigger(ns, ts) // Ignore/Cooldown/Collecting — 상태는 Machine이 갱신.
			}
			continue

		// ── COLLECTING ────────────────────────────────────────
		case Collecting:
			if tm, ok := in.TryGet(); ok {
				if ns, ts, valid := triggerFields(tm); valid {
					m.HandleCollectingEvent(ns, ts)
				}
			}
			m.CheckCollectingTimeouts()
			if m.State() == Collecting {
				if sleepSeconds(ctx, cfg.PollTimeoutS) {
					return transcribed, ctx.Err()
				}
			}
			continue

		// ── PREPROCESSING ─────────────────────────────────────
		case Preprocessing:
			// tail_margin 대기 → 추가 오디오가 링에 쌓이도록.
			if cfg.TailMarginSeconds > 0 {
				if sleepSeconds(ctx, cfg.TailMarginSeconds) {
					return transcribed, ctx.Err()
				}
			}
			segStart, _ := m.Segment()
			bufferNewest := m.segLatestTs
			if _, newest, ok := rb.AvailableWindow(); ok {
				bufferNewest = newest
			}
			segEnd = m.SegmentEnd(bufferNewest)

			// 최소 구간 스킵(actual_speech = segment_latest - segment_start).
			if !m.MinSegmentOK() {
				flushTriggerQueue(in)
				m.ToIdle()
				continue
			}

			raw, ok := rb.ReadRange(segStart, segEnd, true)
			if !ok || len(raw) == 0 {
				flushTriggerQueue(in)
				m.ToIdle()
				continue
			}

			processed, err := safePreprocess(prep, raw, p.SampleRateHz, p.PreprocessConfig)
			if err != nil {
				processed = raw // 전처리 실패 → 원본 사용(Python 대응).
			}

			if cfg.DebugWavDir != "" {
				wavCounter++
				saveDebugWav(cfg.DebugWavDir, wavCounter, raw, processed, p.SampleRateHz)
			}

			pcm = processed
			m.ToProcessing()
			continue

		// ── PROCESSING ────────────────────────────────────────
		case Processing:
			segStart, segLatest := m.Segment()
			res, err := safeTranscribe(model, pcm, p.SampleRateHz)
			if err != nil {
				if p.OnSystemEvent != nil {
					p.OnSystemEvent(rt.SystemEvent{
						Kind:       rt.ThreadDied,
						StreamTs:   segLatest,
						Detail:     map[string]any{"error": err.Error(), "where": p.ThreadName},
						ThreadName: p.ThreadName,
					})
				}
			} else {
				out.PutNowait(msg.NewAsrResult(segLatest, msg.AsrResult{
					Text:           res.Text,
					Language:       res.Language,
					Confidence:     res.Confidence,
					SegmentStartTs: segStart,
					SegmentEndTs:   segEnd,
					DurationS:      res.DurationS,
				}), segLatest, p.ThreadName)
			}

			m.RecordDone(segEnd) // segEnd = 방금 처리한 구간 끝 → 재진입 전진 가드 기준(GD-075)
			flushTriggerQueue(in)
			pcm = nil
			transcribed++

			if p.MaxTranscriptions > 0 && transcribed >= p.MaxTranscriptions {
				return transcribed, nil
			}
			continue
		}
	}
}

// triggerFields는 트리거 메시지(class_event)에서 new_state/stream_ts를 뽑는다.
func triggerFields(m msg.Message) (newState string, streamTs float64, ok bool) {
	if ce, is := m.(msg.ClassEvent); is {
		return ce.NewState, ce.StreamTs, true
	}
	return "", 0, false
}

// drainForLatestActive는 큐를 모두 비우며 마지막 ONSET/ACTIVE 메시지를 찾는다.
// 대응: asr_thread 재진입 브랜치의 드레인 루프. 반환: (최신 active msg, active 있었나, 총 drained 수).
func drainForLatestActive(in *rt.Queue[msg.Message]) (latest msg.Message, hasActive bool, drained int) {
	for {
		m, ok := in.TryGet()
		if !ok {
			return latest, hasActive, drained
		}
		drained++
		if ns, _, valid := triggerFields(m); valid && acceptTrigger(ns) {
			latest = m
			hasActive = true
		}
	}
}

// flushTriggerQueue는 큐에 남은 메시지를 모두 버린다. 반환: 버린 수. 대응: _flush_trigger_queue.
func flushTriggerQueue(in *rt.Queue[msg.Message]) int {
	flushed := 0
	for {
		if _, ok := in.TryGet(); !ok {
			return flushed
		}
		flushed++
	}
}

// sleepSeconds는 s초 대기하되 ctx 취소 시 즉시 true를 반환한다(대응: stop_event.wait(timeout)).
// s<=0이면 ctx 취소 여부만 non-blocking 확인.
func sleepSeconds(ctx context.Context, s float64) bool {
	if s <= 0 {
		select {
		case <-ctx.Done():
			return true
		default:
			return false
		}
	}
	t := time.NewTimer(time.Duration(s * float64(time.Second)))
	defer t.Stop()
	select {
	case <-ctx.Done():
		return true
	case <-t.C:
		return false
	}
}

// safeTranscribe는 모델 추론을 panic-safe로 감싼다(panic→error→THREAD_DIED, 대응: PROCESSING except).
func safeTranscribe(model AsrModel, pcm []float32, sr int) (res msg.AsrResult, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return model.Transcribe(pcm, sr)
}

// safePreprocess는 전처리를 panic-safe로 감싼다(실패 시 호출부가 원본 사용).
func safePreprocess(prep Preprocessor, pcm []float32, sr int, cfg PreprocessConfig) (out []float32, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return prep.Process(pcm, sr, cfg)
}

// saveDebugWav는 raw/processed PCM을 디버깅용 WAV로 저장한다(옵션, best-effort). 대응: _save_debug_wav.
func saveDebugWav(dir string, counter int, raw, processed []float32, sr int) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	_ = audio.WriteWAVMono(filepath.Join(dir, fmt.Sprintf("%04d_raw.wav", counter)), raw, sr)
	_ = audio.WriteWAVMono(filepath.Join(dir, fmt.Sprintf("%04d_processed.wav", counter)), processed, sr)
}
