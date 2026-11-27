package rt

import "testing"

// SystemBus는 내부 DROP_OLD 큐다: full이면 오래된 이벤트를 버리고 최신을 유지한다.
func TestSystemBusDropOld(t *testing.T) {
	bus := NewSystemBus(2)
	bus.Emit(SystemEvent{Kind: ThreadDied, StreamTs: 1})
	bus.Emit(SystemEvent{Kind: ThreadDied, StreamTs: 2})
	bus.Emit(SystemEvent{Kind: ThreadDied, StreamTs: 3}) // full → 1 축출, [2,3] 유지

	e1, ok := bus.TryGet()
	if !ok || e1.StreamTs != 2 {
		t.Fatalf("first = %+v ok=%v, want stream_ts=2", e1, ok)
	}
	e2, ok := bus.TryGet()
	if !ok || e2.StreamTs != 3 {
		t.Fatalf("second = %+v ok=%v, want stream_ts=3", e2, ok)
	}
	if _, ok := bus.TryGet(); ok {
		t.Fatal("third TryGet: expected empty (ok=false)")
	}
}

// 큐의 WithSystemEventSink를 bus.Sink()에 배선하면 QUEUE_FULL 이벤트가 버스로 흐른다.
func TestSystemBusSinkWiring(t *testing.T) {
	bus := NewSystemBus(8)
	q := NewQueue[int](
		Spec{Name: "segment_cmd_queue", Maxsize: 1, Policy: DropNew, EmitQueueFullEvent: true},
		WithSystemEventSink(bus.Sink()),
	)

	q.PutNowait(1, 0, "seg")   // 채움
	q.PutNowait(2, 4.2, "seg") // full → 버스로 QUEUE_FULL 발행

	e, ok := bus.TryGet()
	if !ok {
		t.Fatal("expected a QUEUE_FULL event on the bus")
	}
	if e.Kind != QueueFull {
		t.Fatalf("kind = %q, want QUEUE_FULL", e.Kind)
	}
	if e.StreamTs != 4.2 {
		t.Fatalf("stream_ts = %v, want 4.2", e.StreamTs)
	}
	if e.Detail["queue"] != "segment_cmd_queue" || e.Detail["maxsize"] != 1 {
		t.Fatalf("detail = %+v, want queue=segment_cmd_queue maxsize=1", e.Detail)
	}
}
