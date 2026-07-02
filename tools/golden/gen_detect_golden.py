"""Golden fixture generator — detect (EventDetector) parity.

Python 원본(acu_sed)을 **import만** 하여(원본 불변) 결정적 시나리오를
EventDetector.process_scores 에 통과시키고, 프레임별 결과를 JSONL 골든으로 덤프한다.

- 원본은 수정하지 않는다. 이 스크립트는 Python/src 밖(tools/golden/)에 있다.
- 출력: go_port/testdata/detect/<scenario>/{config.json, input.jsonl, expected.jsonl}
- detect 로직은 순수 float64 파이썬(수치에 numpy 미사용)이라 머신 무관하게 재현된다.

실행:
    python3 tools/golden/gen_detect_golden.py
    (conda py310 환경 권장: conda activate py310)
"""

from __future__ import annotations

import dataclasses
import json
from pathlib import Path
import sys

_REPO_ROOT = Path(__file__).resolve().parents[2]
_PY_SRC = _REPO_ROOT / "Python" / "src"
if str(_PY_SRC) not in sys.path:
    sys.path.insert(0, str(_PY_SRC))

from acu_sed.event_detection import EventDetector  # noqa: E402
from acu_sed.event_detection_config import (  # noqa: E402
    AggregateFsmConfig,
    CategorySpec,
    ClassSpec,
    CooccurLatchConfig,
    EventDetectionConfig,
    LevelGateConfig,
    LevelResidualConfig,
    RepeatConfig,
    SoftPolicyConfig,
    SubpatternBonusConfig,
    SubpatternRule,
    SustainedEscalationConfig,
    SustainedEscalationTier,
    default_emergency_categories,
)

OUT_ROOT = _REPO_ROOT / "go_port" / "testdata" / "detect"


# ── 결정적 테스트용 클래스/aggregate 기본값 ──────────────────────────────
def _cls(label: str) -> ClassSpec:
    """스무딩/디바운싱 제거한 결정적 클래스 스펙."""
    return ClassSpec(
        label=label,
        ema_alpha=1.0,          # no smoothing
        onset_threshold=0.3,
        active_threshold=0.3,
        decay_threshold=0.15,
        idle_threshold=0.1,
        onset_hold_steps=1,
        decay_hold_steps=2,
    )


def _agg(**kw) -> AggregateFsmConfig:
    base = dict(
        attention_threshold=1.0,
        warning_threshold=2.0,
        emergency_threshold=3.0,
        normal_threshold=0.5,
        attention_down_threshold=1.0,
        warning_down_threshold=2.0,
        hold_steps=2,
    )
    base.update(kw)
    return AggregateFsmConfig(**base)


# ── 시나리오 정의: (name, config, [(stream_ts, class_scores), ...]) ──────
def _seq_ramp_decay(labels, high, ts0=0.48, hop=0.48, hold=5, decay=8):
    """labels 를 hold 스텝 동안 high 로 올리고 decay 스텝 동안 0 으로."""
    frames = []
    ts = ts0
    for _ in range(hold):
        frames.append((round(ts, 4), {l: high for l in labels}))
        ts = round(ts + hop, 4)
    for _ in range(decay):
        frames.append((round(ts, 4), {l: 0.0 for l in labels}))
        ts = round(ts + hop, 4)
    return frames


def scenarios():
    # 1) siren + gunshot 램프/디케이 (NORMAL→…→EMERGENCY→하강)
    cfg1 = EventDetectionConfig(
        categories=(
            CategorySpec(name="test_siren", severity_weight=2.0, classes=(_cls("Siren"),)),
            CategorySpec(name="test_gunshot", severity_weight=3.0, classes=(_cls("Gunshot, gunfire"),)),
        ),
        aggregate=_agg(),
        enable_fsm_transition_logs=False,
    )
    seq1 = [
        (0.48, {"Siren": 0.5, "Gunshot, gunfire": 0.0}),
        (0.96, {"Siren": 0.5, "Gunshot, gunfire": 0.0}),
        (1.44, {"Siren": 0.5, "Gunshot, gunfire": 0.5}),
        (1.92, {"Siren": 0.5, "Gunshot, gunfire": 0.5}),
        (2.40, {"Siren": 0.5, "Gunshot, gunfire": 0.5}),
    ]
    ts = 2.88
    for _ in range(8):
        seq1.append((round(ts, 4), {"Siren": 0.0, "Gunshot, gunfire": 0.0}))
        ts = round(ts + 0.48, 4)
    yield "siren_gunshot_ramp", cfg1, seq1

    # 2) emergency_confirm_steps=2 지연 확정
    cfg2 = EventDetectionConfig(
        categories=(
            CategorySpec(name="test_siren", severity_weight=2.0, classes=(_cls("Siren"),)),
            CategorySpec(name="test_gunshot", severity_weight=3.0, classes=(_cls("Gunshot, gunfire"),)),
        ),
        aggregate=_agg(emergency_confirm_steps=2),
        enable_fsm_transition_logs=False,
    )
    seq2 = [
        (0.48, {"Siren": 0.5, "Gunshot, gunfire": 0.0}),
        (0.96, {"Siren": 0.5, "Gunshot, gunfire": 0.0}),
        (1.44, {"Siren": 0.5, "Gunshot, gunfire": 0.5}),
        (1.92, {"Siren": 0.5, "Gunshot, gunfire": 0.5}),
        (2.40, {"Siren": 0.5, "Gunshot, gunfire": 0.5}),
    ]
    yield "emergency_confirm", cfg2, seq2

    # 3) 실제 프리셋(default_emergency_categories) — Siren 램프/디케이로 광범위 경로
    cfg3 = EventDetectionConfig(
        categories=default_emergency_categories(),
        aggregate=AggregateFsmConfig(),
        enable_fsm_transition_logs=False,
    )
    seq3 = _seq_ramp_decay(["Siren"], 0.8, hold=6, decay=8)
    yield "preset_siren_ramp", cfg3, seq3

    # ── 보조 메커니즘 시나리오(골든 3종이 안 다루는 경로) ──────────────────
    yield from _mechanism_scenarios()


def _mech_cls(label, **kw):
    """결정적(ema_alpha=1.0) 클래스 스펙 + override."""
    base = dict(
        label=label, ema_alpha=1.0,
        onset_threshold=0.3, active_threshold=0.3,
        decay_threshold=0.15, idle_threshold=0.1,
        onset_hold_steps=1, decay_hold_steps=2,
    )
    base.update(kw)
    return ClassSpec(**base)


def _mechanism_scenarios():
    # 4) subpattern bonus (additive): Support가 강하면 Siren raw_eff = raw + weight.
    siren_add = _mech_cls(
        "Siren",
        subpattern_bonus=SubpatternBonusConfig(
            enabled=True, mode="additive", require_anchor_recent=True,
            post_onset_window_steps=8, min_rms_db=-45.0, bonus_cap=0.18,
            rules=(SubpatternRule(any_of=("Support",), min_score=0.2, weight=0.15),),
        ),
    )
    cfg4 = EventDetectionConfig(
        categories=(
            CategorySpec(name="main", severity_weight=2.0,
                         classes=(siren_add, _mech_cls("Support"))),
        ),
        aggregate=_agg(), enable_fsm_transition_logs=False,
    )
    seq4 = [
        (0.48, {"Siren": 0.35, "Support": 0.0}),   # IDLE→ONSET (anchor 미형성, bonus 0)
        (0.96, {"Siren": 0.25, "Support": 0.5}),   # ONSET, bonus +0.15 → 0.40 → ACTIVE
        (1.44, {"Siren": 0.25, "Support": 0.5}),   # ACTIVE 유지
        (1.92, {"Siren": 0.25, "Support": 0.0}),   # bonus 0 → 0.25 < decay? 유지/디케이
        (2.40, {"Siren": 0.0, "Support": 0.0}),
    ]
    yield "subpattern_additive", cfg4, seq4

    # 5) subpattern bonus (multiplicative): raw_eff = raw*(1+weight).
    siren_mul = _mech_cls(
        "Siren",
        subpattern_bonus=SubpatternBonusConfig(
            enabled=True, mode="multiplicative", require_anchor_recent=True,
            post_onset_window_steps=8, min_rms_db=-45.0, bonus_cap=0.5,
            rules=(SubpatternRule(any_of=("Support",), min_score=0.2, weight=0.4),),
        ),
    )
    cfg5 = EventDetectionConfig(
        categories=(
            CategorySpec(name="main", severity_weight=2.0,
                         classes=(siren_mul, _mech_cls("Support"))),
        ),
        aggregate=_agg(), enable_fsm_transition_logs=False,
    )
    seq5 = [
        (0.48, {"Siren": 0.35, "Support": 0.0}),
        (0.96, {"Siren": 0.25, "Support": 0.5}),   # 0.25*(1+0.4)=0.35 → ACTIVE
        (1.44, {"Siren": 0.25, "Support": 0.5}),
        (1.92, {"Siren": 0.0, "Support": 0.0}),
    ]
    yield "subpattern_multiplicative", cfg5, seq5

    # 6) cooccur latch: 같은 카테고리 2 라벨 동시 강함 → class latch 연장(IDLE 복귀 지연).
    cfg6 = EventDetectionConfig(
        categories=(
            CategorySpec(
                name="glass", severity_weight=2.0,
                classes=(_mech_cls("Glass", recent_latch_steps=1),
                         _mech_cls("Smash", recent_latch_steps=1)),
                cooccur_latch=CooccurLatchConfig(
                    enabled=True, min_labels=2, latch_steps=6, score_threshold=0.25),
            ),
        ),
        aggregate=_agg(), enable_fsm_transition_logs=False,
    )
    seq6 = [
        (0.48, {"Glass": 0.5, "Smash": 0.5}),   # 둘 다 강함 → cooccur latch 6
        (0.96, {"Glass": 0.0, "Smash": 0.0}),   # 신호 사라져도 latch로 유지
        (1.44, {"Glass": 0.0, "Smash": 0.0}),
        (1.92, {"Glass": 0.0, "Smash": 0.0}),
        (2.40, {"Glass": 0.0, "Smash": 0.0}),
        (2.88, {"Glass": 0.0, "Smash": 0.0}),
        (3.36, {"Glass": 0.0, "Smash": 0.0}),
    ]
    yield "cooccur_latch", cfg6, seq6

    # 7) repeat: window 내 ACTIVE hit>=2 → repeat_latch → mult=max(mult,1.0).
    cfg7 = EventDetectionConfig(
        categories=(
            CategorySpec(
                name="gun", severity_weight=3.0,
                classes=(_mech_cls("Gunshot, gunfire", decay_hold_steps=1, recent_latch_steps=1),),
                repeat=RepeatConfig(enabled=True, window_steps=4,
                                    min_active_hits=2, repeat_latch_steps=5),
            ),
        ),
        aggregate=_agg(), enable_fsm_transition_logs=False,
    )
    seq7 = [
        (0.48, {"Gunshot, gunfire": 0.5}),   # ACTIVE hit1
        (0.96, {"Gunshot, gunfire": 0.0}),   # decay
        (1.44, {"Gunshot, gunfire": 0.5}),   # ACTIVE hit2 → repeat 확정
        (1.92, {"Gunshot, gunfire": 0.0}),   # decay이지만 repeat로 mult 1.0
        (2.40, {"Gunshot, gunfire": 0.0}),
        (2.88, {"Gunshot, gunfire": 0.0}),
    ]
    yield "repeat_latch", cfg7, seq7

    # 8) level gate: weight 감쇠 + onset 금지(rms<min) + silence decay 단축.
    cfg8 = EventDetectionConfig(
        categories=(
            CategorySpec(name="main", severity_weight=2.0, classes=(_mech_cls("Siren"),)),
        ),
        aggregate=_agg(),
        level_gate=LevelGateConfig(
            min_rms_db_for_onset=-40.0, silence_rms_db=-60.0,
            weight_lmin_db=-55.0, weight_lmax_db=-18.0, silence_decay_hold_scale=0.5),
        enable_fsm_transition_logs=False,
    )
    seq8 = [
        (0.48, {"Siren": 0.9}, -50.0),   # rms<-40 → onset 금지(eff 높아도 ONSET 불가)
        (0.96, {"Siren": 0.9}, -30.0),   # onset 허용, weight=(−30+55)/37≈0.6757 → eff≈0.608
        (1.44, {"Siren": 0.9}, -30.0),
        (1.92, {"Siren": 0.0}, -65.0),   # silence → decay_hold_scale 0.5
        (2.40, {"Siren": 0.0}, -65.0),
        (2.88, {"Siren": 0.0}, -65.0),
    ]
    yield "level_gate", cfg8, seq8

    # 9) level_residual: 합성 점수 = level_factor*(1-max_known).
    cfg9 = EventDetectionConfig(
        categories=(
            CategorySpec(name="known", severity_weight=1.0, classes=(_mech_cls("Siren"),)),
            CategorySpec(
                name="resid", severity_weight=2.0, mode="level_residual",
                classes=(_mech_cls("Residual"),),
                level_residual=LevelResidualConfig(min_rms_db=-25.0, rms_floor_db=-30.0, rms_ceil_db=-8.0),
            ),
        ),
        aggregate=_agg(), enable_fsm_transition_logs=False,
    )
    seq9 = [
        (0.48, {"Siren": 0.0, "Residual": 0.0}, -10.0),  # 큰 소리, known 낮음 → residual 합성 큼
        (0.96, {"Siren": 0.0, "Residual": 0.0}, -10.0),
        (1.44, {"Siren": 0.6, "Residual": 0.0}, -10.0),  # known 커짐 → residual 축소
        (1.92, {"Siren": 0.0, "Residual": 0.0}, -40.0),  # rms<min → residual 0
    ]
    yield "level_residual", cfg9, seq9

    # 10) sustained escalation: ACTIVE 지속 → tier multiplier.
    cfg10 = EventDetectionConfig(
        categories=(
            CategorySpec(
                name="main", severity_weight=1.0,
                classes=(_mech_cls("Siren"),),
                sustained_escalation=SustainedEscalationConfig(
                    enabled=True,
                    tiers=(SustainedEscalationTier(after_steps=2, multiplier=1.5),
                           SustainedEscalationTier(after_steps=4, multiplier=2.0)),
                ),
            ),
        ),
        aggregate=_agg(), enable_fsm_transition_logs=False,
    )
    seq10 = [(round(0.48 * (i + 1), 4), {"Siren": 0.8}) for i in range(6)]
    yield "sustained_escalation", cfg10, seq10

    # 11) soft policy: soft-only 카테고리 단독은 warning_threshold-1e-6로 캡.
    cfg11 = EventDetectionConfig(
        categories=(
            CategorySpec(name="soft", severity_weight=3.0,
                         classes=(_mech_cls("Siren"),),
                         soft_policy=SoftPolicyConfig(no_confirm_alone=True)),
        ),
        aggregate=_agg(), enable_fsm_transition_logs=False,
    )
    seq11 = [
        (0.48, {"Siren": 0.8}),
        (0.96, {"Siren": 0.8}),
        (1.44, {"Siren": 0.8}),
    ]
    yield "soft_policy_cap", cfg11, seq11

    # 12) score_influence: contrib = weight*mult*((1-si)+si*smoothed). ema_alpha<1로 smoothed 변화.
    cfg12 = EventDetectionConfig(
        categories=(
            CategorySpec(name="main", severity_weight=2.0,
                         classes=(_mech_cls("Siren", ema_alpha=0.5),)),
        ),
        aggregate=_agg(score_influence=0.5),
        enable_fsm_transition_logs=False,
    )
    seq12 = [
        (0.48, {"Siren": 0.6}),
        (0.96, {"Siren": 0.6}),
        (1.44, {"Siren": 0.6}),
        (1.92, {"Siren": 0.6}),
    ]
    yield "score_influence", cfg12, seq12


# ── 직렬화 헬퍼 ─────────────────────────────────────────────────────────
def _transition_to_dict(t):
    return {
        "label": t.label,
        "category": t.category,
        "prev_state": t.prev_state.value,
        "new_state": t.new_state.value,
        "smoothed_score": t.smoothed_score,
        "raw_score": t.raw_score,
        "stream_ts": t.stream_ts,
    }


def _severity_to_dict(s):
    if s is None:
        return None
    return {
        "prev_level": s.prev_level.value,
        "new_level": s.new_level.value,
        "aggregate_score": s.aggregate_score,
        "active_categories": dict(s.active_categories),
        "repeat_categories": dict(s.repeat_categories),
        "stream_ts": s.stream_ts,
    }


def run_scenario(name, config, seq):
    out_dir = OUT_ROOT / name
    out_dir.mkdir(parents=True, exist_ok=True)

    # config.json — Go 가 동일 파라미터로 재현하도록 (frozen dataclass → dict)
    (out_dir / "config.json").write_text(
        json.dumps(dataclasses.asdict(config), ensure_ascii=False, indent=2),
        encoding="utf-8",
    )

    detector = EventDetector(config)
    with (out_dir / "input.jsonl").open("w", encoding="utf-8") as fin, \
         (out_dir / "expected.jsonl").open("w", encoding="utf-8") as fout:
        for i, frame in enumerate(seq):
            # frame = (ts, scores) 또는 (ts, scores, rms_dbfs).
            ts, scores = frame[0], frame[1]
            rms = frame[2] if len(frame) > 2 else None
            fin.write(json.dumps(
                {"frame": i, "stream_ts": ts, "class_scores": scores, "rms_dbfs": rms},
                ensure_ascii=False,
            ) + "\n")

            cts, sev = detector.process_scores(scores, ts, rms_dbfs=rms)
            snap = detector.get_snapshot()
            fout.write(json.dumps(
                {
                    "frame": i,
                    "stream_ts": ts,
                    "class_transitions": [_transition_to_dict(t) for t in cts],
                    "severity_transition": _severity_to_dict(sev),
                    "snapshot": {
                        "severity_level": snap["severity_level"],
                        "aggregate_score": snap["aggregate_score"],
                        "repeat_categories": snap["repeat_categories"],
                        "class_states": snap["class_states"],
                    },
                },
                ensure_ascii=False,
            ) + "\n")
    return out_dir, len(seq)


def main():
    OUT_ROOT.mkdir(parents=True, exist_ok=True)
    manifest = []
    for name, cfg, seq in scenarios():
        out_dir, n = run_scenario(name, cfg, seq)
        rel = out_dir.relative_to(_REPO_ROOT)
        manifest.append({"scenario": name, "frames": n, "dir": str(rel)})
        print(f"  [{name}] {n} frames → {rel}")
    (OUT_ROOT / "manifest.json").write_text(
        json.dumps(manifest, ensure_ascii=False, indent=2), encoding="utf-8"
    )
    print(f"golden generated: {len(manifest)} scenario(s) → {OUT_ROOT.relative_to(_REPO_ROOT)}")


if __name__ == "__main__":
    main()
