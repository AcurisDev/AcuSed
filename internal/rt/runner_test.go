package rt

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

// panic stage는 crash 대신 THREAD_DIED로 승격되고 Wait는 정상 합류한다.
func TestRunnerPanicToThreadDied(t *testing.T) {
	bus := NewSystemBus(8)
	r := NewRunner(bus)

	r.Go(context.Background(), "boom", func(context.Context) error {
		panic("kaboom")
	})
	r.Wait() // panic이 프로세스를 죽이지 않고 합류돼야 함

	ev, ok := bus.TryGet()
	if !ok || ev.Kind != ThreadDied || ev.ThreadName != "boom" {
		t.Fatalf("event = %+v ok=%v, want THREAD_DIED/boom", ev, ok)
	}
	if ev.Detail["panic"] == nil {
		t.Fatalf("detail missing panic: %+v", ev.Detail)
	}
}

// 정상 stage는 실행되고 Wait로 합류.
func TestRunnerNormalJoin(t *testing.T) {
	r := NewRunner(NewSystemBus(4))
	var ran int32
	r.Go(context.Background(), "s", func(context.Context) error {
		atomic.AddInt32(&ran, 1)
		return nil
	})
	r.Wait()
	if atomic.LoadInt32(&ran) != 1 {
		t.Fatal("stage did not run")
	}
}

// ctx 취소로 stage가 반환하고 Wait가 풀린다(누수 없음).
func TestRunnerCancelGraceful(t *testing.T) {
	r := NewRunner(NewSystemBus(4))
	ctx, cancel := context.WithCancel(context.Background())
	r.Go(ctx, "waiter", func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	})
	cancel()
	joined := make(chan struct{})
	go func() { r.Wait(); close(joined) }()
	select {
	case <-joined:
	case <-time.After(2 * time.Second):
		t.Fatal("Runner.Wait did not return after cancel (goroutine leak)")
	}
}
