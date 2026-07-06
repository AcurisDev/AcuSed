package rt

import (
	"context"
	"time"
)

// RunTee는 in의 유일한 소비자로 동작하며, 꺼낸 항목마다 outs의 각 큐에 복제한다(GD-029).
// 두 번째 소비자를 같은 큐에 직접 붙이면 서로 프레임을 훔치게 되므로(TryGet 경쟁),
// Speech FSM처럼 sed_score를 detect와 동시에 소비해야 하는 경우 이 tee를 sole consumer로 두고
// 소비자별 큐로 복제해 분리한다.
//
// 복제는 각 목적지 큐 자신의 drop 정책/maxsize를 따르는 PutNowait이라 non-blocking이다(DEC-002 유지).
// streamTsOf는 QUEUE_FULL 이벤트 등에 실릴 stream_ts를 T에서 뽑아내는 함수다(제네릭이라 필드 접근 불가).
// ctx 취소 시 즉시 반환한다(graceful).
func RunTee[T any](ctx context.Context, in *Queue[T], outs []*Queue[T], streamTsOf func(T) float64, pollTimeout time.Duration, threadName string) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		item, ok := in.TryGet()
		if !ok {
			if teeSleepOrDone(ctx, pollTimeout) {
				return ctx.Err()
			}
			continue
		}

		ts := streamTsOf(item)
		for _, out := range outs {
			out.PutNowait(item, ts, threadName)
		}
	}
}

func teeSleepOrDone(ctx context.Context, d time.Duration) bool {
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
