package audio

import (
	"context"
	"fmt"
	"time"
)

// AudioEvent 종류(rt.SystemEventKind 문자열 값과 일치). audio는 rt에 의존하지 않으려고(순환 회피, GD-018)
// 중립 이벤트를 sink로 발행하고, cmd/rt에서 rt.SystemEvent로 어댑트한다.
const (
	KindAudioError = "AUDIO_ERROR"
	KindAudioFatal = "AUDIO_FATAL"
)

// AudioEvent는 input 루프가 발행하는 중립 시스템 이벤트다.
type AudioEvent struct {
	Kind     string
	StreamTs float64
	Detail   map[string]any
}

// EventSink는 AudioEvent 소비자다(nil 허용).
type EventSink func(AudioEvent)

// RetryPolicy는 소스 start 재시도 정책이다(대응: audio_input_thread.py RetryPolicy).
type RetryPolicy struct {
	MaxRetries  int
	BaseBackoff time.Duration
	MaxBackoff  time.Duration

	// ResetAfter(GD-027, Python에 없는 Go 확장): 소스가 실패 없이 이만큼 계속
	// 실행되면 연속 실패 카운터를 0으로 리셋한다. 장시간 서비스에서 드문드문 튀는
	// 분리(예: 시간당 1회)가 누적되어 AUDIO_FATAL로 이어지지 않게 한다.
	// 0이면 비활성(Python 원본처럼 프로세스 수명 동안 계속 누적).
	ResetAfter time.Duration
}

// DefaultRetryPolicy는 Python 기본값(5회, base 0.25s, max 5s) + ResetAfter 30s(GD-027)이다.
func DefaultRetryPolicy() RetryPolicy {
	return RetryPolicy{MaxRetries: 5, BaseBackoff: 250 * time.Millisecond, MaxBackoff: 5 * time.Second, ResetAfter: 30 * time.Second}
}

func backoff(attempt int, p RetryPolicy) time.Duration {
	// base * 2^(attempt-1), capped.
	n := attempt - 1
	if n < 0 {
		n = 0
	}
	d := p.BaseBackoff << uint(n)
	if d > p.MaxBackoff || d <= 0 { // 오버플로/초과 시 max로
		d = p.MaxBackoff
	}
	return d
}

// RunInput은 오디오 입력 루프다(대응: run_audio_input_thread; 중간 분리 흡수는 GD-027 확장).
//   - source.Start 실패 → AUDIO_ERROR + backoff 재시도, max_retries 초과 → AUDIO_FATAL 후 종료.
//   - src가 ErrSource면, 실행 중 Err() 채널로 전달되는 오류(예: 캡처 중 디바이스 분리)도
//     **동일한** AUDIO_ERROR/backoff/재시도 경로로 흡수한다(Start()를 다시 불러 reopen).
//   - 연속 실패 카운터는 소스가 retry.ResetAfter 이상 실패 없이 실행되면 리셋된다(GD-027).
//   - onBlock에서 RingBuffer.Append(append 오류는 AUDIO_ERROR non-fatal, 계속).
//   - ctx 취소로 graceful shutdown. 강제 종료 없음.
func RunInput(ctx context.Context, rb *RingBuffer, src Source, sink EventSink, retry RetryPolicy, threadName string) error {
	channels := rb.AudioFormat().Channels

	emit := func(e AudioEvent) {
		if sink != nil {
			sink(e)
		}
	}

	onBlock := func(pcm []float32, ts float64) {
		// 최소·non-blocking. Append 실패(shape 등)는 non-fatal AUDIO_ERROR로 보고하고 계속.
		defer func() {
			if r := recover(); r != nil {
				emit(AudioEvent{Kind: KindAudioError, StreamTs: ts, Detail: map[string]any{"error": fmt.Sprintf("%v", r)}})
			}
		}()
		frames := len(pcm) / channels
		rb.Append(pcm, frames, ts)
	}

	attempts := 0
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		var failErr error
		if startErr := src.Start(onBlock); startErr != nil {
			_ = src.Stop() // best-effort(Python finally)
			failErr = startErr
		} else {
			// 시작 성공: ctx 취소 또는(ErrSource라면) 중간 실패까지 대기.
			var errCh <-chan error
			if es, ok := src.(ErrSource); ok {
				errCh = es.Err()
			}
			runErr, cancelled := waitRunning(ctx, errCh, retry.ResetAfter, func() { attempts = 0 })
			_ = src.Stop()
			if cancelled {
				return runErr
			}
			failErr = runErr
		}

		// Start() 실패 또는 중간 분리 모두 여기서 합류: 동일한 AUDIO_ERROR + backoff + 재시도.
		attempts++
		emit(AudioEvent{Kind: KindAudioError, StreamTs: 0, Detail: map[string]any{"attempt": attempts, "error": failErr.Error()}})

		if attempts >= retry.MaxRetries {
			emit(AudioEvent{Kind: KindAudioFatal, StreamTs: 0, Detail: map[string]any{"attempts": attempts, "error": failErr.Error()}})
			return failErr
		}

		if sleepOrDone(ctx, backoff(attempts, retry)) {
			return ctx.Err()
		}
	}
}

// waitRunning은 소스가 정상 실행 중인 동안 블록한다. ctx 취소 시(cancelled=true) ctx.Err()를,
// 소스가 errCh로 예기치 않은 중단을 보고하면(cancelled=false) 그 오류를 반환한다.
// resetAfter>0이고 그 시간 동안 실패 없이 실행되면 onSustained가 정확히 한 번 호출된다(GD-027).
// errCh가 nil(소스가 ErrSource 미구현)이면 해당 case는 영원히 막혀 기존 동작(ctx 취소까지 실행)과 같다.
func waitRunning(ctx context.Context, errCh <-chan error, resetAfter time.Duration, onSustained func()) (err error, cancelled bool) {
	var resetC <-chan time.Time
	if resetAfter > 0 {
		timer := time.NewTimer(resetAfter)
		defer timer.Stop()
		resetC = timer.C
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err(), true
		case runErr := <-errCh:
			return runErr, false
		case <-resetC:
			onSustained()
			resetC = nil // 세션당 1회만
		}
	}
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
