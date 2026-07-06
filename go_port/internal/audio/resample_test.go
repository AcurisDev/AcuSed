package audio

import (
	"math"
	"testing"
)

func sineAt(rate int, freq, amp float64, n int) []float32 {
	out := make([]float32, n)
	for i := range out {
		out[i] = float32(amp * math.Sin(2*math.Pi*freq*float64(i)/float64(rate)))
	}
	return out
}

// steady-state RMS(시작 전이 skip).
func rmsTail(x []float32, skip int) float64 {
	if skip >= len(x) {
		return 0
	}
	var s float64
	n := 0
	for i := skip; i < len(x); i++ {
		s += float64(x[i]) * float64(x[i])
		n++
	}
	if n == 0 {
		return 0
	}
	return math.Sqrt(s / float64(n))
}

func TestResamplerRatioAndLength(t *testing.T) {
	cases := []struct{ in, out int }{{48000, 16000}, {44100, 16000}, {16000, 16000}, {8000, 16000}}
	for _, c := range cases {
		r := NewResampler(c.in, c.out, 32, 8.6)
		in := sineAt(c.in, 1000, 0.5, c.in) // 1초
		got := r.Process(in, nil)
		want := int(float64(len(in)) * float64(c.out) / float64(c.in))
		if d := math.Abs(float64(len(got) - want)); d > 2 {
			t.Fatalf("%d→%d: out len %d, want ~%d", c.in, c.out, len(got), want)
		}
	}
}

// DC gain: 상수 입력 → 상수 출력(≈ 같은 값), 시작 전이 후.
func TestResamplerDCGain(t *testing.T) {
	r := NewResampler(48000, 16000, 32, 8.6)
	in := make([]float32, 48000)
	for i := range in {
		in[i] = 0.7
	}
	got := r.Process(in, nil)
	// 중앙부 평균 ≈ 0.7.
	mid := got[len(got)/3 : 2*len(got)/3]
	var s float64
	for _, v := range mid {
		s += float64(v)
	}
	avg := s / float64(len(mid))
	if math.Abs(avg-0.7) > 1e-3 {
		t.Fatalf("DC out avg = %.5f, want 0.7", avg)
	}
}

// 통과대역(1kHz@48k) 진폭 보존 + 안티앨리어싱(14kHz@48k, >8k Nyquist → 강한 감쇠).
func TestResamplerPassbandAndAntialias(t *testing.T) {
	const rate, n = 48000, 48000
	// 통과대역.
	pb := NewResampler(rate, 16000, 32, 8.6)
	pbOut := pb.Process(sineAt(rate, 1000, 0.5, n), nil)
	pbRms := rmsTail(pbOut, 100)
	wantRms := 0.5 / math.Sqrt2
	if math.Abs(pbRms-wantRms)/wantRms > 0.05 { // 5% 이내
		t.Fatalf("passband RMS = %.4f, want ~%.4f (±5%%)", pbRms, wantRms)
	}
	// 안티앨리어싱: 14kHz는 16k Nyquist(8k) 위 → 크게 감쇠돼야 alias 유입 방지.
	aa := NewResampler(rate, 16000, 32, 8.6)
	aaOut := aa.Process(sineAt(rate, 14000, 0.5, n), nil)
	aaRms := rmsTail(aaOut, 100)
	atten := 20 * math.Log10(wantRms/(aaRms+1e-12))
	t.Logf("passband RMS %.4f, alias(14k) RMS %.5f, 감쇠 %.1f dB", pbRms, aaRms, atten)
	if atten < 20 { // 최소 20dB 감쇠
		t.Fatalf("anti-alias attenuation %.1f dB < 20 dB", atten)
	}
}

// 스트리밍(블록별) == 단발(한 번에).
func TestResamplerStreamingEqualsSingle(t *testing.T) {
	in := sineAt(44100, 1234, 0.4, 44100)
	single := NewResampler(44100, 16000, 32, 8.6).Process(in, nil)

	stream := NewResampler(44100, 16000, 32, 8.6)
	var got []float32
	for off := 0; off < len(in); off += 512 {
		end := off + 512
		if end > len(in) {
			end = len(in)
		}
		got = stream.Process(in[off:end], got)
	}
	if len(got) != len(single) {
		t.Fatalf("stream len %d != single %d", len(got), len(single))
	}
	for i := range got {
		if got[i] != single[i] {
			t.Fatalf("stream != single at %d: %v vs %v", i, got[i], single[i])
		}
	}
}

func TestResamplerIdentity(t *testing.T) {
	r := NewResampler(16000, 16000, 32, 8.6)
	in := sineAt(16000, 440, 0.3, 1000)
	got := r.Process(in, nil)
	if len(got) != len(in) {
		t.Fatalf("identity len %d != %d", len(got), len(in))
	}
	for i := range in {
		if got[i] != in[i] {
			t.Fatalf("identity changed sample %d", i)
		}
	}
}
