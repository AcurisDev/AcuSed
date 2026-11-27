package eval

import (
	"math"
	"sort"
	"sync"

	"github.com/acurisdev/acused/internal/audio"
	"github.com/acurisdev/acused/internal/sed"
)

// ScoreCollector는 클래스별 raw 점수 분포를 모은다(Review_Improve P6 흡수).
//
// ★ **`yamnet_scores` 이벤트를 쓰면 안 된다** — 그 메시지는 매 프레임 **상위 8개**만 담는다.
// 그러면 top-8에 한 번도 못 드는 저점수 클래스의 통계가 통째로 사라지는데, P6가 문제 삼는
// 대상이 정확히 그 클래스들("0.3을 못 넘는 클래스 존재")이다. 전체 class_scores는 `sed_score`
// 메시지에만 있고, 그건 OnEvent로 흐르지 않는다(detect가 큐로 직접 소비).
//
// 그래서 **모델을 감싼다**: `sed.Model`은 `Predict` 하나뿐인 인터페이스라 데코레이터로
// 전체 class_scores를 그대로 관측할 수 있다. 파이프라인·app.Options·detect 코어를 일절
// 건드리지 않으면서(오프라인 소비자 원칙) 손실 없는 표본을 얻는 유일한 경로다.
type ScoreCollector struct {
	mu      sync.Mutex
	samples map[string][]float64
	frames  int
}

// NewScoreCollector는 빈 수집기를 만든다.
func NewScoreCollector() *ScoreCollector {
	return &ScoreCollector{samples: map[string][]float64{}}
}

// Add는 한 윈도우의 전체 class_scores를 기록한다.
func (c *ScoreCollector) Add(scores map[string]float64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.frames++
	for label, v := range scores {
		c.samples[label] = append(c.samples[label], v)
	}
}

// Frames는 수집한 윈도우 수다.
func (c *ScoreCollector) Frames() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.frames
}

// ClassStats는 한 클래스의 점수 분포 요약이다.
type ClassStats struct {
	Label string  `json:"label"`
	Count int     `json:"count"`
	Min   float64 `json:"min"`
	Mean  float64 `json:"mean"`
	P50   float64 `json:"p50"`
	P90   float64 `json:"p90"`
	P95   float64 `json:"p95"`
	P99   float64 `json:"p99"`
	Max   float64 `json:"max"`
	// OverThresholdFrac은 참고 임계값(기본 0.3)을 넘은 표본 비율이다.
	OverThresholdFrac float64 `json:"over_threshold_frac"`
}

// Percentile은 정렬된 표본의 백분위(선형 보간, numpy 기본과 동일한 방식)를 반환한다.
func Percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	if len(sorted) == 1 {
		return sorted[0]
	}
	if p <= 0 {
		return sorted[0]
	}
	if p >= 100 {
		return sorted[len(sorted)-1]
	}
	idx := (p / 100) * float64(len(sorted)-1)
	lo := int(math.Floor(idx))
	hi := int(math.Ceil(idx))
	if lo == hi {
		return sorted[lo]
	}
	frac := idx - float64(lo)
	return sorted[lo]*(1-frac) + sorted[hi]*frac
}

// Stats는 클래스별 통계를 **최대 점수 내림차순**으로 반환한다.
// threshold는 OverThresholdFrac 계산에 쓰인다(0이면 0.3).
func (c *ScoreCollector) Stats(threshold float64) []ClassStats {
	c.mu.Lock()
	defer c.mu.Unlock()
	if threshold <= 0 {
		threshold = 0.3
	}
	out := make([]ClassStats, 0, len(c.samples))
	for label, vals := range c.samples {
		s := append([]float64(nil), vals...)
		sort.Float64s(s)
		var sum float64
		over := 0
		for _, v := range s {
			sum += v
			if v > threshold {
				over++
			}
		}
		out = append(out, ClassStats{
			Label: label, Count: len(s),
			Min: s[0], Max: s[len(s)-1], Mean: sum / float64(len(s)),
			P50: Percentile(s, 50), P90: Percentile(s, 90),
			P95: Percentile(s, 95), P99: Percentile(s, 99),
			OverThresholdFrac: float64(over) / float64(len(s)),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Max != out[j].Max {
			return out[i].Max > out[j].Max
		}
		return out[i].Label < out[j].Label
	})
	return out
}

// RecordingModel은 sed.Model을 감싸 전체 class_scores를 수집기로 흘린다.
// Predict 결과는 **그대로 통과**시킨다 — 파이프라인 동작·parity 불변.
type RecordingModel struct {
	Inner     sed.Model
	Collector *ScoreCollector
	// Levels는 윈도우별 rms_dbfs를 모은다(nil 허용, 017/GD-073).
	//
	// **왜 여기서 재는가**: `rms_dbfs`는 `msg.SedScore`에 있지만 그 큐는 detect만 소비하고
	// event_output(OnEvent sink)으로는 흐르지 않는다. 반면 모델 데코레이터는 detect가 보는
	// 것과 **같은 윈도우 pcm**을 그대로 받으므로, 파이프라인을 건드리지 않고 레벨을 관측할 수 있다.
	// detect의 level_gate(min_rms_db_for_onset 등)와 대조하려면 이 값이 필요하다.
	Levels *LevelCollector
}

// Predict는 내부 모델에 위임하고 결과를 기록한다.
func (m RecordingModel) Predict(pcm []float32, sampleRate int) (map[string]float64, error) {
	if m.Levels != nil {
		// 엔진 경계에서 pcm은 이미 mono다(GD-005) → channels=1.
		m.Levels.Add(audio.ComputeLevels(pcm, 1).RmsDbfs)
	}
	scores, err := m.Inner.Predict(pcm, sampleRate)
	if err != nil {
		return scores, err
	}
	if m.Collector != nil {
		m.Collector.Add(scores)
	}
	return scores, nil
}

// LevelCollector는 윈도우별 rms_dbfs를 모아 백분위를 낸다(017).
type LevelCollector struct {
	values []float64
}

// Add는 한 윈도우의 rms_dbfs를 기록한다.
func (c *LevelCollector) Add(rmsDbfs float64) { c.values = append(c.values, rmsDbfs) }

// Frames는 수집한 윈도우 수다.
func (c *LevelCollector) Frames() int { return len(c.values) }

// Stats는 rms_dbfs의 (p05, p50, p95, max)를 반환한다. 비었으면 전부 0.
func (c *LevelCollector) Stats() (p05, p50, p95, max float64) {
	if len(c.values) == 0 {
		return 0, 0, 0, 0
	}
	sorted := append([]float64(nil), c.values...)
	sort.Float64s(sorted)
	return Percentile(sorted, 5), Percentile(sorted, 50), Percentile(sorted, 95), sorted[len(sorted)-1]
}
