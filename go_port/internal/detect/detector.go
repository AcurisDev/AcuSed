package detect

import (
	"math"
	"strings"
)

// ---------------------------------------------------------------------------
// EMA Tracker (대응: EmaTracker)
// ---------------------------------------------------------------------------

type emaTracker struct {
	alpha       float64
	value       float64
	initialized bool
}

func newEmaTracker(alpha float64) *emaTracker { return &emaTracker{alpha: alpha} }

func (e *emaTracker) update(raw float64) float64 {
	if !e.initialized {
		e.value = raw
		e.initialized = true
	} else {
		e.value = e.alpha*raw + (1.0-e.alpha)*e.value
	}
	return e.value
}

// ---------------------------------------------------------------------------
// Per-class FSM (대응: ClassFsm)
// ---------------------------------------------------------------------------

type classFsm struct {
	spec                ClassSpec
	category            string
	ema                 *emaTracker
	peakHold            float64
	state               ClassState
	stepsInState        int
	latchRemaining      int
	postOnsetBonusSteps int
	activeDuration      int
}

func newClassFsm(spec ClassSpec, category string) *classFsm {
	return &classFsm{spec: spec, category: category, ema: newEmaTracker(spec.EmaAlpha), state: StateIdle}
}

func (f *classFsm) extendLatch(steps int) {
	if steps < 0 {
		steps = 0
	}
	if steps > f.latchRemaining {
		f.latchRemaining = steps
	}
}

// step은 한 프레임을 처리한다. 상태 전이 시 *ClassTransition, 아니면 nil.
// 연산 순서는 Python ClassFsm.step 그대로다(parity 급소).
func (f *classFsm) step(
	rawScore, streamTs float64,
	peer map[string]float64,
	rmsDbfs *float64,
	onsetAllowed bool,
	decayHoldScale float64,
) *ClassTransition {
	// 1) post_onset 카운터 감소.
	if f.postOnsetBonusSteps > 0 {
		f.postOnsetBonusSteps--
	}

	// 2) subpattern bonus → 3) raw_effective(clip[0,1]).
	bonus := f.computeSubpatternBonus(peer, rmsDbfs)
	rawEff := f.applyBonus(rawScore, bonus)

	// 4) EMA(첫 업데이트=raw).
	smoothed := f.ema.update(rawEff)

	// 5) peak-hold(gamma<=0또는>=1이면 0.85).
	gamma := f.spec.PeakHoldGamma
	if gamma <= 0.0 || gamma >= 1.0 {
		gamma = 0.85
	}
	f.peakHold = math.Max(rawEff, f.peakHold*gamma)

	// 6) signal = max(smoothed, peak_hold).
	signal := math.Max(smoothed, f.peakHold)

	prev := f.state
	f.stepsInState++
	if f.latchRemaining > 0 {
		f.latchRemaining--
	}

	// 7) 상태머신.
	switch f.state {
	case StateIdle:
		if onsetAllowed && signal >= f.spec.OnsetThreshold {
			f.state = StateOnset
			f.stepsInState = 0
			f.latchRemaining = f.spec.RecentLatchSteps
			f.postOnsetBonusSteps = intMax(1, f.spec.SubpatternBonus.PostOnsetWindowSteps)
		}
	case StateOnset:
		if signal < f.spec.IdleThreshold && f.latchRemaining <= 0 {
			f.state = StateIdle
			f.stepsInState = 0
		} else if signal >= f.spec.ActiveThreshold && f.stepsInState >= f.spec.OnsetHoldSteps {
			f.state = StateActive
			f.stepsInState = 0
		}
	case StateActive:
		if signal < f.spec.DecayThreshold {
			f.state = StateDecay
			f.stepsInState = 0
		}
	case StateDecay:
		if signal >= f.spec.ActiveThreshold {
			f.state = StateActive
			f.stepsInState = 0
		} else if signal < f.spec.IdleThreshold &&
			f.stepsInState >= intMax(1, int(math.RoundToEven(float64(f.spec.DecayHoldSteps)*decayHoldScale))) &&
			f.latchRemaining <= 0 {
			f.state = StateIdle
			f.stepsInState = 0
		}
	}

	// 8) active_duration: ACTIVE 증가, IDLE 리셋, DECAY 유지.
	if f.state == StateActive {
		f.activeDuration++
	} else if f.state == StateIdle {
		f.activeDuration = 0
	}

	if f.state != prev {
		return &ClassTransition{
			Label:         f.spec.Label,
			Category:      f.category,
			PrevState:     prev,
			NewState:      f.state,
			SmoothedScore: smoothed,
			RawScore:      rawEff,
			StreamTs:      streamTs,
		}
	}
	return nil
}

func (f *classFsm) applyBonus(rawScore, bonus float64) float64 {
	b := math.Max(0.0, bonus)
	mode := strings.ToLower(f.spec.SubpatternBonus.Mode)
	var eff float64
	if mode == "multiplicative" {
		eff = rawScore * (1.0 + b)
	} else {
		eff = rawScore + b
	}
	return math.Max(0.0, math.Min(1.0, eff))
}

func (f *classFsm) computeSubpatternBonus(peer map[string]float64, rmsDbfs *float64) float64 {
	cfg := f.spec.SubpatternBonus
	if !cfg.Enabled {
		return 0.0
	}
	anchorActive := f.state != StateIdle || f.postOnsetBonusSteps > 0
	if cfg.RequireAnchorRecent && !anchorActive {
		return 0.0
	}
	if rmsDbfs != nil && *rmsDbfs < cfg.MinRmsDb {
		return 0.0
	}
	total := 0.0
	for i := range cfg.Rules {
		rule := cfg.Rules[i]
		if len(rule.AnyOf) == 0 {
			continue
		}
		minS := rule.MinScore
		hit := false
		for _, lbl := range rule.AnyOf {
			if peer[lbl] >= minS { // 없으면 0
				hit = true
				break
			}
		}
		if hit {
			total += rule.Weight
		}
	}
	cap := math.Max(0.0, cfg.BonusCap)
	return math.Max(0.0, math.Min(cap, total))
}

// ---------------------------------------------------------------------------
// Aggregate FSM (대응: AggregateFsm)
// ---------------------------------------------------------------------------

type aggregateFsm struct {
	cfg                   AggregateFsmConfig
	level                 SeverityLevel
	stepsInLevel          int
	emergencyPendingSteps int
}

func newAggregateFsm(cfg AggregateFsmConfig) *aggregateFsm {
	return &aggregateFsm{cfg: cfg, level: SevNormal}
}

// step은 한 프레임을 처리한다. 상승은 순차 if(한 프레임 다단 점프 가능), 하강은 hold 후 한 단계.
func (a *aggregateFsm) step(
	score, streamTs float64,
	activeCats map[string]string,
	repeatCats map[string]bool,
) *SeverityTransition {
	prev := a.level
	a.stepsInLevel++

	// 상승(즉시).
	if a.level == SevNormal {
		if score >= a.cfg.AttentionThreshold {
			a.level = SevAttention
			a.stepsInLevel = 0
		}
	}
	if a.level == SevAttention {
		if score >= a.cfg.WarningThreshold {
			a.level = SevWarning
			a.stepsInLevel = 0
		}
	}
	if a.level == SevWarning {
		confirm := a.cfg.EmergencyConfirmSteps
		if score >= a.cfg.EmergencyThreshold {
			if confirm <= 0 {
				a.level = SevEmergency
				a.stepsInLevel = 0
			} else {
				a.emergencyPendingSteps++
				if a.emergencyPendingSteps >= confirm {
					a.level = SevEmergency
					a.stepsInLevel = 0
					a.emergencyPendingSteps = 0
				}
			}
		} else {
			if a.emergencyPendingSteps > 0 {
				a.emergencyPendingSteps = 0
			}
		}
	}

	// WARNING 이탈 시 pending 리셋.
	if a.level != SevWarning {
		a.emergencyPendingSteps = 0
	}

	// 하강(hold 후 한 단계).
	if a.stepsInLevel >= a.cfg.HoldSteps {
		switch a.level {
		case SevEmergency:
			if score < a.cfg.WarningDownThreshold {
				a.level = SevWarning
				a.stepsInLevel = 0
			}
		case SevWarning:
			if score < a.cfg.AttentionDownThreshold {
				a.level = SevAttention
				a.stepsInLevel = 0
			}
		case SevAttention:
			if score < a.cfg.NormalThreshold {
				a.level = SevNormal
				a.stepsInLevel = 0
			}
		}
	}

	if a.level != prev {
		return &SeverityTransition{
			PrevLevel:        prev,
			NewLevel:         a.level,
			AggregateScore:   score,
			ActiveCategories: copyStrMap(activeCats),
			RepeatCategories: copyBoolMap(repeatCats),
			StreamTs:         streamTs,
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Repeat tracker (대응: _RepeatTracker)
// ---------------------------------------------------------------------------

type repeatTracker struct {
	cfg                  RepeatConfig
	buf                  []int
	idx                  int
	total                int
	repeatLatchRemaining int
}

func newRepeatTracker(cfg RepeatConfig) *repeatTracker {
	n := intMax(1, cfg.WindowSteps)
	return &repeatTracker{cfg: cfg, buf: make([]int, n)}
}

func (r *repeatTracker) step(activeHit bool) {
	if !r.cfg.Enabled {
		r.repeatLatchRemaining = 0
		return
	}
	old := r.buf[r.idx]
	n := 0
	if activeHit {
		n = 1
	}
	r.buf[r.idx] = n
	r.idx = (r.idx + 1) % len(r.buf)
	r.total += n - old

	if r.repeatLatchRemaining > 0 {
		r.repeatLatchRemaining--
	}
	if r.total >= r.cfg.MinActiveHits {
		r.repeatLatchRemaining = intMax(r.repeatLatchRemaining, r.cfg.RepeatLatchSteps)
	}
}

// ---------------------------------------------------------------------------
// Orchestrator (대응: EventDetector)
// ---------------------------------------------------------------------------

type catState struct {
	spec                  CategorySpec
	repeat                *repeatTracker
	cooccurLatchRemaining int
}

// Detector는 EMA + 종류별 FSM + 종합 FSM 오케스트레이터다(순수 로직, 스레딩 없음).
type Detector struct {
	cfg                 EventDetectionConfig
	cats                []*catState          // 카테고리 정의 순서(순회 기준).
	catByName           map[string]*catState // 조회용.
	classFsms           []*classFsm          // _class_fsms.items() 순서(first-occurrence, last-value).
	fsmByLabel          map[string]*classFsm // 라벨 조회용.
	levelResidualLabels map[string]bool
	agg                 *aggregateFsm
	firstCall           bool
}

// NewDetector는 config로 detector를 만든다.
func NewDetector(cfg EventDetectionConfig) *Detector {
	d := &Detector{
		cfg:                 cfg,
		catByName:           make(map[string]*catState),
		fsmByLabel:          make(map[string]*classFsm),
		levelResidualLabels: make(map[string]bool),
		firstCall:           true,
	}
	idxByLabel := make(map[string]int)
	for i := range cfg.Categories {
		cat := cfg.Categories[i]
		cs := &catState{spec: cat, repeat: newRepeatTracker(cat.Repeat)}
		d.cats = append(d.cats, cs)
		d.catByName[cat.Name] = cs
		for j := range cat.Classes {
			fsm := newClassFsm(cat.Classes[j], cat.Name)
			label := cat.Classes[j].Label
			// Python dict: 위치는 first-occurrence, 값은 last-write(중복 라벨 시).
			if k, ok := idxByLabel[label]; ok {
				d.classFsms[k] = fsm
			} else {
				idxByLabel[label] = len(d.classFsms)
				d.classFsms = append(d.classFsms, fsm)
			}
			d.fsmByLabel[label] = fsm
		}
		if cat.Mode == "level_residual" {
			for j := range cat.Classes {
				d.levelResidualLabels[cat.Classes[j].Label] = true
			}
		}
	}
	d.agg = newAggregateFsm(cfg.Aggregate)
	return d
}

// SeverityLevel은 현재 종합 레벨이다.
func (d *Detector) SeverityLevel() SeverityLevel { return d.agg.level }

// ProcessScores는 한 프레임의 class_scores를 처리한다.
// rmsDbfs=nil은 Python rms_dbfs=None(레벨 게이트 미적용).
func (d *Detector) ProcessScores(
	scores map[string]float64,
	streamTs float64,
	rmsDbfs *float64,
) ([]ClassTransition, *SeverityTransition) {
	if d.firstCall {
		d.firstCall = false
		// (원본의 missing-label 경고는 로그 전용이라 출력에 영향 없어 생략.)
	}

	// --- Level gate (global) ---
	var weight float64
	var onsetAllowed, silence bool
	if rmsDbfs == nil {
		weight, onsetAllowed, silence = 1.0, true, false
	} else {
		gate := d.cfg.LevelGate
		weight = gate.scoreWeight(*rmsDbfs)
		onsetAllowed = *rmsDbfs >= gate.MinRmsDbForOnset
		silence = *rmsDbfs <= gate.SilenceRmsDb
	}
	decayHoldScale := 1.0
	if silence {
		decayHoldScale = d.cfg.LevelGate.SilenceDecayHoldScale
	}

	// --- Co-occur latch: 감소 → 강한 라벨 수 평가 ---
	for _, c := range d.cats {
		if c.cooccurLatchRemaining > 0 {
			c.cooccurLatchRemaining--
		}
	}
	for _, c := range d.cats {
		cc := c.spec.CooccurLatch
		if !cc.Enabled {
			continue
		}
		strong := 0
		for k := range c.spec.Classes {
			eff := scores[c.spec.Classes[k].Label] * weight
			if eff >= cc.ScoreThreshold {
				strong++
			}
		}
		if strong >= cc.MinLabels {
			c.cooccurLatchRemaining = intMax(c.cooccurLatchRemaining, cc.LatchSteps)
		}
	}

	// --- Weighted scores (순회 순서 무관: map lookup 용도) ---
	weighted := make(map[string]float64, len(d.classFsms))
	for _, fsm := range d.classFsms {
		weighted[fsm.spec.Label] = scores[fsm.spec.Label] * weight
	}

	// --- Level-residual synthetic scores ---
	if len(d.levelResidualLabels) > 0 {
		maxKnown := 0.0
		for lbl, sc := range weighted {
			if !d.levelResidualLabels[lbl] && sc > maxKnown {
				maxKnown = sc
			}
		}
		for lbl := range d.levelResidualLabels {
			fsm := d.fsmByLabel[lbl]
			lr := d.catByName[fsm.category].spec.LevelResidual
			if rmsDbfs != nil && *rmsDbfs >= lr.MinRmsDb {
				denom := lr.RmsCeilDb - lr.RmsFloorDb
				levelFactor := 1.0
				if denom > 1e-9 {
					levelFactor = clamp((*rmsDbfs-lr.RmsFloorDb)/denom, 0.0, 1.0)
				}
				weighted[lbl] = levelFactor * (1.0 - maxKnown)
			} else {
				weighted[lbl] = 0.0
			}
		}
	}

	// --- Per-class FSM step (순서 = classFsms → class_transitions 순서) ---
	var classTransitions []ClassTransition
	for _, fsm := range d.classFsms {
		if catLatch := d.catByName[fsm.category].cooccurLatchRemaining; catLatch > 0 {
			fsm.extendLatch(catLatch)
		}
		tr := fsm.step(weighted[fsm.spec.Label], streamTs, weighted, rmsDbfs, onsetAllowed, decayHoldScale)
		if tr != nil {
			classTransitions = append(classTransitions, *tr)
		}
	}

	// --- Category best states + best FSM ---
	bestState, bestFsm := d.computeBest()

	// --- Repeat tracking (카테고리 순서) ---
	repeatCats := map[string]bool{}
	for _, c := range d.cats {
		c.repeat.step(bestState[c.spec.Name] == StateActive)
		if c.repeat.repeatLatchRemaining > 0 {
			repeatCats[c.spec.Name] = true
		}
	}

	// --- Active categories (카테고리 순서) ---
	activeCats := map[string]string{}
	for _, c := range d.cats {
		if bs := bestState[c.spec.Name]; bs != StateIdle {
			activeCats[c.spec.Name] = bs.String()
		}
	}

	// --- Aggregate score (카테고리 MAX + repeat + score_influence + escalation + soft cap) ---
	aggScore := d.computeAggregateScore(bestState, bestFsm, repeatCats)

	sevTr := d.agg.step(aggScore, streamTs, activeCats, repeatCats)
	return classTransitions, sevTr
}

// computeBest는 카테고리별 best 상태/FSM을 구한다(순회 순서 무관: rank 비교).
func (d *Detector) computeBest() (map[string]ClassState, map[string]*classFsm) {
	bestState := make(map[string]ClassState, len(d.cats))
	bestFsm := make(map[string]*classFsm, len(d.cats))
	for _, c := range d.cats {
		bestState[c.spec.Name] = StateIdle
	}
	for _, fsm := range d.classFsms {
		cat := fsm.category
		if stateRank[fsm.state] > stateRank[bestState[cat]] {
			bestState[cat] = fsm.state
			bestFsm[cat] = fsm
		}
	}
	return bestState, bestFsm
}

// computeAggregateScore는 카테고리 순서로 기여를 SUM한다(부동소수 순서 = Python).
func (d *Detector) computeAggregateScore(
	bestState map[string]ClassState,
	bestFsm map[string]*classFsm,
	repeatCats map[string]bool,
) float64 {
	scoreInfluence := d.cfg.Aggregate.ScoreInfluence
	aggScore := 0.0
	anySoft, anyNonsoft := false, false
	for _, c := range d.cats {
		bs := bestState[c.spec.Name]
		spec := c.spec
		mult := stateMultiplier[bs]
		if repeatCats[c.spec.Name] {
			mult = math.Max(mult, 1.0)
		}
		bf := bestFsm[c.spec.Name]
		scoreFactor := 1.0
		if scoreInfluence > 0.0 && bf != nil {
			scoreFactor = (1.0 - scoreInfluence) + scoreInfluence*bf.ema.value
		}
		escMult := 1.0
		esc := spec.SustainedEscalation
		if esc.Enabled && bf != nil {
			dur := bf.activeDuration
			for _, tier := range esc.Tiers { // after_steps 오름차순
				if dur >= tier.AfterSteps {
					escMult = tier.Multiplier
				}
			}
		}
		contrib := spec.SeverityWeight * mult * scoreFactor * escMult
		aggScore += contrib
		if contrib > 0.0 {
			if spec.SoftPolicy.NoConfirmAlone {
				anySoft = true
			} else {
				anyNonsoft = true
			}
		}
	}
	if anySoft && !anyNonsoft {
		aggScore = math.Min(aggScore, d.cfg.Aggregate.WarningThreshold-1e-6)
	}
	return aggScore
}

// Snapshot은 현재 상태 스냅샷을 반환한다(대응: get_snapshot). 스텝을 진행하지 않는다.
func (d *Detector) Snapshot() Snapshot {
	bestState, bestFsm := d.computeBest()

	repeatCats := map[string]bool{}
	for _, c := range d.cats {
		if c.repeat.repeatLatchRemaining > 0 {
			repeatCats[c.spec.Name] = true
		}
	}

	aggScore := d.computeAggregateScore(bestState, bestFsm, repeatCats)

	classStates := map[string]ClassStateSnapshot{}
	for _, fsm := range d.classFsms {
		if fsm.state == StateIdle {
			continue
		}
		classStates[fsm.spec.Label] = ClassStateSnapshot{
			State:          fsm.state.String(),
			SmoothedScore:  fsm.ema.value,
			PeakHoldScore:  fsm.peakHold,
			ActiveDuration: fsm.activeDuration,
			Category:       fsm.category,
		}
	}

	return Snapshot{
		SeverityLevel:    d.agg.level.String(),
		AggregateScore:   aggScore,
		RepeatCategories: repeatCats,
		ClassStates:      classStates,
	}
}

func copyStrMap(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func copyBoolMap(m map[string]bool) map[string]bool {
	out := make(map[string]bool, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
