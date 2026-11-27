package sed

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/acurisdev/acused/internal/audio"
	"github.com/acurisdev/acused/internal/msg"
	"github.com/acurisdev/acused/internal/rt"
)

// ScoreTimestamp 모드.
const (
	ScoreWindowEnd = "window_end"
	ScoreWindowMid = "window_mid"
)

// Params는 SED 루프 파라미터다. 대응: sed_thread.py SedWindowParams + 루프 인자.
type Params struct {
	WindowSeconds  float64
	HopSeconds     float64
	ScoreTimestamp string        // "window_end"(기본) | "window_mid"
	PollSleep      time.Duration // available/window 미확보 시 폴링 간격
	MaxWindows     int           // <=0 이면 무제한(Python None). >0 이면 그만큼 발행 후 종료.
	ThreadName     string        // 메시지/이벤트에 실리는 이름
	OnSystemEvent  func(rt.SystemEvent)
	// OnScore는 발행한 sed_score를 그대로 받는 **관측용** 훅이다(nil 허용, GD-083 웹 모니터의 음량 표시).
	// SED goroutine에서 직접 호출되므로 즉시 반환해야 한다(블로킹 금지). 발행 경로·큐·parity 불변.
	OnScore func(msg.SedScore)
}

// scoreTs는 score timestamp를 계산한다(대응: sed_thread._score_ts).
func scoreTs(startTs, endTs float64, mode string) float64 {
	if mode == ScoreWindowMid {
		return (startTs + endTs) / 2.0
	}
	return endTs
}

// Run은 RingBuffer에서 sliding window를 읽어 sed_score를 발행한다(대응: run_sed_thread).
// ctx 취소 시 즉시 반환(graceful). predict 예외는 crash 대신 THREAD_DIED SystemEvent로 승격.
// out은 DROP_OLD 큐여야 한다(최신 유지, DEC-002).
func Run(ctx context.Context, rb *audio.RingBuffer, m Model, out *rt.Queue[msg.SedScore], p Params) error {
	if p.WindowSeconds <= 0 || p.HopSeconds <= 0 {
		return errors.New("sed: window_seconds and hop_seconds must be positive")
	}

	sr := rb.AudioFormat().SampleRateHz
	channels := rb.AudioFormat().Channels

	produced := 0
	var nextEnd float64
	nextEndSet := false

	for {
		// 취소 우선 확인.
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		oldest, newest, ok := rb.AvailableWindow()
		if !ok {
			if sleepOrDone(ctx, p.PollSleep) {
				return ctx.Err()
			}
			continue
		}

		if !nextEndSet {
			nextEnd = oldest + p.WindowSeconds
			nextEndSet = true
		}

		// 뒤처졌으면 oldest로 resync.
		windowStart := nextEnd - p.WindowSeconds
		if windowStart < oldest {
			nextEnd = oldest + p.WindowSeconds
			windowStart = oldest
		}

		// 전체 window 미확보 → 폴링.
		if nextEnd > newest {
			if sleepOrDone(ctx, p.PollSleep) {
				return ctx.Err()
			}
			continue
		}

		pcm, okRead := rb.ReadRange(windowStart, nextEnd, false)
		if !okRead {
			// 반올림 경계이거나 방금 덮여씀 → resync 후 계속.
			nextEnd = oldest + p.WindowSeconds
			if sleepOrDone(ctx, p.PollSleep) {
				return ctx.Err()
			}
			continue
		}

		// predict → 발행. 예외(에러/panic)는 THREAD_DIED로 승격하고 루프 계속.
		publishOne(m, rb, out, pcm, windowStart, nextEnd, newest, channels, sr, p)

		nextEnd += p.HopSeconds
		produced++
		if p.MaxWindows > 0 && produced >= p.MaxWindows {
			return nil
		}
	}
}

// publishOne은 한 window를 predict→levels→sed_score 발행한다.
// 에러/panic 시 THREAD_DIED SystemEvent를 발행하고 조용히 반환한다(crash 금지, Python except 대응).
func publishOne(
	m Model,
	rb *audio.RingBuffer,
	out *rt.Queue[msg.SedScore],
	pcm []float32,
	windowStart, windowEnd, newest float64,
	channels, sr int,
	p Params,
) {
	defer func() {
		if r := recover(); r != nil {
			emitThreadDied(p, windowEnd, fmt.Sprintf("panic: %v", r))
		}
	}()

	scores, err := m.Predict(pcm, sr)
	if err != nil {
		emitThreadDied(p, windowEnd, err.Error())
		return
	}

	msgTs := scoreTs(windowStart, windowEnd, p.ScoreTimestamp)
	lag := newest - msgTs
	if lag < 0 {
		lag = 0
	}
	levels := audio.ComputeLevels(pcm, channels)

	sc := msg.NewSedScore(msgTs, msg.SedScore{
		WindowStartTs: windowStart,
		WindowEndTs:   windowEnd,
		Peak:          levels.Peak,
		Rms:           levels.Rms,
		PeakDbfs:      levels.PeakDbfs,
		RmsDbfs:       levels.RmsDbfs,
		ClassScores:   scores,
		LagS:          lag,
	})
	out.PutNowait(sc, msgTs, p.ThreadName)
	if p.OnScore != nil {
		p.OnScore(sc)
	}
}

func emitThreadDied(p Params, streamTs float64, errText string) {
	if p.OnSystemEvent == nil {
		return
	}
	p.OnSystemEvent(rt.SystemEvent{
		Kind:       rt.ThreadDied,
		StreamTs:   streamTs,
		Detail:     map[string]any{"error": errText, "where": "sed_thread"},
		ThreadName: p.ThreadName,
	})
}

// sleepOrDone은 d만큼 자되 ctx 취소 시 즉시 true를 반환한다(graceful 폴링).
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
