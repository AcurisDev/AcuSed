package segment

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/acurisdev/acused/internal/audio"
	"github.com/acurisdev/acused/internal/msg"
	"github.com/acurisdev/acused/internal/rt"
)

// StageParams는 segment 스테이지 파라미터다.
type StageParams struct {
	Config        Config
	PollTimeout   time.Duration
	MaxSteps      int // <=0 이면 무제한. >0 이면 그만큼 처리 후 종료.
	ThreadName    string
	OnSystemEvent func(rt.SystemEvent)
}

// RunStage는 segment_cmd 큐(DROP_NEW, GD-002)를 소비해 RingBuffer에서 오디오를 추출하고 원자적 WAV로
// 저장한 뒤 Notifier로 알린다. detect/speech.RunStage와 동일한 폴링/취소/panic→THREAD_DIED 관용구.
//
// 오디오는 rb(RingBuffer)로만 읽는다(큐 금지). 파일/소켓 오류는 crash로 번지지 않고 AUDIO_ERROR로
// 관측된 뒤 계속 진행한다. ctx 취소 시 즉시 반환(graceful shutdown). 반환값은 처리한 명령 수.
func RunStage(ctx context.Context, in *rt.Queue[msg.Message], rb *audio.RingBuffer, notifier Notifier, p StageParams) (int, error) {
	processed := 0
	for {
		select {
		case <-ctx.Done():
			return processed, ctx.Err()
		default:
		}

		m, ok := in.TryGet()
		if !ok {
			if sleepOrDone(ctx, p.PollTimeout) {
				return processed, ctx.Err()
			}
			continue
		}

		cmd, ok := m.(msg.SegmentCmd)
		if !ok {
			continue // segment_cmd 아닌 메시지는 무시(방어; 큐엔 segment_cmd만 들어온다).
		}

		if !stageStep(ctx, cmd, rb, notifier, p) {
			continue // panic은 THREAD_DIED로 승격됨 — 카운트 안 함.
		}
		processed++
		if p.MaxSteps > 0 && processed >= p.MaxSteps {
			return processed, nil
		}
	}
}

// stageStep은 한 명령을 처리한다: 추출→저장→Notify. panic이면 THREAD_DIED 승격 후 false(crash 금지).
// 저장 스킵(구간 유실)·파일/소켓 오류는 AUDIO_ERROR로 관측하되 true(처리 완료로 카운트).
func stageStep(ctx context.Context, cmd msg.SegmentCmd, rb *audio.RingBuffer, notifier Notifier, p StageParams) (ok bool) {
	defer func() {
		if r := recover(); r != nil {
			ok = false
			emit(p, rt.ThreadDied, cmd.StreamTs, map[string]any{"error": fmt.Sprintf("%v", r), "where": "segment_extractor"})
		}
	}()

	sf, err := Extract(ctx, cmd, rb, p.Config)
	if err != nil {
		where := "extract"
		if errors.Is(err, ErrNoAudioAvailable) {
			where = "extract_unavailable"
		}
		emit(p, rt.AudioError, cmd.StreamTs, map[string]any{
			"error": err.Error(), "where": where,
			"start_ts": cmd.StartTs, "end_ts": cmd.EndTs,
		})
		return true
	}

	if err := notifier.Notify(sf); err != nil {
		emit(p, rt.AudioError, cmd.StreamTs, map[string]any{
			"error": err.Error(), "where": "notify", "path": sf.Path,
		})
	}
	return true
}

func emit(p StageParams, kind rt.SystemEventKind, streamTs float64, detail map[string]any) {
	if p.OnSystemEvent != nil {
		p.OnSystemEvent(rt.SystemEvent{Kind: kind, StreamTs: streamTs, Detail: detail, ThreadName: p.ThreadName})
	}
}

// sleepOrDone은 d만큼 자되 ctx 취소 시 즉시 true를 반환한다(detect/speech stage와 동일 관용구).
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
