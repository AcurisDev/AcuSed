package normalize

import (
	"math"
	"testing"
)

type capture struct{ last []float32 }

func (c *capture) Predict(pcm []float32, sr int) (map[string]float64, error) {
	c.last = append(c.last[:0], pcm...)
	return map[string]float64{"x": 1}, nil
}

func tone(n int, amp float64) []float32 {
	x := make([]float32, n)
	for i := range x {
		x[i] = float32(amp * math.Sin(2*math.Pi*1000*float64(i)/16000))
	}
	return x
}

func rmsDB(x []float32) float64 {
	var e float64
	for _, v := range x {
		e += float64(v) * float64(v)
	}
	return 10 * math.Log10(e/float64(len(x))+1e-12)
}

// 조용할 때(바닥과 비슷)는 그대로, 바닥보다 크게 튄 소리는 목표 RMS(-20dB)로 키운다. 입력은 바꾸지 않는다.
func TestGatedNormalization(t *testing.T) {
	c := &capture{}
	m := WrapModel(c, Config{})
	quiet := tone(15360, 0.003) // 약 -53dBFS — 바닥
	for i := 0; i < 20; i++ {
		_, _ = m.Predict(quiet, 16000)
	}
	if m.LastGainDB != 0 || math.Abs(rmsDB(c.last)-rmsDB(quiet)) > 1e-6 {
		t.Fatalf("quiet window amplified: gain %.1f", m.LastGainDB)
	}
	soft := tone(15360, 0.02) // 약 -37dBFS — 바닥보다 16dB 큼
	orig := append([]float32(nil), soft...)
	_, _ = m.Predict(soft, 16000)
	if m.LastGainDB < 15 || math.Abs(rmsDB(c.last)-(-20)) > 0.5 {
		t.Fatalf("soft event: gain %.1f, fed rms %.1f, want ~17dB up to -20dBFS", m.LastGainDB, rmsDB(c.last))
	}
	for i := range soft {
		if soft[i] != orig[i] {
			t.Fatal("input slice modified")
		}
	}
}

// 최대 증폭(20dB)과 피크 상한(0.9)을 넘지 않는다. 이미 큰 소리는 키우지 않는다.
func TestGainCapsAndLoudUntouched(t *testing.T) {
	c := &capture{}
	m := WrapModel(c, Config{})
	for i := 0; i < 20; i++ {
		_, _ = m.Predict(tone(15360, 0.0003), 16000) // 약 -73dB 바닥
	}
	_, _ = m.Predict(tone(15360, 0.002), 16000) // 약 -57dB: 목표까지 37dB 필요 → 20dB 상한
	if math.Abs(m.LastGainDB-20) > 1e-9 {
		t.Fatalf("gain = %.2f, want capped 20", m.LastGainDB)
	}
	spiky := tone(15360, 0.02)
	spiky[100] = 0.5 // 피크 0.5 → 0.9까지 5.1dB만 허용
	_, _ = m.Predict(spiky, 16000)
	if m.LastGainDB > 5.11 {
		t.Fatalf("gain = %.2f, want peak-limited ≤5.1", m.LastGainDB)
	}
	_, _ = m.Predict(tone(15360, 0.3), 16000) // 이미 -13dB(목표보다 큼)
	if m.LastGainDB != 0 {
		t.Fatalf("loud window gain = %.2f, want 0", m.LastGainDB)
	}
}
