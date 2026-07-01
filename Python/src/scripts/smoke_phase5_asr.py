"""Phase 5 deterministic smoke: ASR pipeline (trigger → collect → preprocess → transcribe).

No real ASR model or audio hardware required -- feeds synthetic ``sed_score``
messages through EventDetection → ASR trigger queue → ASR thread (DummyAsrModel)
and verifies that the full pipeline produces ``asr_result`` messages.
"""

from __future__ import annotations

import queue
import sys
import threading
import time
from pathlib import Path

import numpy as np

# Allow running this script directly without installing the package.
_REPO_ROOT = Path(__file__).resolve().parents[1]
if str(_REPO_ROOT) not in sys.path:
    sys.path.insert(0, str(_REPO_ROOT))

from acu_sed.asr_config import AsrConfig, AsrPreprocessConfig
from acu_sed.asr_model import DummyAsrModel
from acu_sed.asr_preprocess import preprocess_for_asr
from acu_sed.config import Settings
from acu_sed.event_detection_config import (
    AggregateFsmConfig,
    CategorySpec,
    ClassSpec,
    EventDetectionConfig,
)
from acu_sed.messages import normalize_message
from acu_sed.runtime_wiring import build_runtime
from acu_sed.threading_runtime import ThreadContext
from acu_sed.threads.asr_thread import run_asr_thread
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


def _fill_ring_buffer_with_tone(wiring, duration_s: float = 5.0) -> None:
    """RingBuffer에 합성 톤 오디오를 채운다."""
    sr = 16000
    t = np.arange(int(sr * duration_s), dtype=np.float32) / sr
    tone = (0.3 * np.sin(2 * np.pi * 440.0 * t)).astype(np.float32)
    pcm = tone.reshape(-1, 1)

    chunk_size = 4800  # 0.3s chunks
    stream_ts = 0.0
    for i in range(0, len(pcm), chunk_size):
        chunk = pcm[i: i + chunk_size]
        wiring.ring_buffer.append(chunk, stream_ts=stream_ts)
        stream_ts += len(chunk) / sr


# ── Test 1: Preprocess (unit test) ────────────────────────────────────────


def test_preprocess() -> None:
    """Test the ASR preprocessing pipeline."""
    print("test_preprocess...")

    sr = 16000
    duration = 2.5
    n = int(sr * duration)

    # Silence + tone + silence
    pcm = np.zeros(n, dtype=np.float32)
    tone_start = int(0.3 * sr)
    tone_end = int(2.0 * sr)
    t = np.arange(tone_end - tone_start, dtype=np.float32) / sr
    pcm[tone_start:tone_end] = 0.5 * np.sin(2 * np.pi * 440.0 * t)

    config = AsrPreprocessConfig()
    result = preprocess_for_asr(pcm, sr, config)

    # Trimming should have removed some leading/trailing silence
    assert len(result) < len(pcm), f"Expected trimming, got {len(result)} >= {len(pcm)}"
    assert len(result) > 0, "Result should not be empty"

    # Normalization should have peak near 1.0
    if config.normalize_peak:
        peak = float(np.max(np.abs(result)))
        assert peak > 0.9, f"Expected normalized peak near 1.0, got {peak}"

    print(f"  input={len(pcm)} samples, output={len(result)} samples")
    print("  test_preprocess: OK")


# ── Test 2: Full pipeline (threaded) ──────────────────────────────────────


def test_asr_pipeline_threaded() -> None:
    """Test the full ASR pipeline: EventDetection → trigger → ASR thread."""
    print("test_asr_pipeline_threaded...")

    # Config: speech category with fast FSM for deterministic test
    evt_config = EventDetectionConfig(
        categories=(
            CategorySpec(
                name="human_speech",
                severity_weight=1.0,
                classes=(
                    ClassSpec(
                        label="Speech",
                        ema_alpha=1.0,          # no smoothing
                        onset_threshold=0.3,
                        active_threshold=0.3,
                        decay_threshold=0.15,
                        idle_threshold=0.1,
                        onset_hold_steps=1,
                        decay_hold_steps=1,
                    ),
                ),
            ),
        ),
        aggregate=AggregateFsmConfig(
            attention_threshold=0.5,
            warning_threshold=2.0,
            emergency_threshold=5.0,
            normal_threshold=0.2,
            attention_down_threshold=0.5,
            warning_down_threshold=2.0,
            hold_steps=1,
        ),
    )

    asr_config = AsrConfig(
        enabled=True,
        trigger_category="human_speech",
        max_audio_seconds=2.5,
        lookback_seconds=1.0,
        min_segment_seconds=0.3,
        collect_timeout_seconds=2.0,
        cooldown_seconds=0.5,
        poll_timeout_s=0.05,
    )

    settings = Settings(ring_buffer_seconds=10.0)
    wiring = build_runtime(settings)

    # Fill ring buffer with audio
    _fill_ring_buffer_with_tone(wiring, duration_s=5.0)

    ctx = ThreadContext(stop_event=threading.Event())
    asr_model = DummyAsrModel()

    # Start EventDetection thread
    _detector_holder: list = []

    evt_t = threading.Thread(
        target=run_event_detection_thread,
        kwargs={
            "ctx": ctx,
            "sed_score_queue": wiring.sed_score_queue,
            "event_output_queue": wiring.event_output_queue,
            "on_system_event": wiring.system_bus.emit,
            "config": evt_config,
            "thread_name": "test.event_detection",
            "max_steps": 20,
            "asr_trigger_queue": wiring.asr_trigger_queue,
            "asr_trigger_category": "human_speech",
            "detector_holder": _detector_holder,
        },
        daemon=True,
    )

    trigger_cat = asr_config.trigger_category

    def _get_trigger_active() -> bool:
        if _detector_holder:
            return _detector_holder[0].is_category_active(trigger_cat)
        return False

    # Start ASR thread
    asr_t = threading.Thread(
        target=run_asr_thread,
        kwargs={
            "ctx": ctx,
            "asr_trigger_queue": wiring.asr_trigger_queue,
            "ring_buffer": wiring.ring_buffer,
            "asr_model": asr_model,
            "asr_output_queue": wiring.asr_output_queue,
            "on_system_event": wiring.system_bus.emit,
            "config": asr_config,
            "preprocess_config": AsrPreprocessConfig(),
            "sample_rate_hz": settings.audio_sample_rate_hz,
            "thread_name": "test.asr",
            "max_transcriptions": 1,
            "get_trigger_active": _get_trigger_active,
        },
        daemon=True,
    )

    evt_t.start()
    asr_t.start()

    # Feed synthetic sed_score messages: speech ramps up then decays
    ts = 0.48
    # Steps 0-4: Speech score high → triggers ONSET → ACTIVE
    for i in range(5):
        msg = _make_sed_score_msg(ts, {"Speech": 0.6})
        wiring.sed_score_queue.put_nowait(msg, stream_ts=ts, thread_name="test")
        ts += 0.48
        time.sleep(0.05)

    # Steps 5-9: Speech score drops → DECAY → IDLE (triggers ASR)
    for i in range(5):
        msg = _make_sed_score_msg(ts, {"Speech": 0.0})
        wiring.sed_score_queue.put_nowait(msg, stream_ts=ts, thread_name="test")
        ts += 0.48
        time.sleep(0.05)

    # Feed a few more to ensure EventDetection finishes processing
    for i in range(10):
        msg = _make_sed_score_msg(ts, {"Speech": 0.0})
        wiring.sed_score_queue.put_nowait(msg, stream_ts=ts, thread_name="test")
        ts += 0.48
        time.sleep(0.02)

    # Wait for ASR thread to finish (max_transcriptions=1)
    asr_t.join(timeout=10.0)
    ctx.stop_event.set()
    evt_t.join(timeout=5.0)

    # Collect results from asr_output_queue
    results = []
    while True:
        try:
            r = wiring.asr_output_queue.get_nowait()
            results.append(r)
        except queue.Empty:
            break

    print(f"  ASR results received: {len(results)}")
    for r in results:
        print(f"    type={r.get('type')} text=\"{r.get('text')}\" "
              f"seg=[{r.get('segment_start_ts', 0):.1f}-{r.get('segment_end_ts', 0):.1f}s]")

    assert len(results) >= 1, f"Expected at least 1 ASR result, got {len(results)}"
    assert results[0].get("type") == "asr_result"
    assert "[dummy]" in results[0].get("text", "").lower()

    # Verify event_output_queue got class_events
    events = []
    while True:
        try:
            e = wiring.event_output_queue.get_nowait()
            events.append(e)
        except queue.Empty:
            break
    class_events = [e for e in events if e.get("type") == "class_event"]
    speech_events = [e for e in class_events if e.get("category") == "human_speech"]
    print(f"  class_events total={len(class_events)}, speech={len(speech_events)}")
    assert len(speech_events) >= 1, "Expected speech class_events"

    print("  test_asr_pipeline_threaded: OK")


# ── Main ──────────────────────────────────────────────────────────────────


def main() -> None:
    print("=" * 60)
    print("Phase 5 ASR smoke test")
    print("=" * 60)

    test_preprocess()
    print()
    test_asr_pipeline_threaded()
    print()
    print("=" * 60)
    print("phase5 ASR smoke: ALL PASSED")
    print("=" * 60)


if __name__ == "__main__":
    main()
