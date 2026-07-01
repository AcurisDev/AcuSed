"""Event Detection 설정 -- EMA / 종류별 FSM / 종합 FSM 파라미터.

모든 config 클래스는 frozen dataclass로 런타임 변경을 방지한다.
"""

from __future__ import annotations

from dataclasses import asdict, dataclass
from pathlib import Path
from typing import Any, Dict, List, Tuple, Union


def _clamp(x: float, lo: float, hi: float) -> float:
    return float(max(float(lo), min(float(hi), float(x))))


def _deep_merge_dict(base: Dict[str, Any], override: Dict[str, Any]) -> Dict[str, Any]:
    """Shallow+recursive merge for YAML dicts.

    - Nested dicts are merged.
    - Other values are overwritten when present in override.
    - base is not mutated.
    """

    out: Dict[str, Any] = dict(base)
    for k, v in (override or {}).items():
        if isinstance(v, dict) and isinstance(out.get(k), dict):
            out[k] = _deep_merge_dict(out[k], v)  # type: ignore[arg-type]
        else:
            out[k] = v
    return out


# ---------------------------------------------------------------------------
# Per-class specification
# ---------------------------------------------------------------------------

@dataclass(frozen=True)
class SubpatternRule:
    """클래스 점수 보너스 계산용 서브패턴 규칙 1개."""

    any_of: Tuple[str, ...] = ()
    min_score: float = 0.10
    weight: float = 0.05


@dataclass(frozen=True)
class SubpatternBonusConfig:
    """클래스 내부 후속 패턴 기반 점수 보너스 설정.

    - anchor(해당 클래스 ONSET/ACTIVE 직후) 구간에서만 보너스를 적용할 수 있다.
    - rules 중 조건을 만족한 항목의 weight를 합산해 bonus를 만들고 bonus_cap으로 제한한다.
    - mode:
        additive       -> eff = clip(raw + bonus)
        multiplicative -> eff = clip(raw * (1 + bonus))
    """

    enabled: bool = False
    mode: str = "additive"
    post_onset_window_steps: int = 8
    require_anchor_recent: bool = True
    min_rms_db: float = -45.0
    bonus_cap: float = 0.18
    rules: Tuple[SubpatternRule, ...] = ()

@dataclass(frozen=True)
class ClassSpec:
    """YAMNet 클래스 1개에 대한 EMA/FSM 파라미터.

    ``label`` 은 yamnet_class_map.csv 의 display_name 과 정확히 일치해야 한다.
    """

    label: str

    # EMA smoothing factor (0 < alpha <= 1).
    # 높을수록 빠른 반응 (impulsive → 0.5, sustained → 0.25).
    ema_alpha: float = 0.30

    # Peak-hold decay factor (0 < gamma < 1).
    # p_t = max(x_t, p_{t-1} * gamma)
    # impulsive/impact 계열에서 1프레임 피크를 안정적으로 잡기 위한 보조 신호.
    peak_hold_gamma: float = 0.85

    # Hysteresis thresholds (onset > active, idle < decay).
    onset_threshold: float = 0.40
    active_threshold: float = 0.55
    decay_threshold: float = 0.30
    idle_threshold: float = 0.20

    # Debouncing: 최소 유지 스텝 (1 step = 1 hop = 0.48 s).
    onset_hold_steps: int = 1
    decay_hold_steps: int = 2

    # Latch: 최근 이벤트 유지(조합/디바운싱용).
    # ONSET 진입 시 latch 카운터를 설정하고, ONSET/DECAY에서 IDLE 복귀를
    # 일정 시간 지연시켜 너무 짧게 끊기는 것을 방지한다.
    recent_latch_steps: int = 10

    # 후속 라벨 패턴 기반 점수 보너스(선택).
    subpattern_bonus: SubpatternBonusConfig = SubpatternBonusConfig()


@dataclass(frozen=True)
class RepeatConfig:
    """반복(주기형) 패턴 탐지용 설정.

    window_steps 내에 ACTIVE hit 가 min_active_hits 이상이면 repeat-confirmed.
    repeat-confirmed 상태는 repeat_latch_steps 동안 유지(최근 유지).
    """

    enabled: bool = False
    window_steps: int = 40
    min_active_hits: int = 2
    repeat_latch_steps: int = 40


@dataclass(frozen=True)
class SustainedEscalationTier:
    """ACTIVE 지속 시 severity 기여 배수 단계.

    ACTIVE 누적 after_steps 이상이면 multiplier 적용.
    """

    after_steps: int = 6
    multiplier: float = 1.2


@dataclass(frozen=True)
class SustainedEscalationConfig:
    """ACTIVE 상태 지속 시 severity 에스컬레이션 설정.

    ACTIVE가 지속되면 이벤트 확신도가 높아지므로
    aggregate 기여에 점진적 multiplier를 적용한다.
    active_duration은 ACTIVE에서만 증가하고, DECAY에서는 유지,
    IDLE 복귀 시에만 리셋된다.
    """

    enabled: bool = False
    tiers: Tuple[SustainedEscalationTier, ...] = ()


@dataclass(frozen=True)
class LevelResidualConfig:
    """level_residual 모드 설정.

    합성 점수 = level_factor × (1 - max_known_score).
    소리가 크지만 설정된 클래스에 해당하지 않을 때 활성화.
    """

    min_rms_db: float = -25.0       # 이 이상이어야 합성 점수 생성
    rms_floor_db: float = -30.0     # level_factor = 0.0 매핑
    rms_ceil_db: float = -8.0       # level_factor = 1.0 매핑


@dataclass(frozen=True)
class SoftPolicyConfig:
    """soft-only 카테고리 정책."""

    no_confirm_alone: bool = False


@dataclass(frozen=True)
class CooccurLatchConfig:
    """카테고리 내 동시 라벨(co-occur) 증거 기반 latch 연장 설정.

    같은 카테고리에서 score_threshold 이상 라벨 수가 min_labels 이상이면
    해당 카테고리의 증거 latch를 latch_steps로 설정한다.
    """

    enabled: bool = False
    min_labels: int = 2
    latch_steps: int = 8
    score_threshold: float = 0.25


# ---------------------------------------------------------------------------
# Category (group of related classes)
# ---------------------------------------------------------------------------

@dataclass(frozen=True)
class CategorySpec:
    """관련 YAMNet 클래스의 논리적 그룹.

    ``severity_weight`` 는 종합 FSM 의 집계 점수에 기여하는 가중치이다.
    """

    name: str
    severity_weight: float = 1.0
    classes: Tuple[ClassSpec, ...] = ()

    mode: str = "normal"  # "normal" | "level_residual"
    level_residual: LevelResidualConfig = LevelResidualConfig()

    repeat: RepeatConfig = RepeatConfig()
    soft_policy: SoftPolicyConfig = SoftPolicyConfig()
    cooccur_latch: CooccurLatchConfig = CooccurLatchConfig()
    sustained_escalation: SustainedEscalationConfig = SustainedEscalationConfig()


@dataclass(frozen=True)
class LevelGateConfig:
    """전역 레벨 게이트/가중치(오탐 억제).

    - rms_dbfs 가 너무 낮으면 onset을 금지.
    - rms_dbfs 에 따라 class score를 가중치로 감쇠.
    - silence 구간에서는 decay hold를 단축.
    """

    min_rms_db_for_onset: float = -55.0
    silence_rms_db: float = -60.0
    weight_lmin_db: float = -55.0
    weight_lmax_db: float = -18.0
    silence_decay_hold_scale: float = 0.5

    def score_weight(self, rms_dbfs: float) -> float:
        denom = float(self.weight_lmax_db) - float(self.weight_lmin_db)
        if denom <= 1e-9:
            return 1.0
        x = (float(rms_dbfs) - float(self.weight_lmin_db)) / denom
        return _clamp(x, 0.0, 1.0)


# ---------------------------------------------------------------------------
# Aggregate FSM thresholds
# ---------------------------------------------------------------------------

@dataclass(frozen=True)
class AggregateFsmConfig:
    """종합 FSM 전이 임계값.

    상승(escalation)은 즉시, 하강(de-escalation)은 ``hold_steps`` 이상
    유지 후에만 허용하여 진동을 방지한다.
    """

    # 상승 임계값
    attention_threshold: float = 1.0
    warning_threshold: float = 2.0
    emergency_threshold: float = 3.0

    # 하강 임계값 (히스테리시스)
    normal_threshold: float = 0.5
    attention_down_threshold: float = 1.0
    warning_down_threshold: float = 2.0

    # 하강 전 최소 유지 스텝
    hold_steps: int = 6

    # EMERGENCY 확인 스텝.
    # > 0 이면 WARNING→EMERGENCY 전이 시 aggregate_score 가 emergency_threshold
    # 이상인 상태가 이 스텝 수만큼 연속 유지되어야 전이한다.
    # 0 = 즉시 전이 (기존 동작, 하위 호환).
    emergency_confirm_steps: int = 0

    # Smoothed score 가 aggregate 기여에 미치는 영향도.
    # 0.0 = 순수 상태 기반 (기존 동작, 하위 호환).
    # score_factor = (1 - score_influence) + score_influence × smoothed_score
    # contribution = severity_weight × state_multiplier × score_factor
    score_influence: float = 0.0


# ---------------------------------------------------------------------------
# Top-level config
# ---------------------------------------------------------------------------

@dataclass(frozen=True)
class EventDetectionConfig:
    """Event Detection 최상위 설정."""

    categories: Tuple[CategorySpec, ...] = ()
    aggregate: AggregateFsmConfig = AggregateFsmConfig()

    level_gate: LevelGateConfig = LevelGateConfig()

    # Queue polling timeout (seconds) when no message available.
    poll_timeout_s: float = 0.5

    # 어떤 메시지를 발행할지 제어.
    emit_class_events: bool = True
    emit_severity_events: bool = True

    # FSM 전이 상세 로그 출력 제어 (Class/Aggregate/EventDetector).
    enable_fsm_transition_logs: bool = True


# ---------------------------------------------------------------------------
# Default category presets
# ---------------------------------------------------------------------------

def default_emergency_categories() -> Tuple[CategorySpec, ...]:
    """비상상황 탐지를 위한 기본 카테고리/클래스 프리셋.

    YAMNet display_name 은 models/yamnet_class_map.csv 에서 검증됨.
    """

    return (
        CategorySpec(
            name="siren",
            severity_weight=2.0,
            classes=(
                ClassSpec(label="Siren", ema_alpha=0.25, onset_threshold=0.35),
                ClassSpec(label="Police car (siren)", ema_alpha=0.25, onset_threshold=0.35),
                ClassSpec(label="Ambulance (siren)", ema_alpha=0.25, onset_threshold=0.35),
                ClassSpec(
                    label="Fire engine, fire truck (siren)",
                    ema_alpha=0.25,
                    onset_threshold=0.35,
                ),
                ClassSpec(label="Civil defense siren", ema_alpha=0.25, onset_threshold=0.3),
                ClassSpec(label="Emergency vehicle", ema_alpha=0.25, onset_threshold=0.3),
            ),
        ),
        CategorySpec(
            name="alarm",
            severity_weight=1.5,
            classes=(
                ClassSpec(label="Alarm", ema_alpha=0.3, onset_threshold=0.4),
                ClassSpec(label="Fire alarm", ema_alpha=0.3, onset_threshold=0.35),
                ClassSpec(
                    label="Smoke detector, smoke alarm",
                    ema_alpha=0.3,
                    onset_threshold=0.35,
                ),
                ClassSpec(label="Buzzer", ema_alpha=0.3, onset_threshold=0.4),
                ClassSpec(label="Car alarm", ema_alpha=0.3, onset_threshold=0.4),
            ),
        ),
        CategorySpec(
            name="gunshot_explosion",
            severity_weight=3.0,
            classes=(
                ClassSpec(
                    label="Gunshot, gunfire",
                    ema_alpha=0.5,
                    onset_threshold=0.3,
                    onset_hold_steps=1,
                    decay_hold_steps=6,
                    recent_latch_steps=12,
                ),
                ClassSpec(
                    label="Machine gun",
                    ema_alpha=0.5,
                    onset_threshold=0.3,
                    onset_hold_steps=1,
                    decay_hold_steps=6,
                    recent_latch_steps=12,
                ),
                ClassSpec(
                    label="Explosion",
                    ema_alpha=0.5,
                    onset_threshold=0.3,
                    onset_hold_steps=1,
                    decay_hold_steps=6,
                    recent_latch_steps=12,
                ),
                ClassSpec(label="Fireworks", ema_alpha=0.5, onset_threshold=0.25),
            ),
        ),
        CategorySpec(
            name="human_distress",
            severity_weight=1.0,
            classes=(
                ClassSpec(label="Screaming", ema_alpha=0.3, onset_threshold=0.4),
                ClassSpec(label="Shout", ema_alpha=0.3, onset_threshold=0.4),
                ClassSpec(label="Yell", ema_alpha=0.3, onset_threshold=0.4),
                ClassSpec(label="Crying, sobbing", ema_alpha=0.25, onset_threshold=0.35),
                ClassSpec(label="Baby cry, infant cry", ema_alpha=0.25, onset_threshold=0.35),
                ClassSpec(label="Wail, moan", ema_alpha=0.25, onset_threshold=0.35),
            ),
        ),
        CategorySpec(
            name="glass_break",
            severity_weight=2.0,
            classes=(
                ClassSpec(
                    label="Glass",
                    ema_alpha=0.4,
                    onset_threshold=0.3,
                    onset_hold_steps=1,
                    decay_hold_steps=5,
                    recent_latch_steps=16,
                ),
                ClassSpec(
                    label="Smash, crash",
                    ema_alpha=0.4,
                    onset_threshold=0.3,
                    onset_hold_steps=1,
                    decay_hold_steps=5,
                    recent_latch_steps=16,
                ),
                ClassSpec(
                    label="Breaking",
                    ema_alpha=0.4,
                    onset_threshold=0.3,
                    onset_hold_steps=1,
                    decay_hold_steps=5,
                    recent_latch_steps=16,
                ),
            ),
        ),
        CategorySpec(
            name="horn",
            severity_weight=0.5,
            classes=(
                ClassSpec(
                    label="Vehicle horn, car horn, honking",
                    ema_alpha=0.3,
                    onset_threshold=0.4,
                ),
                ClassSpec(label="Air horn, truck horn", ema_alpha=0.3, onset_threshold=0.4),
                ClassSpec(label="Foghorn", ema_alpha=0.3, onset_threshold=0.35),
            ),
        ),
        CategorySpec(
            name="thunder",
            severity_weight=0.5,
            classes=(
                ClassSpec(label="Thunder", ema_alpha=0.3, onset_threshold=0.35),
                ClassSpec(label="Thunderstorm", ema_alpha=0.3, onset_threshold=0.35),
            ),
        ),
    )


# ---------------------------------------------------------------------------
# YAML serialization
# ---------------------------------------------------------------------------

def _class_spec_from_dict(d: Dict[str, Any]) -> ClassSpec:
    """dict → ClassSpec. YAML에 없는 필드는 기본값 사용."""

    return ClassSpec(
        label=d["label"],
        ema_alpha=float(d.get("ema_alpha", ClassSpec.ema_alpha)),
        peak_hold_gamma=float(d.get("peak_hold_gamma", ClassSpec.peak_hold_gamma)),
        onset_threshold=float(d.get("onset_threshold", ClassSpec.onset_threshold)),
        active_threshold=float(d.get("active_threshold", ClassSpec.active_threshold)),
        decay_threshold=float(d.get("decay_threshold", ClassSpec.decay_threshold)),
        idle_threshold=float(d.get("idle_threshold", ClassSpec.idle_threshold)),
        onset_hold_steps=int(d.get("onset_hold_steps", ClassSpec.onset_hold_steps)),
        decay_hold_steps=int(d.get("decay_hold_steps", ClassSpec.decay_hold_steps)),
        recent_latch_steps=int(d.get("recent_latch_steps", ClassSpec.recent_latch_steps)),
        subpattern_bonus=_subpattern_bonus_from_dict(d.get("subpattern_bonus", {}) or {}),
    )


def _subpattern_rule_from_dict(d: Dict[str, Any]) -> SubpatternRule:
    labels_raw = d.get("any_of", []) or []
    labels = tuple(str(x) for x in labels_raw if str(x).strip())
    return SubpatternRule(
        any_of=labels,
        min_score=float(d.get("min_score", SubpatternRule.min_score)),
        weight=float(d.get("weight", SubpatternRule.weight)),
    )


def _subpattern_bonus_from_dict(d: Dict[str, Any]) -> SubpatternBonusConfig:
    rules_raw = d.get("rules", []) or []
    rules = tuple(_subpattern_rule_from_dict(r) for r in rules_raw if isinstance(r, dict))
    mode = str(d.get("mode", SubpatternBonusConfig.mode)).strip().lower() or "additive"
    if mode not in ("additive", "multiplicative"):
        mode = "additive"

    return SubpatternBonusConfig(
        enabled=bool(d.get("enabled", False)),
        mode=mode,
        post_onset_window_steps=max(
            1,
            int(d.get("post_onset_window_steps", SubpatternBonusConfig.post_onset_window_steps)),
        ),
        require_anchor_recent=bool(
            d.get("require_anchor_recent", SubpatternBonusConfig.require_anchor_recent)
        ),
        min_rms_db=float(d.get("min_rms_db", SubpatternBonusConfig.min_rms_db)),
        bonus_cap=max(0.0, float(d.get("bonus_cap", SubpatternBonusConfig.bonus_cap))),
        rules=rules,
    )


def _repeat_config_from_dict(d: Dict[str, Any]) -> RepeatConfig:
    return RepeatConfig(
        enabled=bool(d.get("enabled", False)),
        window_steps=int(d.get("window_steps", RepeatConfig.window_steps)),
        min_active_hits=int(d.get("min_active_hits", RepeatConfig.min_active_hits)),
        repeat_latch_steps=int(d.get("repeat_latch_steps", RepeatConfig.repeat_latch_steps)),
    )


def _soft_policy_from_dict(d: Dict[str, Any]) -> SoftPolicyConfig:
    return SoftPolicyConfig(
        no_confirm_alone=bool(d.get("no_confirm_alone", False)),
    )


def _sustained_escalation_tier_from_dict(d: Dict[str, Any]) -> SustainedEscalationTier:
    return SustainedEscalationTier(
        after_steps=max(1, int(d.get("after_steps", SustainedEscalationTier.after_steps))),
        multiplier=max(1.0, float(d.get("multiplier", SustainedEscalationTier.multiplier))),
    )


def _sustained_escalation_from_dict(d: Dict[str, Any]) -> SustainedEscalationConfig:
    tiers_raw = d.get("tiers", []) or []
    tiers = tuple(
        _sustained_escalation_tier_from_dict(t)
        for t in tiers_raw
        if isinstance(t, dict)
    )
    # after_steps 오름차순 정렬.
    tiers = tuple(sorted(tiers, key=lambda t: t.after_steps))
    return SustainedEscalationConfig(
        enabled=bool(d.get("enabled", False)),
        tiers=tiers,
    )


def _cooccur_latch_from_dict(d: Dict[str, Any]) -> CooccurLatchConfig:
    return CooccurLatchConfig(
        enabled=bool(d.get("enabled", False)),
        min_labels=max(1, int(d.get("min_labels", CooccurLatchConfig.min_labels))),
        latch_steps=max(1, int(d.get("latch_steps", CooccurLatchConfig.latch_steps))),
        score_threshold=float(d.get("score_threshold", CooccurLatchConfig.score_threshold)),
    )


def _level_gate_from_dict(d: Dict[str, Any]) -> LevelGateConfig:
    return LevelGateConfig(
        min_rms_db_for_onset=float(d.get("min_rms_db_for_onset", -55.0)),
        silence_rms_db=float(d.get("silence_rms_db", -60.0)),
        weight_lmin_db=float(d.get("weight_lmin_db", -55.0)),
        weight_lmax_db=float(d.get("weight_lmax_db", -18.0)),
        silence_decay_hold_scale=float(d.get("silence_decay_hold_scale", 0.5)),
    )


def _level_residual_from_dict(d: Dict[str, Any]) -> LevelResidualConfig:
    return LevelResidualConfig(
        min_rms_db=float(d.get("min_rms_db", LevelResidualConfig.min_rms_db)),
        rms_floor_db=float(d.get("rms_floor_db", LevelResidualConfig.rms_floor_db)),
        rms_ceil_db=float(d.get("rms_ceil_db", LevelResidualConfig.rms_ceil_db)),
    )


def _category_spec_from_dict(d: Dict[str, Any]) -> CategorySpec:
    """dict → CategorySpec (no defaults merge)."""

    classes = tuple(_class_spec_from_dict(c) for c in d.get("classes", []))
    repeat = _repeat_config_from_dict(d.get("repeat", {}) or {})
    soft = _soft_policy_from_dict(d.get("soft_policy", {}) or {})
    cooccur = _cooccur_latch_from_dict(d.get("cooccur_latch", {}) or {})
    sustained = _sustained_escalation_from_dict(d.get("sustained_escalation", {}) or {})
    lvl_res = _level_residual_from_dict(d.get("level_residual", {}) or {})
    return CategorySpec(
        name=d["name"],
        severity_weight=float(d.get("severity_weight", 1.0)),
        classes=classes,
        mode=str(d.get("mode", "normal")),
        level_residual=lvl_res,
        repeat=repeat,
        soft_policy=soft,
        cooccur_latch=cooccur,
        sustained_escalation=sustained,
    )


def _category_spec_from_dict_with_defaults(
    d: Dict[str, Any],
    *,
    defaults: Dict[str, Any],
) -> CategorySpec:
    """dict → CategorySpec using v0.2 defaults merging."""

    # Merge defaults into category-level dict for nested repeat/soft_policy.
    merged_cat = _deep_merge_dict(defaults, d)

    # Repeat: defaults + category override.
    repeat = _repeat_config_from_dict(merged_cat.get("repeat", {}) or {})

    # cooccur_latch: defaults + category override.
    cooccur = _cooccur_latch_from_dict(merged_cat.get("cooccur_latch", {}) or {})

    # sustained_escalation: defaults + category override.
    sustained = _sustained_escalation_from_dict(merged_cat.get("sustained_escalation", {}) or {})

    # level_residual: category-level only (no defaults propagation).
    lvl_res = _level_residual_from_dict(d.get("level_residual", {}) or {})

    # soft_policy: defaults + category override.
    soft_defaults = defaults.get("soft_policy", {}) or {}
    soft_cat = d.get("soft_policy", {}) or {}
    soft_merged = _deep_merge_dict(dict(soft_defaults), soft_cat)
    soft = _soft_policy_from_dict(soft_merged)

    # Per-class specs: merge defaults (class fields) then apply class override.
    class_defaults = dict(defaults)
    class_defaults.pop("repeat", None)
    class_defaults.pop("soft_policy", None)
    class_defaults.pop("cooccur_latch", None)
    class_defaults.pop("sustained_escalation", None)
    class_defaults.pop("level_residual", None)
    classes: List[ClassSpec] = []
    for c in d.get("classes", []) or []:
        merged_cls = _deep_merge_dict(class_defaults, c)
        classes.append(_class_spec_from_dict(merged_cls))

    return CategorySpec(
        name=d["name"],
        severity_weight=float(d.get("severity_weight", merged_cat.get("severity_weight", 1.0))),
        classes=tuple(classes),
        mode=str(d.get("mode", "normal")),
        level_residual=lvl_res,
        repeat=repeat,
        soft_policy=soft,
        cooccur_latch=cooccur,
        sustained_escalation=sustained,
    )


def _aggregate_config_from_dict(d: Dict[str, Any]) -> AggregateFsmConfig:
    """dict → AggregateFsmConfig."""

    return AggregateFsmConfig(
        attention_threshold=float(d.get("attention_threshold", 1.0)),
        warning_threshold=float(d.get("warning_threshold", 2.0)),
        emergency_threshold=float(d.get("emergency_threshold", 3.0)),
        normal_threshold=float(d.get("normal_threshold", 0.5)),
        attention_down_threshold=float(d.get("attention_down_threshold", 1.0)),
        warning_down_threshold=float(d.get("warning_down_threshold", 2.0)),
        hold_steps=int(d.get("hold_steps", 6)),
        emergency_confirm_steps=max(0, int(d.get("emergency_confirm_steps", 0))),
        score_influence=_clamp(float(d.get("score_influence", 0.0)), 0.0, 1.0),
    )


def load_config_from_yaml(path: Union[str, Path]) -> EventDetectionConfig:
    """YAML 파일에서 EventDetectionConfig 를 로드한다.

    YAML에 정의되지 않은 필드는 dataclass 기본값을 사용한다.

    Raises:
        FileNotFoundError: 파일이 없을 때.
        ValueError: 필수 필드(label, name)가 누락되었을 때.
    """

    import yaml  # lazy import to keep yaml optional for core usage

    path = Path(path)
    with open(path, "r", encoding="utf-8") as f:
        data: Dict[str, Any] = yaml.safe_load(f) or {}

    level_gate = _level_gate_from_dict(data.get("level_gate", {}) or {})

    defaults: Dict[str, Any] = dict(data.get("defaults", {}) or {})
    categories_data = data.get("categories", []) or []
    if defaults:
        categories = tuple(
            _category_spec_from_dict_with_defaults(c, defaults=defaults)
            for c in categories_data
        )
    else:
        categories = tuple(_category_spec_from_dict(c) for c in categories_data)

    agg_data = data.get("aggregate", {})
    aggregate = _aggregate_config_from_dict(agg_data) if agg_data else AggregateFsmConfig()

    return EventDetectionConfig(
        categories=categories,
        aggregate=aggregate,
        level_gate=level_gate,
        poll_timeout_s=float(data.get("poll_timeout_s", 0.5)),
        emit_class_events=bool(data.get("emit_class_events", True)),
        emit_severity_events=bool(data.get("emit_severity_events", True)),
        enable_fsm_transition_logs=bool(data.get("enable_fsm_transition_logs", True)),
    )


def save_config_to_yaml(config: EventDetectionConfig, path: Union[str, Path]) -> None:
    """EventDetectionConfig 를 YAML 파일로 저장한다."""

    import yaml

    data: Dict[str, Any] = {}

    # aggregate
    data["aggregate"] = asdict(config.aggregate)

    # level gate
    data["level_gate"] = asdict(config.level_gate)

    # emit flags
    data["emit_class_events"] = config.emit_class_events
    data["emit_severity_events"] = config.emit_severity_events
    data["enable_fsm_transition_logs"] = config.enable_fsm_transition_logs

    # runtime
    data["poll_timeout_s"] = float(config.poll_timeout_s)

    # categories
    cats: List[Dict[str, Any]] = []
    for cat in config.categories:
        cat_dict: Dict[str, Any] = {
            "name": cat.name,
            "severity_weight": cat.severity_weight,
            "mode": cat.mode,
            "level_residual": asdict(cat.level_residual),
            "repeat": asdict(cat.repeat),
            "soft_policy": asdict(cat.soft_policy),
            "cooccur_latch": asdict(cat.cooccur_latch),
            "sustained_escalation": asdict(cat.sustained_escalation),
            "classes": [asdict(cls) for cls in cat.classes],
        }
        cats.append(cat_dict)
    data["categories"] = cats

    path = Path(path)
    path.parent.mkdir(parents=True, exist_ok=True)
    with open(path, "w", encoding="utf-8") as f:
        yaml.dump(data, f, default_flow_style=False, allow_unicode=True, sort_keys=False)
