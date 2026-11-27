package asr

import (
	"context"
	"runtime"
	"testing"
	"time"

	"github.com/acurisdev/acused/internal/audio"
	"github.com/acurisdev/acused/internal/msg"
	"github.com/acurisdev/acused/internal/rt"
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

// ★ 연속 발화 재트리거(GD-072). detect는 class_event를 **상태 전이에만** 발행하므로,
// 연속 발화 중에는 시작의 ONSET 이후 새 트리거가 오지 않는다. TriggerActive가 nil이면
// ASR은 첫 결과 뒤 IDLE로 남아 다시 돌지 않는다 — 실측에서 연속 3발화가 asr_result=1이었다.
//
// 이 테스트는 **결함을 먼저 재현하고(nil → 1건) 수정을 증명한다(훅 → 2건 이상)**.
// wall clock 의존을 피하려고 Clock을 주입한다(파일 리플레이에서 관측 불가한 이유이기도 하다).
func TestAsrStageReentryNeedsTriggerActive(t *testing.T) {
	// 쿨다운이 있어야 재진입 경로(쿨다운 대기 → 큐 빔 → TriggerActive 확인)를 지난다.
	cfg := stageConfig()
	cfg.CooldownSeconds = 0.5
	// 재진입 구간은 [newest-lookback, newest]로 잡히므로 **lookback >= min_segment**가 아니면
	// MinSegmentOK에 걸려 스킵된다(운영값 1.5 >= 0.5과 같은 관계를 테스트에서도 유지).
	cfg.LookbackSeconds = 0.5

	run := func(triggerActive func() bool) int {
		rb := fillRing(8.0)
		in := newTriggerQueue("asr_trigger")
		out := newTriggerQueue("asr_output")
		// 발화 시작의 두 전이만 온다(연속 발화라 이후 전이 없음) — ACTIVE가 구간을 넓혀
		// 첫 건이 MinSegmentOK를 통과한다.
		in.PutNowait(classEvent("ONSET", 0.5), 0.5, "test")
		in.PutNowait(classEvent("ACTIVE", 1.5), 1.5, "test")

		// 주입 시계: 호출할 때마다 조금씩 흘러 쿨다운이 결정적으로 만료된다.
		var ticks float64
		clock := func() float64 { ticks += 0.05; return ticks }

		// 재진입이 없는 케이스는 2건을 못 채워 ctx 타임아웃까지 도는 게 정상이라 짧게 잡는다.
		ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
		defer cancel()
		n, _ := RunStage(ctx, in, rb, DummyAsrModel{}, IdentityPreprocessor{}, out, StageParams{
			Config: cfg, SampleRateHz: stageSR, ThreadName: "asr_thread",
			MaxTranscriptions: 2, // 2건 나오면 즉시 종료(안 나오면 ctx 타임아웃까지)
			TriggerActive:     triggerActive,
			Clock:             clock,
		})
		return n
	}

	if got := run(nil); got != 1 {
		t.Fatalf("TriggerActive=nil이면 재진입이 없어 1건이어야 한다(결함 재현), got %d", got)
	}
	if got := run(func() bool { return true }); got < 2 {
		t.Fatalf("TriggerActive가 활성을 알리면 재진입해 2건 이상이어야 한다, got %d", got)
	}
	// 카테고리가 비활성이면 재진입하지 않는다(과도 트리거 방지).
	if got := run(func() bool { return false }); got != 1 {
		t.Fatalf("TriggerActive=false면 재진입하면 안 된다, got %d", got)
	}
}

// ★ 재진입 전진 가드(GD-075). 재진입은 "링 최신 지점"에서 다시 수집하는데, 링이 그만큼
// 나아갔는지 보지 않으면 **같은 오디오를 반복 인식**한다.
//
// 실측(017): 파일 리플레이에서 오디오가 끝나 링이 멈추자 동일 구간을 **16번** 연속 인식했다.
// 여기서는 링을 고정(더 이상 안 늘어남)해 그 상황을 재현한다 — 가드가 있으면 1건에서 멈춘다.
func TestAsrStageReentryGuardStopsRepeatOnStalledRing(t *testing.T) {
	cfg := stageConfig()
	cfg.CooldownSeconds = 0.05
	cfg.LookbackSeconds = 0.5
	cfg.MinSegmentSeconds = 0.2

	rb := fillRing(3.0) // 링이 3.0s에서 멈춘다(파일 EOF와 같은 상황)
	in := newTriggerQueue("asr_trigger")
	out := newTriggerQueue("asr_output")
	in.PutNowait(classEvent("ONSET", 0.5), 0.5, "test")
	in.PutNowait(classEvent("ACTIVE", 1.5), 1.5, "test")

	var ticks float64
	clock := func() float64 { ticks += 0.05; return ticks }

	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	n, _ := RunStage(ctx, in, rb, DummyAsrModel{}, IdentityPreprocessor{}, out, StageParams{
		Config: cfg, SampleRateHz: stageSR, ThreadName: "asr_thread",
		MaxTranscriptions: 20, // 가드가 없으면 여기까지 치솟는다
		TriggerActive:     func() bool { return true },
		Clock:             clock,
	})
	// 링이 멈춰 있으므로 새로 인식할 오디오가 없다 → 첫 건 이후 재진입하면 안 된다.
	if n > 2 {
		t.Fatalf("정지한 링에서 %d건 인식 — 같은 오디오를 반복하고 있다(전진 가드 미작동)", n)
	}
}

// 링이 계속 전진하면 재진입이 정상 동작해야 한다(가드가 재진입 자체를 막으면 안 된다).
func TestAsrStageReentryStillWorksWhenRingAdvances(t *testing.T) {
	cfg := stageConfig()
	cfg.CooldownSeconds = 0.02
	cfg.LookbackSeconds = 0.5
	cfg.MinSegmentSeconds = 0.2

	rb := fillRing(3.0)
	in := newTriggerQueue("asr_trigger")
	out := newTriggerQueue("asr_output")
	in.PutNowait(classEvent("ONSET", 0.5), 0.5, "test")
	in.PutNowait(classEvent("ACTIVE", 1.5), 1.5, "test")

	// 링을 계속 늘려 라이브 캡처를 흉내낸다.
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		ts := 3.0
		blk := make([]float32, stageSR/2) // 0.5s
		for i := range blk {
			blk[i] = 0.5
		}
		for {
			select {
			case <-stop:
				return
			default:
			}
			rb.Append(blk, len(blk), ts)
			ts += 0.5
			time.Sleep(10 * time.Millisecond)
		}
	}()

	var ticks float64
	clock := func() float64 { ticks += 0.05; return ticks }
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	n, _ := RunStage(ctx, in, rb, DummyAsrModel{}, IdentityPreprocessor{}, out, StageParams{
		Config: cfg, SampleRateHz: stageSR, ThreadName: "asr_thread",
		MaxTranscriptions: 3,
		TriggerActive:     func() bool { return true },
		Clock:             clock,
	})
	if n < 2 {
		t.Fatalf("링이 전진하는데 %d건뿐 — 가드가 재진입을 과하게 막는다", n)
	}
}
