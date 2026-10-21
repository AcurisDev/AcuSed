package siren

import (
	"math"
	"testing"
)

type fakeModel struct {
	closed bool
	calls  int
}

func (f *fakeModel) Predict(pcm []float32, sampleRate int) (map[string]float64, error) {
	f.calls++
	return map[string]float64{"Music": 0.7}, nil
}
func (f *fakeModel) Close() error { f.closed = true; return nil }

// 래퍼는 모델 점수를 그대로 두고 __siren_dsp__만 더하며, 0.48초 hop으로 넘어오는 겹친 창에서
// 새 hop만 밀어 넣어 연속 스트림과 같은 점수를 낸다. Close는 inner로 위임(ONNX 세션 정리).
func TestWrapModelAddsLabelAndMatchesStream(t *testing.T) {
	const win, hop = 15360, 7680
	x := synth(10, func(t float64) float64 { return 1000 - 400*math.Cos(2*math.Pi*t/4) })
	inner := &fakeModel{}
	m := WrapModel(inner, DefaultConfig(), hop)
	ref := New(DefaultConfig())
	ref.Push(x[:win])
	var last map[string]float64
	for end := win; end <= len(x); end += hop {
		var err error
		last, err = m.Predict(x[end-win:end], 16000)
		if err != nil {
			t.Fatal(err)
		}
		if end > win {
			ref.Push(x[end-hop : end])
		}
		if got, want := last[Label], ref.Score().Score; got != want {
			t.Fatalf("end=%d: wrapped %v != stream %v", end, got, want)
		}
	}
	if last["Music"] != 0.7 || last[Label] < 0.9 {
		t.Fatalf("scores = %v, want Music kept and siren high", last)
	}
	if err := m.Close(); err != nil || !inner.closed {
		t.Fatalf("Close not delegated: err=%v closed=%v", err, inner.closed)
	}
}
