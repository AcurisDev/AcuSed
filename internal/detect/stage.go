package detect

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/acurisdev/acused/internal/msg"
	"github.com/acurisdev/acused/internal/rt"
)

// statusRank는 severity_status의 active_categories 재계산용 상태 순위다(IDLE0·ONSET1·DECAY2·ACTIVE3).
// event_detection_thread.py의 rank dict와 동일.
var statusRank = map[string]int{"IDLE": 0, "ONSET": 1, "DECAY": 2, "ACTIVE": 3}

// StageParams는 detect 스테이지 파라미터다. 대응: run_event_detection_thread 인자.
type StageParams struct {
	Config        EventDetectionConfig
	PollTimeout   time.Duration
	MaxSteps      int // <=0 이면 무제한(Python None). >0 이면 그만큼 처리 후 종료.
	ThreadName    string
	OnSystemEvent func(rt.SystemEvent)
	// AsrTrigger가 nil이 아니면 AsrTriggerCategory 카테고리의 class_event를 이 큐로도 추가 발행한다
	// (Python event_detection_thread의 asr_trigger_queue forward). event_output 경로는 불변(가산 발행).
	AsrTrigger         *rt.Queue[msg.Message]
	AsrTriggerCategory string
}

// RunStage는 sed_score를 소비해 EventDetector로 처리하고 event_output에 발행한다.
// 대응: run_event_detection_thread. 큐 empty→poll 대기(ctx 취소 즉시 반환), 에러→THREAD_DIED 후 계속.
//   - 발행: class_event / severity_change(+active/repeat) / severity_status(level≠NORMAL) / yamnet_scores(top-8).
//   - asr_trigger는 ASR 유예 범위라 배선하지 않는다.
//
// 반환: 처리한 프레임 수 + 종료 사유(ctx 취소면 ctx.Err(), max_steps면 nil).
func RunStage(ctx context.Context, in *rt.Queue[msg.SedScore], out *rt.Queue[msg.Message], p StageParams) (int, error) {
	d := NewDetector(p.Config)
	processed := 0
	for {
		select {
		case <-ctx.Done():
			return processed, ctx.Err()
		default:
		}

		sc, ok := in.TryGet()
		if !ok {
			// 큐 비었으면 poll_timeout 대기(ctx 취소 시 즉시 종료).
			if sleepOrDone(ctx, p.PollTimeout) {
				return processed, ctx.Err()
			}
			continue
		}

		// 입력 큐가 typed(msg.SedScore)라 Python의 type!="sed_score" skip은 구조적으로 불필요.
		if !d.stageStep(sc, out, p) {
			continue // 에러(panic)는 THREAD_DIED로 승격됨 — 카운트 안 함(Python continue).
		}
		processed++
		if p.MaxSteps > 0 && processed >= p.MaxSteps {
			return processed, nil
		}
	}
}

// stageStep은 한 프레임을 처리·발행한다. panic이면 THREAD_DIED 승격 후 false(crash 금지).
func (d *Detector) stageStep(sc msg.SedScore, out *rt.Queue[msg.Message], p StageParams) (ok bool) {
	defer func() {
		if r := recover(); r != nil {
			ok = false
			if p.OnSystemEvent != nil {
				p.OnSystemEvent(rt.SystemEvent{
					Kind:       rt.ThreadDied,
					StreamTs:   sc.StreamTs,
					Detail:     map[string]any{"error": fmt.Sprintf("%v", r), "where": "event_detection_thread"},
					ThreadName: p.ThreadName,
				})
			}
		}
	}()

	// sed_score.rms_dbfs는 sed 루프가 항상 채운다 → float로 전달(Python float(rms_dbfs)).
	rms := sc.RmsDbfs
	cts, sev := d.ProcessScores(sc.ClassScores, sc.StreamTs, &rms)

	// class_event.
	if p.Config.EmitClassEvents {
		for _, t := range cts {
			ev := msg.NewClassEvent(t.StreamTs, msg.ClassEvent{
				Label:         t.Label,
				Category:      t.Category,
				PrevState:     t.PrevState.String(),
				NewState:      t.NewState.String(),
				SmoothedScore: t.SmoothedScore,
				RawScore:      t.RawScore,
			})
			out.PutNowait(ev, t.StreamTs, p.ThreadName)
			// asr_trigger forward: trigger_category class_event를 ASR 큐로도 발행(가산, event_output 불변).
			if p.AsrTrigger != nil && t.Category == p.AsrTriggerCategory {
				p.AsrTrigger.PutNowait(ev, t.StreamTs, p.ThreadName)
			}
		}
	}

	// severity_change.
	if p.Config.EmitSeverityEvents && sev != nil {
		out.PutNowait(msg.NewSeverityChange(sev.StreamTs, msg.SeverityChange{
			PrevLevel:        sev.PrevLevel.String(),
			NewLevel:         sev.NewLevel.String(),
			AggregateScore:   sev.AggregateScore,
			ActiveCategories: sev.ActiveCategories,
			RepeatCategories: sev.RepeatCategories,
		}), sev.StreamTs, p.ThreadName)
	}

	// severity_status(프레임 단위, level≠NORMAL일 때만). active_categories는 snapshot에서 재계산.
	if p.Config.EmitSeverityEvents {
		snap := d.Snapshot()
		if snap.SeverityLevel != "NORMAL" {
			active := map[string]string{}
			for _, st := range snap.ClassStates {
				if st.Category == "" {
					continue
				}
				cur := active[st.Category]
				if cur == "" {
					cur = "IDLE"
				}
				if statusRank[st.State] > statusRank[cur] {
					active[st.Category] = st.State
				}
			}
			out.PutNowait(msg.NewSeverityStatus(sc.StreamTs, msg.SeverityStatus{
				Level:            snap.SeverityLevel,
				AggregateScore:   snap.AggregateScore,
				ActiveCategories: active,
			}), sc.StreamTs, p.ThreadName)
		}
	}

	// yamnet_scores(top-8, score 내림차순).
	if len(sc.ClassScores) > 0 {
		if top := topScores(sc.ClassScores, 8); len(top) > 0 {
			out.PutNowait(msg.NewYamnetScores(sc.StreamTs, msg.YamnetScores{TopScores: top}), sc.StreamTs, p.ThreadName)
		}
	}

	return true
}

// topScores는 score 내림차순 상위 k를 반환한다(동점은 label 오름차순으로 결정적 정렬).
// Python은 dict 삽입 순서로 동점을 깨지만 Go map은 순서가 없어 label로 안정화한다(yamnet_scores는 비-parity).
func topScores(scores map[string]float64, k int) []msg.YamnetScore {
	items := make([]msg.YamnetScore, 0, len(scores))
	for lbl, v := range scores {
		items = append(items, msg.YamnetScore{Label: lbl, Score: v})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Score != items[j].Score {
			return items[i].Score > items[j].Score
		}
		return items[i].Label < items[j].Label
	})
	if len(items) > k {
		items = items[:k]
	}
	return items
}

// sleepOrDone은 d만큼 자되 ctx 취소 시 즉시 true를 반환한다.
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
