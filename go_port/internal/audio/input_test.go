package audio

import (
	"context"
	"errors"
	"fmt"
	"runtime"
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

// --- GD-027: 중간 디바이스 분리(언플러그 등) 복원력 --------------------------------

// sessionPlan은 scriptedSource의 한 Start() 세션 동작을 지정한다.
type sessionPlan struct {
	failAfterBlocks int // 0이면 이 세션은 errCh로 실패하지 않음(Stop()까지 계속 실행)
}

// scriptedSource는 하드웨어 없이 RunInput의 중간 실패/reopen/sustained-리셋 경로를
// 검증하기 위한 제어 가능한 stub Source+ErrSource다. Start() 호출 순서(0-based)로
// plans[i]가 세션 i의 동작을 결정하고, len(plans)를 넘는 세션은 defaultFailAfterBlocks를 쓴다.
type scriptedSource struct {
	blockInterval          time.Duration
	plans                  []sessionPlan
	defaultFailAfterBlocks int

	mu         sync.Mutex
	startCount int
	errCh      chan error
	stopCh     chan struct{}
	doneCh     chan struct{}
}

var _ ErrSource = (*scriptedSource)(nil)

func (s *scriptedSource) Start(onBlock func(pcm []float32, ts float64)) error {
	s.mu.Lock()
	idx := s.startCount
	s.startCount++
	failAfter := s.defaultFailAfterBlocks
	if idx < len(s.plans) {
		failAfter = s.plans[idx].failAfterBlocks
	}
	errCh := make(chan error, 1)
	stopCh := make(chan struct{})
	done := make(chan struct{})
	s.errCh, s.stopCh, s.doneCh = errCh, stopCh, done
	s.mu.Unlock()

	go func() {
		defer close(done)
		ticker := time.NewTicker(s.blockInterval)
		defer ticker.Stop()
		n := 0
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				n++
				onBlock([]float32{0.1}, float64(n)*s.blockInterval.Seconds())
				if failAfter > 0 && n >= failAfter {
					select {
					case errCh <- fmt.Errorf("scripted: session %d failed after %d blocks", idx, n):
					default:
					}
					return
				}
			}
		}
	}()
	return nil
}

func (s *scriptedSource) Stop() error {
	s.mu.Lock()
	stopCh, done := s.stopCh, s.doneCh
	s.mu.Unlock()
	if stopCh != nil {
		close(stopCh)
	}
	if done != nil {
		<-done
	}
	return nil
}

func (s *scriptedSource) Err() <-chan error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.errCh
}

func (s *scriptedSource) Starts() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.startCount
}

// 중간 실패(errCh) → AUDIO_ERROR(attempt 포함) → backoff → Start() 재호출(reopen) → 재개.
func TestRunInputMidCaptureFailureReopens(t *testing.T) {
	rb := NewRingBuffer(AudioFormat{SampleRateHz: 16000, Channels: 1}, 1)
	src := &scriptedSource{
		blockInterval: time.Millisecond,
		plans:         []sessionPlan{{failAfterBlocks: 3}}, // session0만 실패, 이후 세션은 계속 실행
	}

	var mu sync.Mutex
	var errDetails []map[string]any
	var fatals int
	sink := func(e AudioEvent) {
		mu.Lock()
		defer mu.Unlock()
		switch e.Kind {
		case KindAudioError:
			errDetails = append(errDetails, e.Detail)
		case KindAudioFatal:
			fatals++
		}
	}
	policy := RetryPolicy{MaxRetries: 5, BaseBackoff: time.Millisecond, MaxBackoff: 2 * time.Millisecond}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- RunInput(ctx, rb, src, sink, policy, "audio") }()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && src.Starts() < 2 {
		time.Sleep(time.Millisecond)
	}
	if got := src.Starts(); got < 2 {
		t.Fatalf("Start count = %d, want >= 2 (reopen after mid-capture failure)", got)
	}

	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("RunInput did not return after cancel")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(errDetails) != 1 {
		t.Fatalf("AUDIO_ERROR count = %d, want 1", len(errDetails))
	}
	if fatals != 0 {
		t.Fatalf("AUDIO_FATAL = %d, want 0", fatals)
	}
	if _, ok := errDetails[0]["attempt"]; !ok {
		t.Fatalf("AUDIO_ERROR detail missing attempt: %v", errDetails[0])
	}
	if _, ok := errDetails[0]["error"]; !ok {
		t.Fatalf("AUDIO_ERROR detail missing error: %v", errDetails[0])
	}
}

// sustained 정상 실행(ResetAfter 경과) 후 연속 실패 카운터가 리셋된다: MaxRetries=3인데
// 총 3회 실패가 나더라도(2회 연속 + 리셋 후 1회) FATAL이 나면 안 된다.
func TestRunInputSustainedSuccessResetsAttempts(t *testing.T) {
	rb := NewRingBuffer(AudioFormat{SampleRateHz: 16000, Channels: 1}, 1)
	src := &scriptedSource{
		blockInterval: 2 * time.Millisecond,
		plans: []sessionPlan{
			{failAfterBlocks: 2},  // session0: 빠른 실패(attempts=1)
			{failAfterBlocks: 2},  // session1: 빠른 실패(attempts=2)
			{failAfterBlocks: 60}, // session2: ResetAfter(30ms)보다 오래(~120ms) 실행 후 실패 → 리셋 후 attempts=1
			// session3+: 실패 없음(취소까지 계속).
		},
	}

	var mu sync.Mutex
	var errCount, fatalCount int
	sink := func(e AudioEvent) {
		mu.Lock()
		defer mu.Unlock()
		switch e.Kind {
		case KindAudioError:
			errCount++
		case KindAudioFatal:
			fatalCount++
		}
	}
	policy := RetryPolicy{MaxRetries: 3, BaseBackoff: time.Millisecond, MaxBackoff: 2 * time.Millisecond, ResetAfter: 30 * time.Millisecond}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- RunInput(ctx, rb, src, sink, policy, "audio") }()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		reachedErrs := errCount >= 3
		mu.Unlock()
		if reachedErrs && src.Starts() >= 4 {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}

	mu.Lock()
	gotErrs, gotFatals := errCount, fatalCount
	mu.Unlock()
	if gotFatals != 0 {
		t.Fatalf("AUDIO_FATAL count = %d, want 0 (attempts must reset after sustained success)", gotFatals)
	}
	if gotErrs != 3 {
		t.Fatalf("AUDIO_ERROR count = %d, want 3", gotErrs)
	}
	if got := src.Starts(); got < 4 {
		t.Fatalf("Start count = %d, want >= 4 (kept reopening past what MaxRetries would allow without reset)", got)
	}

	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("err = %v, want context.Canceled/DeadlineExceeded", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("RunInput did not return after cancel")
	}
}

// 연속 실패(sustained 성공 없이)가 MaxRetries를 넘으면 AUDIO_FATAL 1회 + 종료, reopen 없음.
func TestRunInputConsecutiveFailuresExceedMaxRetriesFatal(t *testing.T) {
	rb := NewRingBuffer(AudioFormat{SampleRateHz: 16000, Channels: 1}, 1)
	src := &scriptedSource{blockInterval: time.Millisecond, defaultFailAfterBlocks: 1}

	var mu sync.Mutex
	var errCount, fatalCount int
	sink := func(e AudioEvent) {
		mu.Lock()
		defer mu.Unlock()
		switch e.Kind {
		case KindAudioError:
			errCount++
		case KindAudioFatal:
			fatalCount++
		}
	}
	policy := RetryPolicy{MaxRetries: 3, BaseBackoff: time.Millisecond, MaxBackoff: 2 * time.Millisecond}

	err := RunInput(context.Background(), rb, src, sink, policy, "audio")
	if err == nil {
		t.Fatal("expected error after AUDIO_FATAL")
	}
	if got := src.Starts(); got != 3 {
		t.Fatalf("Start attempts = %d, want 3 (no reopen after AUDIO_FATAL)", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if errCount != 3 || fatalCount != 1 {
		t.Fatalf("AUDIO_ERROR=%d AUDIO_FATAL=%d, want 3/1", errCount, fatalCount)
	}
}

// --- 단위: backoff 지수/cap, waitRunning 경계 (시간 의존 최소화) ------------------

func TestBackoffExponentialWithCap(t *testing.T) {
	p := RetryPolicy{BaseBackoff: 250 * time.Millisecond, MaxBackoff: 5 * time.Second}
	want := []time.Duration{
		250 * time.Millisecond, // attempt 1: base*2^0
		500 * time.Millisecond, // attempt 2
		1 * time.Second,        // attempt 3
		2 * time.Second,        // attempt 4
		4 * time.Second,        // attempt 5
		5 * time.Second,        // attempt 6: 8s → 5s cap
		5 * time.Second,        // attempt 7: cap 유지
	}
	for i, w := range want {
		if got := backoff(i+1, p); got != w {
			t.Fatalf("backoff(%d) = %v, want %v", i+1, got, w)
		}
	}
	if got := backoff(0, p); got != want[0] {
		t.Fatalf("backoff(0) = %v, want %v (attempt<=0 는 attempt=1과 동일 취급)", got, want[0])
	}
}

func TestWaitRunningSustainedResetFiresOnce(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errCh := make(chan error) // 이 테스트에서는 발화하지 않음
	var resets int
	done := make(chan struct{})
	go func() {
		_, _ = waitRunning(ctx, errCh, 5*time.Millisecond, func() { resets++ })
		close(done)
	}()
	time.Sleep(30 * time.Millisecond) // resetAfter를 여러 배 지나도록
	cancel()
	<-done
	if resets != 1 {
		t.Fatalf("onSustained calls = %d, want 1 (세션당 1회만)", resets)
	}
}

func TestWaitRunningReturnsErrFromErrCh(t *testing.T) {
	errCh := make(chan error, 1)
	wantErr := errors.New("boom")
	errCh <- wantErr
	err, cancelled := waitRunning(context.Background(), errCh, 0, func() {})
	if cancelled {
		t.Fatal("cancelled = true, want false")
	}
	if err != wantErr {
		t.Fatalf("err = %v, want %v", err, wantErr)
	}
}

func TestWaitRunningCtxDone(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err, cancelled := waitRunning(ctx, nil, 0, func() {})
	if !cancelled || !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v cancelled=%v, want context.Canceled/true", err, cancelled)
	}
}

// 반복적인 중간 실패→reopen 후에도 goroutine 수가 기준선으로 복귀하는지(누수 없음) 확인.
func TestRunInputReopenNoGoroutineLeak(t *testing.T) {
	run := func() {
		rb := NewRingBuffer(AudioFormat{SampleRateHz: 16000, Channels: 1}, 1)
		src := &scriptedSource{blockInterval: time.Millisecond, defaultFailAfterBlocks: 2}
		policy := RetryPolicy{MaxRetries: 4, BaseBackoff: time.Millisecond, MaxBackoff: 2 * time.Millisecond}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = RunInput(ctx, rb, src, nil, policy, "audio") // MaxRetries 도달 → AUDIO_FATAL로 자체 종료
	}

	run()
	time.Sleep(20 * time.Millisecond)
	runtime.GC()
	base := runtime.NumGoroutine()

	for i := 0; i < 20; i++ {
		run()
	}
	time.Sleep(50 * time.Millisecond)
	runtime.GC()
	after := runtime.NumGoroutine()

	if after > base+3 {
		t.Fatalf("goroutine leak: base=%d after 20 runs=%d", base, after)
	}
}
