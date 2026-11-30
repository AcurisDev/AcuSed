package audio

import (
	"math"
	"math/rand"
	"testing"
)

func sine(hz, amp float64, n int) []float32 {
	p := make([]float32, n)
	for i := range p {
		p[i] = float32(amp * math.Sin(2*math.Pi*hz*float64(i)/EngineSampleRate))
	}
	return p
}

func rmsOf(p []float32) float64 {
	var e float64
	for _, v := range p {
		e += float64(v) * float64(v)
	}
	return math.Sqrt(e / float64(len(p)))
}

func run(cfg CaptureConfig, in []float32) []float32 {
	st := newGainStage(cfg)
	if st == nil {
		return append([]float32(nil), in...)
	}
	return append([]float32(nil), st.process(in)...)
}

// 기본값(게인 1·고역통과 끔·리미터 끔)은 게인 단계를 만들지 않는다 — 예전·Python과 같은 경로.
func TestGainStageDefaultIsNil(t *testing.T) {
	for _, g := range []float64{0, 1} {
		if newGainStage(CaptureConfig{Gain: g}) != nil {
			t.Fatalf("gain %v: 기본인데 게인 단계가 생겼다", g)
		}
	}
	if newGainStage(CaptureConfig{Gain: 1, HighpassHz: 80}) == nil || newGainStage(CaptureConfig{Limiter: true}) == nil {
		t.Fatal("고역통과·리미터만 켜도 단계가 있어야 한다")
	}
}

// 2차 버터워스 80 Hz: 직류는 막고, fc에서 -3 dB, 20 Hz는 -24 dB, 음성·이벤트 대역(1 kHz)은 그대로.
func TestHighpassResponse(t *testing.T) {
	n := EngineSampleRate * 2
	tail := func(p []float32) []float32 { return p[n/2:] } // 과도 응답이 지난 뒤
	for _, c := range []struct {
		hz, lo, hi float64 // 출력/입력 dB 허용 범위
	}{
		{1000, -0.05, 0.05},
		{300, -0.1, 0.05},
		{80, -3.3, -2.7},
		{20, -26, -22},
	} {
		in := sine(c.hz, 0.1, n)
		out := run(CaptureConfig{Gain: 1, HighpassHz: 80}, in)
		db := 20 * math.Log10(rmsOf(tail(out))/rmsOf(tail(in)))
		if db < c.lo || db > c.hi {
			t.Errorf("%v Hz: %.2f dB, want [%v, %v]", c.hz, db, c.lo, c.hi)
		}
	}
	dc := make([]float32, n)
	for i := range dc {
		dc[i] = 15.0 / 32768 // CCTV 실측 직류 +15 LSB
	}
	if r := rmsOf(tail(run(CaptureConfig{Gain: 10, HighpassHz: 80}, dc))); r > 1e-6 {
		t.Fatalf("직류가 남았다: rms %g", r)
	}
}

// 리미터: 게인 10으로 넘치는 큰 소리도 -1 dBFS를 넘지 않고, 하드 클리핑과 달리 파형 모양이 유지된다.
// 작은 소리는 게인 그대로다.
func TestLimiterKeepsShape(t *testing.T) {
	n := EngineSampleRate
	in := sine(1000, 0.3, n) // ×10 = 3.0 → 하드 클리핑이면 사각파에 가깝다
	lim := run(CaptureConfig{Gain: 10, Limiter: true}, in)
	clip := run(CaptureConfig{Gain: 10}, in)
	for i, v := range lim {
		if math.Abs(float64(v)) > LimiterCeiling+1e-6 {
			t.Fatalf("sample %d = %v > ceiling", i, v)
		}
	}
	// 왜곡 = 같은 주파수 사인으로 맞춘 뒤 남는 성분(최소제곱 배율 k). 뒤쪽 절반(배율이 자리 잡은 뒤).
	distortion := func(out []float32) float64 {
		o, x := out[n/2:], in[n/2:]
		var ox, xx float64
		for i := range o {
			ox += float64(o[i]) * float64(x[i])
			xx += float64(x[i]) * float64(x[i])
		}
		k := ox / xx
		var r, s float64
		for i := range o {
			d := float64(o[i]) - k*float64(x[i])
			r += d * d
			s += float64(o[i]) * float64(o[i])
		}
		return 10 * math.Log10(r/s+1e-30)
	}
	dl, dc := distortion(lim), distortion(clip)
	if dl > -60 || dc < -20 {
		t.Fatalf("왜곡: 리미터 %.1f dB(want < -60), 하드 클리핑 %.1f dB", dl, dc)
	}

	small := sine(1000, 0.01, n) // ×10 = 0.1 → 리미터가 손대지 않는다
	out := run(CaptureConfig{Gain: 10, Limiter: true}, small)
	for i := range out {
		if d := math.Abs(float64(out[i]) - 10*float64(small[i])); d > 1e-6 {
			t.Fatalf("작은 소리 sample %d: %v vs %v", i, out[i], 10*small[i])
		}
	}
}

// 상태가 블록 사이에 이어진다 — 100 ms씩 넣어도 한 번에 넣은 것과 같다(청크 경계에 이음매가 없다).
func TestGainStageBlockInvariant(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	in := make([]float32, EngineSampleRate)
	for i := range in {
		in[i] = float32(rng.NormFloat64() * 0.05)
	}
	cfg := CaptureConfig{Gain: 10, HighpassHz: 80, Limiter: true}
	whole := run(cfg, in)
	st := newGainStage(cfg)
	var parts []float32
	for i := 0; i < len(in); i += 1600 {
		parts = append(parts, st.process(in[i:i+1600])...)
	}
	for i := range whole {
		if whole[i] != parts[i] {
			t.Fatalf("sample %d: %v vs %v", i, whole[i], parts[i])
		}
	}
}

// captureCore 경로: 고역통과·리미터가 걸려도 장치 버퍼는 건드리지 않는다.
func TestCaptureCoreGainStageLeavesInput(t *testing.T) {
	cfg := CaptureConfig{CaptureRateHz: EngineSampleRate, Channels: 1, Dtype: "float32", Gain: 10, HighpassHz: 80, Limiter: true}
	core := newCaptureCore(cfg)
	in := sine(1000, 0.3, 1600)
	keep := append([]float32(nil), in...)
	var got int
	core.feedFloat32(in, func(pcm []float32, _ float64) { got += len(pcm) })
	if got != 1600 {
		t.Fatalf("got %d samples", got)
	}
	for i := range in {
		if in[i] != keep[i] {
			t.Fatal("장치 버퍼가 바뀌었다")
		}
	}
}

// 큰 소리(총성 등) 뒤에는 배율이 돌아온다 — 0.1초 큰 소리 뒤 0.3초면 작은 소리가 다시 게인 그대로다.
func TestLimiterRecovers(t *testing.T) {
	loud := sine(200, 0.5, EngineSampleRate/10)
	quiet := sine(200, 0.01, EngineSampleRate/2)
	out := run(CaptureConfig{Gain: 10, Limiter: true}, append(loud, quiet...))
	q := out[len(loud):]
	after := EngineSampleRate * 3 / 10
	ratio := rmsOf(q[after:]) / rmsOf(quiet[after:])
	if math.Abs(ratio-10) > 0.1 {
		t.Fatalf("큰 소리 0.3초 뒤 배율 %.3f, want 10", ratio)
	}
}
