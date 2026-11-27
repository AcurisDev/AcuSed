package app

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/acurisdev/acused/internal/asr"
	"github.com/acurisdev/acused/internal/audio"
	"github.com/acurisdev/acused/internal/detect"
	"github.com/acurisdev/acused/internal/msg"
)

// human_speech 카테고리 detect 설정 — asr_trigger forward 대상. (smokeDetectConfig의 category만 human_speech로.)
func asrDetectConfig() detect.EventDetectionConfig {
	c := smokeDetectConfig()
	c.Categories[0].Name = "human_speech"
	c.Categories[0].Classes[0].Label = "Speech"
	return c
}

// --enable-asr end-to-end: detect가 human_speech class_event를 asr_trigger로 forward → ASR 스테이지가
// DummyAsrModel로 asr_result 1건 발행. (트리거 배선 + ASR 스테이지 배선 스모크.)
func TestPipelineWithAsr(t *testing.T) {
	s := smokeSettings()
	// FileSource는 realtime 페이싱이 없어 sed가 순간에 모든 윈도우를 쏟아낸다. 기본 sed_score_queue는
	// DROP_OLD라 초반 고득점 프레임이 detect가 소비하기 전 드롭될 수 있으므로(라이브 mic에선 안 생기는
	// 테스트 artifact), 큐를 키워 초반 ONSET 프레임 유실을 막는다.
	s.SedScoreQueueMaxsize = 4096
	// Speech: 4프레임 상승(ONSET/ACTIVE) 후 하강 → DECAY/IDLE class_event 유발.
	up := []float64{0.5, 0.5, 0.5, 0.5}
	scores := append(up, make([]float64, 12)...)
	model := &rampModel{label: "Speech", scores: scores}
	samples := make([]float32, 2000)
	for i := range samples {
		samples[i] = 0.5
	}
	src := audio.NewFileSource(samples, s.AudioSampleRateHz, 64)

	// 빠른 finalize용 작은 ASR config(tail=0, cooldown=0, 짧은 timeout/min).
	asrCfg := asr.DefaultConfig()
	asrCfg.TriggerCategory = "human_speech"
	asrCfg.LookbackSeconds = 0.0
	asrCfg.TailMarginSeconds = 0.0
	asrCfg.CooldownSeconds = 0.0
	asrCfg.MinSegmentSeconds = 0.01
	asrCfg.CollectTimeoutSeconds = 0.05
	asrCfg.PollTimeoutS = 0.002

	// MaxWindows 크게 → sed/detect가 스스로 끝나지 않고 ctx 타임아웃으로만 종료(ASR 처리 시간 확보).
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	res := Run(ctx, Options{
		Settings: s, Src: src, Model: model, DetectCfg: asrDetectConfig(),
		MaxWindows: 100000, PollSleep: time.Millisecond,
		EnableAsr: true, AsrConfig: asrCfg,
	})

	if res.AsrResults < 1 {
		t.Fatalf("asr_results = %d, want >=1 (trigger→ASR→asr_result)", res.AsrResults)
	}
	// ASR 활성이 detect 경로를 깨지 않아야 한다(class_event는 여전히 발행됨 = 트리거 소스).
	if res.ClassEvents < 1 {
		t.Fatalf("class_events = %d, want >=1 (asr trigger source)", res.ClassEvents)
	}
	if len(res.SystemEvents) != 0 {
		t.Fatalf("unexpected system events: %+v", res.SystemEvents)
	}
}

// asr_result가 OnEvent sink로도 흐르는지(GD-066) + AsrResults 카운트가 이중 계상되지 않는지.
// 기존에는 asr_consumer가 카운트만 하고 sink를 안 태워 --out/--log-events에 asr_result가 빠졌다.
func TestPipelineAsrResultReachesOnEvent(t *testing.T) {
	s := smokeSettings()
	s.SedScoreQueueMaxsize = 4096
	up := []float64{0.5, 0.5, 0.5, 0.5}
	scores := append(up, make([]float64, 12)...)
	model := &rampModel{label: "Speech", scores: scores}
	samples := make([]float32, 2000)
	for i := range samples {
		samples[i] = 0.5
	}
	src := audio.NewFileSource(samples, s.AudioSampleRateHz, 64)

	asrCfg := asr.DefaultConfig()
	asrCfg.TriggerCategory = "human_speech"
	asrCfg.LookbackSeconds = 0.0
	asrCfg.TailMarginSeconds = 0.0
	asrCfg.CooldownSeconds = 0.0
	asrCfg.MinSegmentSeconds = 0.01
	asrCfg.CollectTimeoutSeconds = 0.05
	asrCfg.PollTimeoutS = 0.002

	// OnEvent는 파이프라인이 직렬화해 호출한다(GD-066) → sink 자체 락 없이 집계해도 안전.
	// -race가 이 계약 위반을 잡는다.
	var seenAsr int
	var seenClass int
	onEvent := func(m msg.Message) {
		switch m.(type) {
		case msg.AsrResult:
			seenAsr++
		case msg.ClassEvent:
			seenClass++
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	res := Run(ctx, Options{
		Settings: s, Src: src, Model: model, DetectCfg: asrDetectConfig(),
		MaxWindows: 100000, PollSleep: time.Millisecond,
		EnableAsr: true, AsrConfig: asrCfg, OnEvent: onEvent,
	})

	if res.AsrResults < 1 {
		t.Fatalf("asr_results = %d, want >=1", res.AsrResults)
	}
	// sink가 본 asr_result 수 == 요약 카운트(이중 계상/누락 없음).
	if seenAsr != res.AsrResults {
		t.Fatalf("OnEvent saw %d asr_result, but Result.AsrResults = %d", seenAsr, res.AsrResults)
	}
	// 기존 event_output 경로 불변(class_event도 여전히 sink로 흐름).
	if seenClass != res.ClassEvents {
		t.Fatalf("OnEvent saw %d class_event, but Result.ClassEvents = %d", seenClass, res.ClassEvents)
	}
}

// --enable-asr 비활성(기본)에서는 asr_result 0 + ASR 스테이지 미배선(회귀 방지).
func TestPipelineAsrDisabledByDefault(t *testing.T) {
	s := smokeSettings()
	up := []float64{0.5, 0.5, 0.5, 0.5}
	scores := append(up, make([]float64, 12)...)
	model := &rampModel{label: "Speech", scores: scores}
	samples := make([]float32, 2000)
	for i := range samples {
		samples[i] = 0.5
	}
	src := audio.NewFileSource(samples, s.AudioSampleRateHz, 64)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	res := Run(ctx, Options{
		Settings: s, Src: src, Model: model, DetectCfg: asrDetectConfig(),
		MaxWindows: 16, PollSleep: time.Millisecond,
	})
	if res.AsrResults != 0 {
		t.Fatalf("asr_results = %d, want 0 (ASR off by default)", res.AsrResults)
	}
}

// ★ 연속 발화 재트리거 end-to-end(GD-072). detect는 class_event를 **상태 전이에만** 발행하므로
// 발화가 계속되는 동안에는 새 트리거가 오지 않는다 → `TriggerActive` 훅이 없으면 ASR은 첫 결과
// 뒤 IDLE로 남는다(실측: 연속 3발화 클립에서 asr_result=1).
//
// 여기서는 Speech 점수를 **계속 높게** 유지해 detect를 ACTIVE로 붙잡아 두고, 소스도 **라이브처럼
// 계속 오디오를 흘린다**(pacedSource). 배선이 살아 있으면 쿨다운마다 링 최신 지점에서 재수집한다.
//
// ★소스가 pacing되어야 하는 이유(GD-075): 재진입에는 **전진 가드**가 있다 — 링이 직전 처리
// 구간을 충분히 지나야 재진입한다. FileSource는 즉시 전량 전달하고 멈추므로 링이 정지해
// (올바르게) 재진입이 막힌다. 즉 이 테스트가 검증하려는 건 "라이브에서 오디오가 계속 들어올 때
// 재진입한다"이므로, 소스도 그렇게 모사해야 한다.
func TestPipelineAsrReentersWhileCategoryActive(t *testing.T) {
	s := smokeSettings()
	s.SedScoreQueueMaxsize = 4096
	// 계속 0.5 유지 → detect는 ONSET→ACTIVE 후 **전이 없이 ACTIVE로 머문다**(추가 트리거 없음).
	model := &rampModel{label: "Speech", scores: []float64{0.5}}
	samples := make([]float32, 2000)
	for i := range samples {
		samples[i] = 0.5
	}
	src := &pacedSource{samples: samples, sampleRate: s.AudioSampleRateHz, block: 64, gap: 2 * time.Millisecond}

	asrCfg := asr.DefaultConfig()
	asrCfg.TriggerCategory = "human_speech"
	// 재진입 구간은 [newest-lookback, newest]라 lookback >= min_segment여야 스킵되지 않는다.
	asrCfg.LookbackSeconds = 0.05
	asrCfg.TailMarginSeconds = 0.0
	asrCfg.CooldownSeconds = 0.02
	asrCfg.MinSegmentSeconds = 0.01
	asrCfg.CollectTimeoutSeconds = 0.05
	asrCfg.PollTimeoutS = 0.002

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	res := Run(ctx, Options{
		Settings: s, Src: src, Model: model, DetectCfg: asrDetectConfig(),
		MaxWindows: 100000, PollSleep: time.Millisecond,
		EnableAsr: true, AsrConfig: asrCfg,
	})

	// 훅이 배선되지 않았다면 첫 결과 뒤 재진입이 없어 정확히 1건에서 멈춘다.
	if res.AsrResults < 2 {
		t.Fatalf("asr_results = %d, want >=2 (카테고리가 ACTIVE인 동안 재진입해야 한다)", res.AsrResults)
	}
	if len(res.SystemEvents) != 0 {
		t.Fatalf("unexpected system events: %+v", res.SystemEvents)
	}
}

// pacedSource는 오디오를 **시간에 걸쳐** 흘리는 소스다(라이브 캡처 모사).
// FileSource는 realtime 페이싱이 없어 즉시 전량 전달하고 멈추므로, 링이 계속 전진해야
// 성립하는 동작(ASR 재진입 전진 가드, GD-075)을 검증할 수 없다.
type pacedSource struct {
	samples    []float32
	sampleRate int
	block      int
	gap        time.Duration

	mu      sync.Mutex
	stop    chan struct{}
	started bool
}

func (p *pacedSource) Start(onBlock func(pcm []float32, ts float64)) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.started {
		return errors.New("pacedSource already started")
	}
	p.started = true
	p.stop = make(chan struct{})
	stop := p.stop
	go func() {
		total := 0
		// 샘플을 소진하면 처음부터 반복한다 — 라이브 마이크처럼 **끊기지 않게**.
		for {
			for off := 0; off < len(p.samples); off += p.block {
				select {
				case <-stop:
					return
				default:
				}
				end := off + p.block
				if end > len(p.samples) {
					end = len(p.samples)
				}
				onBlock(p.samples[off:end], float64(total)/float64(p.sampleRate))
				total += end - off
				time.Sleep(p.gap)
			}
		}
	}()
	return nil
}

func (p *pacedSource) Stop() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.started {
		return nil
	}
	close(p.stop)
	p.started = false
	return nil
}
