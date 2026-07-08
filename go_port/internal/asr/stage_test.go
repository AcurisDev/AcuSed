package asr

import (
	"context"
	"runtime"
	"testing"
	"time"

	"github.com/acuris/pytogo/internal/audio"
	"github.com/acuris/pytogo/internal/msg"
	"github.com/acuris/pytogo/internal/rt"
)

const stageSR = 1000

// stageConfig: tail_margin=0·cooldown=0·짧은 poll로 빠르게 finalize.
func stageConfig() Config {
	c := DefaultConfig()
	c.LookbackSeconds = 0.0
	c.TailMarginSeconds = 0.0
	c.CooldownSeconds = 0.0
	c.MinSegmentSeconds = 0.2
	c.CollectTimeoutSeconds = 0.2
	c.PollTimeoutS = 0.002
	return c
}

func newTriggerQueue(name string) *rt.Queue[msg.Message] {
	return rt.NewQueue[msg.Message](rt.Spec{Name: name, Maxsize: 16, Policy: rt.DropOld})
}

// 링에 [0, durS] 구간의 오디오를 채운다(진폭 0.5).
func fillRing(durS float64) *audio.RingBuffer {
	rb := audio.NewRingBuffer(audio.AudioFormat{SampleRateHz: stageSR, Channels: 1}, 10.0)
	n := int(durS * stageSR)
	pcm := make([]float32, n)
	for i := range pcm {
		pcm[i] = 0.5
	}
	rb.Append(pcm, n, 0.0)
	return rb
}

// classEvent는 asr_trigger로 넣을 human_speech class_event를 만든다.
func classEvent(newState string, streamTs float64) msg.Message {
	return msg.NewClassEvent(streamTs, msg.ClassEvent{
		Label: "Speech", Category: "human_speech", NewState: newState,
	})
}

// 정상 경로: ONSET→DECAY 트리거 → 구간 읽기 → DummyAsrModel → asr_result 1건(경계·텍스트 검증).
func TestAsrStageHappyPath(t *testing.T) {
	rb := fillRing(2.0)
	in := newTriggerQueue("asr_trigger")
	out := newTriggerQueue("asr_output")

	in.PutNowait(classEvent("ONSET", 0.5), 0.5, "test")
	in.PutNowait(classEvent("DECAY", 1.5), 1.5, "test")

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	n, err := RunStage(ctx, in, rb, DummyAsrModel{}, IdentityPreprocessor{}, out, StageParams{
		Config: stageConfig(), SampleRateHz: stageSR, ThreadName: "asr_thread",
		MaxTranscriptions: 1,
	})
	if err != nil {
		t.Fatalf("RunStage err = %v", err)
	}
	if n != 1 {
		t.Fatalf("transcribed = %d, want 1", n)
	}

	m, ok := out.TryGet()
	if !ok {
		t.Fatal("no asr_result published")
	}
	res, ok := m.(msg.AsrResult)
	if !ok {
		t.Fatalf("published msg type = %T, want AsrResult", m)
	}
	// 구간 경계(asr_thread 대응): start=onset-lookback=0.5, end=min(buffer_newest=2.0, start+max_audio=3.0)=2.0.
	// end는 segment_latest(1.5)가 아니라 링 최신 지점을 쓴다(Python PREPROCESSING).
	if res.SegmentStartTs != 0.5 {
		t.Fatalf("segment_start = %.3f, want 0.5", res.SegmentStartTs)
	}
	if res.SegmentEndTs != 2.0 {
		t.Fatalf("segment_end = %.3f, want 2.0 (buffer_newest)", res.SegmentEndTs)
	}
	if res.StreamTs != 1.5 {
		t.Fatalf("stream_ts = %.3f, want 1.5 (segment_latest)", res.StreamTs)
	}
	if res.Type != "asr_result" {
		t.Fatalf("type = %q, want asr_result", res.Type)
	}
	if res.Language != "dummy" || res.Confidence != 1.0 {
		t.Fatalf("dummy fields wrong: lang=%q conf=%.2f", res.Language, res.Confidence)
	}
	// DummyAsrModel: 읽은 샘플 수 = [0.5,2.0]*1000 = 1500 samples → 1.5s.
	if res.DurationS < 1.4 || res.DurationS > 1.6 {
		t.Fatalf("duration_s = %.3f, want ~1.5", res.DurationS)
	}
}

// ctx 취소 시 즉시 반환(누수 없음).
func TestAsrStageCancelReturns(t *testing.T) {
	rb := fillRing(1.0)
	in := newTriggerQueue("asr_trigger")
	out := newTriggerQueue("asr_output")

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := RunStage(ctx, in, rb, DummyAsrModel{}, IdentityPreprocessor{}, out, StageParams{
			Config: stageConfig(), SampleRateHz: stageSR, ThreadName: "asr_thread",
		})
		done <- err
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("RunStage returned nil err on cancel, want ctx.Err()")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("RunStage did not return after cancel (leak)")
	}
}

// panic 모델 → THREAD_DIED SystemEvent 승격(crash 없음), asr_result 미발행.
func TestAsrStagePanicToThreadDied(t *testing.T) {
	rb := fillRing(2.0)
	in := newTriggerQueue("asr_trigger")
	out := newTriggerQueue("asr_output")
	in.PutNowait(classEvent("ONSET", 0.5), 0.5, "test")
	in.PutNowait(classEvent("DECAY", 1.5), 1.5, "test")

	var events []rt.SystemEvent
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	n, _ := RunStage(ctx, in, rb, panicAsrModel{}, IdentityPreprocessor{}, out, StageParams{
		Config: stageConfig(), SampleRateHz: stageSR, ThreadName: "asr_thread",
		MaxTranscriptions: 1,
		OnSystemEvent:     func(e rt.SystemEvent) { events = append(events, e) },
	})
	if n != 1 {
		t.Fatalf("transcribed = %d, want 1 (counted even on failure)", n)
	}
	if _, ok := out.TryGet(); ok {
		t.Fatal("asr_result published despite transcribe panic")
	}
	var sawThreadDied bool
	for _, e := range events {
		if e.Kind == rt.ThreadDied {
			sawThreadDied = true
		}
	}
	if !sawThreadDied {
		t.Fatalf("expected THREAD_DIED system event, got %+v", events)
	}
}

// 짧은 구간(min_segment 미만) → 스킵, asr_result 미발행. onset<lookback으로 start=0.
func TestAsrStageMinSegmentSkip(t *testing.T) {
	rb := fillRing(1.0)
	in := newTriggerQueue("asr_trigger")
	out := newTriggerQueue("asr_output")

	cfg := stageConfig()
	cfg.LookbackSeconds = 0.0
	cfg.MinSegmentSeconds = 0.5
	// onset=0.1, DECAY=0.2 → actual=0.2 < 0.5 → 스킵.
	in.PutNowait(classEvent("ONSET", 0.1), 0.1, "test")
	in.PutNowait(classEvent("DECAY", 0.2), 0.2, "test")

	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	// MaxTranscriptions=0(무제한): 스킵이면 발행 없이 ctx 취소로 종료.
	_, _ = RunStage(ctx, in, rb, DummyAsrModel{}, IdentityPreprocessor{}, out, StageParams{
		Config: cfg, SampleRateHz: stageSR, ThreadName: "asr_thread",
	})
	if _, ok := out.TryGet(); ok {
		t.Fatal("asr_result published for sub-min_segment window (should skip)")
	}
}

// 반복 구동 후 goroutine 누수 없음.
func TestAsrStageNoLeak(t *testing.T) {
	run := func() {
		rb := fillRing(2.0)
		in := newTriggerQueue("asr_trigger")
		out := newTriggerQueue("asr_output")
		in.PutNowait(classEvent("ONSET", 0.5), 0.5, "test")
		in.PutNowait(classEvent("DECAY", 1.5), 1.5, "test")
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_, _ = RunStage(ctx, in, rb, DummyAsrModel{}, IdentityPreprocessor{}, out, StageParams{
			Config: stageConfig(), SampleRateHz: stageSR, ThreadName: "asr_thread",
			MaxTranscriptions: 1,
		})
	}
	run()
	time.Sleep(30 * time.Millisecond)
	runtime.GC()
	base := runtime.NumGoroutine()
	for i := 0; i < 15; i++ {
		run()
	}
	time.Sleep(50 * time.Millisecond)
	runtime.GC()
	if after := runtime.NumGoroutine(); after > base+3 {
		t.Fatalf("goroutine leak: base=%d after=%d", base, after)
	}
}

type panicAsrModel struct{}

func (panicAsrModel) Transcribe(pcm []float32, sampleRateHz int) (msg.AsrResult, error) {
	panic("asr boom")
}
