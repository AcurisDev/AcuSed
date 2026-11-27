package detect

import (
	"context"
	"testing"
	"time"

	"github.com/acurisdev/acused/internal/msg"
	"github.com/acurisdev/acused/internal/rt"
)

func stageTestConfig() EventDetectionConfig {
	return EventDetectionConfig{
		Categories: []CategorySpec{{
			Name: "test", SeverityWeight: 2.0, Mode: "normal",
			Classes: []ClassSpec{{
				Label: "X", EmaAlpha: 1.0, PeakHoldGamma: 0.85,
				OnsetThreshold: 0.3, ActiveThreshold: 0.3, DecayThreshold: 0.15, IdleThreshold: 0.1,
				OnsetHoldSteps: 1, DecayHoldSteps: 2, RecentLatchSteps: 10,
			}},
		}},
		Aggregate: AggregateFsmConfig{
			AttentionThreshold: 1.0, WarningThreshold: 2.0, EmergencyThreshold: 3.0,
			NormalThreshold: 0.5, AttentionDownThreshold: 1.0, WarningDownThreshold: 2.0, HoldSteps: 2,
		},
		LevelGate:          defaultLevelGate(),
		EmitClassEvents:    true,
		EmitSeverityEvents: true,
	}
}

// 高 rms(레벨게이트 통과)로 sed_score를 넣는 헬퍼.
func pushFrame(q *rt.Queue[msg.SedScore], ts float64, scores map[string]float64) {
	q.PutNowait(msg.NewSedScore(ts, msg.SedScore{
		WindowStartTs: ts, WindowEndTs: ts, RmsDbfs: -6.0, ClassScores: scores,
	}), ts, "t")
}

func drainMessages(q *rt.Queue[msg.Message]) []msg.Message {
	var out []msg.Message
	for {
		m, ok := q.TryGet()
		if !ok {
			return out
		}
		out = append(out, m)
	}
}

// max_steps 만큼 처리 후 종료 + 4종 발행(상승 프레임에서 class_event/severity_change/severity_status/yamnet).
func TestRunStageEmitsAndStops(t *testing.T) {
	in := rt.NewQueue[msg.SedScore](rt.Spec{Name: "sed_score_queue", Maxsize: 64, Policy: rt.DropOld})
	out := rt.NewQueue[msg.Message](rt.Spec{Name: "event_output_queue", Maxsize: 256, Policy: rt.DropOld})

	// 2 프레임: X=0.5 → f0 IDLE→ONSET(agg1.0→ATTENTION), f1 ONSET→ACTIVE(agg2.0→WARNING).
	pushFrame(in, 0.48, map[string]float64{"X": 0.5})
	pushFrame(in, 0.96, map[string]float64{"X": 0.5})

	n, err := RunStage(context.Background(), in, out, StageParams{
		Config: stageTestConfig(), PollTimeout: time.Millisecond, MaxSteps: 2, ThreadName: "ed",
	})
	if err != nil {
		t.Fatalf("RunStage err = %v", err)
	}
	if n != 2 {
		t.Fatalf("processed = %d, want 2", n)
	}

	msgs := drainMessages(out)
	var ce, sc, ss, ys int
	var lastSeverity string
	for _, m := range msgs {
		switch v := m.(type) {
		case msg.ClassEvent:
			ce++
		case msg.SeverityChange:
			sc++
			lastSeverity = v.NewLevel
		case msg.SeverityStatus:
			ss++
		case msg.YamnetScores:
			ys++
		}
	}
	if ce != 2 { // IDLE→ONSET, ONSET→ACTIVE
		t.Fatalf("class_events = %d, want 2", ce)
	}
	if sc != 2 || lastSeverity != "WARNING" { // NORMAL→ATTENTION, ATTENTION→WARNING
		t.Fatalf("severity_changes = %d last=%s, want 2/WARNING", sc, lastSeverity)
	}
	if ss != 2 { // 두 프레임 다 level≠NORMAL
		t.Fatalf("severity_statuses = %d, want 2", ss)
	}
	if ys != 2 {
		t.Fatalf("yamnet_scores = %d, want 2", ys)
	}
}

// severity_status의 active_categories는 snapshot에서 카테고리별 최고 rank로 재계산된다.
func TestRunStageSeverityStatusActiveCategories(t *testing.T) {
	in := rt.NewQueue[msg.SedScore](rt.Spec{Name: "q", Maxsize: 16, Policy: rt.DropOld})
	out := rt.NewQueue[msg.Message](rt.Spec{Name: "o", Maxsize: 64, Policy: rt.DropOld})
	pushFrame(in, 0.48, map[string]float64{"X": 0.5}) // ONSET → severity ATTENTION

	if _, err := RunStage(context.Background(), in, out, StageParams{Config: stageTestConfig(), PollTimeout: time.Millisecond, MaxSteps: 1}); err != nil {
		t.Fatal(err)
	}
	for _, m := range drainMessages(out) {
		if v, ok := m.(msg.SeverityStatus); ok {
			if v.Level != "ATTENTION" {
				t.Fatalf("status level = %s, want ATTENTION", v.Level)
			}
			if v.ActiveCategories["test"] != "ONSET" {
				t.Fatalf("active_categories = %v, want test:ONSET", v.ActiveCategories)
			}
			return
		}
	}
	t.Fatal("no severity_status emitted")
}

// yamnet top_scores는 score 내림차순 상위 8.
func TestTopScores(t *testing.T) {
	scores := map[string]float64{"a": 0.1, "b": 0.9, "c": 0.5, "d": 0.7}
	top := topScores(scores, 2)
	if len(top) != 2 || top[0].Label != "b" || top[1].Label != "d" {
		t.Fatalf("top2 = %+v, want [b, d]", top)
	}
	// 동점은 label 오름차순(결정적).
	tie := map[string]float64{"z": 0.5, "a": 0.5, "m": 0.5}
	got := topScores(tie, 3)
	if got[0].Label != "a" || got[1].Label != "m" || got[2].Label != "z" {
		t.Fatalf("tie order = %+v, want [a m z]", got)
	}
}

// ctx 취소 시 즉시(poll 중) 반환.
func TestRunStageCancel(t *testing.T) {
	in := rt.NewQueue[msg.SedScore](rt.Spec{Name: "q", Maxsize: 4, Policy: rt.DropOld})
	out := rt.NewQueue[msg.Message](rt.Spec{Name: "o", Maxsize: 4, Policy: rt.DropOld})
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

// emit 플래그 off면 해당 메시지를 발행하지 않는다(yamnet은 계속 발행).
func TestRunStageEmitFlags(t *testing.T) {
	cfg := stageTestConfig()
	cfg.EmitClassEvents = false
	cfg.EmitSeverityEvents = false
	in := rt.NewQueue[msg.SedScore](rt.Spec{Name: "q", Maxsize: 16, Policy: rt.DropOld})
	out := rt.NewQueue[msg.Message](rt.Spec{Name: "o", Maxsize: 64, Policy: rt.DropOld})
	pushFrame(in, 0.48, map[string]float64{"X": 0.5})
	if _, err := RunStage(context.Background(), in, out, StageParams{Config: cfg, PollTimeout: time.Millisecond, MaxSteps: 1}); err != nil {
		t.Fatal(err)
	}
	for _, m := range drainMessages(out) {
		switch m.(type) {
		case msg.ClassEvent, msg.SeverityChange, msg.SeverityStatus:
			t.Fatalf("emit off but got %T", m)
		}
	}
}
