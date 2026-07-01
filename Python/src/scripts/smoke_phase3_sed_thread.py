from __future__ import annotations

import sys
from pathlib import Path
import queue
import threading

import numpy as np


# Allow running this script directly without installing the package.
_REPO_ROOT = Path(__file__).resolve().parents[1]
if str(_REPO_ROOT) not in sys.path:
    sys.path.insert(0, str(_REPO_ROOT))

from acu_sed import DummySedModel, Settings
from acu_sed.runtime_wiring import build_runtime
from acu_sed.threading_runtime import ThreadContext
from acu_sed.threads.sed_thread import SedWindowParams, run_sed_thread


# Smoke-test knobs (not production defaults).
#
# This script feeds a finite amount of audio and expects `run_sed_thread()` to
# produce a fixed number of windows and then return. For that to be
# deterministic, ring buffer capacity must be large enough to contain the
# oldest window we still need to score.
SMOKE_SR_HZ = 10
SMOKE_WINDOW_S = 1.0
SMOKE_HOP_S = 0.5
SMOKE_MAX_WINDOWS = 4
# Need at least: window + (max_windows-1)*hop = 2.5s of retained history.
SMOKE_RING_BUFFER_S = 3.0


def main() -> None:
    settings = Settings(
        audio_sample_rate_hz=SMOKE_SR_HZ,
        audio_channels=1,
        audio_dtype="float32",
        ring_buffer_seconds=SMOKE_RING_BUFFER_S,
        sed_window_seconds=SMOKE_WINDOW_S,
        sed_hop_seconds=SMOKE_HOP_S,
        sed_score_timestamp="window_end",
    )

    wiring = build_runtime(settings)
    ctx = ThreadContext(stop_event=threading.Event())

    # Feed 3 seconds of deterministic audio: 0..29 at 10Hz
    pcm = np.arange(30, dtype=np.float32).reshape(-1, 1)
    wiring.ring_buffer.append(pcm[:10], stream_ts=0.0)
    wiring.ring_buffer.append(pcm[10:], stream_ts=1.0)

    run_sed_thread(
        ctx,
        ring_buffer=wiring.ring_buffer,
        model=DummySedModel(),
        sed_score_queue=wiring.sed_score_queue,
        on_system_event=wiring.system_bus.emit,
        params=SedWindowParams(
            window_seconds=settings.sed_window_seconds,
            hop_seconds=settings.sed_hop_seconds,
            score_timestamp=settings.sed_score_timestamp,
        ),
        thread_name="smoke_sed",
        max_windows=SMOKE_MAX_WINDOWS,
    )

    msgs: list[dict] = []
    while True:
        try:
            msgs.append(wiring.sed_score_queue.get_nowait())
        except queue.Empty:
            break

    assert len(msgs) == SMOKE_MAX_WINDOWS, f"expected {SMOKE_MAX_WINDOWS} sed_score messages, got {len(msgs)}"
    assert all(m.get("type") == "sed_score" for m in msgs)
    assert all(m.get("schema_version") == 1 for m in msgs)

    stream_ts = [m["stream_ts"] for m in msgs]
    assert stream_ts == sorted(stream_ts)

    print("phase3 sed_thread smoke ok", stream_ts)


if __name__ == "__main__":
    main()
