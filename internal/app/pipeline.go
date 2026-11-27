// Package app는 SED 파이프라인의 공유 조립부다(신규 설계, 포팅 아님 — Python엔 통합 러너 없음).
// audio_input→sed→detect→(+speech→segment)→supervisor 전 스테이지를 배선하고 수명주기를 관리한다.
// bounded(smoke: MaxWindows>0)와 unbounded(prod: MaxWindows<=0, 시그널/치명으로만 종료)를
// 같은 코드로 처리한다 — 종료 트리거(작업 완료·시그널·Supervisor 치명)는 모두 하나의 context
// cancel로 수렴한다(강제 종료 없음, GD-042/GD-043). cmd/acu-sed(prod)·cmd/acu-sed-smoke가 공유.
package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/acurisdev/acused/internal/asr"
	"github.com/acurisdev/acused/internal/audio"
	"github.com/acurisdev/acused/internal/config"
	"github.com/acurisdev/acused/internal/detect"
	"github.com/acurisdev/acused/internal/msg"
	"github.com/acurisdev/acused/internal/rt"
	"github.com/acurisdev/acused/internal/sed"
	"github.com/acurisdev/acused/internal/segment"
	"github.com/acurisdev/acused/internal/speech"
)

// Options는 Run 입력이다(src/model/notifier는 주입 → 테스트에서 stub 사용, CGO-free).
type Options struct {
	Settings   config.Settings
	Src        audio.Source
	Model      sed.Model
	DetectCfg  detect.EventDetectionConfig
	MaxWindows int           // <=0 이면 무제한(prod). >0 이면 그만큼 처리 후 작업 완료로 종료(smoke).
	PollSleep  time.Duration // 스테이지 폴링 간격(0이면 5ms 기본).
	// OnEvent는 이벤트 sink(JSONL/log)다. nil 허용. 여러 스테이지(event_consumer·asr_consumer)가
	// 발행하지만 **직렬화되어 호출**되므로 구현이 자체 동기화를 할 필요는 없다(GD-066).
	// 흐르는 타입: class_event·severity_change·severity_status·yamnet_scores·asr_result.
	OnEvent             func(msg.Message)
	EnableSpeechFsm     bool // GD-029/031: 기본 off. on이면 sed_score를 fan-out해 Speech FSM도 구동.
	SpeechCfg           speech.Config
	SegmentCfg          segment.Config   // GD-032~036: OutputDir="" → pid 기반 임시 dir.
	Notifier            segment.Notifier // nil이면 CollectorNotifier(집계) 기본. prod는 NewNotifier로 주입.
	EnableAsr           bool             // GD-048~052: 기본 off. on이면 detect가 trigger_category class_event를 asr_trigger로 forward + ASR 스테이지 구동.
	AsrModel            asr.AsrModel     // nil이면 DummyAsrModel 기본.
	AsrConfig           asr.Config       // 빈 값이면 DefaultConfig.
	AsrPreprocessConfig asr.PreprocessConfig

	// OnAsrStatus는 ASR 상태 전이(collecting/preprocessing/processing/idle) **관측용** 훅이다(nil 허용, GD-067).
	// ASR은 설계상 collect_timeout+tail_margin 동안 대기하는데, 그 사이 detect 상태 전이가 없으면
	// 콘솔이 조용해져 멈춘 것처럼 보인다 — 진행 상황을 드러내기 위한 것. 파이프라인 동작·parity 불변.
	// **OnEvent와 달리 직렬화되지 않는다**(ASR goroutine에서 직접 호출) → sink는 goroutine-safe여야 한다.
	OnAsrStatus func(state string, segStartTs, segLatestTs float64)

	// OnSedScore는 SED가 발행한 sed_score를 받는 **관측용** 훅이다(nil 허용, GD-083). 웹 모니터가
	// 음량(rms/peak dBFS)을 그리는 데 쓴다. SED goroutine에서 직접 호출되므로 goroutine-safe하고
	// 즉시 반환해야 한다. 파이프라인 동작·parity 불변.
	OnSedScore func(msg.SedScore)
}

// Result는 실행 요약이다.
type Result struct {
	SedScores         int
	ClassEvents       int
	SeverityChanges   int
	SeverityStatuses  int
	YamnetScores      int
	SegmentCmds       int
	AsrResults        int
	FinalSeverity     string
	SystemEvents      []rt.SystemEvent
	Drops             map[string]rt.DropMetrics
	ShutdownTriggered bool // Supervisor가 치명 이벤트로 graceful shutdown을 트리거했는지(→ exit code, GD-044).
}

// countingNotifier는 주입된 Notifier를 감싸 Notify 횟수를 센다(집계 결정성 — Collector/Zmq 무관).
type countingNotifier struct {
	inner segment.Notifier
	n     int64
}

func (c *countingNotifier) Notify(f segment.SegmentFile) error {
	atomic.AddInt64(&c.n, 1)
	return c.inner.Notify(f)
}
func (c *countingNotifier) Close() error { return c.inner.Close() }
func (c *countingNotifier) Count() int   { return int(atomic.LoadInt64(&c.n)) }

// Run은 파이프라인을 조립·실행하고 요약을 반환한다.
// bounded면 sed(MaxWindows)와 detect(MaxSteps)가 완료되는 즉시 cancel로 전체를 graceful 종료한다.
// unbounded면 두 스테이지가 스스로 끝나지 않으므로 parent 취소(시그널) 또는 Supervisor 치명 cancel로만 종료된다.
func Run(parent context.Context, opts Options) Result {
	pollSleep := opts.PollSleep
	if pollSleep <= 0 {
		pollSleep = 5 * time.Millisecond
	}

	w := rt.Build(opts.Settings)
	runner := rt.NewRunner(w.Bus)
	ctx, cancel := context.WithCancel(parent)
	defer cancel()

	// Supervisor = SystemBus의 유일 소비자(GD-041). 치명 이벤트(AUDIO_FATAL / 코어 스테이지 THREAD_DIED)
	// 시 cancel을 1회 호출해 graceful shutdown을 트리거한다(강제 종료 없음, GD-042).
	sup := rt.NewSupervisor(rt.DefaultSupervisorConfig(), cancel)

	// 이벤트 집계는 **개수만** 센다. 예전에는 모든 메시지(yamnet_scores는 프레임마다)를 쌓았다가 끝날 때
	// 셌는데, 무기한 라이브 실행에서 메모리가 계속 늘었다(CCTV 보드 80MB → 수 시간에 300MB, history 035).
	var mu sync.Mutex
	var tally eventTally

	// ASR 트리거 카테고리의 활성 여부 추적기(GD-072). EnableAsr일 때만 만든다 — nil이면
	// TriggerActive를 주입하지 않아 오늘과 동일하게 동작한다(Python도 None이면 동일).
	var triggerActive *triggerActiveTracker

	// collectEvent는 이벤트를 집계에 쌓고 sink(opts.OnEvent)로 흘린다.
	// OnEvent는 mu를 잡은 채 호출한다 — event_consumer와 asr_consumer가 동시에 부르므로(GD-066)
	// sink 구현(파일 encoder 등)이 자체 동기화 없이도 안전하도록 **직렬화 호출**을 계약으로 보장한다.
	// 이벤트 레이트는 낮아(class_event/severity_change/asr_result) 락 유지 중 I/O는 무해.
	collectEvent := func(m msg.Message) {
		mu.Lock()
		defer mu.Unlock()
		tally.add(m)
		if triggerActive != nil {
			triggerActive.observe(m) // 관찰만 — 이벤트 흐름/스키마 불변
		}
		if opts.OnEvent != nil {
			opts.OnEvent(m)
		}
	}

	// audio input 루프(ctx 취소까지). AudioEvent → rt.SystemEvent 어댑트.
	runner.Go(ctx, "audio_input", func(ctx context.Context) error {
		sink := func(e audio.AudioEvent) {
			w.Bus.Emit(rt.SystemEvent{Kind: rt.SystemEventKind(e.Kind), StreamTs: e.StreamTs, Detail: e.Detail, ThreadName: "audio_input"})
		}
		return audio.RunInput(ctx, w.Ring, opts.Src, sink, audio.DefaultRetryPolicy(), "audio_input")
	})

	// SED가 쓰는 sed_score 대상: 기본은 w.SedScore에 직접(detect가 유일 소비자).
	// Speech FSM 활성화 시에만 raw 큐 + tee로 fan-out한다(GD-029) — detect 소비 경로/parity는 불변.
	sedOut := w.SedScore
	var speechIn *rt.Queue[msg.SedScore]
	if opts.EnableSpeechFsm {
		raw := rt.NewQueue[msg.SedScore](
			rt.Spec{Name: "sed_score_raw", Maxsize: opts.Settings.SedScoreQueueMaxsize, Policy: rt.DropOld},
			rt.WithMetrics(w.Metrics), rt.WithSystemEventSink(w.Bus.Sink()),
		)
		speechIn = rt.NewQueue[msg.SedScore](
			rt.Spec{Name: "sed_score_speech", Maxsize: opts.Settings.SedScoreQueueMaxsize, Policy: rt.DropOld},
			rt.WithMetrics(w.Metrics), rt.WithSystemEventSink(w.Bus.Sink()),
		)
		sedOut = raw
		runner.Go(ctx, "sed_score_tee", func(ctx context.Context) error {
			return rt.RunTee(ctx, raw, []*rt.Queue[msg.SedScore]{w.SedScore, speechIn},
				func(m msg.SedScore) float64 { return m.StreamTs }, pollSleep, "sed_score_tee")
		})
	}

	// SED + detect(+speech)는 작업 스테이지: 전부 끝나면 종료 신호(bounded). unbounded면 ctx 취소로만 반환.
	var sedFrames int
	var work sync.WaitGroup
	workCount := 2
	if opts.EnableSpeechFsm {
		workCount = 3
	}
	work.Add(workCount)
	runner.Go(ctx, "sed", func(ctx context.Context) error {
		defer work.Done()
		return sed.Run(ctx, w.Ring, opts.Model, sedOut, sed.Params{
			WindowSeconds:  opts.Settings.SedWindowSeconds,
			HopSeconds:     opts.Settings.SedHopSeconds,
			ScoreTimestamp: opts.Settings.SedScoreTimestamp,
			PollSleep:      pollSleep,
			MaxWindows:     opts.MaxWindows,
			ThreadName:     "sed",
			OnSystemEvent:  w.Bus.Emit,
			OnScore:        opts.OnSedScore,
		})
	})
	// ASR 활성 시 detect가 trigger_category class_event를 asr_trigger 큐로도 forward한다(가산, event_output 불변).
	asrCfg := opts.AsrConfig
	if asrCfg.TriggerCategory == "" {
		asrCfg = asr.DefaultConfig()
	}
	// PreprocessConfig 미지정(zero) → DefaultPreprocessConfig(trim_silence=true, frame_length=512).
	// zero면 TrimFrameLength=0이라 나눗셈 위험 + 전처리 무효화되므로 방어적으로 기본값 채택.
	asrPrepCfg := opts.AsrPreprocessConfig
	if asrPrepCfg.TrimFrameLength == 0 {
		asrPrepCfg = asr.DefaultPreprocessConfig()
	}
	detectParams := detect.StageParams{
		Config:        opts.DetectCfg,
		PollTimeout:   pollSleep,
		MaxSteps:      opts.MaxWindows,
		ThreadName:    "event_detection",
		OnSystemEvent: w.Bus.Emit,
	}
	if opts.EnableAsr {
		detectParams.AsrTrigger = w.AsrTrigger
		detectParams.AsrTriggerCategory = asrCfg.TriggerCategory
		triggerActive = newTriggerActiveTracker(asrCfg.TriggerCategory)
	}
	runner.Go(ctx, "detect", func(ctx context.Context) error {
		defer work.Done()
		n, err := detect.RunStage(ctx, w.SedScore, w.EventOutput, detectParams)
		mu.Lock()
		sedFrames = n
		mu.Unlock()
		return err
	})
	if opts.EnableSpeechFsm {
		runner.Go(ctx, "speech", func(ctx context.Context) error {
			defer work.Done()
			_, err := speech.RunStage(ctx, speechIn, w.SegmentCmd, speech.StageParams{
				Config:        opts.SpeechCfg,
				PollTimeout:   pollSleep,
				MaxSteps:      opts.MaxWindows,
				ThreadName:    "speech_fsm",
				OnSystemEvent: w.Bus.Emit,
			})
			return err
		})
	}

	// event_output 소비자.
	runner.Go(ctx, "event_consumer", func(ctx context.Context) error {
		for {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case m := <-w.EventOutput.C():
				collectEvent(m)
			}
		}
	})

	// segment_cmd 소비자 = 실제 Segment Extractor 스테이지(GD-032~036). Notifier는 주입(기본 CollectorNotifier).
	segCfg := opts.SegmentCfg
	if segCfg.SampleRateHz == 0 {
		segCfg = segment.DefaultConfig()
		segCfg.OutputDir = opts.SegmentCfg.OutputDir
	}
	if segCfg.OutputDir == "" {
		segCfg.OutputDir = filepath.Join(os.TempDir(), fmt.Sprintf("acu_segments_%d", os.Getpid()))
	}
	inner := opts.Notifier
	if inner == nil {
		inner = &segment.CollectorNotifier{}
	}
	segNotifier := &countingNotifier{inner: inner}
	runner.Go(ctx, "segment_extractor", func(ctx context.Context) error {
		_, err := segment.RunStage(ctx, w.SegmentCmd, w.Ring, segNotifier, segment.StageParams{
			Config:        segCfg,
			PollTimeout:   pollSleep,
			ThreadName:    "segment_extractor",
			OnSystemEvent: w.Bus.Emit,
		})
		return err
	})

	// ASR 스테이지(GD-048~052): asr_trigger 소비 → RingBuffer에서 speech 구간 읽기 → 전처리 → transcribe →
	// asr_result 발행. 기본 off. detect/speech/segment와 동일 취소/panic 관용구. 작업 스테이지 아님(ctx까지 상시).
	var asrResults int
	if opts.EnableAsr {
		asrModel := opts.AsrModel
		if asrModel == nil {
			asrModel = asr.DummyAsrModel{}
		}
		runner.Go(ctx, "asr", func(ctx context.Context) error {
			_, err := asr.RunStage(ctx, w.AsrTrigger, w.Ring, asrModel, asr.StandardPreprocessor{}, w.AsrOutput, asr.StageParams{
				Config:           asrCfg,
				PreprocessConfig: asrPrepCfg,
				SampleRateHz:     opts.Settings.AudioSampleRateHz,
				ThreadName:       "asr_thread",
				OnSystemEvent:    w.Bus.Emit,
				// 쿨다운 후 큐가 비었을 때 "카테고리가 아직 활성"이면 링 최신 지점에서 재수집한다
				// (GD-072). 이게 없으면 연속 발화 시 첫 결과 뒤 재트리거가 안 된다.
				TriggerActive: triggerActive.isActive,
				OnStatus: func(st asr.State, segStart, segLatest float64) {
					if opts.OnAsrStatus != nil {
						opts.OnAsrStatus(st.String(), segStart, segLatest)
					}
				},
			})
			return err
		})
		runner.Go(ctx, "asr_consumer", func(ctx context.Context) error {
			for {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case m := <-w.AsrOutput.C():
					if _, ok := m.(msg.AsrResult); ok {
						// sink로도 흘린다(--out JSONL·--log-events, GD-066). collectEvent가 mu를
						// 잡으므로 카운터 갱신과 분리해 중첩 락을 피한다. 카운트는 여기서만 1회.
						collectEvent(m)
						mu.Lock()
						asrResults++
						mu.Unlock()
					}
				}
			}
		})
	}

	// SystemBus 소비자 = Supervisor(유일 소비자). 치명 이벤트면 cancel()로 graceful shutdown 트리거.
	runner.Go(ctx, "supervisor", func(ctx context.Context) error {
		return sup.Run(ctx, w.Bus)
	})

	// sed+detect(+speech) 완료 → 취소 → 나머지 stage 합류(bounded). unbounded면 work.Wait는 ctx 취소
	// 후에야 반환하므로 여기 cancel은 idempotent no-op.
	go func() { work.Wait(); cancel() }()
	runner.Wait()

	// 취소 후 event_output/segment_cmd/버스에 남은 항목 배출(소비자가 놓친 것).
	for {
		m, ok := w.EventOutput.TryGet()
		if !ok {
			break
		}
		collectEvent(m)
	}
	// 취소 시점에 큐에 남았던 segment_cmd는 추출 스테이지가 못 잡았을 수 있으므로 여기서 동기 추출한다
	// (집계 결정성). ctx는 이미 취소됐으니 미래 대기 없는 별도 background로 처리(링은 정적).
	for {
		m, ok := w.SegmentCmd.TryGet()
		if !ok {
			break
		}
		if cmd, ok := m.(msg.SegmentCmd); ok {
			if sf, err := segment.Extract(context.Background(), cmd, w.Ring, segCfg); err == nil {
				_ = segNotifier.Notify(sf)
			}
		}
	}
	// 취소 후 asr_output에 남은 결과 배출(소비자가 놓친 것).
	if opts.EnableAsr {
		for {
			m, ok := w.AsrOutput.TryGet()
			if !ok {
				break
			}
			if _, ok := m.(msg.AsrResult); ok {
				collectEvent(m)
				mu.Lock()
				asrResults++
				mu.Unlock()
			}
		}
	}
	// 취소 후 버스에 남은 시스템 이벤트는 Supervisor가 배수해 스냅샷에 반영한다(단일 소비자 유지).
	sup.Drain(w.Bus)

	// 요약 집계. SedScores = detect가 처리한 프레임 수. SegmentCmds = 실제 추출·저장·알림된 세그먼트 수.
	// SystemEvents/ShutdownTriggered = Supervisor 스냅샷.
	snap := sup.Snapshot()
	res := Result{
		FinalSeverity:     "NORMAL",
		Drops:             w.Metrics.Snapshot(),
		SystemEvents:      snap.Events,
		ShutdownTriggered: snap.ShutdownTriggered,
		SedScores:         sedFrames,
		SegmentCmds:       segNotifier.Count(),
		AsrResults:        asrResults,
	}
	mu.Lock()
	res.ClassEvents = tally.classEvents
	res.SeverityChanges = tally.severityChanges
	res.SeverityStatuses = tally.severityStatuses
	res.YamnetScores = tally.yamnetScores
	if tally.finalSeverity != "" {
		res.FinalSeverity = tally.finalSeverity
	}
	mu.Unlock()
	return res
}

// eventTally는 Result용 이벤트 개수다(메시지를 보관하지 않는다 — 메모리 일정).
type eventTally struct {
	classEvents, severityChanges, severityStatuses, yamnetScores int
	finalSeverity                                                string
}

func (t *eventTally) add(m msg.Message) {
	switch v := m.(type) {
	case msg.ClassEvent:
		t.classEvents++
	case msg.SeverityChange:
		t.severityChanges++
		t.finalSeverity = v.NewLevel
	case msg.SeverityStatus:
		t.severityStatuses++
	case msg.YamnetScores:
		t.yamnetScores++
	}
}
