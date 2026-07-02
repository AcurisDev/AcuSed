package logmel

import (
	"math"
	"testing"
)

func TestNewAndConstants(t *testing.T) {
	f, err := New(BackendFFT)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.window) != FrameLength || len(f.mel) != RFFTBins*MelBins {
		t.Fatalf("asset sizes: window=%d mel=%d", len(f.window), len(f.mel))
	}
	// periodic Hann: window[0]==0, window[200]==1.
	if f.window[0] != 0 {
		t.Fatalf("window[0]=%v, want 0", f.window[0])
	}
	if math.Abs(float64(f.window[200])-1.0) > 1e-6 {
		t.Fatalf("window[200]=%v, want 1", f.window[200])
	}
	// matmul backend는 rfft 없이 에러.
	if _, err := New(BackendMatmul); err == nil {
		t.Fatal("matmul without rfft should error")
	}
}

func TestComputeShapeAndPad(t *testing.T) {
	f, _ := New(BackendFFT)
	// 짧은 입력(pad) / 정확 / 긴 입력(trim) 모두 (96,64) 산출.
	for _, n := range []int{4000, PatchSamples, 20000} {
		pcm := make([]float32, n)
		for i := range pcm {
			pcm[i] = float32(0.1 * math.Sin(float64(i)*0.01))
		}
		out := f.Compute(pcm, 1)
		if len(out) != NumFrames*MelBins {
			t.Fatalf("n=%d: out len %d, want %d", n, len(out), NumFrames*MelBins)
		}
	}
	// 무음(0) → 모든 값이 log(0+eps)=ln(1e-3)≈-6.907755.
	silent := make([]float32, PatchSamples)
	out := f.Compute(silent, 1)
	want := float32(math.Log(LogEpsilon))
	for i, v := range out {
		if math.Abs(float64(v-want)) > 1e-4 {
			t.Fatalf("silence out[%d]=%v, want %v (ln 1e-3)", i, v, want)
		}
	}
}

// 다채널 downmix: 스테레오(L,R) 평균이 mono와 동일 결과.
func TestComputeDownmix(t *testing.T) {
	f, _ := New(BackendFFT)
	n := PatchSamples
	mono := make([]float32, n)
	stereo := make([]float32, n*2)
	for i := 0; i < n; i++ {
		v := float32(0.2 * math.Sin(float64(i)*0.02))
		mono[i] = v
		stereo[i*2] = v * 0.5   // L
		stereo[i*2+1] = v * 1.5 // R → 평균 v
	}
	om := f.Compute(mono, 1)
	os := f.Compute(stereo, 2)
	if d := maxAbsDiff(om, os); d > 1e-4 {
		t.Fatalf("downmix mismatch max|Δ|=%.3e", d)
	}
}
