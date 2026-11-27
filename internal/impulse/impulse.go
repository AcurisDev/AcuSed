// Package impulse는 총성 같은 "날카로운 충격음"을 신호 처리로 찾는 검출기다(신규 설계, 포팅 아님 — 029).
//
// 왜 필요한가: 총성은 모델(YAMNet)이 폭발·폭죽·문소리 등으로 이름을 쪼개고, 멀리서 나면 잔향이
// 문지름·사포질 같은 생활음으로 잡힌다(2026-10-23 실녹음). 반면 총성의 **물리적 모양**은 독특하다 —
// 1ms 안팎으로 치솟고, 고음이 많고, 순간/평균 차(크레스트)가 크다. 실측(크게 튼 총성 72개 vs 폭죽·문 31개):
// 상승 시간 중앙 1.0ms vs 13ms, 스펙트럼 중심 1.7kHz vs 0.57kHz, 3kHz↑ 비율 0.22 vs 0.03.
//
// 동작: 100Hz 고역통과 후 5ms 에너지 열에서 직전 150ms 중앙값보다 JumpDB 이상 뛰는 지점을 후보로 잡고,
// 50ms 뒤 특징(상승 시간·크레스트·초반 20ms 스펙트럼 중심·고역 비율·상대 크기)을 재 0~1 점수를 매긴다.
// Score는 최근 0.96초(SED 창) 안의 최고 점수. 결정적·순수 Go.
package impulse

import (
	"math"
	"sort"
)

const (
	sr        = 16000
	frame     = 80   // 5ms
	baseFrms  = 30   // 150ms 기준 구간
	afterFrms = 10   // 피크 뒤 50ms를 기다렸다가 평가
	histLen   = 4800 // 300ms 고역통과 샘플 링
	fftN      = 512
	specLen   = 320 // 20ms
)

// Config는 검출 기준이다. 0값은 기본값.
type Config struct {
	HighpassHz    float64 // 100
	JumpDB        float64 // 18: 직전 150ms 대비 이만큼 뛰어야 후보
	MinPeakDB     float64 // -45: 피크 절대 하한(dBFS)
	WindowSeconds float64 // 0.96: Score가 보는 최근 구간
	LoudLoDB      float64 // 18: 점프가 이 이상이면 크기 점수 시작
	LoudHiDB      float64 // 26: 점프가 이 이상이면 크기 점수 만점
}

func (c Config) withDefaults() Config {
	if c.HighpassHz == 0 {
		c.HighpassHz = 100
	}
	if c.JumpDB == 0 {
		c.JumpDB = 18
	}
	if c.MinPeakDB == 0 {
		c.MinPeakDB = -45
	}
	if c.WindowSeconds == 0 {
		c.WindowSeconds = 0.96
	}
	if c.LoudLoDB == 0 {
		c.LoudLoDB = 18
	}
	if c.LoudHiDB == 0 {
		c.LoudHiDB = 26
	}
	return c
}

// Impulse는 평가된 순간음 하나다.
type Impulse struct {
	T        float64 // 스트림 시작 기준 초(피크 위치)
	PeakDB   float64
	JumpDB   float64
	RiseMs   float64
	CrestDB  float64
	Centroid float64
	HiRatio  float64
	Score    float64
}

// Detector는 16k mono 스트림을 받아 순간음을 찾는다. goroutine-safe하지 않다.
type Detector struct {
	cfg      Config
	a        float64 // 고역통과 계수
	px, py   float64
	hist     [histLen]float64 // 고역통과 샘플 링
	n        int64            // 지금까지 받은 샘플 수
	acc      float64
	accN     int
	edb      []float64 // 5ms 에너지(dB) 최근 baseFrms+afterFrms+1개
	lastCand int64     // 마지막 후보 프레임 번호(100ms 재검출 금지)
	frameNo  int64
	pending  []pend
	recent   []Impulse
	re, im   [fftN]float64
}

type pend struct {
	frameNo int64
	jump    float64
}

// New는 검출기를 만든다.
func New(cfg Config) *Detector {
	cfg = cfg.withDefaults()
	return &Detector{cfg: cfg, a: math.Exp(-2 * math.Pi * cfg.HighpassHz / sr), lastCand: -1 << 40}
}

// Push는 샘플을 이어 붙인다.
func (d *Detector) Push(pcm []float32) {
	for _, v := range pcm {
		x := float64(v)
		d.py = d.a * (d.py + x - d.px)
		d.px = x
		d.hist[d.n%histLen] = d.py
		d.n++
		d.acc += d.py * d.py
		d.accN++
		if d.accN == frame {
			d.onFrame(10 * math.Log10(d.acc/frame+1e-12))
			d.acc, d.accN = 0, 0
		}
	}
}

func (d *Detector) onFrame(e float64) {
	d.edb = append(d.edb, e)
	if len(d.edb) > baseFrms+afterFrms+1 {
		d.edb = d.edb[1:]
	}
	d.frameNo++
	cur := d.frameNo - 1 // 방금 끝난 프레임 번호
	// 후보 판정: 직전 baseFrms 프레임 중앙값 대비 점프.
	if len(d.edb) >= baseFrms+1 && cur-d.lastCand > 20 {
		base := median(d.edb[len(d.edb)-1-baseFrms : len(d.edb)-1])
		if j := e - base; j >= d.cfg.JumpDB {
			d.pending = append(d.pending, pend{frameNo: cur, jump: j})
			d.lastCand = cur
		}
	}
	// 50ms가 지난 후보를 평가한다.
	for len(d.pending) > 0 && cur-d.pending[0].frameNo >= afterFrms {
		p := d.pending[0]
		d.pending = d.pending[1:]
		if imp, ok := d.evaluate(p); ok {
			d.recent = append(d.recent, imp)
		}
	}
	// 오래된 순간음 정리: Score 창과 Count(최근 4초 연발) 중 긴 쪽 + 여유까지 보관.
	keep := float64(d.n)/sr - math.Max(2*d.cfg.WindowSeconds, 4.5)
	for len(d.recent) > 0 && d.recent[0].T < keep {
		d.recent = d.recent[1:]
	}
}

func (d *Detector) at(i int64) float64 { return d.hist[((i%histLen)+histLen)%histLen] }

func (d *Detector) evaluate(p pend) (Impulse, bool) {
	start := p.frameNo*frame - frame // 후보 프레임 한 칸 앞부터
	end := start + int64(frame) + 50*sr/1000
	if start < d.n-histLen+1 || end > d.n {
		return Impulse{}, false
	}
	pk, pkI := 0.0, start
	for i := start; i < end; i++ {
		if a := math.Abs(d.at(i)); a > pk {
			pk, pkI = a, i
		}
	}
	pkDB := 20 * math.Log10(pk+1e-12)
	if pkDB < d.cfg.MinPeakDB {
		return Impulse{}, false
	}
	// 상승 시간: 피크 앞 20ms에서 처음 10%를 넘은 지점부터 처음 50%에 닿은 지점까지.
	// "피크까지"로 재면 잡음성 충격음은 최댓값 샘플이 몇 ms 뒤에 우연히 나와 날카로운 소리도 느리게 잰다.
	riseStart := pkI - 20*sr/1000
	if riseStart < d.n-histLen+1 {
		riseStart = d.n - histLen + 1
	}
	first, half := pkI, pkI
	for i := riseStart; i <= pkI; i++ {
		if math.Abs(d.at(i)) >= 0.1*pk {
			first = i
			break
		}
	}
	for i := first; i <= pkI; i++ {
		if math.Abs(d.at(i)) >= 0.5*pk {
			half = i
			break
		}
	}
	rise := float64(half-first) / sr * 1000
	// 크레스트: 피크 대 피크 뒤 50ms RMS.
	var e float64
	nE := int64(50 * sr / 1000)
	for i := pkI; i < pkI+nE && i < d.n; i++ {
		e += d.at(i) * d.at(i)
	}
	crest := pkDB - 10*math.Log10(e/float64(nE)+1e-12)
	// 초반 20ms 스펙트럼.
	for i := 0; i < fftN; i++ {
		d.re[i], d.im[i] = 0, 0
		if i < specLen && pkI+int64(i) < d.n {
			w := 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(specLen-1))
			d.re[i] = d.at(pkI+int64(i)) * w
		}
	}
	fft512(d.re[:], d.im[:])
	var tot, wsum, hi float64
	for k := 1; k <= fftN/2; k++ {
		f := float64(k) * sr / fftN
		pw := d.re[k]*d.re[k] + d.im[k]*d.im[k]
		tot += pw
		wsum += f * pw
		if f >= 3000 {
			hi += pw
		}
	}
	cen, hr := 0.0, 0.0
	if tot > 0 {
		cen, hr = wsum/tot, hi/tot
	}
	imp := Impulse{T: float64(pkI) / sr, PeakDB: pkDB, JumpDB: p.jump, RiseMs: rise, CrestDB: crest, Centroid: cen, HiRatio: hr}
	sharp := ramp(5.0-rise, 0, 3.5) // 1.5ms 이하 1, 5ms 이상 0
	bright := math.Max(ramp(cen, 800, 1600), ramp(hr, 0.08, 0.20))
	imp.Score = sharp * bright * ramp(crest, 10, 14) * ramp(p.jump, d.cfg.LoudLoDB, d.cfg.LoudHiDB)
	return imp, true
}

// Result는 최근 창의 판정이다.
type Result struct {
	Score float64 // 최근 WindowSeconds 안 순간음 점수의 최댓값
	Count int     // 최근 4초 안에서 점수 0.5 이상인 순간음 수(연발 판단용)
}

// Score는 최근 창의 판정을 낸다.
func (d *Detector) Score() Result {
	now := float64(d.n) / sr
	var r Result
	for _, im := range d.recent {
		if im.T > now-d.cfg.WindowSeconds-0.05 && im.Score > r.Score {
			r.Score = im.Score
		}
		if im.T > now-4 && im.Score >= 0.5 {
			r.Count++
		}
	}
	return r
}

// Recent는 보관 중인 순간음 목록이다(측정 도구용, 복사본).
func (d *Detector) Recent() []Impulse { return append([]Impulse(nil), d.recent...) }

func median(v []float64) float64 {
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	return s[len(s)/2]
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
