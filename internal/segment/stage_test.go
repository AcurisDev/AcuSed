package segment

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/acurisdev/acused/internal/audio"
	"github.com/acurisdev/acused/internal/msg"
	"github.com/acurisdev/acused/internal/rt"
)

func newCmdQueue(maxsize int) *rt.Queue[msg.Message] {
	return rt.NewQueue[msg.Message](rt.Spec{
		Name: "segment_cmd_queue", Maxsize: maxsize, Policy: rt.DropNew, EmitQueueFullEvent: false,
	})
}

// TestStageNominal은 큐로 들어온 segment_cmd가 추출·저장되고 Notifier가 정확히 1회 호출됨을 검증한다.
func TestStageNominal(t *testing.T) {
	rb := newRing()
	fillRamp(rb, 3.0)
	q := newCmdQueue(8)
	q.PutNowait(msg.NewSegmentCmd(2.0, msg.SegmentCmd{SegmentType: "speech", StartTs: 1.0, EndTs: 2.0}), 2.0, "speech")

	notifier := &CollectorNotifier{}
	ctx, cancel := context.WithCancel(context.Background())

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _ = RunStage(ctx, q, rb, notifier, StageParams{
			Config:      testConfig(t.TempDir()),
			PollTimeout: 5 * time.Millisecond,
			ThreadName:  "segment_extractor",
		})
	}()

	waitFor(t, func() bool { return notifier.Count() == 1 })
	cancel()
	wg.Wait()

	files := notifier.Files()
	if len(files) != 1 {
		t.Fatalf("notified = %d, want 1", len(files))
	}
	if files[0].DurationS < 0.99 || files[0].DurationS > 1.01 {
		t.Fatalf("duration = %v, want ~1.0", files[0].DurationS)
	}
	if files[0].Path == "" {
		t.Fatal("empty path")
	}
}

// TestStageContextCancelReturns는 빈 큐에서 ctx 취소 시 스테이지가 즉시 반환함을 검증한다.
func TestStageContextCancelReturns(t *testing.T) {
	rb := newRing()
	q := newCmdQueue(8)
	ctx, cancel := context.WithCancel(context.Background())

	done := make(chan struct{})
	go func() {
		_, _ = RunStage(ctx, q, rb, NoopNotifier{}, StageParams{PollTimeout: 20 * time.Millisecond})
		close(done)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("RunStage did not return promptly after cancel")
	}
}

// TestStagePanicPromotedToThreadDied는 Notify에서 panic이 crash 대신 THREAD_DIED로 승격됨을 검증한다.
func TestStagePanicPromotedToThreadDied(t *testing.T) {
	rb := newRing()
	fillRamp(rb, 2.0)
	q := newCmdQueue(8)
	q.PutNowait(msg.NewSegmentCmd(1.5, msg.SegmentCmd{StartTs: 0.5, EndTs: 1.5}), 1.5, "speech")

	var mu sync.Mutex
	var events []rt.SystemEvent
	ctx, cancel := context.WithCancel(context.Background())

	done := make(chan struct{})
	go func() {
		_, _ = RunStage(ctx, q, rb, panicNotifier{}, StageParams{
			Config:      testConfig(t.TempDir()),
			PollTimeout: 5 * time.Millisecond,
			ThreadName:  "segment_extractor",
			OnSystemEvent: func(e rt.SystemEvent) {
				mu.Lock()
				events = append(events, e)
				mu.Unlock()
			},
		})
		close(done)
	}()

	waitFor(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(events) >= 1
	})
	cancel()
	<-done

	mu.Lock()
	defer mu.Unlock()
	if events[0].Kind != rt.ThreadDied {
		t.Fatalf("kind = %v, want THREAD_DIED", events[0].Kind)
	}
}

// TestStageUnavailableEmitsAudioError는 유실 구간이 AUDIO_ERROR로 관측되고 crash하지 않음을 검증한다.
func TestStageUnavailableEmitsAudioError(t *testing.T) {
	rb := audio.NewRingBuffer(audio.AudioFormat{SampleRateHz: testSR, Channels: 1}, 1.0)
	fillRamp(rb, 3.0) // 앞부분 전부 덮여쓰임
	q := newCmdQueue(8)
	q.PutNowait(msg.NewSegmentCmd(0.2, msg.SegmentCmd{StartTs: 0.0, EndTs: 0.2}), 0.2, "speech")

	var mu sync.Mutex
	var events []rt.SystemEvent
	notifier := &CollectorNotifier{}
	ctx, cancel := context.WithCancel(context.Background())

	done := make(chan struct{})
	go func() {
		_, _ = RunStage(ctx, q, rb, notifier, StageParams{
			Config:      testConfig(t.TempDir()),
			PollTimeout: 5 * time.Millisecond,
			OnSystemEvent: func(e rt.SystemEvent) {
				mu.Lock()
				events = append(events, e)
				mu.Unlock()
			},
		})
		close(done)
	}()

	waitFor(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(events) >= 1
	})
	cancel()
	<-done

	mu.Lock()
	defer mu.Unlock()
	if events[0].Kind != rt.AudioError {
		t.Fatalf("kind = %v, want AUDIO_ERROR", events[0].Kind)
	}
	if notifier.Count() != 0 {
		t.Fatalf("notified = %d, want 0 (nothing saved)", notifier.Count())
	}
}

type panicNotifier struct{}

func (panicNotifier) Notify(SegmentFile) error { panic("boom") }
func (panicNotifier) Close() error             { return nil }

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("condition not met within deadline")
}
