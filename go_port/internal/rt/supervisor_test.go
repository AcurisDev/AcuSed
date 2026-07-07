package rt

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

// Decide는 순수 함수 — 각 kind → 기대 Action(정책표 GD-038 그대로).
func TestSupervisorDecide(t *testing.T) {
	cfg := DefaultSupervisorConfig()
	cases := []struct {
		name string
		ev   SystemEvent
		want SupervisorAction
	}{
		{"audio_fatal", SystemEvent{Kind: AudioFatal}, ActionShutdown},
		{"audio_error", SystemEvent{Kind: AudioError}, ActionContinue},
		{"queue_full", SystemEvent{Kind: QueueFull}, ActionContinue},
		{"thread_died_critical_sed", SystemEvent{Kind: ThreadDied, ThreadName: "sed"}, ActionShutdown},
		{"thread_died_critical_audio", SystemEvent{Kind: ThreadDied, ThreadName: "audio_input"}, ActionShutdown},
		{"thread_died_critical_detect", SystemEvent{Kind: ThreadDied, ThreadName: "event_detection"}, ActionShutdown},
		{"thread_died_noncritical_speech", SystemEvent{Kind: ThreadDied, ThreadName: "speech_fsm"}, ActionContinue},
		{"thread_died_noncritical_segment", SystemEvent{Kind: ThreadDied, ThreadName: "segment_extractor"}, ActionContinue},
		{"thread_died_unknown_thread", SystemEvent{Kind: ThreadDied, ThreadName: "mystery"}, ActionContinue},
		{"unknown_kind", SystemEvent{Kind: SystemEventKind("WEIRD")}, ActionContinue},
	}
	for _, c := range cases {
		if got := cfg.Decide(c.ev); got != c.want {
			t.Errorf("%s: Decide = %v, want %v", c.name, got, c.want)
		}
	}
}

// AUDIO_FATAL 한 건 → shutdown 정확히 1회, 스냅샷 카운트 정확.
func TestSupervisorShutdownOnFatal(t *testing.T) {
	bus := NewSystemBus(16)
	var n int32
	sup := NewSupervisor(DefaultSupervisorConfig(), func() { atomic.AddInt32(&n, 1) })

	bus.Emit(SystemEvent{Kind: AudioFatal, StreamTs: 1.5})
	sup.Drain(bus)

	if got := atomic.LoadInt32(&n); got != 1 {
		t.Fatalf("shutdown calls = %d, want 1", got)
	}
	snap := sup.Snapshot()
	if !snap.ShutdownTriggered {
		t.Fatalf("ShutdownTriggered = false, want true")
	}
	if snap.Counts[AudioFatal] != 1 {
		t.Fatalf("Counts[AUDIO_FATAL] = %d, want 1", snap.Counts[AudioFatal])
	}
	if len(snap.Events) != 1 {
		t.Fatalf("len(Events) = %d, want 1", len(snap.Events))
	}
}

// 여러 치명 이벤트가 와도 shutdown은 1회만(idempotent).
func TestSupervisorShutdownIdempotent(t *testing.T) {
	bus := NewSystemBus(16)
	var n int32
	sup := NewSupervisor(DefaultSupervisorConfig(), func() { atomic.AddInt32(&n, 1) })

	bus.Emit(SystemEvent{Kind: AudioFatal})
	bus.Emit(SystemEvent{Kind: ThreadDied, ThreadName: "sed"})
	bus.Emit(SystemEvent{Kind: AudioFatal})
	sup.Drain(bus)

	if got := atomic.LoadInt32(&n); got != 1 {
		t.Fatalf("shutdown calls = %d, want 1 (idempotent)", got)
	}
	if !sup.Snapshot().ShutdownTriggered {
		t.Fatalf("ShutdownTriggered = false, want true")
	}
}

// 비치명 이벤트만으로는 shutdown이 트리거되지 않는다.
func TestSupervisorNonFatalNoShutdown(t *testing.T) {
	bus := NewSystemBus(16)
	var n int32
	sup := NewSupervisor(DefaultSupervisorConfig(), func() { atomic.AddInt32(&n, 1) })

	bus.Emit(SystemEvent{Kind: AudioError})
	bus.Emit(SystemEvent{Kind: QueueFull})
	bus.Emit(SystemEvent{Kind: ThreadDied, ThreadName: "segment_extractor"}) // 비치명 스레드
	sup.Drain(bus)

	if got := atomic.LoadInt32(&n); got != 0 {
		t.Fatalf("shutdown calls = %d, want 0", got)
	}
	snap := sup.Snapshot()
	if snap.ShutdownTriggered {
		t.Fatalf("ShutdownTriggered = true, want false")
	}
	if snap.Counts[AudioError] != 1 || snap.Counts[QueueFull] != 1 || snap.Counts[ThreadDied] != 1 {
		t.Fatalf("counts wrong: %+v", snap.Counts)
	}
	if len(snap.Events) != 3 {
		t.Fatalf("len(Events) = %d, want 3", len(snap.Events))
	}
}

// 비치명 스레드 사망은 shutdown 없음, 치명 스레드 사망은 shutdown.
func TestSupervisorThreadDiedCriticality(t *testing.T) {
	busN := NewSystemBus(4)
	var nNon int32
	supNon := NewSupervisor(DefaultSupervisorConfig(), func() { atomic.AddInt32(&nNon, 1) })
	busN.Emit(SystemEvent{Kind: ThreadDied, ThreadName: "speech_fsm"})
	supNon.Drain(busN)
	if atomic.LoadInt32(&nNon) != 0 {
		t.Fatalf("non-critical thread death triggered shutdown")
	}

	busC := NewSystemBus(4)
	var nCrit int32
	supCrit := NewSupervisor(DefaultSupervisorConfig(), func() { atomic.AddInt32(&nCrit, 1) })
	busC.Emit(SystemEvent{Kind: ThreadDied, ThreadName: "sed"})
	supCrit.Drain(busC)
	if atomic.LoadInt32(&nCrit) != 1 {
		t.Fatalf("critical thread death did not trigger shutdown")
	}
}

// Run: 실 shutdown(=cancel) 주입 → AUDIO_FATAL이 graceful shutdown을 트리거하고 Run이 반환.
func TestSupervisorRunShutdownTriggersReturn(t *testing.T) {
	bus := NewSystemBus(16)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var n int32
	sup := NewSupervisor(DefaultSupervisorConfig(), func() { atomic.AddInt32(&n, 1); cancel() })

	done := make(chan error, 1)
	go func() { done <- sup.Run(ctx, bus) }()

	bus.Emit(SystemEvent{Kind: AudioFatal})

	select {
	case <-done: // shutdown → cancel → Run 반환
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after fatal-triggered shutdown (leak)")
	}
	if got := atomic.LoadInt32(&n); got != 1 {
		t.Fatalf("shutdown calls = %d, want 1", got)
	}
	if !sup.Snapshot().ShutdownTriggered {
		t.Fatalf("ShutdownTriggered = false, want true")
	}
}

// Run: ctx 취소만으로 즉시 반환(누수 없음), 취소 시점 잔여 이벤트도 배수.
func TestSupervisorRunCancelReturns(t *testing.T) {
	bus := NewSystemBus(16)
	ctx, cancel := context.WithCancel(context.Background())
	var n int32
	sup := NewSupervisor(DefaultSupervisorConfig(), func() { atomic.AddInt32(&n, 1) })

	done := make(chan error, 1)
	go func() { done <- sup.Run(ctx, bus) }()

	bus.Emit(SystemEvent{Kind: AudioError}) // 비치명
	cancel()

	select {
	case err := <-done:
		if err == nil {
			t.Fatalf("Run returned nil err on cancel, want ctx.Err()")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after ctx cancel (leak)")
	}
	if atomic.LoadInt32(&n) != 0 {
		t.Fatalf("shutdown triggered by non-fatal event")
	}
	// 취소 전 발행한 비치명 이벤트는 배수되어 관측됐어야 한다.
	if sup.Snapshot().Counts[AudioError] != 1 {
		t.Fatalf("AUDIO_ERROR not drained on cancel: %+v", sup.Snapshot().Counts)
	}
}
