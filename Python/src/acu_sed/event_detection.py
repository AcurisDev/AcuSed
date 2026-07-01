"""Event Detection 핵심 로직 -- EMA / 종류별 FSM / 종합 FSM.

스레딩·큐 의존 없는 순수 로직 모듈. 단위 테스트 용이.
"""

from __future__ import annotations

import logging
from dataclasses import dataclass, field
from enum import Enum
from typing import Any, Dict, List, Optional, Tuple

from .event_detection_config import (
    AggregateFsmConfig,
    CategorySpec,
    ClassSpec,
    EventDetectionConfig,
    LevelResidualConfig,
    RepeatConfig,
    SubpatternBonusConfig,
    SustainedEscalationConfig,
)

log = logging.getLogger(__name__)


# ---------------------------------------------------------------------------
# Enums
# ---------------------------------------------------------------------------

class ClassFsmState(str, Enum):
    IDLE = "IDLE"
    ONSET = "ONSET"
    ACTIVE = "ACTIVE"
    DECAY = "DECAY"


class SeverityLevel(str, Enum):
    NORMAL = "NORMAL"
    ATTENTION = "ATTENTION"
    WARNING = "WARNING"
    EMERGENCY = "EMERGENCY"


# ---------------------------------------------------------------------------
# Transition records
# ---------------------------------------------------------------------------

@dataclass(frozen=True)
class ClassFsmTransition:
    """종류별 FSM 상태 전이 기록."""

    label: str
    category: str
    prev_state: ClassFsmState
    new_state: ClassFsmState
    smoothed_score: float
    raw_score: float
    stream_ts: float


@dataclass(frozen=True)
class SeverityTransition:
    """종합 FSM severity 전이 기록."""

    prev_level: SeverityLevel
    new_level: SeverityLevel
    aggregate_score: float
    active_categories: Dict[str, str]  # category_name → best ClassFsmState.value
    stream_ts: float
    repeat_categories: Dict[str, bool] = field(default_factory=dict)


# ---------------------------------------------------------------------------
# EMA Tracker
# ---------------------------------------------------------------------------

class EmaTracker:
    """단일 클래스 점수에 대한 Exponential Moving Average."""

    __slots__ = ("_alpha", "_value", "_initialized")

    def __init__(self, alpha: float) -> None:
        self._alpha = alpha
        self._value: float = 0.0
        self._initialized: bool = False

    @property
    def value(self) -> float:
        return self._value

    def update(self, raw_score: float) -> float:
        if not self._initialized:
            self._value = raw_score
            self._initialized = True
        else:
            self._value = self._alpha * raw_score + (1.0 - self._alpha) * self._value
        return self._value

    def reset(self) -> None:
        self._value = 0.0
        self._initialized = False


# ---------------------------------------------------------------------------
# Per-class FSM
# ---------------------------------------------------------------------------

_STATE_RANK = {
    ClassFsmState.IDLE: 0,
    ClassFsmState.ONSET: 1,
    ClassFsmState.DECAY: 2,
    ClassFsmState.ACTIVE: 3,
}


class ClassFsm:
    """종류별 FSM: IDLE → ONSET → ACTIVE → DECAY.

    히스테리시스 임계값 + hold steps 로 디바운싱.
    """

    __slots__ = (
        "_spec",
        "_category",
        "_ema",
        "_peak_hold",
        "_state",
        "_steps_in_state",
        "_latch_remaining",
        "_post_onset_bonus_steps",
        "_enable_transition_logs",
        "_active_duration",
    )

    def __init__(
        self,
        spec: ClassSpec,
        category_name: str,
        *,
        enable_transition_logs: bool = True,
    ) -> None:
        self._spec = spec
        self._category = category_name
        self._ema = EmaTracker(spec.ema_alpha)
        self._peak_hold: float = 0.0
        self._state = ClassFsmState.IDLE
        self._steps_in_state: int = 0
        self._latch_remaining: int = 0
        self._post_onset_bonus_steps: int = 0
        self._enable_transition_logs: bool = bool(enable_transition_logs)
        self._active_duration: int = 0

    @property
    def state(self) -> ClassFsmState:
        return self._state

    @property
    def label(self) -> str:
        return self._spec.label

    @property
    def category(self) -> str:
        return self._category

    @property
    def smoothed_score(self) -> float:
        return self._ema.value

    @property
    def peak_hold_score(self) -> float:
        return self._peak_hold

    @property
    def active_duration(self) -> int:
        return self._active_duration

    def extend_latch(self, steps: int) -> None:
        self._latch_remaining = max(int(self._latch_remaining), int(max(0, steps)))

    def step(
        self,
        raw_score: float,
        stream_ts: float,
        *,
        peer_scores: Optional[Dict[str, float]] = None,
        rms_dbfs: Optional[float] = None,
        onset_allowed: bool = True,
        decay_hold_scale: float = 1.0,
    ) -> Optional[ClassFsmTransition]:
        """한 프레임 처리. 상태 전이 시 ``ClassFsmTransition`` 반환, 아니면 None."""

        if self._post_onset_bonus_steps > 0:
            self._post_onset_bonus_steps -= 1

        bonus, bonus_hits = self._compute_subpattern_bonus(
            peer_scores=peer_scores,
            rms_dbfs=rms_dbfs,
        )
        raw_effective = self._apply_bonus(raw_score, bonus)

        if self._enable_transition_logs and float(bonus) > 0.0:
            hit_text = " | ".join(bonus_hits) if bonus_hits else "-"
            log.info(
                "\033[1;32mClassFSM bonus applied: label=%s category=%s state=%s mode=%s raw_in=%.4f bonus=%.4f raw_eff=%.4f hits=%s ts=%.3f\033[0m",
                self._spec.label,
                self._category,
                self._state.value,
                self._spec.subpattern_bonus.mode,
                float(raw_score),
                float(bonus),
                float(raw_effective),
                hit_text,
                float(stream_ts),
            )

        smoothed = self._ema.update(raw_effective)
        gamma = float(self._spec.peak_hold_gamma)
        if gamma <= 0.0 or gamma >= 1.0:
            gamma = 0.85
        self._peak_hold = max(float(raw_effective), float(self._peak_hold) * gamma)
        signal = max(float(smoothed), float(self._peak_hold))
        prev = self._state
        steps_before = self._steps_in_state
        latch_before = self._latch_remaining
        self._steps_in_state += 1

        # 래치 카운터 감소 (non-IDLE 상태에서만 활성).
        if self._latch_remaining > 0:
            self._latch_remaining -= 1

        if self._state == ClassFsmState.IDLE:
            if onset_allowed and signal >= self._spec.onset_threshold:
                self._state = ClassFsmState.ONSET
                self._steps_in_state = 0
                # 래치 시작: ONSET 진입 시 카운터 설정.
                self._latch_remaining = self._spec.recent_latch_steps
                self._post_onset_bonus_steps = int(
                    max(1, self._spec.subpattern_bonus.post_onset_window_steps)
                )

        elif self._state == ClassFsmState.ONSET:
            if signal < self._spec.idle_threshold and self._latch_remaining <= 0:
                # False trigger → back to IDLE (래치 만료 시에만).
                self._state = ClassFsmState.IDLE
                self._steps_in_state = 0
            elif (
                signal >= self._spec.active_threshold
                and self._steps_in_state >= self._spec.onset_hold_steps
            ):
                self._state = ClassFsmState.ACTIVE
                self._steps_in_state = 0

        elif self._state == ClassFsmState.ACTIVE:
            if signal < self._spec.decay_threshold:
                self._state = ClassFsmState.DECAY
                self._steps_in_state = 0

        elif self._state == ClassFsmState.DECAY:
            if signal >= self._spec.active_threshold:
                # Re-trigger.
                self._state = ClassFsmState.ACTIVE
                self._steps_in_state = 0
            elif (
                signal < self._spec.idle_threshold
                and self._steps_in_state
                >= max(1, int(round(self._spec.decay_hold_steps * float(decay_hold_scale))))
                and self._latch_remaining <= 0
            ):
                # IDLE 복귀: decay_hold_steps AND 래치 만료 모두 충족 시에만.
                self._state = ClassFsmState.IDLE
                self._steps_in_state = 0

        # --- Active duration 카운터 ---
        # ACTIVE: 매 step 증가. DECAY: 유지(리셋 안 함). IDLE 진입: 리셋.
        if self._state == ClassFsmState.ACTIVE:
            self._active_duration += 1
        elif self._state == ClassFsmState.IDLE:
            self._active_duration = 0

        if self._state != prev:
            if self._enable_transition_logs:
                log.info(
                    (
                        "ClassFSM transition: label=%s category=%s %s->%s "
                        "raw_in=%.4f raw_eff=%.4f bonus=%.4f smoothed=%.4f peak_hold=%.4f signal=%.4f "
                        "thr(onset=%.4f active=%.4f decay=%.4f idle=%.4f) "
                        "hold(onset=%d decay=%d) steps_before=%d latch(before=%d after=%d) "
                        "active_duration=%d onset_allowed=%s decay_hold_scale=%.3f ts=%.3f"
                    ),
                    self._spec.label,
                    self._category,
                    prev.value,
                    self._state.value,
                    float(raw_score),
                    float(raw_effective),
                    float(bonus),
                    float(smoothed),
                    float(self._peak_hold),
                    float(signal),
                    float(self._spec.onset_threshold),
                    float(self._spec.active_threshold),
                    float(self._spec.decay_threshold),
                    float(self._spec.idle_threshold),
                    int(self._spec.onset_hold_steps),
                    int(self._spec.decay_hold_steps),
                    int(steps_before),
                    int(latch_before),
                    int(self._latch_remaining),
                    int(self._active_duration),
                    bool(onset_allowed),
                    float(decay_hold_scale),
                    float(stream_ts),
                )
            return ClassFsmTransition(
                label=self._spec.label,
                category=self._category,
                prev_state=prev,
                new_state=self._state,
                smoothed_score=smoothed,
                raw_score=raw_effective,
                stream_ts=stream_ts,
            )
        return None

    def _apply_bonus(self, raw_score: float, bonus: float) -> float:
        cfg = self._spec.subpattern_bonus
        raw = float(raw_score)
        b = max(0.0, float(bonus))
        mode = str(cfg.mode).lower()
        if mode == "multiplicative":
            eff = raw * (1.0 + b)
        else:
            eff = raw + b
        return float(max(0.0, min(1.0, eff)))

    def _compute_subpattern_bonus(
        self,
        *,
        peer_scores: Optional[Dict[str, float]],
        rms_dbfs: Optional[float],
    ) -> Tuple[float, List[str]]:
        cfg: SubpatternBonusConfig = self._spec.subpattern_bonus
        if not bool(cfg.enabled):
            return 0.0, []

        anchor_active = (self._state != ClassFsmState.IDLE) or (self._post_onset_bonus_steps > 0)
        if bool(cfg.require_anchor_recent) and not anchor_active:
            return 0.0, []

        if rms_dbfs is not None and float(rms_dbfs) < float(cfg.min_rms_db):
            return 0.0, []

        scores = peer_scores or {}
        total = 0.0
        hits: List[str] = []
        for idx, rule in enumerate(cfg.rules, start=1):
            if not rule.any_of:
                continue
            min_s = float(rule.min_score)
            hit_label: Optional[str] = None
            hit_score: float = 0.0
            for lbl in rule.any_of:
                s = float(scores.get(lbl, 0.0))
                if s >= min_s:
                    hit_label = lbl
                    hit_score = s
                    break
            if hit_label is not None:
                weight = float(rule.weight)
                total += weight
                hits.append(
                    f"r{idx}:{hit_label}={hit_score:.3f}>={min_s:.3f}(+{weight:.3f})"
                )

        cap = max(0.0, float(cfg.bonus_cap))
        bonus = float(max(0.0, min(cap, total)))
        if total > cap and cap > 0.0:
            hits.append(f"cap:{total:.3f}->{cap:.3f}")
        return bonus, hits


# ---------------------------------------------------------------------------
# Aggregate score computation
# ---------------------------------------------------------------------------

_STATE_MULTIPLIER = {
    ClassFsmState.IDLE: 0.0,
    ClassFsmState.ONSET: 0.5,
    ClassFsmState.ACTIVE: 1.0,
    ClassFsmState.DECAY: 0.25,
}


# ---------------------------------------------------------------------------
# Aggregate FSM
# ---------------------------------------------------------------------------

class AggregateFsm:
    """종합 FSM: NORMAL → ATTENTION → WARNING → EMERGENCY.

    상승은 즉시, 하강은 hold_steps 후.
    """

    __slots__ = ("_cfg", "_level", "_steps_in_level", "_emergency_pending_steps", "_enable_transition_logs")

    def __init__(self, config: AggregateFsmConfig, *, enable_transition_logs: bool = True) -> None:
        self._cfg = config
        self._level = SeverityLevel.NORMAL
        self._steps_in_level: int = 0
        self._emergency_pending_steps: int = 0
        self._enable_transition_logs: bool = bool(enable_transition_logs)

    @property
    def level(self) -> SeverityLevel:
        return self._level

    def step(
        self,
        aggregate_score: float,
        stream_ts: float,
        active_categories: Dict[str, str],
        *,
        repeat_categories: Optional[Dict[str, bool]] = None,
    ) -> Optional[SeverityTransition]:
        """한 프레임 처리. severity 전이 시 ``SeverityTransition`` 반환."""

        prev = self._level
        steps_before = self._steps_in_level
        self._steps_in_level += 1

        # --- Upward transitions (immediate) ---
        if self._level == SeverityLevel.NORMAL:
            if aggregate_score >= self._cfg.attention_threshold:
                self._level = SeverityLevel.ATTENTION
                self._steps_in_level = 0

        if self._level == SeverityLevel.ATTENTION:
            if aggregate_score >= self._cfg.warning_threshold:
                self._level = SeverityLevel.WARNING
                self._steps_in_level = 0

        if self._level == SeverityLevel.WARNING:
            confirm_needed = int(self._cfg.emergency_confirm_steps)
            if aggregate_score >= self._cfg.emergency_threshold:
                if confirm_needed <= 0:
                    # 즉시 전이 (기존 동작).
                    self._level = SeverityLevel.EMERGENCY
                    self._steps_in_level = 0
                else:
                    self._emergency_pending_steps += 1
                    if self._emergency_pending_steps >= confirm_needed:
                        self._level = SeverityLevel.EMERGENCY
                        self._steps_in_level = 0
                        self._emergency_pending_steps = 0
                    elif self._enable_transition_logs:
                        log.info(
                            "AggregateFSM emergency pending: %d/%d score=%.4f ts=%.3f",
                            self._emergency_pending_steps,
                            confirm_needed,
                            float(aggregate_score),
                            float(stream_ts),
                        )
            else:
                # Score 가 threshold 미만 → pending 리셋.
                if self._emergency_pending_steps > 0:
                    if self._enable_transition_logs:
                        log.info(
                            "AggregateFSM emergency pending reset: was %d/%d score=%.4f < thr=%.4f ts=%.3f",
                            self._emergency_pending_steps,
                            int(self._cfg.emergency_confirm_steps),
                            float(aggregate_score),
                            float(self._cfg.emergency_threshold),
                            float(stream_ts),
                        )
                    self._emergency_pending_steps = 0

        # WARNING 이탈 시 pending 리셋 (하강 또는 확정 후).
        if self._level != SeverityLevel.WARNING:
            self._emergency_pending_steps = 0

        # --- Downward transitions (require hold) ---
        if self._steps_in_level >= self._cfg.hold_steps:
            if self._level == SeverityLevel.EMERGENCY:
                if aggregate_score < self._cfg.warning_down_threshold:
                    self._level = SeverityLevel.WARNING
                    self._steps_in_level = 0
            elif self._level == SeverityLevel.WARNING:
                if aggregate_score < self._cfg.attention_down_threshold:
                    self._level = SeverityLevel.ATTENTION
                    self._steps_in_level = 0
            elif self._level == SeverityLevel.ATTENTION:
                if aggregate_score < self._cfg.normal_threshold:
                    self._level = SeverityLevel.NORMAL
                    self._steps_in_level = 0

        if self._level != prev:
            if self._enable_transition_logs:
                log.info(
                    (
                        "AggregateFSM transition: %s->%s score=%.4f "
                        "thr(attn=%.4f warn=%.4f emerg=%.4f normal_dn=%.4f attn_dn=%.4f warn_dn=%.4f) "
                        "hold_steps=%d steps_before=%d active_categories=%s repeat_categories=%s ts=%.3f"
                    ),
                    prev.value,
                    self._level.value,
                    float(aggregate_score),
                    float(self._cfg.attention_threshold),
                    float(self._cfg.warning_threshold),
                    float(self._cfg.emergency_threshold),
                    float(self._cfg.normal_threshold),
                    float(self._cfg.attention_down_threshold),
                    float(self._cfg.warning_down_threshold),
                    int(self._cfg.hold_steps),
                    int(steps_before),
                    dict(active_categories),
                    dict(repeat_categories or {}),
                    float(stream_ts),
                )
            return SeverityTransition(
                prev_level=prev,
                new_level=self._level,
                aggregate_score=aggregate_score,
                active_categories=dict(active_categories),
                repeat_categories=dict(repeat_categories or {}),
                stream_ts=stream_ts,
            )
        return None


@dataclass
class _RepeatTracker:
    cfg: RepeatConfig
    buf: List[int]
    idx: int
    total: int
    repeat_latch_remaining: int

    @classmethod
    def create(cls, cfg: RepeatConfig) -> "_RepeatTracker":
        n = max(1, int(cfg.window_steps))
        return cls(cfg=cfg, buf=[0] * n, idx=0, total=0, repeat_latch_remaining=0)

    def step(self, *, active_hit: bool) -> None:
        if not self.cfg.enabled:
            self.repeat_latch_remaining = 0
            return

        old = int(self.buf[self.idx])
        new = 1 if active_hit else 0
        self.buf[self.idx] = new
        self.idx = (self.idx + 1) % len(self.buf)
        self.total += new - old

        if self.repeat_latch_remaining > 0:
            self.repeat_latch_remaining -= 1

        if self.total >= int(self.cfg.min_active_hits):
            self.repeat_latch_remaining = max(
                self.repeat_latch_remaining,
                int(self.cfg.repeat_latch_steps),
            )


# ---------------------------------------------------------------------------
# Orchestrator
# ---------------------------------------------------------------------------

class EventDetector:
    """EMA + 종류별 FSM + 종합 FSM 오케스트레이터.

    순수 로직. 스레딩/큐 없이 단위 테스트 가능.
    """

    def __init__(self, config: EventDetectionConfig) -> None:
        self._config = config
        self._enable_transition_logs = bool(config.enable_fsm_transition_logs)
        self._class_fsms: Dict[str, ClassFsm] = {}
        self._category_specs: Dict[str, CategorySpec] = {}
        self._repeat_trackers: Dict[str, _RepeatTracker] = {}
        self._cooccur_latch_remaining: Dict[str, int] = {}

        for cat in config.categories:
            self._category_specs[cat.name] = cat
            self._repeat_trackers[cat.name] = _RepeatTracker.create(cat.repeat)
            self._cooccur_latch_remaining[cat.name] = 0
            for cls in cat.classes:
                self._class_fsms[cls.label] = ClassFsm(
                    cls,
                    cat.name,
                    enable_transition_logs=self._enable_transition_logs,
                )

        # level_residual 모드 라벨 식별 (가상 클래스).
        self._level_residual_labels: set = set()
        for cat in config.categories:
            if cat.mode == "level_residual":
                for cls in cat.classes:
                    self._level_residual_labels.add(cls.label)

        self._aggregate_fsm = AggregateFsm(
            config.aggregate,
            enable_transition_logs=self._enable_transition_logs,
        )
        self._first_call = True

    @property
    def severity_level(self) -> SeverityLevel:
        return self._aggregate_fsm.level

    def process_scores(
        self,
        class_scores: Dict[str, float],
        stream_ts: float,
        *,
        rms_dbfs: Optional[float] = None,
    ) -> Tuple[List[ClassFsmTransition], Optional[SeverityTransition]]:
        """한 프레임의 class_scores 처리.

        Returns:
            (per-class 전이 목록, Optional severity 전이)
        """

        # 첫 호출 시 설정된 라벨이 실제 class_scores 에 있는지 확인.
        # level_residual 가상 라벨은 YAMNet에 없으므로 제외.
        if self._first_call:
            self._first_call = False
            missing = [
                l for l in self._class_fsms
                if l not in class_scores and l not in self._level_residual_labels
            ]
            if missing:
                log.warning(
                    "EventDetector: configured labels not found in class_scores: %s",
                    missing,
                )

        # --- Level gate (global) ---
        if rms_dbfs is None:
            weight = 1.0
            onset_allowed = True
            silence = False
        else:
            gate = self._config.level_gate
            weight = gate.score_weight(float(rms_dbfs))
            onset_allowed = float(rms_dbfs) >= float(gate.min_rms_db_for_onset)
            silence = float(rms_dbfs) <= float(gate.silence_rms_db)

        decay_hold_scale = self._config.level_gate.silence_decay_hold_scale if silence else 1.0

        # --- Co-occur evidence latch (category-level) ---
        # If multiple labels in the same category are strong in this frame,
        # extend a short category evidence latch and propagate it to class latch.
        for cat in list(self._cooccur_latch_remaining):
            if self._cooccur_latch_remaining[cat] > 0:
                self._cooccur_latch_remaining[cat] -= 1

        for cat_name, cat_spec in self._category_specs.items():
            cc = cat_spec.cooccur_latch
            if not cc.enabled:
                continue
            strong_hits = 0
            thr = float(cc.score_threshold)
            for lbl in cat_spec.classes:
                raw = float(class_scores.get(lbl.label, 0.0))
                eff = raw * float(weight)
                if eff >= thr:
                    strong_hits += 1
            if strong_hits >= int(cc.min_labels):
                self._cooccur_latch_remaining[cat_name] = max(
                    self._cooccur_latch_remaining.get(cat_name, 0),
                    int(cc.latch_steps),
                )

        # --- Per-class FSM step ---
        class_transitions: List[ClassFsmTransition] = []
        weighted_scores: Dict[str, float] = {
            label: float(class_scores.get(label, 0.0)) * float(weight)
            for label in self._class_fsms
        }

        # --- Level-residual synthetic scores ---
        # 소리가 크지만 설정된 클래스에 해당하지 않을 때 가상 점수 생성.
        if self._level_residual_labels:
            max_known = 0.0
            for lbl, sc in weighted_scores.items():
                if lbl not in self._level_residual_labels and sc > max_known:
                    max_known = sc
            for lbl in self._level_residual_labels:
                cat_name = self._class_fsms[lbl].category
                lr = self._category_specs[cat_name].level_residual
                if rms_dbfs is not None and float(rms_dbfs) >= float(lr.min_rms_db):
                    denom = float(lr.rms_ceil_db) - float(lr.rms_floor_db)
                    if denom > 1e-9:
                        level_factor = max(0.0, min(1.0,
                            (float(rms_dbfs) - float(lr.rms_floor_db)) / denom,
                        ))
                    else:
                        level_factor = 1.0
                    weighted_scores[lbl] = level_factor * (1.0 - max_known)
                else:
                    weighted_scores[lbl] = 0.0

        for label, fsm in self._class_fsms.items():
            cat_latch = int(self._cooccur_latch_remaining.get(fsm.category, 0))
            if cat_latch > 0:
                fsm.extend_latch(cat_latch)
            eff = float(weighted_scores.get(label, 0.0))
            transition = fsm.step(
                eff,
                stream_ts,
                peer_scores=weighted_scores,
                rms_dbfs=rms_dbfs,
                onset_allowed=onset_allowed,
                decay_hold_scale=decay_hold_scale,
            )
            if transition is not None:
                class_transitions.append(transition)

        # --- Category best states + best FSM per category ---
        best_state_by_cat: Dict[str, ClassFsmState] = {
            name: ClassFsmState.IDLE for name in self._category_specs
        }
        best_fsm_by_cat: Dict[str, Optional[ClassFsm]] = {
            name: None for name in self._category_specs
        }
        for fsm in self._class_fsms.values():
            cat = fsm.category
            cur = best_state_by_cat.get(cat, ClassFsmState.IDLE)
            if _STATE_RANK[fsm.state] > _STATE_RANK[cur]:
                best_state_by_cat[cat] = fsm.state
                best_fsm_by_cat[cat] = fsm

        # --- Repeat tracking ---
        repeat_cats: Dict[str, bool] = {}
        for cat, best_state in best_state_by_cat.items():
            tr = self._repeat_trackers.get(cat)
            if tr is None:
                continue
            tr.step(active_hit=(best_state == ClassFsmState.ACTIVE))
            if tr.repeat_latch_remaining > 0:
                repeat_cats[cat] = True

        # --- Aggregate score (category MAX + repeat latch + score influence) ---
        # Also apply soft_policy.no_confirm_alone: soft-only activity caps at WARNING threshold.
        score_influence = float(self._config.aggregate.score_influence)
        agg_score = 0.0
        any_nonsoft = False
        any_soft = False
        active_cats: Dict[str, str] = {}
        category_contribs: Dict[str, float] = {}
        for cat, best_state in best_state_by_cat.items():
            if best_state != ClassFsmState.IDLE:
                active_cats[cat] = best_state.value

            spec = self._category_specs[cat]
            mult = _STATE_MULTIPLIER[best_state]
            if repeat_cats.get(cat, False):
                mult = max(mult, 1.0)

            # score_influence: smoothed_score 를 기여에 반영.
            best_fsm = best_fsm_by_cat.get(cat)
            if score_influence > 0.0 and best_fsm is not None:
                smoothed = float(best_fsm.smoothed_score)
                score_factor = (1.0 - score_influence) + score_influence * smoothed
            else:
                score_factor = 1.0

            # sustained_escalation: ACTIVE 지속 시 기여 배수 증가.
            escalation_mult = 1.0
            esc_cfg = spec.sustained_escalation
            if esc_cfg.enabled and best_fsm is not None:
                dur = best_fsm.active_duration
                for tier in esc_cfg.tiers:
                    if dur >= tier.after_steps:
                        escalation_mult = tier.multiplier

            contrib = float(spec.severity_weight) * float(mult) * score_factor * escalation_mult
            category_contribs[cat] = float(contrib)
            agg_score += contrib

            if self._enable_transition_logs and escalation_mult > 1.0 and best_fsm is not None:
                log.info(
                    "\033[1;31mSustained escalation: category=%s label=%s "
                    "active_duration=%d escalation_mult=%.2f "
                    "contrib=%.4f (base=%.4f) ts=%.3f\033[0m",
                    cat,
                    best_fsm.label,
                    best_fsm.active_duration,
                    escalation_mult,
                    float(contrib),
                    float(spec.severity_weight) * float(mult) * score_factor,
                    float(stream_ts),
                )

            if contrib > 0.0:
                if bool(spec.soft_policy.no_confirm_alone):
                    any_soft = True
                else:
                    any_nonsoft = True

        if any_soft and not any_nonsoft:
            cap = float(self._config.aggregate.warning_threshold) - 1e-6
            agg_score = min(float(agg_score), cap)

        severity_transition = self._aggregate_fsm.step(
            float(agg_score),
            stream_ts,
            active_cats,
            repeat_categories=repeat_cats,
        )

        if severity_transition is not None and self._enable_transition_logs:
            log.info(
                "EventDetector aggregate detail: level=%s score=%.4f category_contribs=%s active_categories=%s repeat_categories=%s ts=%.3f",
                severity_transition.new_level.value,
                float(agg_score),
                dict(category_contribs),
                dict(active_cats),
                dict(repeat_cats),
                float(stream_ts),
            )

        return class_transitions, severity_transition

    def is_category_active(self, category_name: str) -> bool:
        """특정 카테고리의 best class가 ONSET/ACTIVE 상태인지 확인."""
        for fsm in self._class_fsms.values():
            if fsm.category == category_name and fsm.state in (
                ClassFsmState.ONSET,
                ClassFsmState.ACTIVE,
            ):
                return True
        return False

    def get_snapshot(self) -> Dict[str, Any]:
        """현재 detector 상태 스냅샷 (디버깅/모니터링용)."""

        best_state_by_cat: Dict[str, ClassFsmState] = {
            name: ClassFsmState.IDLE for name in self._category_specs
        }
        best_fsm_by_cat: Dict[str, Optional[ClassFsm]] = {
            name: None for name in self._category_specs
        }
        for fsm in self._class_fsms.values():
            cat = fsm.category
            cur = best_state_by_cat.get(cat, ClassFsmState.IDLE)
            if _STATE_RANK[fsm.state] > _STATE_RANK[cur]:
                best_state_by_cat[cat] = fsm.state
                best_fsm_by_cat[cat] = fsm

        repeat_cats = {
            cat: True
            for cat, tr in self._repeat_trackers.items()
            if tr.repeat_latch_remaining > 0
        }

        score_influence = float(self._config.aggregate.score_influence)
        agg_score = 0.0
        any_soft = False
        any_nonsoft = False
        for cat, best_state in best_state_by_cat.items():
            spec = self._category_specs[cat]
            mult = _STATE_MULTIPLIER[best_state]
            if repeat_cats.get(cat, False):
                mult = max(mult, 1.0)
            best_fsm = best_fsm_by_cat.get(cat)
            if score_influence > 0.0 and best_fsm is not None:
                smoothed = float(best_fsm.smoothed_score)
                score_factor = (1.0 - score_influence) + score_influence * smoothed
            else:
                score_factor = 1.0
            escalation_mult = 1.0
            esc_cfg = spec.sustained_escalation
            if esc_cfg.enabled and best_fsm is not None:
                dur = best_fsm.active_duration
                for tier in esc_cfg.tiers:
                    if dur >= tier.after_steps:
                        escalation_mult = tier.multiplier
            contrib = float(spec.severity_weight) * float(mult) * score_factor * escalation_mult
            agg_score += contrib
            if contrib > 0.0:
                if bool(spec.soft_policy.no_confirm_alone):
                    any_soft = True
                else:
                    any_nonsoft = True

        if any_soft and not any_nonsoft:
            cap = float(self._config.aggregate.warning_threshold) - 1e-6
            agg_score = min(float(agg_score), cap)

        return {
            "severity_level": self._aggregate_fsm.level.value,
            "aggregate_score": float(agg_score),
            "repeat_categories": dict(repeat_cats),
            "class_states": {
                label: {
                    "state": fsm.state.value,
                    "smoothed_score": round(fsm.smoothed_score, 4),
                    "peak_hold_score": round(getattr(fsm, "peak_hold_score", 0.0), 4),
                    "active_duration": fsm.active_duration,
                    "category": fsm.category,
                }
                for label, fsm in self._class_fsms.items()
                if fsm.state != ClassFsmState.IDLE
            },
        }
