package rt

// SystemEventKind는 시스템 이벤트 종류다(4종).
// 대응: Python acu_sed/events.py SystemEventKind.
type SystemEventKind string

const (
	AudioError SystemEventKind = "AUDIO_ERROR"
	AudioFatal SystemEventKind = "AUDIO_FATAL"
	ThreadDied SystemEventKind = "THREAD_DIED"
	QueueFull  SystemEventKind = "QUEUE_FULL"
)

// SystemEvent는 내부 시스템 이벤트다. 대응: Python acu_sed/events.py SystemEvent.
// Detail은 진단용 임의 필드(JSON 직렬화 가능한 값).
type SystemEvent struct {
	Kind       SystemEventKind
	StreamTs   float64
	Detail     map[string]any
	ThreadName string
}

// SystemBus는 SystemEvent 발행/수신 버스다(내부 큐는 DROP_OLD, full 이벤트 미발행).
// 대응: Python acu_sed/system_bus.py SystemEventBus.
// 직접 호출 대신 Supervisor가 유일 소비자로서 C()/TryGet()으로 관측한다(supervisor.go).
type SystemBus struct {
	q *Queue[SystemEvent]
}

func NewSystemBus(maxsize int) *SystemBus {
	return &SystemBus{
		q: NewQueue[SystemEvent](Spec{
			Name:               "system_event_queue",
			Maxsize:            maxsize,
			Policy:             DropOld,
			EmitQueueFullEvent: false, // 버스 자신은 full 이벤트를 만들지 않는다(무한 루프 방지).
		}),
	}
}

// Emit은 이벤트를 발행한다. full이면 DROP_OLD(최신 유지).
func (b *SystemBus) Emit(e SystemEvent) {
	b.q.PutNowait(e, e.StreamTs, e.ThreadName)
}

// TryGet은 이벤트 하나를 non-blocking으로 꺼낸다.
func (b *SystemBus) TryGet() (SystemEvent, bool) { return b.q.TryGet() }

// C는 select 소비용 수신 채널을 반환한다.
func (b *SystemBus) C() <-chan SystemEvent { return b.q.C() }

// Sink는 다른 큐의 WithSystemEventSink에 넘길 발행 함수를 반환한다.
func (b *SystemBus) Sink() func(SystemEvent) { return b.Emit }
