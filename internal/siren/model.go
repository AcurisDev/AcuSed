package siren

import (
	"io"
	"sync"

	"github.com/acurisdev/acused/internal/sed"
)

// Label은 class_scores에 주입하는 합성 클래스 이름이다(__scream_head__·__loud_unknown__과 같은 관례).
// 운영 YAML의 siren 카테고리에 이 라벨이 있다(--siren-dsp가 없으면 점수가 오지 않아 IDLE 그대로).
const Label = "__siren_dsp__"

// Model은 SED 모델을 감싸 매 창마다 검출기 점수를 Label로 더한다. 모델 점수는 바꾸지 않는다.
// SED 루프는 0.96초 창을 0.48초 hop으로 넘기므로, 첫 창은 통째로, 이후엔 새로 들어온 뒤쪽 hop만 검출기에 민다
// (resync로 창이 건너뛰면 그 순간만 궤적이 이어 붙는다 — 4초 창이라 곧 회복).
type Model struct {
	inner   sed.Model
	hop     int
	mu      sync.Mutex
	det     *Detector
	started bool
}

// WrapModel은 inner를 감싼다. hopSamples는 SED hop(16k에서 7680).
func WrapModel(inner sed.Model, cfg Config, hopSamples int) *Model {
	return &Model{inner: inner, hop: hopSamples, det: New(cfg)}
}

// Predict는 inner 결과에 Label 점수를 더한 새 맵을 돌려준다.
func (m *Model) Predict(pcm []float32, sampleRate int) (map[string]float64, error) {
	scores, err := m.inner.Predict(pcm, sampleRate)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	switch {
	case !m.started || len(pcm) <= m.hop:
		m.det.Push(pcm)
		m.started = true
	default:
		m.det.Push(pcm[len(pcm)-m.hop:])
	}
	r := m.det.Score()
	m.mu.Unlock()

	out := make(map[string]float64, len(scores)+1)
	for k, v := range scores {
		out[k] = v
	}
	out[Label] = r.Score
	return out, nil
}

// Close는 inner가 Closer면 닫는다(ONNX 세션 정리, GD-074 — 감싸도 종료 abort가 다시 생기지 않게).
func (m *Model) Close() error {
	if c, ok := m.inner.(io.Closer); ok {
		return c.Close()
	}
	return nil
}
