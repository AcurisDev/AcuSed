// Package rt — 실시간 배관: bounded drop 큐 + 메트릭 + SystemEvent 버스.
// 대응: Python acu_sed/{queues,metrics,events,system_bus}.py.
//
// 설계(GD-007): Python god-object/콜백을 1:1 이식하지 않고 타입드 채널을 backbone으로 쓴다.
// 드롭 정책만이 순수 채널로 표현 불가하므로, Queue[T]가 buffered channel을 감싸고
// DROP_OLD의 "빼고-넣기"만 내부 mutex로 원자화한다.
package rt

import "sync"

// DropPolicy는 큐 full 시 동작이다(DEC-002).
type DropPolicy int

const (
	// DropOld: full이면 가장 오래된 항목을 버리고 새 항목을 넣는다(최신 유지). sed_score 등.
	DropOld DropPolicy = iota
	// DropNew: full이면 새 항목을 버린다(오래된 것 보존). segment_cmd 등.
	DropNew
)

// Spec은 큐 하나의 설정이다. 대응: Python queues.py QueueSpec.
type Spec struct {
	Name               string
	Maxsize            int
	Policy             DropPolicy
	EmitQueueFullEvent bool // true면 full 시 QUEUE_FULL SystemEvent 발행(segment_cmd 권장).
}

type queueConfig struct {
	metrics *MetricsRegistry
	sink    func(SystemEvent)
}

// Option은 Queue 생성 옵션이다(제네릭 아님 — 호출부에서 타입 인자 불필요).
type Option func(*queueConfig)

// WithMetrics는 드롭 카운트를 집계할 레지스트리를 연결한다(nil 허용).
func WithMetrics(m *MetricsRegistry) Option {
	return func(c *queueConfig) { c.metrics = m }
}

// WithSystemEventSink는 QUEUE_FULL 이벤트 발행 함수를 연결한다(예: bus.Emit; nil 허용).
func WithSystemEventSink(sink func(SystemEvent)) Option {
	return func(c *queueConfig) { c.sink = sink }
}

// Queue는 bounded + non-blocking + drop 큐다(DEC-002).
// buffered channel 래퍼. C()로 select 소비 가능.
type Queue[T any] struct {
	spec    Spec
	ch      chan T
	mu      sync.Mutex // DROP_OLD "빼고-넣기" 원자성 전용(GD-007).
	metrics *MetricsRegistry
	sink    func(SystemEvent)
}

// NewQueue는 spec으로 큐를 만든다. maxsize<1이면 1로 보정.
func NewQueue[T any](spec Spec, opts ...Option) *Queue[T] {
	var cfg queueConfig
	for _, o := range opts {
		o(&cfg)
	}
	maxsize := spec.Maxsize
	if maxsize < 1 {
		maxsize = 1
	}
	return &Queue[T]{
		spec:    spec,
		ch:      make(chan T, maxsize),
		metrics: cfg.metrics,
		sink:    cfg.sink,
	}
}

// PutNowait은 절대 block하지 않는다. 성공 시 true, 드롭 시 false.
// 대응: Python queues.py BoundedDropQueue.put_nowait (Empty-race 폴스루 포함).
//
// 주의(DROP_OLD 카운트 의미): DROP_OLD가 성공하면 "오래된 것"을 버리고(dropped_old++)
// 새 항목을 넣어 true를 반환한다 — 즉 반환 true여도 drop_old가 오를 수 있다.
// dropped_new는 "이번 항목이 버려짐"(false 반환)일 때만 오른다.
func (q *Queue[T]) PutNowait(item T, streamTs float64, threadName string) bool {
	// fast-path: 여유 있으면 바로 넣는다.
	select {
	case q.ch <- item:
		return true
	default:
	}

	// full. 필요 시 QUEUE_FULL 이벤트 발행(드롭 처리 전, Python과 동일 순서).
	if q.spec.EmitQueueFullEvent && q.sink != nil {
		q.sink(SystemEvent{
			Kind:       QueueFull,
			StreamTs:   streamTs,
			Detail:     map[string]any{"queue": q.spec.Name, "maxsize": q.spec.Maxsize},
			ThreadName: threadName,
		})
	}

	switch q.spec.Policy {
	case DropNew:
		q.incDropNew()
		return false

	case DropOld:
		// "빼고-넣기"를 원자화(다른 producer의 fast-path 삽입과 경쟁 최소화).
		q.mu.Lock()
		defer q.mu.Unlock()
		select {
		case <-q.ch:
			q.incDropOld() // 오래된 하나를 버림.
		default:
			// 경쟁으로 비어짐(Python Empty 폴스루) — 그대로 재삽입 시도.
		}
		select {
		case q.ch <- item:
			return true
		default:
			// 여전히 full(재삽입 사이 다른 producer가 채움) — 이번 항목 드롭.
			q.incDropNew()
			return false
		}

	default:
		// 방어적 기본값(Python defensive default와 동일).
		q.incDropNew()
		return false
	}
}

// TryGet은 항목 하나를 non-blocking으로 꺼낸다. 없으면 (zero, false).
func (q *Queue[T]) TryGet() (T, bool) {
	select {
	case v := <-q.ch:
		return v, true
	default:
		var zero T
		return zero, false
	}
}

// C는 select 소비용 수신 채널을 반환한다.
func (q *Queue[T]) C() <-chan T { return q.ch }

// Len은 현재 버퍼에 든 항목 수다.
func (q *Queue[T]) Len() int { return len(q.ch) }

// Name은 큐 이름이다.
func (q *Queue[T]) Name() string { return q.spec.Name }

func (q *Queue[T]) incDropNew() {
	if q.metrics != nil {
		q.metrics.IncDropNew(q.spec.Name)
	}
}

func (q *Queue[T]) incDropOld() {
	if q.metrics != nil {
		q.metrics.IncDropOld(q.spec.Name)
	}
}
