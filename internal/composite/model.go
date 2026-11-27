package composite

import (
	"io"
	"sync"

	"github.com/acurisdev/acused/internal/sed"
)

// Model은 SED 모델을 감싸 매 창마다 복합 사건 점수를 각 사건의 Label로 더한다. 모델 점수는 바꾸지 않는다.
// 모델이 낸 521개 점수 전체를 보므로(화면의 상위 8개가 아니라) 낮은 순위 성분도 놓치지 않는다.
type Model struct {
	inner    sed.Model
	mu       sync.Mutex
	trackers []*Tracker
	labels   []string
	names    []string
	supp     [][]int  // 사건 i를 억제하는 사건들의 인덱스
	recent   [][]bool // 사건별 최근 창(프레임) 성립 여부 링
	head     int
}

// WrapModel은 inner를 감싼다. hopSeconds는 SED hop(0.48).
func WrapModel(inner sed.Model, events []EventSpec, hopSeconds float64) *Model {
	m := &Model{inner: inner}
	idx := map[string]int{}
	w := 1
	for i, e := range events {
		m.trackers = append(m.trackers, NewTracker(e, hopSeconds))
		m.labels = append(m.labels, e.Label)
		m.names = append(m.names, e.Name)
		idx[e.Name] = i
		if n := int(e.WindowSeconds/hopSeconds + 0.5); n > w {
			w = n
		}
	}
	m.supp = make([][]int, len(events))
	for i, e := range events {
		for _, s := range e.SuppressedBy {
			if j, ok := idx[s]; ok {
				m.supp[i] = append(m.supp[i], j)
			}
		}
	}
	m.recent = make([][]bool, len(events))
	for i := range m.recent {
		m.recent[i] = make([]bool, w)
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
	res := make([]Result, len(m.trackers))
	for i, t := range m.trackers {
		res[i] = t.Observe(scores)
		m.recent[i][m.head] = res[i].Satisfied
	}
	for i := range m.trackers {
		r := res[i]
		if r.Satisfied && m.suppressed(i) {
			r.Score = 0.39 // 부분 증거 상한 바로 아래 — 화면에서도 숨는다
		}
		out[m.labels[i]] = r.Score
	}
	m.head = (m.head + 1) % len(m.recent[0])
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

// suppressed는 사건 i를 억제하는 사건이 최근 창 안에서 한 번이라도 성립했는지다.
func (m *Model) suppressed(i int) bool {
	for _, j := range m.supp[i] {
		for _, ok := range m.recent[j] {
			if ok {
				return true
			}
		}
	}
	return false
}
