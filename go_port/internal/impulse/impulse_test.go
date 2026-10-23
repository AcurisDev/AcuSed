package impulse

import (
	"math"
	"math/rand"
	"testing"
)

// burst는 무음(약한 잡음) 위에 at초마다 순간음 하나를 놓는다. attackMs 동안 선형으로 치솟고 decayMs로 감쇠.
// bright면 넓은 대역 잡음(총성처럼 고음 많음), 아니면 저역 사인(문 쿵처럼 낮은 음).
func burst(seconds float64, at []float64, attackMs, decayMs float64, bright bool, amp float64) []float32 {
	rng := rand.New(rand.NewSource(3))
	x := make([]float32, int(seconds*sr))
	for i := range x {
		x[i] = float32(0.001 * rng.NormFloat64())
	}
	for _, t0 := range at {
		s0 := int(t0 * sr)
		for i := 0; i < int(0.3*sr) && s0+i < len(x); i++ {
			tm := float64(i) / sr * 1000
			env := math.Exp(-(tm - attackMs) / decayMs)
			if tm < attackMs {
				env = tm / attackMs
			}
			var v float64
			if bright {
				v = rng.NormFloat64()
			} else {
				v = math.Sin(2 * math.Pi * 120 * float64(i) / sr)
			}
			x[s0+i] += float32(amp * env * v)
		}
	}
	return x
}

func impulses(x []float32) []Impulse {
	d := New(Config{})
	seen := map[float64]bool{}
	var out []Impulse
	for off := 0; off+7680 <= len(x); off += 7680 {
		d.Push(x[off : off+7680])
		for _, im := range d.Recent() {
			if !seen[im.T] {
				seen[im.T] = true
				out = append(out, im)
			}
		}
	}
	return out
}

// 총성 모양(0.2ms 상승·넓은 대역·큰 크레스트)은 높게, 같은 크기의 저역 쿵(15ms 상승·120Hz)은 낮게.
func TestGunLikeVsThump(t *testing.T) {
	at := []float64{1.0, 2.0, 3.0, 4.0}
	gun := impulses(burst(5, at, 0.2, 25, true, 0.3))
	thump := impulses(burst(5, at, 15, 60, false, 0.3))
	if len(gun) != len(at) {
		t.Fatalf("gun impulses = %d, want %d", len(gun), len(at))
	}
	for _, im := range gun {
		if im.Score < 0.7 || im.RiseMs > 1.5 || im.Centroid < 1600 {
			t.Fatalf("gun-like impulse scored low: %+v", im)
		}
		if math.Abs(im.T-math.Round(im.T)) > 0.01 {
			t.Fatalf("impulse time %.3f not at the burst", im.T)
		}
	}
	for _, im := range thump {
		if im.Score >= 0.3 {
			t.Fatalf("thump scored high: %+v", im)
		}
	}
}

// 조용한 잡음·작은 순간음(-45dBFS 미만)은 순간음으로 세지 않는다.
func TestQuietAndNoiseIgnored(t *testing.T) {
	if n := len(impulses(burst(5, nil, 0, 0, true, 0))); n != 0 {
		t.Fatalf("noise floor produced %d impulses", n)
	}
	if n := len(impulses(burst(5, []float64{1, 2}, 0.2, 25, true, 0.003))); n != 0 {
		t.Fatalf("tiny bursts produced %d impulses", n)
	}
}

// Score는 최근 0.96초만 보고, Count는 최근 4초의 강한 순간음(연발) 수다.
func TestScoreWindowAndCount(t *testing.T) {
	x := burst(8, []float64{1.0, 1.4, 1.8}, 0.2, 25, true, 0.3)
	d := New(Config{})
	d.Push(x[:int(2.2*sr)])
	if r := d.Score(); r.Score < 0.7 || r.Count != 3 {
		t.Fatalf("right after burst: %+v, want high score and 3 shots", r)
	}
	d.Push(x[int(2.2*sr):int(4.0*sr)])
	if r := d.Score(); r.Score != 0 || r.Count != 3 {
		t.Fatalf("2s later: %+v, want score 0 (outside 0.96s) and count 3 (inside 4s)", r)
	}
	d.Push(x[int(4.0*sr):])
	if r := d.Score(); r.Count != 0 {
		t.Fatalf("6s later: %+v, want count 0", r)
	}
}

// 입력을 어떻게 잘라 넣어도 결과가 같다(결정적).
func TestChunkingDeterministic(t *testing.T) {
	x := burst(5, []float64{1.0, 2.5, 3.1}, 0.3, 30, true, 0.25)
	a, b := New(Config{}), New(Config{})
	a.Push(x)
	for off := 0; off < len(x); off += 777 {
		end := off + 777
		if end > len(x) {
			end = len(x)
		}
		b.Push(x[off:end])
	}
	ra, rb := a.Recent(), b.Recent()
	if len(ra) != len(rb) {
		t.Fatalf("chunking changed impulse count %d vs %d", len(ra), len(rb))
	}
	for i := range ra {
		if ra[i] != rb[i] {
			t.Fatalf("impulse %d differs: %+v vs %+v", i, ra[i], rb[i])
		}
	}
}
