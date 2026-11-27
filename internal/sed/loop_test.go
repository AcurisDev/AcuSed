package sed

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/acurisdev/acused/internal/audio"
	"github.com/acurisdev/acused/internal/msg"
	"github.com/acurisdev/acused/internal/rt"
)

func constPCM(n int, v float32) []float32 {
	out := make([]float32, n)
	for i := range out {
		out[i] = v
	}
	return out
}

func approxEq(a, b float64) bool { return math.Abs(a-b) <= 1e-9 }

// 결정적 replay: 미리 채운 RingBuffer + DummyModel → MaxWindows 발행. window/lag/levels/scores 검증.
func TestRunDeterministicReplay(t *testing.T) {
	sr := 1000
	rb := audio.NewRingBuffer(audio.AudioFormat{SampleRateHz: sr, Channels: 1}, 5)
	rb.Append(constPCM(100, 0.5), 100, 0.0) // 0.1s @ sr1000, oldest=0 newest=0.1

	out := rt.NewQueue[msg.SedScore](rt.Spec{Name: "sed_score_queue", Maxsize: 16, Policy: rt.DropOld})
	m := DummyModel{ClassName: "sed_dummy"}

	err := Run(context.Background(), rb, m, out, Params{
		WindowSeconds: 0.01, HopSeconds: 0.01, ScoreTimestamp: ScoreWindowEnd,
		PollSleep: time.Millisecond, MaxWindows: 3,
	})
	if err != nil {
		t.Fatalf("Run err = %v, want nil", err)
	}

	var got []msg.SedScore
	for {
		v, ok := out.TryGet()
		if !ok {
			break
		}
		got = append(got, v)
	}
	if len(got) != 3 {
		t.Fatalf("published %d, want 3", len(got))
	}

	// window_end 0.01/0.02/0.03, window_start 0.00/0.01/0.02, lag = newest(0.1)-window_end.
	wantEnds := []float64{0.01, 0.02, 0.03}
	for i, sc := range got {
		if !approxEq(sc.WindowEndTs, wantEnds[i]) || !approxEq(sc.WindowStartTs, wantEnds[i]-0.01) {
			t.Fatalf("[%d] window = [%v,%v], want end %v", i, sc.WindowStartTs, sc.WindowEndTs, wantEnds[i])
		}
		if !approxEq(sc.StreamTs, wantEnds[i]) { // score_ts = window_end
			t.Fatalf("[%d] stream_ts = %v, want %v", i, sc.StreamTs, wantEnds[i])
		}
		if wantLag := 0.1 - wantEnds[i]; !approxEq(sc.LagS, wantLag) {
			t.Fatalf("[%d] lag = %v, want %v", i, sc.LagS, wantLag)
		}
		if !approxEq(sc.Peak, 0.5) || !approxEq(sc.Rms, 0.5) {
			t.Fatalf("[%d] levels peak=%v rms=%v, want 0.5/0.5", i, sc.Peak, sc.Rms)
		}
		if v, ok := sc.ClassScores["sed_dummy"]; !ok || v != 0.0 {
			t.Fatalf("[%d] class_scores = %v, want {sed_dummy:0}", i, sc.ClassScores)
		}
		if sc.Type != "sed_score" || sc.SchemaVersion != 1 {
			t.Fatalf("[%d] common fields wrong: %+v", i, sc.Base)
		}
	}
}

// OnScore 관측 훅(GD-083)은 발행한 sed_score를 같은 순서·같은 값으로 받는다. 큐 발행은 그대로다.
func TestRunOnScoreObservesPublished(t *testing.T) {
	rb := audio.NewRingBuffer(audio.AudioFormat{SampleRateHz: 1000, Channels: 1}, 5)
	rb.Append(constPCM(100, 0.5), 100, 0.0)
	out := rt.NewQueue[msg.SedScore](rt.Spec{Name: "sed_score_queue", Maxsize: 16, Policy: rt.DropOld})

	var seen []msg.SedScore
	err := Run(context.Background(), rb, DummyModel{ClassName: "sed_dummy"}, out, Params{
		WindowSeconds: 0.01, HopSeconds: 0.01, ScoreTimestamp: ScoreWindowEnd,
		PollSleep: time.Millisecond, MaxWindows: 3,
		OnScore: func(sc msg.SedScore) { seen = append(seen, sc) },
	})
	if err != nil {
		t.Fatalf("Run err = %v, want nil", err)
	}
	if len(seen) != 3 || out.Len() != 3 {
		t.Fatalf("observed %d / queued %d, want 3 / 3", len(seen), out.Len())
	}
	for i := range seen {
		q, _ := out.TryGet()
		if seen[i].StreamTs != q.StreamTs || seen[i].RmsDbfs != q.RmsDbfs {
			t.Fatalf("[%d] observed %+v != queued %+v", i, seen[i], q)
		}
	}
}

// score_timestamp=window_mid이면 msg_ts=(start+end)/2.
func TestRunWindowMid(t *testing.T) {
	rb := audio.NewRingBuffer(audio.AudioFormat{SampleRateHz: 1000, Channels: 1}, 5)
	rb.Append(constPCM(100, 0.25), 100, 0.0)
	out := rt.NewQueue[msg.SedScore](rt.Spec{Name: "q", Maxsize: 8, Policy: rt.DropOld})

	_ = Run(context.Background(), rb, DummyModel{}, out, Params{
		WindowSeconds: 0.01, HopSeconds: 0.01, ScoreTimestamp: ScoreWindowMid,
		PollSleep: time.Millisecond, MaxWindows: 1,
	})
	sc, ok := out.TryGet()
	if !ok {
		t.Fatal("no message")
	}
	if !approxEq(sc.StreamTs, 0.005) { // (0+0.01)/2
		t.Fatalf("mid stream_ts = %v, want 0.005", sc.StreamTs)
	}
}

// 뒤처짐 → oldest resync: 작은 capacity에서 overwrite 후 SED가 [0.5,1.0]을 건너뛰고 oldest로 재동기.
func TestRunResyncOnFallBehind(t *testing.T) {
	sr := 1000
	// capacity 0.5s(500 frames). window/hop 0.5s.
	rb := audio.NewRingBuffer(audio.AudioFormat{SampleRateHz: sr, Channels: 1}, 0.5)
	rb.Append(constPCM(500, 0.5), 500, 0.0) // oldest=0 newest=0.5

	out := rt.NewQueue[msg.SedScore](rt.Spec{Name: "q", Maxsize: 64, Policy: rt.DropOld})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, rb, DummyModel{}, out, Params{
			WindowSeconds: 0.5, HopSeconds: 0.5, ScoreTimestamp: ScoreWindowEnd,
			PollSleep: time.Millisecond,
		})
	}()

	// 1) 첫 window [0,0.5] 발행을 기다린다 → Run이 이후 poll 상태임을 보장(happens-before).
	first := waitForPublish(t, out, func(sc msg.SedScore) bool { return approxEq(sc.WindowEndTs, 0.5) })
	if !approxEq(first.WindowStartTs, 0.0) {
		t.Fatalf("first window_start = %v, want 0", first.WindowStartTs)
	}

	// 2) overwrite: 1.0s 추가 → oldest=1.0 newest=1.5(마지막 500 frames만 보존, 값 0.3).
	rb.Append(constPCM(1000, 0.3), 1000, 0.5)

	// 3) resync 결과: window_start>=1.0 인 발행이 나와야 한다.
	after := waitForPublish(t, out, func(sc msg.SedScore) bool { return sc.WindowStartTs >= 1.0-1e-9 })
	if !approxEq(after.WindowStartTs, 1.0) || !approxEq(after.WindowEndTs, 1.5) {
		t.Fatalf("resync window = [%v,%v], want [1.0,1.5]", after.WindowStartTs, after.WindowEndTs)
	}
	if math.Abs(after.Peak-0.3) > 1e-6 { // overwrite된 새 데이터(float32 0.3)
		t.Fatalf("resync peak = %v, want ~0.3", after.Peak)
	}

	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("Run err = %v, want context.Canceled", err)
	}

	// 건너뛴 window [0.5,1.0]은 발행되지 않았어야 한다(resync가 jump).
	// (drain 하여 확인)
	sawSkipped := approxEq(first.WindowStartTs, 0.5) || approxEq(after.WindowStartTs, 0.5)
	for {
		v, ok := out.TryGet()
		if !ok {
			break
		}
		if approxEq(v.WindowStartTs, 0.5) {
			sawSkipped = true
		}
	}
	if sawSkipped {
		t.Fatal("window [0.5,1.0] should have been skipped by resync")
	}
}

// ctx 취소 시 즉시(폴링 중) 반환.
func TestRunCancelReturns(t *testing.T) {
	rb := audio.NewRingBuffer(audio.AudioFormat{SampleRateHz: 1000, Channels: 1}, 1) // 빈 버퍼
	out := rt.NewQueue[msg.SedScore](rt.Spec{Name: "q", Maxsize: 4, Policy: rt.DropOld})
	ctx, cancel := context.WithCancel(context.Background())

	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, rb, DummyModel{}, out, Params{
			WindowSeconds: 0.5, HopSeconds: 0.5, PollSleep: 5 * time.Millisecond,
		})
	}()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after cancel")
	}
}

// predict 에러는 THREAD_DIED SystemEvent로 승격하고 루프는 계속(crash 금지).
func TestRunPredictErrorEmitsThreadDied(t *testing.T) {
	rb := audio.NewRingBuffer(audio.AudioFormat{SampleRateHz: 1000, Channels: 1}, 5)
	rb.Append(constPCM(100, 0.5), 100, 0.0)
	out := rt.NewQueue[msg.SedScore](rt.Spec{Name: "q", Maxsize: 8, Policy: rt.DropOld})

	var events []rt.SystemEvent
	err := Run(context.Background(), rb, errModel{}, out, Params{
		WindowSeconds: 0.01, HopSeconds: 0.01, PollSleep: time.Millisecond,
		MaxWindows: 2, ThreadName: "sed",
		OnSystemEvent: func(e rt.SystemEvent) { events = append(events, e) },
	})
	if err != nil {
		t.Fatalf("Run err = %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("THREAD_DIED events = %d, want 2 (루프 계속)", len(events))
	}
	e := events[0]
	if e.Kind != rt.ThreadDied || e.ThreadName != "sed" || e.Detail["where"] != "sed_thread" {
		t.Fatalf("event = %+v", e)
	}
	// 에러 시 sed_score는 발행되지 않는다.
	if _, ok := out.TryGet(); ok {
		t.Fatal("no sed_score should be published on predict error")
	}
}

type errModel struct{}

func (errModel) Predict(pcm []float32, sampleRate int) (map[string]float64, error) {
	return nil, errors.New("boom")
}

type panicModel struct{}

func (panicModel) Predict(pcm []float32, sampleRate int) (map[string]float64, error) {
	panic("kaboom")
}

// predict panic도 crash 대신 THREAD_DIED로 승격(recover).
func TestRunPredictPanicEmitsThreadDied(t *testing.T) {
	rb := audio.NewRingBuffer(audio.AudioFormat{SampleRateHz: 1000, Channels: 1}, 5)
	rb.Append(constPCM(100, 0.5), 100, 0.0)
	out := rt.NewQueue[msg.SedScore](rt.Spec{Name: "q", Maxsize: 8, Policy: rt.DropOld})

	var events []rt.SystemEvent
	err := Run(context.Background(), rb, panicModel{}, out, Params{
		WindowSeconds: 0.01, HopSeconds: 0.01, PollSleep: time.Millisecond, MaxWindows: 1,
		OnSystemEvent: func(e rt.SystemEvent) { events = append(events, e) },
	})
	if err != nil {
		t.Fatalf("Run err = %v (panic must not crash)", err)
	}
	if len(events) != 1 || events[0].Kind != rt.ThreadDied {
		t.Fatalf("events = %+v, want 1 THREAD_DIED", events)
	}
}

// 잘못된 파라미터는 에러.
func TestRunInvalidParams(t *testing.T) {
	rb := audio.NewRingBuffer(audio.AudioFormat{SampleRateHz: 1000, Channels: 1}, 1)
	out := rt.NewQueue[msg.SedScore](rt.Spec{Name: "q", Maxsize: 1, Policy: rt.DropOld})
	for _, p := range []Params{
		{WindowSeconds: 0, HopSeconds: 0.5},
		{WindowSeconds: 0.5, HopSeconds: 0},
	} {
		if err := Run(context.Background(), rb, DummyModel{}, out, p); err == nil {
			t.Fatalf("expected error for params %+v", p)
		}
	}
}

// waitForPublish는 조건을 만족하는 발행을 폴링으로 기다린다(타임아웃 가드).
func waitForPublish(t *testing.T, out *rt.Queue[msg.SedScore], pred func(msg.SedScore) bool) msg.SedScore {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if v, ok := out.TryGet(); ok {
			if pred(v) {
				return v
			}
			continue
		}
		time.Sleep(200 * time.Microsecond)
	}
	t.Fatal("timed out waiting for matching publish")
	return msg.SedScore{}
}
