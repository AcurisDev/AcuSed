package audio

import "math"

// Resampler는 유리수 비율(L/M) 폴리페이즈 FIR 리샘플러다(순수 Go, 안티앨리어싱).
// 캡처 경계에서 디바이스 rate → 16000으로 변환(§C9, GD-019). 안티앨리어싱은 SED 정확도에 직결.
// Kaiser windowed-sinc 저역통과를 폴리페이즈 분해해 스트리밍(블록 간 history 유지)으로 처리한다.
type Resampler struct {
	l, m  int         // 업샘플 L / 다운샘플 M (gcd 약분)
	p     int         // phase당 탭 수
	poly  [][]float32 // [L][P]: poly[phase][k] = h[phase + k*L]
	hist  []float32   // 최근 P 입력(절대 인덱스 % P 링)
	inN   int64       // 소비한 입력 샘플 수
	outN  int64       // 산출한 출력 샘플 수
	ident bool        // inRate==outRate → 통과
}

func gcdInt(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	if a < 0 {
		return -a
	}
	return a
}

// NewResampler는 inRate→outRate 리샘플러를 만든다. tapsPerPhase는 phase당 탭 수(품질),
// beta는 Kaiser 파라미터(스톱밴드 감쇠; 8.6≈-80dB). inRate==outRate면 통과.
func NewResampler(inRate, outRate, tapsPerPhase int, beta float64) *Resampler {
	if inRate == outRate {
		return &Resampler{l: 1, m: 1, p: 1, ident: true}
	}
	g := gcdInt(inRate, outRate)
	l := outRate / g
	m := inRate / g
	if tapsPerPhase < 1 {
		tapsPerPhase = DefaultResampleTaps
	}
	poly := designPolyphase(l, m, tapsPerPhase, beta)
	return &Resampler{
		l: l, m: m, p: tapsPerPhase, poly: poly,
		hist: make([]float32, tapsPerPhase),
	}
}

// designPolyphase는 Kaiser windowed-sinc 저역통과(DC gain L)를 폴리페이즈로 분해한다.
func designPolyphase(l, m, p int, beta float64) [][]float32 {
	maxLM := l
	if m > maxLM {
		maxLM = m
	}
	fc := 0.5 / float64(maxLM) // 정규화 컷오프(업샘플 rate, Nyquist=0.5)
	n := p * l                 // 프로토타입 길이 Lh
	h := make([]float64, n)
	center := float64(n-1) / 2.0
	i0b := besselI0(beta)
	var sum float64
	for i := 0; i < n; i++ {
		x := float64(i) - center
		// 이상적 LPF 임펄스 2*fc*sinc(2*fc*x)
		s := 2.0 * fc * sinc(2.0*fc*x)
		// Kaiser window
		r := 2.0*float64(i)/float64(n-1) - 1.0
		w := besselI0(beta*math.Sqrt(math.Max(0, 1-r*r))) / i0b
		h[i] = s * w
		sum += h[i]
	}
	// DC gain을 L로 정규화(업샘플 삽입 zero 보상).
	scale := float64(l) / sum
	poly := make([][]float32, l)
	for phase := 0; phase < l; phase++ {
		row := make([]float32, p)
		for k := 0; k < p; k++ {
			idx := phase + k*l
			if idx < n {
				row[k] = float32(h[idx] * scale)
			}
		}
		poly[phase] = row
	}
	return poly
}

func sinc(x float64) float64 {
	if x == 0 {
		return 1.0
	}
	px := math.Pi * x
	return math.Sin(px) / px
}

// besselI0는 수정 베셀 I0(급수).
func besselI0(x float64) float64 {
	sum := 1.0
	term := 1.0
	half := x / 2.0
	for k := 1; k < 64; k++ {
		term *= (half / float64(k))
		t2 := term * term
		sum += t2
		if t2 < 1e-16*sum {
			break
		}
	}
	return sum
}

// Process는 입력 블록을 리샘플해 dst에 append한 슬라이스를 반환한다(스트리밍, history 유지).
func (r *Resampler) Process(in []float32, dst []float32) []float32 {
	if r.ident {
		return append(dst, in...)
	}
	l64 := int64(r.l)
	m64 := int64(r.m)
	pp := int64(r.p)
	for _, x := range in {
		r.hist[int(r.inN%pp)] = x
		r.inN++
		for {
			q := (r.outN * m64) / l64
			if q > r.inN-1 {
				break
			}
			phase := int((r.outN * m64) % l64)
			row := r.poly[phase]
			var acc float32
			for k := 0; k < r.p; k++ {
				idx := q - int64(k)
				if idx < 0 {
					break // 시작부 zero-pad(그 이후 k는 더 과거라 전부 0)
				}
				if idx >= r.inN-pp { // 링에 있는 최근 P개
					acc += r.hist[int(idx%pp)] * row[k]
				}
			}
			dst = append(dst, acc)
			r.outN++
		}
	}
	return dst
}

// Ratio는 출력/입력 샘플 비율(outRate/inRate)이다.
func (r *Resampler) Ratio() float64 { return float64(r.l) / float64(r.m) }
