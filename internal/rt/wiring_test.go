package rt

import (
	"testing"

	"github.com/acurisdev/acused/internal/config"
	"github.com/acurisdev/acused/internal/msg"
)

func TestBuildResources(t *testing.T) {
	s := config.Default()
	w := Build(s)

	if w.Metrics == nil || w.Bus == nil || w.Ring == nil {
		t.Fatal("Build must create metrics/bus/ring")
	}
	if w.SedScore == nil || w.EventOutput == nil || w.SegmentCmd == nil || w.AsrTrigger == nil || w.AsrOutput == nil {
		t.Fatal("Build must create all 5 queues")
	}
	if f := w.Ring.AudioFormat(); f.SampleRateHz != 16000 || f.Channels != 1 {
		t.Fatalf("ring format = %+v, want 16000/1", f)
	}
	// 이름 확인.
	if w.SedScore.Name() != "sed_score_queue" || w.SegmentCmd.Name() != "segment_cmd_queue" {
		t.Fatalf("queue names wrong")
	}
}

// 드롭 정책 확인(DEC-002): sed_score=DROP_OLD, segment_cmd=DROP_NEW+emit QUEUE_FULL.
func TestBuildDropPolicies(t *testing.T) {
	s := config.Default()
	s.SedScoreQueueMaxsize = 1
	s.SegmentCmdQueueMaxsize = 1
	w := Build(s)

	m := func(k string) msg.Message { return msg.NewSystemEvent(1, msg.SystemEvent{Kind: k}) }

	// sed_score DROP_OLD: full 후에도 put은 성공(오래된 것 축출).
	if !w.SedScore.PutNowait(msg.NewSedScore(1, msg.SedScore{}), 1, "t") {
		t.Fatal("sed_score put1 should succeed")
	}
	if !w.SedScore.PutNowait(msg.NewSedScore(2, msg.SedScore{}), 2, "t") {
		t.Fatal("sed_score DROP_OLD: put on full should still succeed (evict old)")
	}
	if d := w.Metrics.Snapshot()["sed_score_queue"]; d.DroppedOld != 1 {
		t.Fatalf("sed_score DroppedOld = %d, want 1", d.DroppedOld)
	}

	// segment_cmd DROP_NEW + emit: full 후 put 실패(신규 드롭) + 버스에 QUEUE_FULL.
	if !w.SegmentCmd.PutNowait(m("a"), 1, "t") {
		t.Fatal("segment_cmd put1 should succeed")
	}
	if w.SegmentCmd.PutNowait(m("b"), 2, "t") {
		t.Fatal("segment_cmd DROP_NEW: put on full should fail (drop new)")
	}
	ev, ok := w.Bus.TryGet()
	if !ok || ev.Kind != QueueFull || ev.Detail["queue"] != "segment_cmd_queue" {
		t.Fatalf("expected QUEUE_FULL on bus, got %+v ok=%v", ev, ok)
	}
	if d := w.Metrics.Snapshot()["segment_cmd_queue"]; d.DroppedNew != 1 {
		t.Fatalf("segment_cmd DroppedNew = %d, want 1", d.DroppedNew)
	}
}
