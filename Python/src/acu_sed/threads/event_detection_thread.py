"""Event Detection Thread -- sed_score 소비 → EMA + FSM → event 발행."""

from __future__ import annotations

import logging
import queue
from typing import Optional

from ..event_detection import EventDetector
from ..event_detection_config import EventDetectionConfig
from ..events import SystemEvent, SystemEventKind
from ..messages import normalize_message
from ..queues import BoundedDropQueue
from ..threading_runtime import ThreadContext

log = logging.getLogger(__name__)


def run_event_detection_thread(
    ctx: ThreadContext,
    *,
    sed_score_queue: BoundedDropQueue[dict],
    event_output_queue: BoundedDropQueue[dict],
    on_system_event,
    config: EventDetectionConfig,
    thread_name: Optional[str] = None,
    max_steps: Optional[int] = None,
    asr_trigger_queue: Optional[BoundedDropQueue[dict]] = None,
    asr_trigger_category: str = "human_speech",
    detector_holder: Optional[list] = None,
) -> None:
    """Event Detection Thread main loop.

    ``sed_score_queue`` 에서 sed_score 메시지를 소비하고,
    EMA + 종류별 FSM + 종합 FSM 을 거쳐
    ``class_event`` / ``severity_change`` / ``severity_status`` 메시지를
    ``event_output_queue`` 에 발행한다.

    Policies:
    - Queue empty → ``stop_event.wait(timeout)`` 로 cooperative shutdown.
    - 예외 → SystemEvent(THREAD_DIED) 발행 후 계속 실행.
    - ``max_steps`` 설정 시 해당 횟수 처리 후 종료 (smoke test 용).
    """

    detector = EventDetector(config)
    if detector_holder is not None:
        detector_holder.append(detector)
    processed = 0

    while not ctx.stop_event.is_set():
        # --- Consume sed_score message ---
        try:
            msg = sed_score_queue.get_nowait()
        except queue.Empty:
            if ctx.stop_event.wait(timeout=config.poll_timeout_s):
                break
            continue

        if msg.get("type") != "sed_score":
            continue

        stream_ts = float(msg.get("stream_ts", 0.0))
        class_scores = msg.get("class_scores", {})
        rms_dbfs = msg.get("rms_dbfs")

        try:
            class_transitions, severity_transition = detector.process_scores(
                class_scores,
                stream_ts,
                rms_dbfs=None if rms_dbfs is None else float(rms_dbfs),
            )
        except Exception as e:  # pylint: disable=broad-exception-caught
            on_system_event(
                SystemEvent(
                    kind=SystemEventKind.THREAD_DIED,
                    stream_ts=stream_ts,
                    detail={"error": repr(e), "where": "event_detection_thread"},
                    thread_name=thread_name,
                )
            )
            continue

        # --- Publish per-class transitions ---
        if config.emit_class_events:
            for t in class_transitions:
                event_msg = normalize_message(
                    {
                        "label": t.label,
                        "category": t.category,
                        "prev_state": t.prev_state.value,
                        "new_state": t.new_state.value,
                        "smoothed_score": float(t.smoothed_score),
                        "raw_score": float(t.raw_score),
                    },
                    msg_type="class_event",
                    stream_ts=t.stream_ts,
                )
                event_output_queue.put_nowait(
                    event_msg, stream_ts=t.stream_ts, thread_name=thread_name,
                )
                # --- Forward speech events to ASR trigger queue ---
                if asr_trigger_queue is not None and t.category == asr_trigger_category:
                    asr_trigger_queue.put_nowait(
                        event_msg, stream_ts=t.stream_ts, thread_name=thread_name,
                    )

        # --- Publish severity transitions ---
        if config.emit_severity_events and severity_transition is not None:
            sev_msg = normalize_message(
                {
                    "prev_level": severity_transition.prev_level.value,
                    "new_level": severity_transition.new_level.value,
                    "aggregate_score": float(severity_transition.aggregate_score),
                    "active_categories": dict(severity_transition.active_categories),
                    "repeat_categories": dict(severity_transition.repeat_categories),
                },
                msg_type="severity_change",
                stream_ts=severity_transition.stream_ts,
            )
            event_output_queue.put_nowait(
                sev_msg, stream_ts=severity_transition.stream_ts, thread_name=thread_name,
            )

        # --- Publish per-frame severity status (only when set to non-NORMAL) ---
        if config.emit_severity_events:
            snap = detector.get_snapshot()
            level = str(snap.get("severity_level", "NORMAL"))
            if level != "NORMAL":
                rank = {"IDLE": 0, "ONSET": 1, "DECAY": 2, "ACTIVE": 3}
                active_categories: dict[str, str] = {}
                for st in (snap.get("class_states", {}) or {}).values():
                    if not isinstance(st, dict):
                        continue
                    cat = str(st.get("category", ""))
                    state = str(st.get("state", "IDLE"))
                    if not cat:
                        continue
                    cur = active_categories.get(cat, "IDLE")
                    if rank.get(state, 0) > rank.get(cur, 0):
                        active_categories[cat] = state

                status_msg = normalize_message(
                    {
                        "level": level,
                        "aggregate_score": float(snap.get("aggregate_score", 0.0)),
                        "active_categories": active_categories,
                    },
                    msg_type="severity_status",
                    stream_ts=stream_ts,
                )
                event_output_queue.put_nowait(
                    status_msg,
                    stream_ts=stream_ts,
                    thread_name=thread_name,
                )

        # --- Publish raw YAMNet top scores every frame ---
        if isinstance(class_scores, dict) and class_scores:
            raw_items = sorted(
                ((k, float(v)) for k, v in class_scores.items() if v is not None),
                key=lambda kv: kv[1],
                reverse=True,
            )[:8]
            if raw_items:
                yamnet_msg = normalize_message(
                    {"top_scores": raw_items},
                    msg_type="yamnet_scores",
                    stream_ts=stream_ts,
                )
                event_output_queue.put_nowait(
                    yamnet_msg, stream_ts=stream_ts, thread_name=thread_name,
                )

        processed += 1
        if max_steps is not None and processed >= max_steps:
            break

    log.info(
        "%s: stopped after %d steps (severity=%s)",
        thread_name or "event_detection_thread",
        processed,
        detector.severity_level.value,
    )
