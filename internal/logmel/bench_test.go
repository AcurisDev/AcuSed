package logmel

import (
	"math"
	"testing"
)

func benchSignal(n int) []float32 {
	x := make([]float32, n)
	for i := range x {
		x[i] = float32(0.3 * math.Sin(2*math.Pi*440.0*float64(i)/16000.0))
	}
	return x
}

// per-window full compute(fft). RTF ≈ 지연 / hop(0.48s).
func BenchmarkComputeFFT(b *testing.B) {
	f, _ := New(BackendFFT)
	win := benchSignal(15360)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = f.Compute(win, 1)
	}
}

// 스트리밍 fast-path(정렬 hop) — head 재사용으로 tail만 재계산.
func BenchmarkStreamerFFT(b *testing.B) {
	f, _ := New(BackendFFT)
	st := f.NewStreamer(0.48)
	window, hop := 15360, 7680
	sig := benchSignal(window + hop*(b.N+2))
	b.ReportAllocs()
	b.ResetTimer()
	start := 0
	for i := 0; i < b.N; i++ {
		if start+window > len(sig) {
			start = 0
		}
		_ = st.Compute(sig[start:start+window], 1)
		start += hop
	}
}
