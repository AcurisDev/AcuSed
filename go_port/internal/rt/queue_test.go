package rt

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// drainInts는 큐를 완전히 비우고 꺼낸 순서대로 반환한다.
func drainInts(q *Queue[int]) []int {
	var out []int
	for {
		v, ok := q.TryGet()
		if !ok {
			return out
		}
		out = append(out, v)
	}
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// DROP_OLD: cap 초과 put 시 가장 오래된 것부터 축출되고 최신 N개가 순서 유지된다.
func TestDropOldKeepsLatest(t *testing.T) {
	m := NewMetricsRegistry()
	q := NewQueue[int](Spec{Name: "sed_score_queue", Maxsize: 3, Policy: DropOld}, WithMetrics(m))

	for _, v := range []int{1, 2, 3} {
		if !q.PutNowait(v, 0, "") {
			t.Fatalf("put %d: expected true (buffer not full yet)", v)
		}
	}
	// 4,5는 full 상태에서 오래된 것(1,2)을 축출하고 성공해야 한다.
	if !q.PutNowait(4, 0, "") {
		t.Fatal("put 4: DROP_OLD should evict oldest and succeed (true)")
	}
	if !q.PutNowait(5, 0, "") {
		t.Fatal("put 5: DROP_OLD should evict oldest and succeed (true)")
	}

	got := drainInts(q)
	if want := []int{3, 4, 5}; !equalInts(got, want) {
		t.Fatalf("drain order = %v, want %v", got, want)
	}

	snap := m.Snapshot()
	if d := snap["sed_score_queue"]; d.DroppedOld != 2 || d.DroppedNew != 0 {
		t.Fatalf("metrics = %+v, want DroppedOld=2 DroppedNew=0", d)
	}
}

// DROP_NEW: full 이후 신규 항목이 드롭(false)되고 기존 항목은 보존된다.
func TestDropNewDropsNew(t *testing.T) {
	m := NewMetricsRegistry()
	q := NewQueue[int](Spec{Name: "segment_cmd_queue", Maxsize: 3, Policy: DropNew}, WithMetrics(m))

	for _, v := range []int{1, 2, 3} {
		if !q.PutNowait(v, 0, "") {
			t.Fatalf("put %d: expected true", v)
		}
	}
	if q.PutNowait(4, 0, "") {
		t.Fatal("put 4: DROP_NEW on full should drop new and return false")
	}
	if q.PutNowait(5, 0, "") {
		t.Fatal("put 5: DROP_NEW on full should drop new and return false")
	}

	got := drainInts(q)
	if want := []int{1, 2, 3}; !equalInts(got, want) {
		t.Fatalf("drain order = %v, want %v (existing preserved)", got, want)
	}

	snap := m.Snapshot()
	if d := snap["segment_cmd_queue"]; d.DroppedNew != 2 || d.DroppedOld != 0 {
		t.Fatalf("metrics = %+v, want DroppedNew=2 DroppedOld=0", d)
	}
}

// PutNowait은 어떤 정책/full 상태에서도 절대 block하지 않는다(타임아웃 가드).
func TestPutNowaitNeverBlocks(t *testing.T) {
	cases := []struct {
		name   string
		policy DropPolicy
	}{
		{"drop_old", DropOld},
		{"drop_new", DropNew},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			q := NewQueue[int](Spec{Name: tc.name, Maxsize: 1, Policy: tc.policy})
			q.PutNowait(0, 0, "") // full로 만든다(리더 없음).

			done := make(chan bool, 1)
			go func() { done <- q.PutNowait(1, 0, "") }()

			select {
			case <-done:
				// 반환값 자체는 정책마다 다르므로 검사하지 않는다. 반환됐다는 것만 확인.
			case <-time.After(2 * time.Second):
				t.Fatal("PutNowait blocked on a full queue (no reader)")
			}
		})
	}
}

// EmitQueueFullEvent(segment_cmd형): full 시 QUEUE_FULL 이벤트를 드롭 전에 sink로 발행한다.
func TestEmitQueueFullEvent(t *testing.T) {
	m := NewMetricsRegistry()
	var mu sync.Mutex
	var events []SystemEvent
	sink := func(e SystemEvent) {
		mu.Lock()
		events = append(events, e)
		mu.Unlock()
	}

	q := NewQueue[int](
		Spec{Name: "segment_cmd_queue", Maxsize: 2, Policy: DropNew, EmitQueueFullEvent: true},
		WithMetrics(m), WithSystemEventSink(sink),
	)

	q.PutNowait(1, 0.0, "seg")
	q.PutNowait(2, 0.0, "seg")
	// full: 이벤트 발행 + drop_new + false
	if q.PutNowait(3, 1.5, "seg") {
		t.Fatal("put 3: expected false (DROP_NEW on full)")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(events) != 1 {
		t.Fatalf("got %d events, want 1", len(events))
	}
	e := events[0]
	if e.Kind != QueueFull {
		t.Fatalf("kind = %q, want QUEUE_FULL", e.Kind)
	}
	if e.StreamTs != 1.5 {
		t.Fatalf("stream_ts = %v, want 1.5", e.StreamTs)
	}
	if e.ThreadName != "seg" {
		t.Fatalf("thread_name = %q, want seg", e.ThreadName)
	}
	if e.Detail["queue"] != "segment_cmd_queue" {
		t.Fatalf("detail[queue] = %v, want segment_cmd_queue", e.Detail["queue"])
	}
	if e.Detail["maxsize"] != 2 {
		t.Fatalf("detail[maxsize] = %v, want 2", e.Detail["maxsize"])
	}

	if d := m.Snapshot()["segment_cmd_queue"]; d.DroppedNew != 1 {
		t.Fatalf("DroppedNew = %d, want 1", d.DroppedNew)
	}
}

// QUEUE_FULL은 "매 오버플로마다" 발행된다(1회가 아니라 full put마다). Python queues.py와 동일.
func TestEmitQueueFullEventEveryOverflow(t *testing.T) {
	m := NewMetricsRegistry()
	var events []SystemEvent
	sink := func(e SystemEvent) { events = append(events, e) } // 단일 goroutine, 락 불필요

	q := NewQueue[int](
		Spec{Name: "segment_cmd_queue", Maxsize: 2, Policy: DropNew, EmitQueueFullEvent: true},
		WithMetrics(m), WithSystemEventSink(sink),
	)

	q.PutNowait(1, 0.0, "seg") // 채움
	q.PutNowait(2, 0.0, "seg") // full

	const overflows = 3
	for i := 0; i < overflows; i++ {
		ts := float64(i) + 0.1
		if q.PutNowait(100+i, ts, "seg") {
			t.Fatalf("overflow put %d: expected false", i)
		}
	}

	if len(events) != overflows {
		t.Fatalf("got %d QUEUE_FULL events, want %d (발행은 매 오버플로마다)", len(events), overflows)
	}
	for i, e := range events {
		if e.Kind != QueueFull {
			t.Fatalf("event %d kind = %q, want QUEUE_FULL", i, e.Kind)
		}
		if want := float64(i) + 0.1; e.StreamTs != want {
			t.Fatalf("event %d stream_ts = %v, want %v (각 발행이 해당 put의 ts)", i, e.StreamTs, want)
		}
	}
	if d := m.Snapshot()["segment_cmd_queue"]; d.DroppedNew != overflows {
		t.Fatalf("DroppedNew = %d, want %d", d.DroppedNew, overflows)
	}
}

// DROP_OLD 큐는 EmitQueueFullEvent=false면 full이어도 이벤트를 발행하지 않는다.
func TestNoEmitWhenDisabled(t *testing.T) {
	var count int
	sink := func(SystemEvent) { count++ }
	q := NewQueue[int](
		Spec{Name: "sed_score_queue", Maxsize: 1, Policy: DropOld, EmitQueueFullEvent: false},
		WithSystemEventSink(sink),
	)
	q.PutNowait(1, 0, "")
	q.PutNowait(2, 0, "") // full → drop_old, 이벤트 없음
	if count != 0 {
		t.Fatalf("sink called %d times, want 0", count)
	}
}

// 동시성(-race): 다중 producer PutNowait + 다중 consumer TryGet.
// 불변식: putsFalse == dropNew, putsTrue == received + dropOld (완전 배출로 remaining=0),
//
//	totalPuts == received + dropOld + dropNew.
func TestConcurrentPutGetRace(t *testing.T) {
	const (
		producers = 8
		perProd   = 1000
		consumers = 4
		maxsize   = 16
	)
	m := NewMetricsRegistry()
	q := NewQueue[int](Spec{Name: "race_queue", Maxsize: maxsize, Policy: DropOld}, WithMetrics(m))

	var putsTrue, putsFalse, received int64

	var prodWg sync.WaitGroup
	for p := 0; p < producers; p++ {
		prodWg.Add(1)
		go func(base int) {
			defer prodWg.Done()
			for i := 0; i < perProd; i++ {
				if q.PutNowait(base+i, 0, "") {
					atomic.AddInt64(&putsTrue, 1)
				} else {
					atomic.AddInt64(&putsFalse, 1)
				}
			}
		}(p * perProd)
	}

	stop := make(chan struct{})
	var consWg sync.WaitGroup
	for c := 0; c < consumers; c++ {
		consWg.Add(1)
		go func() {
			defer consWg.Done()
			for {
				select {
				case <-stop:
					// 최종 배출: 남은 항목을 모두 소비한다.
					for {
						if _, ok := q.TryGet(); !ok {
							return
						}
						atomic.AddInt64(&received, 1)
					}
				default:
					if _, ok := q.TryGet(); ok {
						atomic.AddInt64(&received, 1)
					}
				}
			}
		}()
	}

	prodWg.Wait()
	close(stop)
	consWg.Wait()

	if n := q.Len(); n != 0 {
		t.Fatalf("queue not fully drained: Len()=%d", n)
	}

	snap := m.Snapshot()["race_queue"]
	dropOld, dropNew := snap.DroppedOld, snap.DroppedNew
	totalPuts := int64(producers * perProd)

	if putsTrue+putsFalse != totalPuts {
		t.Fatalf("putsTrue(%d)+putsFalse(%d) != totalPuts(%d)", putsTrue, putsFalse, totalPuts)
	}
	if putsFalse != dropNew {
		t.Fatalf("putsFalse(%d) != dropNew(%d)", putsFalse, dropNew)
	}
	if putsTrue != received+dropOld {
		t.Fatalf("putsTrue(%d) != received(%d)+dropOld(%d)", putsTrue, received, dropOld)
	}
	if totalPuts != received+dropOld+dropNew {
		t.Fatalf("totalPuts(%d) != received(%d)+dropOld(%d)+dropNew(%d)", totalPuts, received, dropOld, dropNew)
	}
}
