package rt

import (
	"github.com/acurisdev/acused/internal/audio"
	"github.com/acurisdev/acused/internal/config"
	"github.com/acurisdev/acused/internal/msg"
)

// Wiring은 공유 런타임 리소스 묶음이다(대응: runtime_wiring.py RuntimeWiring).
// Build은 리소스 생성만 하고, 실제 배선(방향 채널 연결)은 cmd/조립 함수에서 한다(GD-007/C8).
// stop_event는 이식하지 않는다 — 종료는 context 트리로 전파한다.
type Wiring struct {
	Metrics *MetricsRegistry
	Bus     *SystemBus
	Ring    *audio.RingBuffer

	SedScore    *Queue[msg.SedScore] // sed 루프 출력(typed)
	EventOutput *Queue[msg.Message]
	SegmentCmd  *Queue[msg.Message]
	AsrTrigger  *Queue[msg.Message]
	AsrOutput   *Queue[msg.Message]
}

// Build은 settings로 공유 리소스를 생성한다(드롭 정책 = DEC-002).
func Build(s config.Settings) *Wiring {
	metrics := NewMetricsRegistry()
	bus := NewSystemBus(s.SystemEventQueueMaxsize)

	ring := audio.NewRingBuffer(
		audio.AudioFormat{SampleRateHz: s.AudioSampleRateHz, Channels: s.AudioChannels},
		s.RingBufferSeconds,
	)

	sedScore := NewQueue[msg.SedScore](
		Spec{Name: "sed_score_queue", Maxsize: s.SedScoreQueueMaxsize, Policy: DropOld},
		WithMetrics(metrics), WithSystemEventSink(bus.Sink()),
	)
	eventOutput := NewQueue[msg.Message](
		Spec{Name: "event_output_queue", Maxsize: s.EventOutputQueueMaxsize, Policy: DropOld},
		WithMetrics(metrics), WithSystemEventSink(bus.Sink()),
	)
	segmentCmd := NewQueue[msg.Message](
		Spec{Name: "segment_cmd_queue", Maxsize: s.SegmentCmdQueueMaxsize, Policy: DropNew, EmitQueueFullEvent: true},
		WithMetrics(metrics), WithSystemEventSink(bus.Sink()),
	)
	asrTrigger := NewQueue[msg.Message](
		Spec{Name: "asr_trigger_queue", Maxsize: s.AsrTriggerQueueMaxsize, Policy: DropOld},
		WithMetrics(metrics), WithSystemEventSink(bus.Sink()),
	)
	asrOutput := NewQueue[msg.Message](
		Spec{Name: "asr_output_queue", Maxsize: s.AsrOutputQueueMaxsize, Policy: DropOld},
		WithMetrics(metrics), WithSystemEventSink(bus.Sink()),
	)

	return &Wiring{
		Metrics:     metrics,
		Bus:         bus,
		Ring:        ring,
		SedScore:    sedScore,
		EventOutput: eventOutput,
		SegmentCmd:  segmentCmd,
		AsrTrigger:  asrTrigger,
		AsrOutput:   asrOutput,
	}
}
