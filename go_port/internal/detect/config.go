package detect

import "math"

// 설정 struct 들의 json 태그는 Python dataclass 필드명(snake_case)과 일치한다.
// 골든 config.json(= dataclasses.asdict(config))을 그대로 Unmarshal할 수 있다.
// 대응: event_detection_config.py.

// SubpatternRule은 클래스 점수 보너스 규칙 1개다.
type SubpatternRule struct {
	AnyOf    []string `json:"any_of"`
	MinScore float64  `json:"min_score"`
	Weight   float64  `json:"weight"`
}

// SubpatternBonusConfig는 서브패턴 기반 점수 보너스 설정이다.
type SubpatternBonusConfig struct {
	Enabled              bool             `json:"enabled"`
	Mode                 string           `json:"mode"` // "additive" | "multiplicative"
	PostOnsetWindowSteps int              `json:"post_onset_window_steps"`
	RequireAnchorRecent  bool             `json:"require_anchor_recent"`
	MinRmsDb             float64          `json:"min_rms_db"`
	BonusCap             float64          `json:"bonus_cap"`
	Rules                []SubpatternRule `json:"rules"`
}

// ClassSpec은 YAMNet 클래스 1개의 EMA/FSM 파라미터다.
type ClassSpec struct {
	Label            string                `json:"label"`
	EmaAlpha         float64               `json:"ema_alpha"`
	PeakHoldGamma    float64               `json:"peak_hold_gamma"`
	OnsetThreshold   float64               `json:"onset_threshold"`
	ActiveThreshold  float64               `json:"active_threshold"`
	DecayThreshold   float64               `json:"decay_threshold"`
	IdleThreshold    float64               `json:"idle_threshold"`
	OnsetHoldSteps   int                   `json:"onset_hold_steps"`
	DecayHoldSteps   int                   `json:"decay_hold_steps"`
	RecentLatchSteps int                   `json:"recent_latch_steps"`
	SubpatternBonus  SubpatternBonusConfig `json:"subpattern_bonus"`
}

// RepeatConfig는 반복(주기형) 패턴 탐지 설정이다.
type RepeatConfig struct {
	Enabled          bool `json:"enabled"`
	WindowSteps      int  `json:"window_steps"`
	MinActiveHits    int  `json:"min_active_hits"`
	RepeatLatchSteps int  `json:"repeat_latch_steps"`
}

// SustainedEscalationTier는 ACTIVE 지속 시 기여 배수 단계다.
type SustainedEscalationTier struct {
	AfterSteps int     `json:"after_steps"`
	Multiplier float64 `json:"multiplier"`
}

// SustainedEscalationConfig는 ACTIVE 지속 escalation 설정이다(tiers는 after_steps 오름차순).
type SustainedEscalationConfig struct {
	Enabled bool                      `json:"enabled"`
	Tiers   []SustainedEscalationTier `json:"tiers"`
}

// LevelResidualConfig는 level_residual 모드 설정이다.
type LevelResidualConfig struct {
	MinRmsDb   float64 `json:"min_rms_db"`
	RmsFloorDb float64 `json:"rms_floor_db"`
	RmsCeilDb  float64 `json:"rms_ceil_db"`
}

// SoftPolicyConfig는 soft-only 카테고리 정책이다.
type SoftPolicyConfig struct {
	NoConfirmAlone bool `json:"no_confirm_alone"`
}

// CooccurLatchConfig는 카테고리 내 동시 라벨 증거 기반 latch 연장 설정이다.
type CooccurLatchConfig struct {
	Enabled        bool    `json:"enabled"`
	MinLabels      int     `json:"min_labels"`
	LatchSteps     int     `json:"latch_steps"`
	ScoreThreshold float64 `json:"score_threshold"`
}

// CategorySpec은 관련 클래스의 논리 그룹이다.
type CategorySpec struct {
	Name                string                    `json:"name"`
	SeverityWeight      float64                   `json:"severity_weight"`
	Classes             []ClassSpec               `json:"classes"`
	Mode                string                    `json:"mode"` // "normal" | "level_residual"
	LevelResidual       LevelResidualConfig       `json:"level_residual"`
	Repeat              RepeatConfig              `json:"repeat"`
	SoftPolicy          SoftPolicyConfig          `json:"soft_policy"`
	CooccurLatch        CooccurLatchConfig        `json:"cooccur_latch"`
	SustainedEscalation SustainedEscalationConfig `json:"sustained_escalation"`
}

// LevelGateConfig는 전역 레벨 게이트/가중치 설정이다.
type LevelGateConfig struct {
	MinRmsDbForOnset      float64 `json:"min_rms_db_for_onset"`
	SilenceRmsDb          float64 `json:"silence_rms_db"`
	WeightLminDb          float64 `json:"weight_lmin_db"`
	WeightLmaxDb          float64 `json:"weight_lmax_db"`
	SilenceDecayHoldScale float64 `json:"silence_decay_hold_scale"`
}

// scoreWeight는 rms_dbfs → [0,1] 가중치다(대응: LevelGateConfig.score_weight).
func (g LevelGateConfig) scoreWeight(rmsDbfs float64) float64 {
	denom := g.WeightLmaxDb - g.WeightLminDb
	if denom <= 1e-9 {
		return 1.0
	}
	x := (rmsDbfs - g.WeightLminDb) / denom
	return clamp(x, 0.0, 1.0)
}

// AggregateFsmConfig는 종합 FSM 임계값이다.
type AggregateFsmConfig struct {
	AttentionThreshold     float64 `json:"attention_threshold"`
	WarningThreshold       float64 `json:"warning_threshold"`
	EmergencyThreshold     float64 `json:"emergency_threshold"`
	NormalThreshold        float64 `json:"normal_threshold"`
	AttentionDownThreshold float64 `json:"attention_down_threshold"`
	WarningDownThreshold   float64 `json:"warning_down_threshold"`
	HoldSteps              int     `json:"hold_steps"`
	EmergencyConfirmSteps  int     `json:"emergency_confirm_steps"`
	ScoreInfluence         float64 `json:"score_influence"`
}

// AggregateGroupMode는 그룹 합산 방식이다.
const (
	// GroupModeMax: 그룹 내 **최대 기여만** 반영하고 나머지는 0. 한 사건이 상관 카테고리
	// 여러 개를 동시 점화할 때의 SUM 인플레이션을 막는다(Review §P5).
	GroupModeMax = "max"
	// GroupModeResidualMax: 그룹 밖 최대 기여를 **넘을 때만** 반영한다(넘지 못하면 0).
	// level_residual 카테고리 전용 — 그 합성 점수는 `levelFactor × (1 − maxKnown)`이라
	// **알려진 클래스의 여집합**이다. 즉 알려진 탐지와 동시에 점화되는 것은 독립 증거가
	// 아니라 **대수적 항등식**이고(실측: raw 합이 정확히 1.0000), 그대로 SUM하면 하나의
	// 증거를 둘로 쪼개 이중 계상한다. "이미 설명된 소리면 잔차는 기여하지 않는다"가 의미다.
	GroupModeResidualMax = "residual_max"
)

// AggregateGroupSpec은 상관 카테고리 그룹이다(Go 확장 — Python 원본에 없는 스키마).
// **선언하지 않으면 기존 SUM 경로가 그대로 돈다**(하위호환·parity 유지).
type AggregateGroupSpec struct {
	Name       string   `json:"name"`
	Mode       string   `json:"mode"`
	Categories []string `json:"categories"`
	// SecondaryWeight는 mode=max에서 **최대가 아닌** 구성원의 기여에 곱할 계수다(기본 0).
	//
	// 0이면 순수 MAX(동반 증거를 완전히 버린다). 그런데 Review §1.2가 기록한 설계 의도는
	// "단독 2.8 < EMERGENCY 3.0이라 **반복/동반 증거를 요구**"이므로, 동반 증거에 0점을 주면
	// 의도를 반대 방향으로 어긴다 — 실측에서도 scream_3이 EMERGENCY→WARNING으로 **과교정**됐다.
	// 0<w<1이면 "동반 증거는 인정하되 선형 합산은 하지 않는다"가 되어 의도가 보존된다.
	SecondaryWeight float64 `json:"secondary_weight,omitempty"`
}

// EventDetectionConfig는 최상위 설정이다.
type EventDetectionConfig struct {
	Categories []CategorySpec     `json:"categories"`
	Aggregate  AggregateFsmConfig `json:"aggregate"`
	LevelGate  LevelGateConfig    `json:"level_gate"`
	// AggregateGroups는 Go 확장(GD-070). 비어 있으면 기존 SUM과 **비트 동일**.
	AggregateGroups         []AggregateGroupSpec `json:"aggregate_groups,omitempty"`
	PollTimeoutS            float64              `json:"poll_timeout_s"`
	EmitClassEvents         bool                 `json:"emit_class_events"`
	EmitSeverityEvents      bool                 `json:"emit_severity_events"`
	EnableFsmTransitionLogs bool                 `json:"enable_fsm_transition_logs"`
}

// ---------------------------------------------------------------------------
// dataclass 기본값 (YAML 로더가 누락 필드 채울 때 사용). event_detection_config.py 기본값과 일치.
// ---------------------------------------------------------------------------

func defaultSubpatternRule() SubpatternRule {
	return SubpatternRule{AnyOf: nil, MinScore: 0.10, Weight: 0.05}
}

func defaultSubpatternBonus() SubpatternBonusConfig {
	return SubpatternBonusConfig{
		Enabled:              false,
		Mode:                 "additive",
		PostOnsetWindowSteps: 8,
		RequireAnchorRecent:  true,
		MinRmsDb:             -45.0,
		BonusCap:             0.18,
		Rules:                nil,
	}
}

func defaultClassSpec() ClassSpec {
	return ClassSpec{
		EmaAlpha:         0.30,
		PeakHoldGamma:    0.85,
		OnsetThreshold:   0.40,
		ActiveThreshold:  0.55,
		DecayThreshold:   0.30,
		IdleThreshold:    0.20,
		OnsetHoldSteps:   1,
		DecayHoldSteps:   2,
		RecentLatchSteps: 10,
		SubpatternBonus:  defaultSubpatternBonus(),
	}
}

func defaultRepeatConfig() RepeatConfig {
	return RepeatConfig{Enabled: false, WindowSteps: 40, MinActiveHits: 2, RepeatLatchSteps: 40}
}

func defaultSustainedTier() SustainedEscalationTier {
	return SustainedEscalationTier{AfterSteps: 6, Multiplier: 1.2}
}

func defaultLevelResidual() LevelResidualConfig {
	return LevelResidualConfig{MinRmsDb: -25.0, RmsFloorDb: -30.0, RmsCeilDb: -8.0}
}

func defaultCooccurLatch() CooccurLatchConfig {
	return CooccurLatchConfig{Enabled: false, MinLabels: 2, LatchSteps: 8, ScoreThreshold: 0.25}
}

func defaultLevelGate() LevelGateConfig {
	return LevelGateConfig{
		MinRmsDbForOnset:      -55.0,
		SilenceRmsDb:          -60.0,
		WeightLminDb:          -55.0,
		WeightLmaxDb:          -18.0,
		SilenceDecayHoldScale: 0.5,
	}
}

// DefaultConfig는 카테고리 없는 기본 설정이다(aggregate/level_gate 기본값 + emit 플래그 on).
// cmd에서 --config(YAML) 미지정 시 사용. 카테고리가 없으므로 이벤트 전이는 발생하지 않는다(NORMAL 유지).
func DefaultConfig() EventDetectionConfig {
	return EventDetectionConfig{
		Aggregate:               defaultAggregate(),
		LevelGate:               defaultLevelGate(),
		PollTimeoutS:            0.5,
		EmitClassEvents:         true,
		EmitSeverityEvents:      true,
		EnableFsmTransitionLogs: false,
	}
}

func defaultAggregate() AggregateFsmConfig {
	return AggregateFsmConfig{
		AttentionThreshold:     1.0,
		WarningThreshold:       2.0,
		EmergencyThreshold:     3.0,
		NormalThreshold:        0.5,
		AttentionDownThreshold: 1.0,
		WarningDownThreshold:   2.0,
		HoldSteps:              6,
		EmergencyConfirmSteps:  0,
		ScoreInfluence:         0.0,
	}
}

// ---------------------------------------------------------------------------
// 수치 헬퍼
// ---------------------------------------------------------------------------

func clamp(x, lo, hi float64) float64 {
	return math.Max(lo, math.Min(hi, x))
}

func intMax(a, b int) int {
	if a > b {
		return a
	}
	return b
}
