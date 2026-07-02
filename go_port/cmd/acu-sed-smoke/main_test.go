package main

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/acuris/pytogo/internal/audio"
	"github.com/acuris/pytogo/internal/config"
	"github.com/acuris/pytogo/internal/detect"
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
	// peak-hold(×0.85/frame)가 서서히 감쇠하므로 IDLE/NORMAL 복귀까지 충분한 decay 프레임을 준다(M3 siren 시나리오와 동형).
	up := []float64{0.5, 0.5, 0.5, 0.5}
	scores := append(up, make([]float64, 12)...)
	model := &rampModel{label: "X", scores: scores}
	// PCM 진폭 0.5 → rms ~-6dBFS → level gate weight 1.0(점수 그대로 통과).
	samples := make([]float32, 2000)
	for i := range samples {
		samples[i] = 0.5
	}
	src := audio.NewFileSource(samples, s.AudioSampleRateHz, 64)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	res := runPipeline(ctx, pipelineOpts{
		settings: s, src: src, model: model, detectCfg: smokeDetectConfig(),
		maxWindows: 16, pollSleep: time.Millisecond,
	})

	if res.SedScores != 16 {
		t.Fatalf("sed frames = %d, want 16", res.SedScores)
	}
	// yamnet_scores는 매 프레임(class_scores 있음) → 16.
	if res.YamnetScores != 16 {
		t.Fatalf("yamnet_scores = %d, want 16", res.YamnetScores)
	}
	// class_event: IDLE→ONSET→ACTIVE 상승 + 하강(DECAY→…→IDLE) 여러 전이.
	if res.ClassEvents < 3 {
		t.Fatalf("class_events = %d, want >=3 (up+down transitions)", res.ClassEvents)
	}
	// severity_change: NORMAL→ATTENTION→WARNING 상승 후 하강 → 최소 3.
	if res.SeverityChanges < 3 {
		t.Fatalf("severity_changes = %d, want >=3", res.SeverityChanges)
	}
	// WARNING 도달 후 하강 → 최종 severity는 다시 NORMAL로 복귀.
	if res.FinalSeverity != "NORMAL" {
		t.Fatalf("final severity = %s, want NORMAL (decayed back)", res.FinalSeverity)
	}
	// severity_status는 level≠NORMAL 프레임에서 발행 → 몇 개는 있어야 함.
	if res.SeverityStatuses < 1 {
		t.Fatalf("severity_statuses = %d, want >=1", res.SeverityStatuses)
	}
	// 깨끗한 실행 → 시스템 이벤트 없음(THREAD_DIED/AUDIO_*).
	if len(res.SystemEvents) != 0 {
		t.Fatalf("unexpected system events: %+v", res.SystemEvents)
	}
	// 드롭 없음(cap 충분).
	for name, d := range res.Drops {
		if d.DroppedNew > 0 || d.DroppedOld > 0 {
			t.Fatalf("unexpected drops[%s]: %+v", name, d)
		}
	}
}

// ctx 취소만으로 파이프라인이 누수 없이 종료(runPipeline 반환 = 합류 완료).
func TestPipelineCancelTerminates(t *testing.T) {
	s := smokeSettings()
	src := audio.NewFileSource(make([]float32, 500), s.AudioSampleRateHz, 64)
	model := &rampModel{label: "X", scores: []float64{0.5}}

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()

	done := make(chan struct{})
	go func() {
		// maxWindows를 크게 잡아 데이터 소진 후 poll 상태 → ctx 타임아웃으로만 종료.
		runPipeline(ctx, pipelineOpts{
			settings: s, src: src, model: model, detectCfg: smokeDetectConfig(),
			maxWindows: 100000, pollSleep: time.Millisecond,
		})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("runPipeline did not terminate after ctx timeout (goroutine leak)")
	}
}
