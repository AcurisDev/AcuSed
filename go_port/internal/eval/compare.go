package eval

// compare — 전이학습 헤드 효과 측정의 **순수 로직**(tag 밖, ORT 없이 단위 테스트). GD-078.
//
// 질문: "YAMNet 단독 대비 헤드를 결합하면 **프레임 단위** 미탐/오탐이 줄어드는가? 어떤 결합이 최선인가?"
// 019는 severity 델타(클립 최종/최대 심각도)로 봤는데 그건 대리지표다. 여기서는 detect FSM을 거치지
// 않고 프레임 레벨에서 YAMNet-scream vs 헤드-scream을 직접 비교한다(해석이 깔끔하다).
//
// ⚠️ **클립 GT의 한계**: Truth는 프레임별 정답이 아니라 **클립 라벨**이다(positive 클립의 조용한
// 프레임도 positive로 센다). 그래서 지표에 `_proxy`를 붙여 **FA/hour가 아님**을 못박는다(020 관문).

import (
	"math"
	"sort"
)

// CombineMode는 YAMNet-scream과 헤드-scream을 합치는 방식이다.
type CombineMode string

const (
	CombineAugment  CombineMode = "augment"  // max(y,h) — 019 현행. 미탐만 줄이고 오탐은 못 줄인다(MAX).
	CombineReplace  CombineMode = "replace"  // h — YAMNet 무시, 헤드만.
	CombineGate     CombineMode = "gate"     // min(y,h) — 논리곱 근사. 둘 다 높아야 발화(오탐↓ 기대).
	CombineWeighted CombineMode = "weighted" // α·y + (1-α)·h.
)

// AllCombineModes는 리포트가 훑는 4종이다.
var AllCombineModes = []CombineMode{CombineAugment, CombineReplace, CombineGate, CombineWeighted}

// HeadScreamKey는 HeadScores에서 scream 클래스의 키다(binary·multilabel 공통).
const HeadScreamKey = "scream"

// Truth 값(클립 GT).
const (
	TruthPositive = "positive"
	TruthNegative = "negative"
)

// ScoredLabel은 라벨+점수 쌍이다(YAMNet top-K 관측용, 022).
type ScoredLabel struct {
	Label string  `json:"label"`
	Score float64 `json:"score"`
}

// FrameObs는 한 윈도우의 관측이다.
//
// **Truth는 프레임 GT가 아니라 클립 GT**다(이름·주석으로 못박음): positive 클립의 모든 프레임이
// positive로 표시된다. 실제로는 그 클립 안에도 비명 아닌 프레임이 섞여 있으므로, recall_proxy는
// 과소평가, fa_proxy는 과대평가 방향의 편향이 있다 — 절대값이 아니라 **방식 간 상대 비교**에 쓴다.
type FrameObs struct {
	Clip         string             `json:"clip"`
	Frame        int                `json:"frame"`
	StreamTs     float64            `json:"stream_ts"`
	YamnetScream float64            `json:"yamnet_scream"` // human_scream_shout YAMNet 라벨들의 MAX(합성 라벨 제외)
	HeadScores   map[string]float64 `json:"head_scores"`   // 헤드 클래스별 prob(scream 필수, 멀티라벨이면 pain/crying/…도)
	Truth        string             `json:"truth"`         // "positive" | "negative" (클립 GT)
	// YamnetTop은 그 프레임 YAMNet 상위 K 클래스(합성 라벨 제외)다. --show-top>0일 때만 채워진다(022).
	YamnetTop []ScoredLabel `json:"yamnet_top,omitempty"`
	// RmsDbfs는 그 윈도우의 RMS dBFS다(audio.ComputeLevels, SED 루프와 동일). 레벨 게이트 측정용(023).
	// ⚠️ 리터럴로 만든 FrameObs는 zero(0.0)="매우 큰 소리"라 게이트를 항상 통과 — 게이트는 opt-in.
	RmsDbfs float64 `json:"rms_dbfs,omitempty"`
}

// LevelGate는 detect `min_rms_db_for_onset`의 **프레임 근사**다(023).
// ⚠️ **정확한 FSM 재현이 아니다**: detect는 ONSET 진입만 막고 이미 ACTIVE인 상태는 유지하는데,
// compare는 프레임 단위라 "게이트 아래면 발화 안 한 것으로 간주"하는 근사다. 정확한 확인은 evaluate(013).
type LevelGate struct {
	MinRmsDbForOnset float64 // detect 기본 -55.0
	Enabled          bool
}

// Passes는 이 프레임이 게이트를 통과하는지(= ONSET 진입 허용)다. 미사용(Enabled=false)이면 항상 통과.
func (g LevelGate) Passes(rmsDbfs float64) bool {
	if !g.Enabled {
		return true
	}
	return rmsDbfs >= g.MinRmsDbForOnset
}

// fired는 (게이트 통과 && 결합점수 ≥ thr)이다.
func (o FrameObs) fired(mode CombineMode, alpha, thr float64, gate LevelGate) bool {
	return gate.Passes(o.RmsDbfs) && o.Combined(mode, alpha) >= thr
}

// headScream은 헤드의 scream prob(없으면 0).
func (o FrameObs) headScream() float64 { return o.HeadScores[HeadScreamKey] }

// Combined는 결합 방식에 따른 단일 점수다(scream 축 기준).
func (o FrameObs) Combined(mode CombineMode, alpha float64) float64 {
	y, h := o.YamnetScream, o.headScream()
	switch mode {
	case CombineReplace:
		return h
	case CombineGate:
		return math.Min(y, h)
	case CombineWeighted:
		return alpha*y + (1-alpha)*h
	default: // augment
		return math.Max(y, h)
	}
}

// Confusion은 YAMNet vs 헤드 2×2 분류를 positive/negative 클립별로 집계한다.
type Confusion struct {
	// [truth] → counts
	Both       map[string]int // 둘 다 발화
	HeadOnly   map[string]int // 헤드만: positive면 미탐 회복 후보, negative면 신규 오탐
	YamnetOnly map[string]int // YAMNet만: positive면 헤드 미탐, negative면 헤드가 억제한 오탐
	Neither    map[string]int
	Total      map[string]int
}

// BuildConfusion은 임계(yThr, hThr)로 2×2 혼동표를 만든다.
func BuildConfusion(obs []FrameObs, yThr, hThr float64) Confusion {
	c := Confusion{
		Both: map[string]int{}, HeadOnly: map[string]int{}, YamnetOnly: map[string]int{},
		Neither: map[string]int{}, Total: map[string]int{},
	}
	for _, o := range obs {
		if o.Truth == "" {
			continue
		}
		c.Total[o.Truth]++
		yf := o.YamnetScream >= yThr
		hf := o.headScream() >= hThr
		switch {
		case yf && hf:
			c.Both[o.Truth]++
		case hf:
			c.HeadOnly[o.Truth]++
		case yf:
			c.YamnetOnly[o.Truth]++
		default:
			c.Neither[o.Truth]++
		}
	}
	return c
}

// Metrics는 한 (방식, 임계)의 프레임 발화 지표다.
type Metrics struct {
	Mode      CombineMode
	Alpha     float64
	Threshold float64
	PosFrames int
	NegFrames int
	PosFired  int
	NegFired  int
}

// RecallProxy는 positive 클립에서 발화한 프레임 비율이다(높을수록 미탐 적음).
func (m Metrics) RecallProxy() float64 {
	if m.PosFrames == 0 {
		return 0
	}
	return float64(m.PosFired) / float64(m.PosFrames)
}

// FAProxy는 negative 클립에서 발화한 프레임 비율이다(낮을수록 오탐 적음). **FA/hour 아님**.
func (m Metrics) FAProxy() float64 {
	if m.NegFrames == 0 {
		return 0
	}
	return float64(m.NegFired) / float64(m.NegFrames)
}

// Evaluate는 한 (방식, alpha, 임계)에서 발화 프레임을 센다(게이트 미적용, 기존 동작).
func Evaluate(obs []FrameObs, mode CombineMode, alpha, thr float64) Metrics {
	return EvaluateGated(obs, mode, alpha, thr, LevelGate{})
}

// EvaluateGated는 레벨 게이트를 적용해 발화 프레임을 센다(023). gate.Enabled=false면 Evaluate와 동일.
func EvaluateGated(obs []FrameObs, mode CombineMode, alpha, thr float64, gate LevelGate) Metrics {
	m := Metrics{Mode: mode, Alpha: alpha, Threshold: thr}
	for _, o := range obs {
		fired := o.fired(mode, alpha, thr, gate)
		switch o.Truth {
		case TruthPositive:
			m.PosFrames++
			if fired {
				m.PosFired++
			}
		case TruthNegative:
			m.NegFrames++
			if fired {
				m.NegFired++
			}
		}
	}
	return m
}

// Sweep은 임계 목록을 훑어 각 방식의 (fa_proxy, recall_proxy) 곡선 점들을 낸다.
func Sweep(obs []FrameObs, mode CombineMode, alpha float64, thrs []float64) []Metrics {
	out := make([]Metrics, 0, len(thrs))
	for _, t := range thrs {
		out = append(out, Evaluate(obs, mode, alpha, t))
	}
	return out
}

// LinThresholds는 [lo,hi]를 n등분한 임계 목록이다(스윕용).
func LinThresholds(lo, hi float64, n int) []float64 {
	if n < 2 {
		return []float64{lo}
	}
	out := make([]float64, n)
	for i := 0; i < n; i++ {
		out[i] = lo + (hi-lo)*float64(i)/float64(n-1)
	}
	return out
}

// ClipTruth는 클립 기대치에서 GT를 판정한다(GD-078 규칙, 신규 라벨링 없이 기존 매니페스트 재사용).
//   - posCat이 must_include_categories에 있으면 positive
//   - must_not_trigger에 있으면 negative
//   - 둘 다 아니면 "" (집계 제외)
func ClipTruth(e Expect, posCat string) string {
	for _, c := range e.MustIncludeCategories {
		if c == posCat {
			return TruthPositive
		}
	}
	for _, c := range e.MustNotTrigger {
		if c == posCat {
			return TruthNegative
		}
	}
	return ""
}

// Frame flag(022, 클립 GT 기준 — 021 지표와 동일 판정을 재사용).
const (
	FlagNone    = ""
	FlagFA      = "FA"      // negative 클립에서 결합점수 ≥ thr (오탐)
	FlagMiss    = "MISS"    // positive 클립에서 결합점수 < thr (미탐)
	FlagRecover = "RECOVER" // positive & 헤드만 발화(YAMNet<yThr≤head) = 021 headOnly
)

// FrameFlag는 한 프레임의 플래그를 021과 **동일한 판정**으로 매긴다(중복 구현 금지).
func FrameFlag(o FrameObs, mode CombineMode, alpha, yThr, hThr, thr float64) string {
	comb := o.Combined(mode, alpha)
	switch o.Truth {
	case TruthNegative:
		if comb >= thr {
			return FlagFA
		}
	case TruthPositive:
		if comb < thr {
			return FlagMiss
		}
		if o.YamnetScream < yThr && o.headScream() >= hThr {
			return FlagRecover
		}
	}
	return FlagNone
}

// ClipFrames는 한 클립의 프레임을 stream_ts 순으로 묶은 것이다(타임라인용).
type ClipFrames struct {
	Clip   string
	Truth  string
	Frames []FrameObs
}

// GroupByClip은 관측을 클립별로 묶어 stream_ts 순 정렬한다(클립명 순).
func GroupByClip(obs []FrameObs) []ClipFrames {
	byClip := map[string]*ClipFrames{}
	var order []string
	for _, o := range obs {
		cf := byClip[o.Clip]
		if cf == nil {
			cf = &ClipFrames{Clip: o.Clip, Truth: o.Truth}
			byClip[o.Clip] = cf
			order = append(order, o.Clip)
		}
		cf.Frames = append(cf.Frames, o)
	}
	sort.Strings(order)
	out := make([]ClipFrames, 0, len(order))
	for _, c := range order {
		cf := byClip[c]
		sort.SliceStable(cf.Frames, func(i, j int) bool { return cf.Frames[i].StreamTs < cf.Frames[j].StreamTs })
		out = append(out, *cf)
	}
	return out
}

// LongestFlaggedRun은 flag가 target인 최장 연속 구간의 (길이, 시작ts, 끝ts)를 반환한다.
// FSM latch/hold로 완화 가능한지 판단하는 데 쓴다(연속 오탐이 길면 latch로 못 지운다).
func LongestFlaggedRun(frames []FrameObs, target string, mode CombineMode, alpha, yThr, hThr, thr float64) (int, float64, float64) {
	best, bestLo, bestHi := 0, 0.0, 0.0
	cur, curLo := 0, 0.0
	for _, o := range frames {
		if FrameFlag(o, mode, alpha, yThr, hThr, thr) == target {
			if cur == 0 {
				curLo = o.StreamTs
			}
			cur++
			if cur > best {
				best, bestLo, bestHi = cur, curLo, o.StreamTs
			}
		} else {
			cur = 0
		}
	}
	return best, bestLo, bestHi
}

// ClipMax는 클립별 스코어 최댓값 요약이다(리포트/네거티브 수집용).
type ClipMax struct {
	Clip         string
	Truth        string
	Frames       int
	YamnetScream float64
	HeadScream   float64
}

// SummarizeByClip은 프레임 관측을 클립별 최댓값으로 접는다(정렬: 클립명).
func SummarizeByClip(obs []FrameObs) []ClipMax {
	byClip := map[string]*ClipMax{}
	for _, o := range obs {
		cm := byClip[o.Clip]
		if cm == nil {
			cm = &ClipMax{Clip: o.Clip, Truth: o.Truth}
			byClip[o.Clip] = cm
		}
		cm.Frames++
		if o.YamnetScream > cm.YamnetScream {
			cm.YamnetScream = o.YamnetScream
		}
		if hs := o.headScream(); hs > cm.HeadScream {
			cm.HeadScream = hs
		}
	}
	out := make([]ClipMax, 0, len(byClip))
	for _, cm := range byClip {
		out = append(out, *cm)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Clip < out[j].Clip })
	return out
}
