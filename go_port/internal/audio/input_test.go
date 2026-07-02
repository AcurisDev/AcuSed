package audio

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

// alwaysFailSource는 Start가 항상 실패한다(retry/AUDIO_FATAL 경로 검증).
type alwaysFailSource struct {
	mu     sync.Mutex
	starts int
}

func (s *alwaysFailSource) Start(func(pcm []float32, ts float64)) error {
	s.mu.Lock()
	s.starts++
	s.mu.Unlock()
	return errors.New("start failed")
}
func (s *alwaysFailSource) Stop() error { return nil }

func TestRunInputRetryThenFatal(t *testing.T) {
	rb := NewRingBuffer(AudioFormat{SampleRateHz: 16000, Channels: 1}, 1)
	src := &alwaysFailSource{}

	var errs, fatals int
	sink := func(e AudioEvent) {
		switch e.Kind {
		case KindAudioError:
			errs++
		case KindAudioFatal:
			fatals++
		}
	}
	policy := RetryPolicy{MaxRetries: 3, BaseBackoff: time.Millisecond, MaxBackoff: 2 * time.Millisecond}

	err := RunInput(context.Background(), rb, src, sink, policy, "audio")
	if err == nil {
		t.Fatal("expected error after fatal")
	}
	if src.starts != 3 {
		t.Fatalf("Start attempts = %d, want 3", src.starts)
	}
	if errs != 3 || fatals != 1 {
		t.Fatalf("AUDIO_ERROR=%d AUDIO_FATAL=%d, want 3/1", errs, fatals)
	}
}

// okSource는 Start 성공(전달 없음). ctx 취소로 graceful 종료해야 한다.
type okSource struct {
	mu      sync.Mutex
	stopped bool
	started chan struct{}
}

func (s *okSource) Start(func(pcm []float32, ts float64)) error {
	close(s.started)
	return nil
}
func (s *okSource) Stop() error {
	s.mu.Lock()
	s.stopped = true
	s.mu.Unlock()
	return nil
}

func TestRunInputStartOkThenCancel(t *testing.T) {
	rb := NewRingBuffer(AudioFormat{SampleRateHz: 16000, Channels: 1}, 1)
	src := &okSource{started: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())

	done := make(chan error, 1)
	go func() {
		done <- RunInput(ctx, rb, src, nil, DefaultRetryPolicy(), "audio")
	}()
	<-src.started // Start 호출 보장 후 취소(레이스 제거)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("RunInput did not return after cancel")
	}
	src.mu.Lock()
	defer src.mu.Unlock()
	if !src.stopped {
		t.Fatal("source.Stop not called on shutdown")
	}
}

// FileSource → RingBuffer append: 전달된 샘플이 버퍼에 들어간다(onBlock 경로).
func TestRunInputFeedsRingBuffer(t *testing.T) {
	rb := NewRingBuffer(AudioFormat{SampleRateHz: 10, Channels: 1}, 5)
	src := NewFileSource([]float32{0.5, 0.5, 0.5, 0.5}, 10, 2)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan struct{})
	go func() { _ = RunInput(ctx, rb, src, nil, DefaultRetryPolicy(), "audio"); close(done) }()

	// 버퍼가 4 프레임(0.4s)을 담을 때까지 폴링.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, newest, ok := rb.AvailableWindow(); ok && newest >= 0.4-1e-9 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	_, newest, ok := rb.AvailableWindow()
	if !ok || newest < 0.4-1e-9 {
		t.Fatalf("ring not filled: newest=%v ok=%v", newest, ok)
	}
	got, ok := rb.ReadRange(0.0, 0.4, false)
	if !ok || len(got) != 4 || got[0] != 0.5 {
		t.Fatalf("ring content = %v ok=%v", got, ok)
	}
	cancel()
	<-done
}
