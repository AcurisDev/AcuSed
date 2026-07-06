package rt

import (
	"context"
	"testing"
	"time"
)

func tsOfInt(v int) float64 { return float64(v) }

func TestRunTeeDuplicatesToAllOutputs(t *testing.T) {
	in := NewQueue[int](Spec{Name: "in", Maxsize: 8, Policy: DropOld})
	out1 := NewQueue[int](Spec{Name: "out1", Maxsize: 8, Policy: DropOld})
	out2 := NewQueue[int](Spec{Name: "out2", Maxsize: 8, Policy: DropOld})

	for i := 1; i <= 3; i++ {
		in.PutNowait(i, float64(i), "test")
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- RunTee(ctx, in, []*Queue[int]{out1, out2}, tsOfInt, time.Millisecond, "tee") }()

	deadline := time.After(2 * time.Second)
	for out1.Len() < 3 || out2.Len() < 3 {
		select {
		case <-deadline:
			t.Fatalf("timed out waiting for tee to duplicate: out1=%d out2=%d", out1.Len(), out2.Len())
		case <-time.After(time.Millisecond):
		}
	}

	for _, q := range []*Queue[int]{out1, out2} {
		for i := 1; i <= 3; i++ {
			v, ok := q.TryGet()
			if !ok || v != i {
				t.Fatalf("queue %s: got (%d,%v), want (%d,true)", q.Name(), v, ok, i)
			}
		}
	}

	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("RunTee returned nil error after cancel, want ctx.Err()")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("RunTee did not return after cancel")
	}
}

func TestRunTeeCancelWhenEmpty(t *testing.T) {
	in := NewQueue[int](Spec{Name: "in", Maxsize: 4, Policy: DropOld})
	out := NewQueue[int](Spec{Name: "out", Maxsize: 4, Policy: DropOld})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- RunTee(ctx, in, []*Queue[int]{out}, tsOfInt, 5*time.Millisecond, "tee") }()

	time.Sleep(10 * time.Millisecond)
	cancel()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("RunTee returned nil error after cancel, want ctx.Err()")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("RunTee did not return after cancel")
	}
}
