package app

import (
	"context"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/acurisdev/acused/internal/msg"
)

// cycleModel은 X 점수를 [0.5×4, 0×12]로 끝없이 반복한다 → 상승·하강 전이가 계속 나와
// class_event·severity_change·severity_status·yamnet_scores가 무기한 실행처럼 꾸준히 발행된다.
type cycleModel struct {
	mu sync.Mutex
	i  int
}

func (m *cycleModel) Predict(pcm []float32, sampleRate int) (map[string]float64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v := 0.0
	if m.i%16 < 4 {
		v = 0.5
	}
	m.i++
	return map[string]float64{"X": v}, nil
}

// endlessSource는 라이브 마이크처럼 소리를 끝없이 흘린다(링은 실제 운용처럼 작게 두고, 뒤처지면 SED가 resync).
type endlessSource struct {
	sr   int
	stop chan struct{}
	done chan struct{}
}

func (s *endlessSource) Start(onBlock func(pcm []float32, ts float64)) error {
	s.stop, s.done = make(chan struct{}), make(chan struct{})
	go func() {
		defer close(s.done)
		blk := make([]float32, 1000)
		for i := range blk {
			blk[i] = 0.5
		}
		var n int64
		for {
			select {
			case <-s.stop:
				return
			default:
			}
			onBlock(blk, float64(n)/float64(s.sr))
			n += int64(len(blk))
			time.Sleep(time.Millisecond)
		}
	}()
	return nil
}

func (s *endlessSource) Stop() error {
	if s.stop != nil {
		close(s.stop)
		<-s.done
		s.stop = nil
	}
	return nil
}

func heapAfterGC() uint64 {
	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return ms.HeapAlloc
}

// 무기한 라이브 실행에서 메모리가 프레임 수에 비례해 늘면 안 된다(history 035).
// 예전에는 파이프라인이 모든 이벤트 메시지(yamnet_scores는 프레임마다)를 끝날 때 개수를 세려고
// 쌓아 두어, CCTV 보드에서 RSS가 80MB → 몇 시간 만에 300MB 가까이 늘었다.
// 앞쪽(웜업 이후)과 뒤쪽에서 GC 후 힙을 재서, 그 사이 프레임당 증가량이 거의 0이어야 한다.
func TestPipelineMemoryBoundedLongRun(t *testing.T) {
	if testing.Short() {
		t.Skip("긴 실행")
	}
	const early, late = 5000, 60000
	s := smokeSettings()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	var n atomic.Int64
	var heapEarly, heapLate uint64
	hook := func(msg.SedScore) { // SED goroutine — 측정이 끝나면 바로 종료시킨다
		switch n.Add(1) {
		case early:
			heapEarly = heapAfterGC()
		case late:
			heapLate = heapAfterGC()
			cancel()
		}
	}
	// detect가 SED보다 느리면 sed_score 큐가 오래된 것을 버린다(DROP_OLD, 설계) — 처리 프레임 수는 정확히 맞추지 않는다.
	res := Run(ctx, Options{
		Settings: s, Src: &endlessSource{sr: s.AudioSampleRateHz},
		Model: &cycleModel{}, DetectCfg: smokeDetectConfig(),
		PollSleep: 50 * time.Microsecond, OnSedScore: hook,
	})

	if res.ClassEvents < late/64 || res.SeverityChanges < late/64 {
		t.Fatalf("이벤트가 꾸준히 나야 함: class=%d severity=%d", res.ClassEvents, res.SeverityChanges)
	}
	if heapEarly == 0 || heapLate == 0 {
		t.Fatal("힙 측정 지점을 지나지 못함")
	}
	growth := int64(heapLate) - int64(heapEarly)
	perFrame := float64(growth) / float64(late-early)
	t.Logf("heap early=%.1fMB late=%.1fMB growth=%.2fMB (%.1f B/frame) events: class=%d severity=%d status=%d yamnet=%d",
		float64(heapEarly)/(1<<20), float64(heapLate)/(1<<20), float64(growth)/(1<<20), perFrame,
		res.ClassEvents, res.SeverityChanges, res.SeverityStatuses, res.YamnetScores)
	// 55k SED 프레임(실시간 약 7시간 분량, hop 0.48s 기준) 동안 1MB 미만 — 사실상 0이어야 한다.
	if growth > 1<<20 {
		t.Fatalf("메모리가 프레임에 비례해 늘어남: %.2fMB / %d frames (%.1f B/frame)", float64(growth)/(1<<20), late-early, perFrame)
	}
}
