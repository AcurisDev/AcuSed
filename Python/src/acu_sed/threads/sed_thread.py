from __future__ import annotations

import time
from dataclasses import dataclass
from typing import Optional

from ..audio_levels import compute_audio_levels
from ..events import SystemEvent, SystemEventKind
from ..messages import normalize_message
from ..ring_buffer import RingBuffer
from ..sed_model import SedModel
from ..threading_runtime import ThreadContext


@dataclass(frozen=True)
class SedWindowParams:
    window_seconds: float
    hop_seconds: float
    score_timestamp: str = "window_end"  # 'window_end' | 'window_mid'


def _score_ts(start_ts: float, end_ts: float, mode: str) -> float:
    if mode == "window_mid":
        return (start_ts + end_ts) / 2.0
    return end_ts


def run_sed_thread(
    ctx: ThreadContext,
    *,
    ring_buffer: RingBuffer,
    model: SedModel,
    sed_score_queue,
    on_system_event,
    params: SedWindowParams,
    thread_name: Optional[str] = None,
    poll_sleep_s: float = 0.01,
    max_windows: Optional[int] = None,
) -> None:
    """SED Thread main loop (Phase 3).

    Reads sliding windows from the RingBuffer and publishes `sed_score` messages.

    Policies:
    - If window isn't available yet -> wait (poll) without blocking input.
    - If requested window is already overwritten -> resync to oldest available.
    - If queue is full -> rely on bounded drop policy (DEC-002).
    """

    if params.window_seconds <= 0 or params.hop_seconds <= 0:
        raise ValueError("window_seconds and hop_seconds must be positive")

    produced = 0
    next_end_ts: Optional[float] = None

    while not ctx.stop_event.is_set():
        win = ring_buffer.available_window()
        if win is None:
            time.sleep(poll_sleep_s)
            continue

        oldest_ts, newest_ts = win
        if next_end_ts is None:
            next_end_ts = oldest_ts + params.window_seconds

        # Resync if we've fallen behind and our window start is older than available.
        window_start_ts = next_end_ts - params.window_seconds
        if window_start_ts < oldest_ts:
            next_end_ts = oldest_ts + params.window_seconds
            window_start_ts = oldest_ts

        # Wait until the full window is available.
        if next_end_ts > newest_ts:
            time.sleep(poll_sleep_s)
            continue

        pcm = ring_buffer.read_range(window_start_ts, next_end_ts, allow_partial=False)
        if pcm is None:
            # Could be a rounding edge or just got overwritten; resync and keep going.
            next_end_ts = oldest_ts + params.window_seconds
            time.sleep(poll_sleep_s)
            continue

        try:
            scores = model.predict(pcm, sample_rate_hz=ring_buffer.audio_format.sample_rate_hz)
            msg_ts = _score_ts(window_start_ts, next_end_ts, params.score_timestamp)
            lag_s = max(0.0, float(newest_ts) - float(msg_ts))
            levels = compute_audio_levels(pcm)

            msg = normalize_message(
                {
                    "window_start_ts": float(window_start_ts),
                    "window_end_ts": float(next_end_ts),
                    "peak": float(levels.peak),
                    "rms": float(levels.rms),
                    "peak_dbfs": float(levels.peak_dbfs),
                    "rms_dbfs": float(levels.rms_dbfs),
                    "class_scores": dict(scores),
                    "lag_s": float(lag_s),
                },
                msg_type="sed_score",
                stream_ts=float(msg_ts),
            )

            sed_score_queue.put_nowait(msg, stream_ts=float(msg_ts), thread_name=thread_name)
        except Exception as e:  # pylint: disable=broad-exception-caught
            on_system_event(
                SystemEvent(
                    kind=SystemEventKind.THREAD_DIED,
                    stream_ts=float(next_end_ts),
                    detail={"error": repr(e), "where": "sed_thread"},
                    thread_name=thread_name,
                )
            )
            # Keep running; Supervisor can decide to stop later.

        next_end_ts += params.hop_seconds
        produced += 1
        if max_windows is not None and produced >= max_windows:
            break
