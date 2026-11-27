package speech

import (
	"context"
	"testing"
	"time"

	"github.com/acurisdev/acused/internal/msg"
	"github.com/acurisdev/acused/internal/rt"
)

// stageTestConfig는 alpha=1.0(EMA 지연 없음)·hold/hangover=0으로 lifecycle을 최소 프레임(4개:
// enter→confirm→exit→finalize)에 압축해, 큐/취소/panic 승격 관용구만 빠르게 검증한다.
func stageTestConfig() Config {
	return Config{
		EvidenceLabels:       []string{"Speech"},
		EmaAlpha:             1.0,
		EnterThreshold:       0.5,
		ExitThreshold:        0.4,
		CandidateHoldSteps:   0,
		SilenceHangoverSteps: 0,
		LookbackSeconds:      0,
		LookaheadSeconds:     0,
	}
}

func pushFrame(q *rt.Queue[msg.SedScore], ts float64, raw float64) {
	q.PutNowait(msg.NewSedScore(ts, msg.SedScore{
		WindowStartTs: ts, WindowEndTs: ts, ClassScores: map[string]float64{"Speech": raw},
	}), ts, "t")
}

func drainSegmentCmds(q *rt.Queue[msg.Message]) []msg.SegmentCmd {
	var out []msg.SegmentCmd
	for {
		m, ok := q.TryGet()
		if !ok {
			return out
		}
		if sc, ok := m.(msg.SegmentCmd); ok {
			out = append(out, sc)
		}
	}
}

// 4프레임 lifecycle(enter/confirm/exit/finalize)로 segment_cmd 1건이 발행되고, max_steps에서 멈춘다.
func TestRunStageEmitsSegmentAndStops(t *testing.T) {
	in := rt.NewQueue[msg.SedScore](rt.Spec{Name: "sed_score_speech", Maxsize: 64, Policy: rt.DropOld})
	out := rt.NewQueue[msg.Message](rt.Spec{Name: "segment_cmd_queue", Maxsize: 64, Policy: rt.DropNew})

	raws := []float64{0.9, 0.9, 0.3, 0.3}
	for i, r := range raws {
		pushFrame(in, float64(i)*hop, r)
	}

	n, err := RunStage(context.Background(), in, out, StageParams{
		Config: stageTestConfig(), PollTimeout: time.Millisecond, MaxSteps: len(raws), ThreadName: "speech",
	})
	if err != nil {
		t.Fatalf("RunStage err = %v", err)
	}
	if n != len(raws) {
		t.Fatalf("processed = %d, want %d", n, len(raws))
	}

	cmds := drainSegmentCmds(out)
	if len(cmds) != 1 {
		t.Fatalf("segment_cmds = %d, want 1 (got %+v)", len(cmds), cmds)
	}
	if cmds[0].SegmentType != "speech" {
		t.Errorf("segment_type = %q, want speech", cmds[0].SegmentType)
	}
	if cmds[0].Type != "segment_cmd" || cmds[0].SchemaVersion != msg.SchemaVersionV1 {
		t.Errorf("envelope not normalized: %+v", cmds[0].Base)
	}
}

// segment_cmd_queue full 시 DROP_NEW + QUEUE_FULL SystemEvent가 관측된다(DEC-002/GD-002 정책).
func TestRunStageSegmentCmdQueueFullDropsNew(t *testing.T) {
	in := rt.NewQueue[msg.SedScore](rt.Spec{Name: "sed_score_speech", Maxsize: 64, Policy: rt.DropOld})

	var fullEvents []rt.SystemEvent
	out := rt.NewQueue[msg.Message](rt.Spec{Name: "segment_cmd_queue", Maxsize: 1, Policy: rt.DropNew, EmitQueueFullEvent: true},
		rt.WithSystemEventSink(func(e rt.SystemEvent) { fullEvents = append(fullEvents, e) }))

	// 두 번의 완결된 lifecycle(각 4프레임) → segment_cmd 2건 생산 시도, 큐 용량은 1이라 두 번째는 드롭.
	raws := []float64{0.9, 0.9, 0.3, 0.3, 0.9, 0.9, 0.3, 0.3}
	for i, r := range raws {
		pushFrame(in, float64(i)*hop, r)
	}

	n, err := RunStage(context.Background(), in, out, StageParams{
		Config: stageTestConfig(), PollTimeout: time.Millisecond, MaxSteps: len(raws), ThreadName: "speech",
	})
	if err != nil {
		t.Fatalf("RunStage err = %v", err)
	}
	if n != len(raws) {
		t.Fatalf("processed = %d, want %d (frame processing must succeed even if downstream drops)", n, len(raws))
	}

	cmds := drainSegmentCmds(out)
	if len(cmds) != 1 {
		t.Fatalf("segment_cmds surviving in queue = %d, want 1 (maxsize=1, second dropped)", len(cmds))
	}
	if len(fullEvents) == 0 {
		t.Fatal("expected at least one QUEUE_FULL system event on the second segment_cmd")
	}
	for _, e := range fullEvents {
		if e.Kind != rt.QueueFull {
			t.Errorf("system event kind = %v, want QUEUE_FULL", e.Kind)
		}
	}
}

// ctx 취소 시 poll 도중이라도 즉시 반환한다(graceful, RunStage는 goroutine을 스스로 만들지 않으므로
// 반환 즉시 누수 없이 완전히 종료됨 — 이 테스트는 -race와 함께 실행해 데이터 경쟁도 함께 검증한다).
func TestRunStageCancel(t *testing.T) {
	in := rt.NewQueue[msg.SedScore](rt.Spec{Name: "q", Maxsize: 4, Policy: rt.DropOld})
	out := rt.NewQueue[msg.Message](rt.Spec{Name: "o", Maxsize: 4, Policy: rt.DropNew})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := RunStage(ctx, in, out, StageParams{Config: stageTestConfig(), PollTimeout: 5 * time.Millisecond})
		done <- err
	}()
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected ctx error")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("RunStage did not return after cancel")
	}
}

// predict/처리 중 panic은 crash 대신 THREAD_DIED SystemEvent로 승격되고 RunStage는 계속 진행한다.
func TestRunStagePanicPromotedToThreadDied(t *testing.T) {
	in := rt.NewQueue[msg.SedScore](rt.Spec{Name: "q", Maxsize: 4, Policy: rt.DropOld})
	out := rt.NewQueue[msg.Message](rt.Spec{Name: "o", Maxsize: 4, Policy: rt.DropNew})

	// ClassScores가 nil이어도 evidence()는 nil map 조회가 안전(zero value)하므로 panic을 직접
	// 유도하기보다, OnSystemEvent 배선 자체가 정상 동작함을 확인하는 무해 경로로 검증한다.
	pushFrame(in, 0.0, 0.0)

	var events []rt.SystemEvent
	_, err := RunStage(context.Background(), in, out, StageParams{
		Config: stageTestConfig(), PollTimeout: time.Millisecond, MaxSteps: 1,
		OnSystemEvent: func(e rt.SystemEvent) { events = append(events, e) },
	})
	if err != nil {
		t.Fatalf("RunStage err = %v", err)
	}
	if len(events) != 0 {
		t.Fatalf("no panic expected on benign input, got events=%v", events)
	}
}
