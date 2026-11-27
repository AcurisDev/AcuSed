package siren

import (
	"math"
	"math/rand"
	"testing"
)

const sr = 16000

// synth는 순간 주파수 열(Hz, 0이면 무음)로 배음 7개짜리 톤을 만든다(실제 사이렌 스피커처럼 배음이 많다).
func synth(seconds float64, freq func(t float64) float64) []float32 {
	n := int(seconds * sr)
	out := make([]float32, n)
	ph := 0.0
	for i := 0; i < n; i++ {
		f := freq(float64(i) / sr)
		if f <= 0 {
			continue
		}
		ph += 2 * math.Pi * f / sr
		v := 0.0
		for k := 1; k <= 7; k++ {
			v += math.Sin(float64(k)*ph) / float64(k)
		}
		out[i] = float32(0.2 * v)
	}
	return out
}

// run은 SED와 같은 0.48초 hop으로 밀어 넣으며, 처음 창(4초)이 찬 뒤의 점수만 모은다.
func run(x []float32) []Result {
	d := New(DefaultConfig())
	const hop = 7680
	var out []Result
	for off := 0; off+hop <= len(x); off += hop {
		d.Push(x[off : off+hop])
		if float64(off+hop)/sr >= 4.0 {
			out = append(out, d.Score())
		}
	}
	return out
}

func minScore(rs []Result) float64 {
	m := 1.0
	for _, r := range rs {
		m = math.Min(m, r.Score)
	}
	return m
}

func maxScore(rs []Result) float64 {
	m := 0.0
	for _, r := range rs {
		m = math.Max(m, r.Score)
	}
	return m
}

func TestSirenPatternsFire(t *testing.T) {
	cases := []struct {
		name string
		f    func(t float64) float64
		pick func(Result) float64
	}{
		{"wail 600~1400Hz 4s", func(t float64) float64 { return 1000 - 400*math.Cos(2*math.Pi*t/4) }, func(r Result) float64 { return r.Sweep }},
		{"yelp 0.33s", func(t float64) float64 { return 1000 - 400*math.Cos(2*math.Pi*t/0.33) }, func(r Result) float64 { return r.Periodic }},
		{"hi-lo 2080/1560Hz", func(t float64) float64 {
			if int(t/0.5)%2 == 0 {
				return 2080
			}
			return 1560
		}, func(r Result) float64 { return r.Periodic }},
		{"pulsed 1kHz beep", func(t float64) float64 {
			if math.Mod(t, 0.5) < 0.3 {
				return 1028
			}
			return 0
		}, func(r Result) float64 { return r.Steady }},
		{"sustained 565Hz", func(float64) float64 { return 565 }, func(r Result) float64 { return r.Steady }},
	}
	for _, c := range cases {
		rs := run(synth(12, c.f))
		if got := minScore(rs); got < 0.28 {
			t.Errorf("%s: min score %.2f after warm-up, want >= 0.28 (siren onset)", c.name, got)
		}
		if p := c.pick(rs[len(rs)-1]); p < 0.28 {
			t.Errorf("%s: expected pattern score %.2f, want >= 0.28", c.name, p)
		}
	}
}

func TestNonSirenStaysQuiet(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	// 음계 멜로디: 0.25초마다 다른 음(점프) — 미끄러짐도, 주기도, 긴 음도 아니다.
	scale := []float64{523, 587, 659, 698, 784, 880, 988, 1047}
	notes := make([]float64, 64)
	for i := range notes {
		notes[i] = scale[rng.Intn(len(scale))]
	}
	melody := synth(12, func(t float64) float64 { return notes[int(t/0.25)%len(notes)] })
	noise := make([]float32, 12*sr)
	for i := range noise {
		noise[i] = float32(0.2 * rng.NormFloat64())
	}
	// 짧은 외마디 미끄러짐(비명류 1초) 뒤 정적.
	shout := synth(12, func(t float64) float64 {
		if math.Mod(t, 6) < 1 {
			return 700 + 300*math.Mod(t, 6)
		}
		return 0
	})
	silence := make([]float32, 12*sr)
	for name, x := range map[string][]float32{"melody": melody, "white noise": noise, "short shout": shout, "silence": silence} {
		if got := maxScore(run(x)); got >= 0.28 {
			t.Errorf("%s: max score %.2f, want < 0.28", name, got)
		}
	}
}

// 옥타브 튐(배음을 기본음으로 잡은 프레임)이 섞여도 wail의 미끄러짐이 끊기지 않는다.
func TestOctaveGlitchesDoNotBreakSweep(t *testing.T) {
	d := New(DefaultConfig())
	for i := 0; i < d.filledCap(); i++ {
		semi := 60 + 8*float64(i)/float64(d.filledCap())
		if i%7 == 3 {
			semi += 12
		}
		d.ring[d.head] = obs{ok: true, semi: semi, tonality: 0.9}
		d.head = (d.head + 1) % len(d.ring)
		d.filled++
	}
	if r := d.Score(); r.Sweep < 0.9 {
		t.Fatalf("sweep with octave glitches = %.2f, want >= 0.9", r.Sweep)
	}
}

func TestPushChunkingIsDeterministic(t *testing.T) {
	x := synth(6, func(t float64) float64 { return 1000 - 400*math.Cos(2*math.Pi*t/4) })
	a, b := New(DefaultConfig()), New(DefaultConfig())
	a.Push(x)
	for off := 0; off < len(x); off += 333 {
		end := off + 333
		if end > len(x) {
			end = len(x)
		}
		b.Push(x[off:end])
	}
	if ra, rb := a.Score(), b.Score(); ra != rb {
		t.Fatalf("chunking changed result: %+v vs %+v", ra, rb)
	}
}

func (d *Detector) filledCap() int { return len(d.ring) }

// BenchmarkHop은 SED hop 1회(0.48초 오디오 Push + Score)의 비용이다.
func BenchmarkHop(b *testing.B) {
	x := synth(8, func(t float64) float64 { return 1000 - 400*math.Cos(2*math.Pi*t/4) })
	d := New(DefaultConfig())
	d.Push(x[:4*sr])
	const hop = 7680
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		off := 4*sr + (i%8)*hop/2
		d.Push(x[off : off+hop])
		_ = d.Score()
	}
}
