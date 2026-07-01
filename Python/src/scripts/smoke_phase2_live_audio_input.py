from __future__ import annotations

import argparse
import importlib
import sys
import threading
import time
from typing import TYPE_CHECKING

from pathlib import Path

import numpy as np


# Allow running this script directly without installing the package.
_REPO_ROOT = Path(__file__).resolve().parents[1]
if str(_REPO_ROOT) not in sys.path:
    sys.path.insert(0, str(_REPO_ROOT))

from acu_sed.audio_source import SoundDeviceConfig, SoundDeviceSource
from acu_sed.config import Settings
from acu_sed.events import SystemEvent, SystemEventKind
from acu_sed.runtime_wiring import build_runtime
from acu_sed.threading_runtime import ThreadContext
from acu_sed.threads.audio_input_thread import RetryPolicy, run_audio_input_thread


if TYPE_CHECKING:
    import sounddevice as sounddevice  # type: ignore[import-not-found]  # noqa: F401


def main() -> None:
    parser = argparse.ArgumentParser(description="Phase 2 smoke: live audio -> RingBuffer")
    parser.add_argument("--duration", type=float, default=3.0, help="seconds to capture")
    parser.add_argument("--sample-rate", type=int, default=16000)
    parser.add_argument("--channels", type=int, default=1)
    parser.add_argument("--dtype", type=str, default="float32")
    parser.add_argument("--block-size", type=int, default=1024)
    parser.add_argument("--ring-buffer-seconds", type=float, default=10.0)
    parser.add_argument("--device", type=int, default=None)
    parser.add_argument(
        "--min-rms",
        type=float,
        default=1e-4,
        help="minimum RMS level required to consider capture non-silent",
    )
    parser.add_argument(
        "--min-peak",
        type=float,
        default=1e-3,
        help="minimum peak(abs) required to consider capture non-silent",
    )
    args = parser.parse_args()

    # Fail fast if sounddevice isn't installed.
    try:
        importlib.import_module("sounddevice")
    except Exception as exc:
        print(
            "sounddevice is not installed. Install it first, e.g.:\n"
            "  pip install sounddevice\n",
            file=sys.stderr,
        )
        raise SystemExit(2) from exc

    settings = Settings(
        audio_sample_rate_hz=args.sample_rate,
        audio_channels=args.channels,
        audio_dtype=args.dtype,
        ring_buffer_seconds=float(args.ring_buffer_seconds),
    )

    wiring = build_runtime(settings)

    stop_event = threading.Event()
    ctx = ThreadContext(stop_event=stop_event)

    system_events: list[SystemEvent] = []

    def on_system_event(ev: SystemEvent) -> None:
        system_events.append(ev)
        wiring.system_bus.emit(ev)
        print(f"system_event kind={ev.kind.value} ts={ev.stream_ts:.3f} detail={ev.detail}")

    source = SoundDeviceSource(
        SoundDeviceConfig(
            sample_rate_hz=settings.audio_sample_rate_hz,
            channels=settings.audio_channels,
            dtype=settings.audio_dtype,
            block_size=args.block_size,
            device=args.device,
        )
    )

    thread = threading.Thread(
        target=run_audio_input_thread,
        name="smoke_audio_input",
        daemon=True,
        kwargs={
            "ctx": ctx,
            "ring_buffer": wiring.ring_buffer,
            "source": source,
            "on_system_event": on_system_event,
            "retry": RetryPolicy(max_retries=1, base_backoff_s=0.1, max_backoff_s=0.2),
            "thread_name": "smoke_audio_input",
        },
    )

    t0 = time.time()
    thread.start()
    time.sleep(max(0.1, float(args.duration)))
    stop_event.set()
    thread.join(timeout=5.0)

    if thread.is_alive():
        raise AssertionError("audio input thread did not stop within timeout")

    if any(ev.kind == SystemEventKind.AUDIO_FATAL for ev in system_events):
        raise AssertionError("AUDIO_FATAL occurred during capture")

    win = wiring.ring_buffer.available_window()
    if win is None:
        raise AssertionError("ring_buffer is empty; no audio captured")

    oldest, newest = win
    if newest <= oldest:
        raise AssertionError(f"invalid window: {win}")

    # Validate there is actual signal (not just frames).
    sample_window_s = min(float(args.duration), float(args.ring_buffer_seconds), 2.0)
    sample_start_ts = max(float(oldest), float(newest) - sample_window_s)
    pcm = wiring.ring_buffer.read_range(sample_start_ts, float(newest), allow_partial=True)
    if pcm is None or pcm.size == 0:
        raise AssertionError("could not read audio back from ring buffer")

    pcm_f = pcm.astype(np.float32, copy=False)
    peak = float(np.max(np.abs(pcm_f)))
    rms = float(np.sqrt(np.mean(np.square(pcm_f))))

    if peak < float(args.min_peak) and rms < float(args.min_rms):
        raise AssertionError(
            f"audio looks silent: peak={peak:.6g} rms={rms:.6g} "
            f"(min_peak={args.min_peak} min_rms={args.min_rms})"
        )

    elapsed = time.time() - t0
    print(
        f"phase2 live audio smoke ok window=({oldest:.3f}, {newest:.3f}) "
        f"elapsed_s={elapsed:.2f} peak={peak:.6g} rms={rms:.6g}"
    )


if __name__ == "__main__":
    main()
