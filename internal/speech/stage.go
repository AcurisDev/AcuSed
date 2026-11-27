package speech

import (
	"context"
	"fmt"
	"time"

	"github.com/acurisdev/acused/internal/msg"
	"github.com/acurisdev/acused/internal/rt"
)

// StageParams는 speech 스테이지 파라미터다.
type StageParams struct {
	Config        Config
	PollTimeout   time.Duration
	MaxSteps      int // <=0 이면 무제한. >0 이면 그만큼 처리 후 종료.
	ThreadName    string
	OnSystemEvent func(rt.SystemEvent)
}

// RunStage는 sed_score를 소비해 Speech FSM을 구동하고, 세그먼트 확정 시 segment_cmd를
// out(DROP_NEW, GD-002)에 put_nowait한다. detect.RunStage와 동일한 폴링/취소/panic 승격 관용구.
// in은 fan-out된 speech 전용 큐여야 한다(GD-029) — detect의 sed_score 큐와 절대 공유하지 않는다.
func RunStage(ctx context.Context, in *rt.Queue[msg.SedScore], out *rt.Queue[msg.Message], p StageParams) (int, error) {
	f := New(p.Config)
	processed := 0
	for {
		select {
		case <-ctx.Done():
			return processed, ctx.Err()
		default:
		}

		sc, ok := in.TryGet()
		if !ok {
			if sleepOrDone(ctx, p.PollTimeout) {
				return processed, ctx.Err()
			}
			continue
		}

		if !stageStep(f, sc, out, p) {
			continue // panic은 THREAD_DIED로 승격됨 — 카운트 안 함.
		}
		processed++
		if p.MaxSteps > 0 && processed >= p.MaxSteps {
			return processed, nil
		}
	}
}

// stageStep은 한 프레임을 처리·발행한다. panic이면 THREAD_DIED 승격 후 false(crash 금지).
func stageStep(f *FSM, sc msg.SedScore, out *rt.Queue[msg.Message], p StageParams) (ok bool) {
	defer func() {
		if r := recover(); r != nil {
			ok = false
			if p.OnSystemEvent != nil {
				p.OnSystemEvent(rt.SystemEvent{
					Kind:       rt.ThreadDied,
					StreamTs:   sc.StreamTs,
					Detail:     map[string]any{"error": fmt.Sprintf("%v", r), "where": "speech_fsm"},
					ThreadName: p.ThreadName,
				})
			}
		}
	}()

	if seg := f.Step(sc.ClassScores, sc.StreamTs); seg != nil {
		out.PutNowait(msg.NewSegmentCmd(sc.StreamTs, msg.SegmentCmd{
			SegmentType: "speech",
			StartTs:     seg.StartTs,
			EndTs:       seg.EndTs,
		}), sc.StreamTs, p.ThreadName)
	}

	return true
}

// sleepOrDone은 d만큼 자되 ctx 취소 시 즉시 true를 반환한다(detect/stage.go와 동일 관용구).
func sleepOrDone(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		select {
		case <-ctx.Done():
			return true
		default:
			return false
		}
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return true
	case <-t.C:
		return false
	}
}
