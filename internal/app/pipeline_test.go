package app

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/acurisdev/acused/internal/audio"
	"github.com/acurisdev/acused/internal/config"
	"github.com/acurisdev/acused/internal/detect"
	"github.com/acurisdev/acused/internal/msg"
	"github.com/acurisdev/acused/internal/rt"
	"github.com/acurisdev/acused/internal/segment"
	"github.com/acurisdev/acused/internal/speech"
)

// rampModel은 프레임마다 지정 라벨 점수를 시퀀스대로 반환하는 stub Model.
// (DummyModel=0.0은 이벤트를 못 내므로 wiring 검증엔 이 stub을 쓴다.)
type rampModel struct {
	label  string
	scores []float64
	mu     sync.Mutex
	i      int
}

func (m *rampModel) Predict(pcm []float32, sampleRate int) (map[string]float64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v := 0.0
	if m.i < len(m.scores) {
		v = m.scores[m.i]
	} else if len(m.scores) > 0 {
		v = m.scores[len(m.scores)-1]
	}
	m.i++
	return map[string]float64{m.label: v}, nil
}

// dualRampModel은 두 라벨(detect용/speech용)을 각자의 시퀀스대로 동시에 반환하는 stub Model.
// detect와 Speech FSM을 같은 파이프라인에서 동시에 구동하는 fan-out(GD-029) 회귀 테스트에 쓴다.
type dualRampModel struct {
	labelA, labelB   string
	scoresA, scoresB []float64
	mu               sync.Mutex
	i                int
}

func (m *dualRampModel) at(scores []float64, i int) float64 {
	if i < len(scores) {
		return scores[i]
	}
	if len(scores) > 0 {
		return scores[len(scores)-1]
	}
	return 0.0
}

func (m *dualRampModel) Predict(pcm []float32, sampleRate int) (map[string]float64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]float64{m.labelA: m.at(m.scoresA, m.i), m.labelB: m.at(m.scoresB, m.i)}
	m.i++
	return out, nil
}

// panicModel은 Predict마다 panic해 코어 스테이지(sed) THREAD_DIED를 유발한다.
// (sed.Run은 panic을 recover해 THREAD_DIED로 승격 후 루프를 계속하므로, Supervisor의
// 치명 판단(→ graceful shutdown)으로만 파이프라인이 접혀야 한다.)
type panicModel struct{}

func (panicModel) Predict(pcm []float32, sampleRate int) (map[string]float64, error) {
	panic("boom")
}

// 작은 결정적 설정(sr 1000, window/hop 0.01)으로 파이프라인을 빠르게 구동.
func smokeSettings() config.Settings {
	s := config.Default()
	s.AudioSampleRateHz = 1000
	s.RingBufferSeconds = 5
	s.SedWindowSeconds = 0.01 // 10 samples
	s.SedHopSeconds = 0.01
	return s
}

// M3 siren 시나리오를 본뜬 detect 설정(카테고리 1개, 결정적).
func smokeDetectConfig() detect.EventDetectionConfig {
	return detect.EventDetectionConfig{
		Categories: []detect.CategorySpec{{
			Name: "test", SeverityWeight: 2.0, Mode: "normal",
			Classes: []detect.ClassSpec{{
				Label: "X", EmaAlpha: 1.0, PeakHoldGamma: 0.85,
				OnsetThreshold: 0.3, ActiveThreshold: 0.3, DecayThreshold: 0.15, IdleThreshold: 0.1,
				OnsetHoldSteps: 1, DecayHoldSteps: 2, RecentLatchSteps: 10,
			}},
		}},
		Aggregate: detect.AggregateFsmConfig{
			AttentionThreshold: 1.0, WarningThreshold: 2.0, EmergencyThreshold: 3.0,
			NormalThreshold: 0.5, AttentionDownThreshold: 1.0, WarningDownThreshold: 2.0,
			HoldSteps: 2,
		},
		LevelGate:          detect.LevelGateConfig{MinRmsDbForOnset: -55, SilenceRmsDb: -60, WeightLminDb: -55, WeightLmaxDb: -18, SilenceDecayHoldScale: 0.5},
		EmitClassEvents:    true,
		EmitSeverityEvents: true,
	}
}

// end-to-end: FileSource(loud PCM) → sed(stub ramp) → detect → event_output.
// NORMAL→상승→하강 전이 + 4종 발행 + 취소 합류(-race).
func TestPipelineEndToEndEvents(t *testing.T) {
	s := smokeSettings()
	// 16 window: X를 4프레임 0.5(상승), 12프레임 0.0(하강)으로 램프.
	up := []float64{0.5, 0.5, 0.5, 0.5}
	scores := append(up, make([]float64, 12)...)
	model := &rampModel{label: "X", scores: scores}
	samples := make([]float32, 2000)
	for i := range samples {
		samples[i] = 0.5
	}
	src := audio.NewFileSource(samples, s.AudioSampleRateHz, 64)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	res := Run(ctx, Options{
		Settings: s, Src: src, Model: model, DetectCfg: smokeDetectConfig(),
		MaxWindows: 16, PollSleep: time.Millisecond,
	})

	if res.SedScores != 16 {
		t.Fatalf("sed frames = %d, want 16", res.SedScores)
	}
	if res.YamnetScores != 16 {
		t.Fatalf("yamnet_scores = %d, want 16", res.YamnetScores)
	}
	if res.ClassEvents < 3 {
		t.Fatalf("class_events = %d, want >=3 (up+down transitions)", res.ClassEvents)
	}
	if res.SeverityChanges < 3 {
		t.Fatalf("severity_changes = %d, want >=3", res.SeverityChanges)
	}
	if res.FinalSeverity != "NORMAL" {
		t.Fatalf("final severity = %s, want NORMAL (decayed back)", res.FinalSeverity)
	}
	if res.SeverityStatuses < 1 {
		t.Fatalf("severity_statuses = %d, want >=1", res.SeverityStatuses)
	}
	if len(res.SystemEvents) != 0 {
		t.Fatalf("unexpected system events: %+v", res.SystemEvents)
	}
	if res.ShutdownTriggered {
		t.Fatalf("ShutdownTriggered = true on clean run, want false")
	}
	for name, d := range res.Drops {
		if d.DroppedNew > 0 || d.DroppedOld > 0 {
			t.Fatalf("unexpected drops[%s]: %+v", name, d)
		}
	}
}

// OnSedScore 관측 훅(GD-083)은 SED가 발행한 프레임마다 1회 불리고, 켜도 detect 결과가 바뀌지 않는다.
func TestPipelineOnSedScoreObservesEveryFrame(t *testing.T) {
	s := smokeSettings()
	scores := append([]float64{0.5, 0.5, 0.5, 0.5}, make([]float64, 12)...)
	samples := make([]float32, 2000)
	for i := range samples {
		samples[i] = 0.5
	}
	run := func(hook func(msg.SedScore)) Result {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return Run(ctx, Options{
			Settings: s, Src: audio.NewFileSource(samples, s.AudioSampleRateHz, 64),
			Model: &rampModel{label: "X", scores: scores}, DetectCfg: smokeDetectConfig(),
			MaxWindows: 16, PollSleep: time.Millisecond, OnSedScore: hook,
		})
	}
	var mu sync.Mutex
	var seen []msg.SedScore
	on := run(func(sc msg.SedScore) { mu.Lock(); seen = append(seen, sc); mu.Unlock() })
	off := run(nil)

	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 16 {
		t.Fatalf("observed %d sed_score, want 16", len(seen))
	}
	for i := 1; i < len(seen); i++ {
		if seen[i].StreamTs <= seen[i-1].StreamTs {
			t.Fatalf("observed out of order at %d: %v <= %v", i, seen[i].StreamTs, seen[i-1].StreamTs)
		}
	}
	if on.ClassEvents != off.ClassEvents || on.SeverityChanges != off.SeverityChanges || on.FinalSeverity != off.FinalSeverity {
		t.Fatalf("hook changed detect results: on=%+v off=%+v", on, off)
	}
}

// Speech FSM 활성화(fan-out, GD-029) 시에도 detect 결과가 비활성 때와 동일해야 한다(parity 불변 증명) +
// Speech FSM 자신도 segment_cmd를 정확히 1건 발행해야 한다.
func TestPipelineEndToEndWithSpeechFsm(t *testing.T) {
	s := smokeSettings()
	up := []float64{0.5, 0.5, 0.5, 0.5}
	xScores := append(up, make([]float64, 12)...)
	speechScores := append([]float64{0.9, 0.9, 0.3, 0.3}, make([]float64, 12)...)

	model := &dualRampModel{labelA: "X", scoresA: xScores, labelB: "Speech", scoresB: speechScores}
	samples := make([]float32, 2000)
	for i := range samples {
		samples[i] = 0.5
	}
	src := audio.NewFileSource(samples, s.AudioSampleRateHz, 64)

	speechCfg := speech.Config{
		EvidenceLabels: []string{"Speech"}, EmaAlpha: 1.0,
		EnterThreshold: 0.5, ExitThreshold: 0.4,
		CandidateHoldSteps: 0, SilenceHangoverSteps: 0,
		LookbackSeconds: 0, LookaheadSeconds: 0,
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	segCfg := segment.DefaultConfig()
	segCfg.OutputDir = t.TempDir()

	res := Run(ctx, Options{
		Settings: s, Src: src, Model: model, DetectCfg: smokeDetectConfig(),
		MaxWindows: 16, PollSleep: time.Millisecond,
		EnableSpeechFsm: true, SpeechCfg: speechCfg, SegmentCfg: segCfg,
	})

	if res.SedScores != 16 {
		t.Fatalf("sed frames = %d, want 16", res.SedScores)
	}
	if res.ClassEvents < 3 {
		t.Fatalf("class_events = %d, want >=3 (fan-out must not change detect behavior)", res.ClassEvents)
	}
	if res.SeverityChanges < 3 {
		t.Fatalf("severity_changes = %d, want >=3 (fan-out must not change detect behavior)", res.SeverityChanges)
	}
	if res.FinalSeverity != "NORMAL" {
		t.Fatalf("final severity = %s, want NORMAL", res.FinalSeverity)
	}
	if res.SegmentCmds != 1 {
		t.Fatalf("segment_cmds = %d, want 1", res.SegmentCmds)
	}
	if len(res.SystemEvents) != 0 {
		t.Fatalf("unexpected system events: %+v", res.SystemEvents)
	}
	for name, d := range res.Drops {
		if d.DroppedNew > 0 || d.DroppedOld > 0 {
			t.Fatalf("unexpected drops[%s]: %+v", name, d)
		}
	}
}

// 코어 스테이지(sed) THREAD_DIED → Supervisor가 치명 판단 → graceful shutdown 트리거 →
// 파이프라인이 ctx 타임아웃 전에 스스로 접혀야 한다(강제 종료·행 없음, ShutdownTriggered=true).
func TestPipelineSupervisorShutdownOnCriticalThreadDied(t *testing.T) {
	s := smokeSettings()
	src := audio.NewFileSource(make([]float32, 4000), s.AudioSampleRateHz, 64)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	done := make(chan Result, 1)
	go func() {
		done <- Run(ctx, Options{
			Settings: s, Src: src, Model: panicModel{}, DetectCfg: smokeDetectConfig(),
			MaxWindows: 1000000, PollSleep: time.Millisecond,
		})
	}()

	var res Result
	select {
	case res = <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("pipeline did not collapse after critical THREAD_DIED (supervisor shutdown failed / hang)")
	}

	if !res.ShutdownTriggered {
		t.Fatalf("ShutdownTriggered = false, want true (critical THREAD_DIED → graceful shutdown)")
	}
	var sawThreadDied bool
	for _, ev := range res.SystemEvents {
		if ev.Kind == rt.ThreadDied {
			sawThreadDied = true
		}
	}
	if !sawThreadDied {
		t.Fatalf("expected THREAD_DIED system event in snapshot, got %+v", res.SystemEvents)
	}
}

// ctx 취소만으로 파이프라인이 누수 없이 종료(Run 반환 = 합류 완료).
func TestPipelineCancelTerminates(t *testing.T) {
	s := smokeSettings()
	src := audio.NewFileSource(make([]float32, 500), s.AudioSampleRateHz, 64)
	model := &rampModel{label: "X", scores: []float64{0.5}}

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()

	done := make(chan struct{})
	go func() {
		// MaxWindows를 크게 잡아 데이터 소진 후 poll 상태 → ctx 타임아웃으로만 종료(unbounded 모사).
		Run(ctx, Options{
			Settings: s, Src: src, Model: model, DetectCfg: smokeDetectConfig(),
			MaxWindows: 100000, PollSleep: time.Millisecond,
		})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Run did not terminate after ctx timeout (goroutine leak)")
	}
}
