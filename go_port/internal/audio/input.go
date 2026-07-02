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
}

// DefaultRetryPolicy는 Python 기본값(5회, base 0.25s, max 5s)이다.
func DefaultRetryPolicy() RetryPolicy {
	return RetryPolicy{MaxRetries: 5, BaseBackoff: 250 * time.Millisecond, MaxBackoff: 5 * time.Second}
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

// RunInput은 오디오 입력 루프다(대응: run_audio_input_thread).
//   - source.Start 실패 → AUDIO_ERROR + backoff 재시도, max_retries 초과 → AUDIO_FATAL 후 종료.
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

		startErr := src.Start(onBlock)
		if startErr == nil {
			// 시작 성공: ctx 취소까지 대기(소스가 백그라운드로 전달).
			<-ctx.Done()
			_ = src.Stop()
			return ctx.Err()
		}

		// 시작 실패: 재시도.
		_ = src.Stop() // best-effort(Python finally)
		attempts++
		emit(AudioEvent{Kind: KindAudioError, StreamTs: 0, Detail: map[string]any{"attempt": attempts, "error": startErr.Error()}})

		if attempts >= retry.MaxRetries {
			emit(AudioEvent{Kind: KindAudioFatal, StreamTs: 0, Detail: map[string]any{"attempts": attempts, "error": startErr.Error()}})
			return startErr
		}

		if sleepOrDone(ctx, backoff(attempts, retry)) {
			return ctx.Err()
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
