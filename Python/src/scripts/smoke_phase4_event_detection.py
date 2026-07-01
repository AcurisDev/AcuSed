"""Phase 4 deterministic smoke: EventDetector (EMA + FSM) on synthetic scores.

No model or audio required -- feeds synthetic ``sed_score`` messages directly
into the EventDetector and verifies that per-class FSM transitions and
aggregate severity changes occur as expected.
"""

from __future__ import annotations

import queue
import sys
import threading
from pathlib import Path

# Allow running this script directly without installing the package.
_REPO_ROOT = Path(__file__).resolve().parents[1]
if str(_REPO_ROOT) not in sys.path:
    sys.path.insert(0, str(_REPO_ROOT))

from acu_sed.config import Settings
from acu_sed.event_detection import (
    ClassFsmState,
    EventDetector,
    SeverityLevel,
)
from acu_sed.event_detection_config import (
    AggregateFsmConfig,
    CategorySpec,
    ClassSpec,
    EventDetectionConfig,
)
from acu_sed.messages import normalize_message
from acu_sed.runtime_wiring import build_runtime
from acu_sed.threading_runtime import ThreadContext
from acu_sed.threads.event_detection_thread import run_event_detection_thread


# ── Helpers ────────────────────────────────────────────────────────────────

def _make_sed_score_msg(stream_ts: float, class_scores: dict[str, float]) -> dict:
    return normalize_message(
        {
            "window_start_ts": stream_ts - 0.96,
            "window_end_ts": stream_ts,
            "peak": 0.5,
            "rms": 0.3,
            "peak_dbfs": -6.0,
            "rms_dbfs": -10.0,
            "class_scores": class_scores,
            "lag_s": 0.0,
        },
        msg_type="sed_score",
        stream_ts=stream_ts,
    )


# ── Test 1: Pure-logic EventDetector (no threading) ───────────────────────

def test_event_detector_pure() -> None:
    """Test EMA + ClassFSM + AggregateFSM without threads/queues."""

    config = EventDetectionConfig(
        categories=(
            CategorySpec(
                name="test_siren",
                severity_weight=2.0,
                classes=(
                    ClassSpec(
                        label="Siren",
                        ema_alpha=1.0,          # no smoothing for deterministic test
                        onset_threshold=0.3,
                        active_threshold=0.3,
                        decay_threshold=0.15,
                        idle_threshold=0.1,
                        onset_hold_steps=1,      # fast for test
                        decay_hold_steps=2,
                    ),
                ),
            ),
            CategorySpec(
                name="test_gunshot",
                severity_weight=3.0,
                classes=(
                    ClassSpec(
                        label="Gunshot, gunfire",
                        ema_alpha=1.0,
                        onset_threshold=0.3,
                        active_threshold=0.3,
                        decay_threshold=0.15,
                        idle_threshold=0.1,
                        onset_hold_steps=1,
                        decay_hold_steps=2,
                    ),
                ),
            ),
        ),
        aggregate=AggregateFsmConfig(
            attention_threshold=1.0,
            warning_threshold=2.0,
            emergency_threshold=3.0,
            normal_threshold=0.5,
            attention_down_threshold=1.0,
            warning_down_threshold=2.0,
            hold_steps=2,
        ),
    )

    detector = EventDetector(config)
    assert detector.severity_level == SeverityLevel.NORMAL

    # --- Sequence: Siren ramps up ---
    # Step 0: Siren=0.5 → IDLE→ONSET; agg = 0.5*2.0 = 1.0 → NORMAL→ATTENTION
    ct, st = detector.process_scores(
        {"Siren": 0.5, "Gunshot, gunfire": 0.0}, stream_ts=0.48,
    )
    assert len(ct) == 1
    assert ct[0].label == "Siren"
    assert ct[0].new_state == ClassFsmState.ONSET
    assert st is not None
    assert st.new_level == SeverityLevel.ATTENTION
    print(f"  After step 0: severity={detector.severity_level.value}")

    # Step 1: Siren still 0.5 → ONSET→ACTIVE (onset_hold_steps=1 satisfied);
    # agg = 1.0*2.0 = 2.0 → ATTENTION→WARNING
    ct, st = detector.process_scores(
        {"Siren": 0.5, "Gunshot, gunfire": 0.0}, stream_ts=0.96,
    )
    siren_transitions = [t for t in ct if t.label == "Siren"]
    assert len(siren_transitions) == 1
    assert siren_transitions[0].new_state == ClassFsmState.ACTIVE
    print(f"  After step 1: severity={detector.severity_level.value}")

    # Step 2: Add gunshot → two simultaneous ACTIVE events
    ct, st = detector.process_scores(
        {"Siren": 0.5, "Gunshot, gunfire": 0.5}, stream_ts=1.44,
    )
    gunshot_transitions = [t for t in ct if t.label == "Gunshot, gunfire"]
    if gunshot_transitions:
        assert gunshot_transitions[0].new_state in (ClassFsmState.ONSET, ClassFsmState.ACTIVE)

    print(f"  After step 2: severity={detector.severity_level.value}")

    # Step 3: Both still high
    ct, st = detector.process_scores(
        {"Siren": 0.5, "Gunshot, gunfire": 0.5}, stream_ts=1.92,
    )
    print(f"  After step 3: severity={detector.severity_level.value}")

    # Step 4: Both still high -- severity should be high
    ct, st = detector.process_scores(
        {"Siren": 0.5, "Gunshot, gunfire": 0.5}, stream_ts=2.40,
    )
    print(f"  After step 4: severity={detector.severity_level.value}")
    # With both ACTIVE: agg = max(2.0) + max(3.0) = 5.0 >= emergency_threshold
    # Severity should eventually reach EMERGENCY

    # --- Decay: scores drop ---
    for i in range(8):
        ts = 2.88 + i * 0.48
        ct, st = detector.process_scores(
            {"Siren": 0.0, "Gunshot, gunfire": 0.0}, stream_ts=ts,
        )
        snap = detector.get_snapshot()
        print(f"  Decay step {i}: severity={snap['severity_level']}, active={snap['class_states']}")

    final_snap = detector.get_snapshot()
    print(f"  Final: severity={final_snap['severity_level']}")

    # After enough decay steps, severity should come back down.
    # (Exact path depends on hold_steps and decay timing.)
    print("  test_event_detector_pure: OK")


# ── Test 2: EventDetection Thread (threaded) ──────────────────────────────

def test_event_detection_thread() -> None:
    """Test the EventDetection Thread consuming sed_score messages."""

    config = EventDetectionConfig(
        categories=(
            CategorySpec(
                name="test_alarm",
                severity_weight=2.0,
                classes=(
                    ClassSpec(
                        label="Alarm",
                        ema_alpha=1.0,
                        onset_threshold=0.3,
                        active_threshold=0.3,
                        decay_threshold=0.15,
                        idle_threshold=0.1,
                        onset_hold_steps=1,
                        decay_hold_steps=2,
                    ),
                ),
            ),
        ),
        aggregate=AggregateFsmConfig(
            attention_threshold=1.0,
            warning_threshold=2.0,
            emergency_threshold=3.0,
            normal_threshold=0.5,
            attention_down_threshold=1.0,
            warning_down_threshold=2.0,
            hold_steps=2,
        ),
        poll_timeout_s=0.1,
        emit_class_events=True,
        emit_severity_events=True,
    )

    settings = Settings()
    wiring = build_runtime(settings)
    ctx = ThreadContext(stop_event=threading.Event())

    # Feed synthetic sed_score messages into sed_score_queue.
    num_steps = 10
    for i in range(num_steps):
        ts = (i + 1) * 0.48
        # First 5 steps: Alarm active; last 5: Alarm silent.
        alarm_score = 0.6 if i < 5 else 0.0
        msg = _make_sed_score_msg(ts, {"Alarm": alarm_score})
        wiring.sed_score_queue.put_nowait(msg, stream_ts=ts)

    # Run the event detection thread.
    run_event_detection_thread(
        ctx,
        sed_score_queue=wiring.sed_score_queue,
        event_output_queue=wiring.event_output_queue,
        on_system_event=wiring.system_bus.emit,
        config=config,
        thread_name="smoke_event_detection",
        max_steps=num_steps,
    )

    # Collect output events.
    events: list[dict] = []
    while True:
        try:
            events.append(wiring.event_output_queue.get_nowait())
        except queue.Empty:
            break

    print(f"  Received {len(events)} event(s):")
    for evt in events:
        print(f"    {evt.get('type')}: {evt}")

    # Verify we got at least some transitions.
    class_events = [e for e in events if e.get("type") == "class_event"]
    severity_events = [e for e in events if e.get("type") == "severity_change"]

    assert len(class_events) > 0, "expected at least one class_event"
    print(f"  class_events={len(class_events)}, severity_events={len(severity_events)}")

    # Verify class_event fields.
    for e in class_events:
        assert "label" in e
        assert "category" in e
        assert "prev_state" in e
        assert "new_state" in e
        assert "smoothed_score" in e
        assert "schema_version" in e
        assert "stream_ts" in e

    # Verify severity_change fields (if any).
    for e in severity_events:
        assert "prev_level" in e
        assert "new_level" in e
        assert "aggregate_score" in e
        assert "active_categories" in e
        assert "schema_version" in e

    print("  test_event_detection_thread: OK")


# ── Test 3: EMERGENCY escalation confirmation ────────────────────────────

def test_emergency_confirmation() -> None:
    """emergency_confirm_steps > 0 일 때 WARNING→EMERGENCY 가 지연되는지 확인."""

    config = EventDetectionConfig(
        categories=(
            CategorySpec(
                name="test_siren",
                severity_weight=2.0,
                classes=(
                    ClassSpec(
                        label="Siren",
                        ema_alpha=1.0,
                        onset_threshold=0.3,
                        active_threshold=0.3,
                        decay_threshold=0.15,
                        idle_threshold=0.1,
                        onset_hold_steps=1,
                        decay_hold_steps=2,
                    ),
                ),
            ),
            CategorySpec(
                name="test_gunshot",
                severity_weight=3.0,
                classes=(
                    ClassSpec(
                        label="Gunshot, gunfire",
                        ema_alpha=1.0,
                        onset_threshold=0.3,
                        active_threshold=0.3,
                        decay_threshold=0.15,
                        idle_threshold=0.1,
                        onset_hold_steps=1,
                        decay_hold_steps=2,
                    ),
                ),
            ),
        ),
        aggregate=AggregateFsmConfig(
            attention_threshold=1.0,
            warning_threshold=2.0,
            emergency_threshold=3.0,
            normal_threshold=0.5,
            attention_down_threshold=1.0,
            warning_down_threshold=2.0,
            hold_steps=2,
            emergency_confirm_steps=2,
        ),
    )

    detector = EventDetector(config)

    # Step 0: Siren ONSET → agg = 2.0*0.5 = 1.0 → ATTENTION
    detector.process_scores(
        {"Siren": 0.5, "Gunshot, gunfire": 0.0}, stream_ts=0.48,
    )
    assert detector.severity_level == SeverityLevel.ATTENTION
    print(f"  Step 0: severity={detector.severity_level.value}")

    # Step 1: Siren ACTIVE → agg = 2.0*1.0 = 2.0 → WARNING
    detector.process_scores(
        {"Siren": 0.5, "Gunshot, gunfire": 0.0}, stream_ts=0.96,
    )
    assert detector.severity_level == SeverityLevel.WARNING
    print(f"  Step 1: severity={detector.severity_level.value}")

    # Step 2: Gunshot ONSET → agg = 2.0 + 3.0*0.5 = 3.5 ≥ 3.0
    # confirm_steps=2 이므로 아직 EMERGENCY 가 아니어야 함 (pending=1)
    detector.process_scores(
        {"Siren": 0.5, "Gunshot, gunfire": 0.5}, stream_ts=1.44,
    )
    assert detector.severity_level == SeverityLevel.WARNING, \
        f"expected WARNING (pending), got {detector.severity_level.value}"
    print(f"  Step 2: severity={detector.severity_level.value} (pending 1/2)")

    # Step 3: 계속 high → pending=2 ≥ confirm_steps → EMERGENCY 확정
    detector.process_scores(
        {"Siren": 0.5, "Gunshot, gunfire": 0.5}, stream_ts=1.92,
    )
    assert detector.severity_level == SeverityLevel.EMERGENCY, \
        f"expected EMERGENCY (confirmed), got {detector.severity_level.value}"
    print(f"  Step 3: severity={detector.severity_level.value} (confirmed!)")

    print("  test_emergency_confirmation: OK")


# ── Test 3b: EMERGENCY confirmation reset on score drop ──────────────────

def test_emergency_confirmation_reset() -> None:
    """score 가 threshold 미만으로 내려가면 pending 리셋 확인."""

    config = EventDetectionConfig(
        categories=(
            CategorySpec(
                name="test_siren",
                severity_weight=2.0,
                classes=(
                    ClassSpec(
                        label="Siren",
                        ema_alpha=1.0,
                        peak_hold_gamma=0.01,
                        onset_threshold=0.3,
                        active_threshold=0.3,
                        decay_threshold=0.15,
                        idle_threshold=0.1,
                        onset_hold_steps=1,
                        decay_hold_steps=2,
                    ),
                ),
            ),
            CategorySpec(
                name="test_gunshot",
                severity_weight=3.0,
                classes=(
                    ClassSpec(
                        label="Gunshot, gunfire",
                        ema_alpha=1.0,
                        peak_hold_gamma=0.01,
                        onset_threshold=0.3,
                        active_threshold=0.3,
                        decay_threshold=0.15,
                        idle_threshold=0.1,
                        onset_hold_steps=1,
                        decay_hold_steps=2,
                    ),
                ),
            ),
        ),
        aggregate=AggregateFsmConfig(
            attention_threshold=1.0,
            warning_threshold=2.0,
            emergency_threshold=3.0,
            normal_threshold=0.5,
            attention_down_threshold=1.0,
            warning_down_threshold=2.0,
            hold_steps=2,
            emergency_confirm_steps=3,
        ),
    )

    detector = EventDetector(config)

    # Ramp to WARNING
    detector.process_scores({"Siren": 0.5, "Gunshot, gunfire": 0.0}, stream_ts=0.48)
    detector.process_scores({"Siren": 0.5, "Gunshot, gunfire": 0.0}, stream_ts=0.96)
    assert detector.severity_level == SeverityLevel.WARNING

    # pending 1: agg ≥ 3.0
    detector.process_scores({"Siren": 0.5, "Gunshot, gunfire": 0.5}, stream_ts=1.44)
    assert detector.severity_level == SeverityLevel.WARNING

    # pending 2: agg ≥ 3.0
    detector.process_scores({"Siren": 0.5, "Gunshot, gunfire": 0.5}, stream_ts=1.92)
    assert detector.severity_level == SeverityLevel.WARNING

    # Score drop → pending 리셋 (gunshot 스코어를 0으로)
    detector.process_scores({"Siren": 0.5, "Gunshot, gunfire": 0.0}, stream_ts=2.40)
    assert detector.severity_level == SeverityLevel.WARNING  # agg < 3.0, still WARNING

    # 다시 high → pending 1부터 다시 시작
    detector.process_scores({"Siren": 0.5, "Gunshot, gunfire": 0.5}, stream_ts=2.88)
    assert detector.severity_level == SeverityLevel.WARNING  # pending=1, need 3

    detector.process_scores({"Siren": 0.5, "Gunshot, gunfire": 0.5}, stream_ts=3.36)
    assert detector.severity_level == SeverityLevel.WARNING  # pending=2

    detector.process_scores({"Siren": 0.5, "Gunshot, gunfire": 0.5}, stream_ts=3.84)
    assert detector.severity_level == SeverityLevel.EMERGENCY  # pending=3 → confirmed
    print(f"  Final: severity={detector.severity_level.value}")

    print("  test_emergency_confirmation_reset: OK")


# ── Test 4: Score influence ──────────────────────────────────────────────

def test_score_influence() -> None:
    """score_influence 가 aggregate contribution 에 반영되는지 확인."""

    cat = CategorySpec(
        name="test_siren",
        severity_weight=2.0,
        classes=(
            ClassSpec(
                label="Siren",
                ema_alpha=1.0,
                onset_threshold=0.3,
                active_threshold=0.3,
                decay_threshold=0.15,
                idle_threshold=0.1,
                onset_hold_steps=1,
                decay_hold_steps=2,
            ),
        ),
    )

    config_no = EventDetectionConfig(
        categories=(cat,),
        aggregate=AggregateFsmConfig(score_influence=0.0, hold_steps=2),
    )
    config_yes = EventDetectionConfig(
        categories=(cat,),
        aggregate=AggregateFsmConfig(score_influence=0.5, hold_steps=2),
    )

    det_no = EventDetector(config_no)
    det_yes = EventDetector(config_yes)

    # ACTIVE 까지 진행 (ema_alpha=1.0 이므로 smoothed=raw=0.5)
    for ts in [0.48, 0.96]:
        det_no.process_scores({"Siren": 0.5}, stream_ts=ts)
        det_yes.process_scores({"Siren": 0.5}, stream_ts=ts)

    snap_no = det_no.get_snapshot()
    snap_yes = det_yes.get_snapshot()

    # score_influence=0.0: agg = 2.0 * 1.0 * 1.0 = 2.0
    # score_influence=0.5: agg = 2.0 * 1.0 * (0.5 + 0.5*0.5) = 2.0 * 0.75 = 1.5
    agg_no = snap_no["aggregate_score"]
    agg_yes = snap_yes["aggregate_score"]

    print(f"  score_influence=0.0: agg={agg_no:.4f}")
    print(f"  score_influence=0.5: agg={agg_yes:.4f}")

    assert abs(agg_no - 2.0) < 0.01, f"expected ~2.0, got {agg_no}"
    assert abs(agg_yes - 1.5) < 0.01, f"expected ~1.5, got {agg_yes}"
    assert agg_yes < agg_no, f"expected lower aggregate with score_influence"

    print("  test_score_influence: OK")


# ── Main ──────────────────────────────────────────────────────────────────

def main() -> None:
    print("=== Test 1: Pure EventDetector logic ===")
    test_event_detector_pure()

    print()
    print("=== Test 2: EventDetection Thread ===")
    test_event_detection_thread()

    print()
    print("=== Test 3: EMERGENCY Escalation Confirmation ===")
    test_emergency_confirmation()

    print()
    print("=== Test 3b: EMERGENCY Confirmation Reset ===")
    test_emergency_confirmation_reset()

    print()
    print("=== Test 4: Score Influence ===")
    test_score_influence()

    print()
    print("phase4 event_detection smoke ok")


if __name__ == "__main__":
    main()
