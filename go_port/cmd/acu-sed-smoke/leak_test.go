package main

import (
	"context"
	"runtime"
	"testing"
	"time"

	"github.com/acuris/pytogo/internal/audio"
	"github.com/acuris/pytogo/internal/speech"
)

// 반복 구동 후 goroutine 수가 기준선으로 복귀하는지(누수 없음) 확인.
// 각 runPipeline은 context 취소 + Runner.Wait로 전 스테이지를 합류시켜야 한다.
func TestPipelineNoGoroutineLeak(t *testing.T) {
	s := smokeSettings()
	run := func() {
		src := audio.NewFileSource(make([]float32, 1000), s.AudioSampleRateHz, 64)
		model := &rampModel{label: "X", scores: []float64{0.5, 0.5, 0.5, 0, 0, 0}}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = runPipeline(ctx, pipelineOpts{
			settings: s, src: src, model: model, detectCfg: smokeDetectConfig(),
			maxWindows: 6, pollSleep: time.Millisecond,
		})
	}

	// 워밍업(런타임 내부 goroutine 안정화) 후 기준선 측정.
	run()
	time.Sleep(50 * time.Millisecond)
	runtime.GC()
	base := runtime.NumGoroutine()

	for i := 0; i < 20; i++ {
		run()
	}
	time.Sleep(100 * time.Millisecond)
	runtime.GC()
	after := runtime.NumGoroutine()

	// 약간의 여유(런타임/테스트 goroutine 변동)만 허용.
	if after > base+3 {
		t.Fatalf("goroutine leak: base=%d after 20 runs=%d", base, after)
	}
}

// Speech FSM 활성화(fan-out tee + speech 스테이지 추가 goroutine, GD-029)에서도 누수 없이 합류한다.
func TestPipelineNoGoroutineLeakWithSpeechFsm(t *testing.T) {
	s := smokeSettings()
	run := func() {
		src := audio.NewFileSource(make([]float32, 1000), s.AudioSampleRateHz, 64)
		model := &rampModel{label: "X", scores: []float64{0.5, 0.5, 0.5, 0, 0, 0}}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = runPipeline(ctx, pipelineOpts{
			settings: s, src: src, model: model, detectCfg: smokeDetectConfig(),
			maxWindows: 6, pollSleep: time.Millisecond,
			enableSpeechFsm: true, speechCfg: speech.DefaultConfig(),
		})
	}

	run()
	time.Sleep(50 * time.Millisecond)
	runtime.GC()
	base := runtime.NumGoroutine()

	for i := 0; i < 20; i++ {
		run()
	}
	time.Sleep(100 * time.Millisecond)
	runtime.GC()
	after := runtime.NumGoroutine()

	if after > base+3 {
		t.Fatalf("goroutine leak: base=%d after 20 runs=%d", base, after)
	}
}
