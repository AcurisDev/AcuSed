package composite

import (
	"io"
	"sync"

	"github.com/acuris/pytogo/internal/sed"
)

// Model은 SED 모델을 감싸 매 창마다 복합 사건 점수를 각 사건의 Label로 더한다. 모델 점수는 바꾸지 않는다.
// 모델이 낸 521개 점수 전체를 보므로(화면의 상위 8개가 아니라) 낮은 순위 성분도 놓치지 않는다.
type Model struct {
	inner    sed.Model
	mu       sync.Mutex
	trackers []*Tracker
	labels   []string
}

// WrapModel은 inner를 감싼다. hopSeconds는 SED hop(0.48).
func WrapModel(inner sed.Model, events []EventSpec, hopSeconds float64) *Model {
	m := &Model{inner: inner}
	for _, e := range events {
		m.trackers = append(m.trackers, NewTracker(e, hopSeconds))
		m.labels = append(m.labels, e.Label)
	}
	return m
}

// Predict는 inner 결과에 사건 점수를 더한 새 맵을 돌려준다.
func (m *Model) Predict(pcm []float32, sampleRate int) (map[string]float64, error) {
	scores, err := m.inner.Predict(pcm, sampleRate)
	if err != nil {
		return nil, err
	}
	out := make(map[string]float64, len(scores)+len(m.trackers))
	for k, v := range scores {
		out[k] = v
	}
	m.mu.Lock()
	for i, t := range m.trackers {
		out[m.labels[i]] = t.Observe(scores).Score
	}
	m.mu.Unlock()
	return out, nil
}

// Close는 inner가 Closer면 닫는다(ONNX 세션 정리, GD-074).
func (m *Model) Close() error {
	if c, ok := m.inner.(io.Closer); ok {
		return c.Close()
	}
	return nil
}
