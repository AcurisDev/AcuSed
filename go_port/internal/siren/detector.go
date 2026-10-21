// Package siren은 음높이 흐름으로 사이렌·경보음을 찾는 신호 처리 검출기다(신규 설계, 포팅 아님 — 027).
//
// 왜 필요한가: SED 모델(YAMNet 계열)은 0.96초 조각을 따로 본다. 사이렌의 정체는 음높이가 1~4초 주기로
// 오르내리거나(wail·yelp) 두 음이 번갈아 나오는(hi-lo) **시간 패턴**에 있어, 0.96초 안에서 음이 머물거나
// 좁게 오가면 "신시사이저 한 음"과 구분되지 않는다. 실측(2026-10-21 경보 녹음)에서 경보 구간의 52%를
// Music으로 봤다. 이 검출기는 최근 수 초의 음높이 궤적으로 그 패턴을 직접 잰다.
//
// 동작: 32ms 프레임마다 주 음높이(300~3000Hz)와 배음 순도(tonality)를 구해 링에 쌓고, Score가 최근
// WindowSeconds 동안의 궤적에서 세 패턴을 0~1 점수로 낸다 — 미끄러짐(sweep)·주기 반복(periodic)·긴 단음(steady).
// 결정적·순수 Go·할당 최소. 모델 점수와 섞는 일은 하지 않는다(WrapModel이 합성 클래스로 주입).
package siren

import (
	"math"
	"sort"
)

// Config는 검출기 설정이다. 0값 필드는 DefaultConfig 값으로 채운다.
type Config struct {
	SampleRateHz  int     // 16000 고정(엔진 계약)
	MinHz, MaxHz  float64 // 주 음높이 탐색 대역
	MinFrameDb    float64 // 이보다 조용한 프레임은 음높이 없음
	MinTonality   float64 // 배음 에너지 비율이 이보다 낮으면 음높이 없음(잡음·다성 음악·말소리 배제)
	WindowSeconds float64 // 패턴을 보는 시간 폭
	SteadyWeight  float64 // 긴 단음 점수의 상한(악기 지속음과 겹칠 수 있어 낮게)
}

// DefaultConfig는 2026-10-21 경보 녹음·합성 사이렌으로 잡은 시작값이다.
func DefaultConfig() Config {
	return Config{
		SampleRateHz: 16000, MinHz: 300, MaxHz: 3000,
		MinFrameDb: -50, MinTonality: 0.5,
		WindowSeconds: 4.0, SteadyWeight: 0.6,
	}
}

func (c Config) withDefaults() Config {
	d := DefaultConfig()
	if c.SampleRateHz == 0 {
		c.SampleRateHz = d.SampleRateHz
	}
	if c.MinHz == 0 {
		c.MinHz = d.MinHz
	}
	if c.MaxHz == 0 {
		c.MaxHz = d.MaxHz
	}
	if c.MinFrameDb == 0 {
		c.MinFrameDb = d.MinFrameDb
	}
	if c.MinTonality == 0 {
		c.MinTonality = d.MinTonality
	}
	if c.WindowSeconds == 0 {
		c.WindowSeconds = d.WindowSeconds
	}
	if c.SteadyWeight == 0 {
		c.SteadyWeight = d.SteadyWeight
	}
	return c
}

// Result는 최근 창의 판정이다. Score = max(Sweep, Periodic, Steady).
type Result struct {
	Score    float64
	Sweep    float64 // 넓은 폭으로 매끄럽게 미끄러짐(느린 wail)
	Periodic float64 // 음높이 궤적의 주기 반복(yelp·hi-lo·빠른 wail)
	Steady   float64 // 같은 음이 수 초간 흔들림 없이 지속(단음 경보), 상한 SteadyWeight
	Coverage float64 // 창 안에서 음높이가 잡힌 프레임 비율
	Purity   float64 // 음높이가 잡힌 프레임의 평균 배음 순도(0~1)
	PitchHz  float64 // 가장 최근 프레임의 음높이(없으면 0)
}

type obs struct {
	ok       bool
	semi     float64 // MIDI 반음 단위 음높이
	tonality float64
}

// Detector는 스트림을 받아 음높이 궤적을 쌓는다. goroutine-safe하지 않다(한 스트림 = 한 goroutine).
type Detector struct {
	cfg     Config
	pending []float32
	ring    []obs
	head    int
	filled  int
	re, im  [frameLen]float64
}

// New는 검출기를 만든다.
func New(cfg Config) *Detector {
	cfg = cfg.withDefaults()
	n := int(math.Round(cfg.WindowSeconds * float64(cfg.SampleRateHz) / frameLen))
	if n < 8 {
		n = 8
	}
	return &Detector{cfg: cfg, ring: make([]obs, n)}
}

// Push는 16kHz mono 샘플을 이어 붙인다. 32ms 프레임이 찰 때마다 음높이를 계산한다.
func (d *Detector) Push(pcm []float32) {
	d.pending = append(d.pending, pcm...)
	off := 0
	for len(d.pending)-off >= frameLen {
		d.ring[d.head] = d.analyze(d.pending[off : off+frameLen])
		d.head = (d.head + 1) % len(d.ring)
		if d.filled < len(d.ring) {
			d.filled++
		}
		off += frameLen
	}
	if off > 0 {
		d.pending = append(d.pending[:0], d.pending[off:]...)
	}
}

// Reset은 쌓인 궤적을 비운다(스트림 불연속 시).
func (d *Detector) Reset() {
	d.pending = d.pending[:0]
	d.head, d.filled = 0, 0
}

func (d *Detector) analyze(frame []float32) obs {
	var e float64
	for _, v := range frame {
		e += float64(v) * float64(v)
	}
	if 10*math.Log10(e/frameLen+1e-20) < d.cfg.MinFrameDb {
		return obs{}
	}
	for i := 0; i < frameLen; i++ {
		d.re[i] = float64(frame[i]) * hann[i]
		d.im[i] = 0
	}
	fft512(d.re[:], d.im[:])
	var mag [frameLen/2 + 1]float64
	for k := range mag {
		mag[k] = d.re[k]*d.re[k] + d.im[k]*d.im[k]
	}
	bw := float64(d.cfg.SampleRateHz) / frameLen
	lo := int(math.Ceil(d.cfg.MinHz / bw))
	hi := int(math.Floor(d.cfg.MaxHz / bw))
	if hi > frameLen/2-1 {
		hi = frameLen/2 - 1
	}
	pk := lo
	for k := lo; k <= hi; k++ {
		if mag[k] > mag[pk] {
			pk = k
		}
	}
	if mag[pk] <= 0 {
		return obs{}
	}
	// 옥타브 오검출 정리: 절반 주파수에 충분히 센 봉우리가 있으면 그것이 기본음이다(배음을 잡은 경우).
	for iter := 0; iter < 2; iter++ {
		h := int(math.Round(float64(pk) / 2))
		if h < lo {
			break
		}
		best := h
		for k := h - 1; k <= h+1; k++ {
			if k >= lo && mag[k] > mag[best] {
				best = k
			}
		}
		if mag[best] >= 0.2*mag[pk] && mag[best] >= mag[best-1] && mag[best] >= mag[best+1] {
			pk = best
		} else {
			break
		}
	}
	// 포물선 보간(로그 크기)으로 빈 사이 주파수.
	a, b, c := math.Log(mag[pk-1]+1e-30), math.Log(mag[pk]+1e-30), math.Log(mag[pk+1]+1e-30)
	delta := 0.0
	if den := a - 2*b + c; den < 0 {
		delta = math.Max(-0.5, math.Min(0.5, 0.5*(a-c)/den))
	}
	f0 := (float64(pk) + delta) * bw
	// 배음 순도: 기본음 정수배 ±2빈 에너지 / 150Hz~6kHz 전체 에너지.
	totLo, totHi := int(150/bw), int(6000/bw)
	var tot, harm float64
	for k := totLo; k <= totHi; k++ {
		tot += mag[k]
	}
	for h := 1; h <= 8; h++ {
		ck := int(math.Round(float64(h) * f0 / bw))
		if ck+2 > totHi {
			break
		}
		if ck-2 < totLo {
			continue
		}
		for k := ck - 2; k <= ck+2; k++ {
			harm += mag[k]
		}
	}
	ton := 0.0
	if tot > 0 {
		ton = harm / tot
	}
	if ton < d.cfg.MinTonality {
		return obs{tonality: ton}
	}
	return obs{ok: true, semi: 69 + 12*math.Log2(f0/440), tonality: ton}
}

// series는 링을 시간순(오래된 것 → 최신)으로 편다. 아직 덜 찬 앞부분은 음높이 없음으로 둔다.
// 실녹음은 음높이 추적이 가끔 한 옥타브 튄다(배음을 기본음으로 잡음) — 직전 음높이 기준으로 옥타브를 되돌리고,
// 이어진 구간마다 5점 중앙값으로 고립된 튐을 지운다. 이게 없으면 느린 wail의 미끄러짐이 "점프"로 끊긴다.
func (d *Detector) series() []obs {
	n := len(d.ring)
	out := make([]obs, n)
	start := (d.head - d.filled + n) % n
	for i := 0; i < d.filled; i++ {
		out[n-d.filled+i] = d.ring[(start+i)%n]
	}
	ref, have := 0.0, false
	for i := range out {
		if !out[i].ok {
			continue
		}
		if have {
			for _, k := range []float64{12, -12, 24, -24} {
				if math.Abs(out[i].semi-k-ref) < 1.5 {
					out[i].semi -= k
					break
				}
			}
		}
		ref, have = out[i].semi, true
	}
	sm := make([]float64, n)
	for i := range out {
		if !out[i].ok {
			continue
		}
		var w []float64
		for j := i - 2; j <= i+2; j++ {
			if j >= 0 && j < n && out[j].ok {
				w = append(w, out[j].semi)
			}
		}
		sort.Float64s(w)
		sm[i] = w[len(w)/2]
	}
	for i := range out {
		if out[i].ok {
			out[i].semi = sm[i]
		}
	}
	return out
}

// Score는 최근 창의 판정을 낸다(창마다 1회 — 0.48초 hop이면 비용 무시 가능).
func (d *Detector) Score() Result {
	s := d.series()
	n := len(s)
	var r Result
	if d.filled > 0 {
		if last := d.ring[(d.head-1+n)%n]; last.ok {
			r.PitchHz = 440 * math.Pow(2, (last.semi-69)/12)
		}
	}
	valid := 0
	var tonSum float64
	for _, o := range s {
		if o.ok {
			valid++
			tonSum += o.tonality
		}
	}
	r.Coverage = float64(valid) / float64(n)
	if valid < n/4 {
		return r
	}
	cov := ramp(r.Coverage, 0.45, 0.7)
	r.Sweep = cov * sweepScore(s)
	r.Periodic = cov * periodicScore(s)
	frameSec := frameLen / float64(d.cfg.SampleRateHz)
	r.Purity = tonSum / float64(valid)
	purity := ramp(r.Purity, 0.55, 0.75)
	r.Steady = d.cfg.SteadyWeight * purity * math.Max(sustainedScore(s, frameSec), pulsedScore(s))
	r.Score = math.Max(r.Sweep, math.Max(r.Periodic, r.Steady))
	return r
}

// sweepScore: 같은 방향으로 이어진 미끄러짐의 최대 폭(반음)과 점프 비율로 매긴다.
// 악기 멜로디는 음과 음 사이가 점프(≥1반음)라 폭이 쌓이지 않고, 비브라토는 방향이 자주 바뀌어 폭이 작다.
func sweepScore(s []obs) float64 {
	var steps, jumps int
	best, run := 0.0, 0.0
	dir := 0
	for i := 1; i < len(s); i++ {
		if !s[i].ok || !s[i-1].ok {
			run, dir = 0, 0
			continue
		}
		dd := s[i].semi - s[i-1].semi
		steps++
		if math.Abs(dd) >= 1.0 {
			jumps++
			run, dir = 0, 0
			continue
		}
		sg := 0
		if dd > 0.08 {
			sg = 1
		} else if dd < -0.08 {
			sg = -1
		}
		if sg != 0 && dir != 0 && sg != dir {
			run = 0
		}
		if sg != 0 {
			dir = sg
		}
		run += dd
		if math.Abs(run) > best {
			best = math.Abs(run)
		}
	}
	if steps == 0 {
		return 0
	}
	jumpFrac := float64(jumps) / float64(steps)
	return ramp(best, 4.0, 7.0) * ramp(1-jumpFrac, 0.8, 0.95)
}

// periodicScore: 음높이 궤적의 자기상관이 0.16~2초 지연에서 높고, 폭이 2반음 이상이면 주기 반복이다.
func periodicScore(s []obs) float64 {
	n := len(s)
	var vals []float64
	for _, o := range s {
		if o.ok {
			vals = append(vals, o.semi)
		}
	}
	if len(vals) < n/3 {
		return 0
	}
	sorted := append([]float64(nil), vals...)
	sort.Float64s(sorted)
	rng := sorted[len(sorted)*9/10] - sorted[len(sorted)/10]
	if rng < 1.5 {
		return 0
	}
	var mean float64
	for _, v := range vals {
		mean += v
	}
	mean /= float64(len(vals))
	minLag, maxLag := 5, n/2
	bestR := 0.0
	prev, prev2 := 0.0, 0.0
	for lag := 1; lag <= maxLag; lag++ {
		var sxy, sxx, syy float64
		pairs := 0
		for i := lag; i < n; i++ {
			if !s[i].ok || !s[i-lag].ok {
				continue
			}
			x, y := s[i].semi-mean, s[i-lag].semi-mean
			sxy += x * y
			sxx += x * x
			syy += y * y
			pairs++
		}
		r := 0.0
		if pairs >= n/4 && sxx > 0 && syy > 0 {
			r = sxy / math.Sqrt(sxx*syy)
		}
		// 지연 0 근처의 완만한 감쇠가 아니라 다시 솟는 봉우리만 센다.
		if lag-1 >= minLag && prev > prev2 && prev >= r && prev > bestR {
			bestR = prev
		}
		prev2, prev = prev, r
	}
	return ramp(bestR, 0.6, 0.85) * ramp(rng, 2.5, 4.5)
}

// sustainedScore: 점프(≥1반음) 없이 끊기지 않고 이어진 가장 긴 음(초). 천천히 흐르는 지속음(민방위형)과
// 단음 경보를 함께 잡는다. 악기 지속음과 겹칠 수 있어 호출부가 SteadyWeight로 상한을 둔다.
func sustainedScore(s []obs, frameSec float64) float64 {
	best, run := 0, 0
	for i := range s {
		switch {
		case !s[i].ok:
			run = 0
		case run > 0 && math.Abs(s[i].semi-s[i-1].semi) >= 1.0:
			run = 1
		default:
			run++
		}
		if run > best {
			best = run
		}
	}
	return ramp(float64(best)*frameSec, 2.0, 3.0)
}

// pulsedScore: 같은 음(±1반음)이 일정 간격으로 켜졌다 꺼지는 "삑-삑" 경보. 음높이 대신 **켜짐/꺼짐 열**의
// 자기상관으로 주기를 본다. 말소리·멜로디는 음높이가 흩어져 첫 조건에서 빠진다.
func pulsedScore(s []obs) float64 {
	n := len(s)
	var vals []float64
	for _, o := range s {
		if o.ok {
			vals = append(vals, o.semi)
		}
	}
	if len(vals) < n*3/10 || len(vals) > n*95/100 {
		return 0
	}
	sorted := append([]float64(nil), vals...)
	sort.Float64s(sorted)
	if sorted[len(sorted)*9/10]-sorted[len(sorted)/10] > 0.6 {
		return 0
	}
	on := make([]float64, n)
	var mean float64
	for i, o := range s {
		if o.ok {
			on[i] = 1
		}
		mean += on[i]
	}
	mean /= float64(n)
	bestR, prev, prev2 := 0.0, 0.0, 0.0
	for lag := 1; lag <= n/2; lag++ {
		var sxy, sxx, syy float64
		for i := lag; i < n; i++ {
			x, y := on[i]-mean, on[i-lag]-mean
			sxy += x * y
			sxx += x * x
			syy += y * y
		}
		r := 0.0
		if sxx > 0 && syy > 0 {
			r = sxy / math.Sqrt(sxx*syy)
		}
		if lag-1 >= 4 && prev > prev2 && prev >= r && prev > bestR {
			bestR = prev
		}
		prev2, prev = prev, r
	}
	return ramp(bestR, 0.4, 0.7)
}

func ramp(x, lo, hi float64) float64 {
	if x <= lo {
		return 0
	}
	if x >= hi {
		return 1
	}
	return (x - lo) / (hi - lo)
}
