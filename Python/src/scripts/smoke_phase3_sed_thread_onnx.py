from __future__ import annotations

import argparse
import ctypes
import importlib
import os
import queue
import sys
import threading
from pathlib import Path


# Allow running this script directly without installing the package.
_REPO_ROOT = Path(__file__).resolve().parents[1]
if str(_REPO_ROOT) not in sys.path:
    sys.path.insert(0, str(_REPO_ROOT))


def _preload_conda_libstdcxx() -> None:
    """Preload conda's libstdc++ to avoid CXXABI mismatches on aarch64."""

    prefix = os.environ.get("CONDA_PREFIX", "").strip()
    if not prefix:
        return

    lib_path = Path(prefix) / "lib" / "libstdc++.so.6"
    if not lib_path.exists():
        return

    try:
        ctypes.CDLL(str(lib_path), mode=ctypes.RTLD_GLOBAL)
    except OSError:
        return


_preload_conda_libstdcxx()

import numpy as np

from acu_sed.config import Settings
from acu_sed.runtime_wiring import build_runtime
from acu_sed.sed_model_onnx import (
    OnnxYamnetConfig,
    OnnxYamnetLogMelConfig,
    OnnxYamnetLogMelSedModel,
    OnnxYamnetSedModel,
)
from acu_sed.threading_runtime import ThreadContext
from acu_sed.threads.sed_thread import SedWindowParams, run_sed_thread


def main() -> None:
    parser = argparse.ArgumentParser(description="Phase 3 smoke: SED thread using YAMNet ONNX")
    parser.add_argument("--model", type=str, default="models/model.onnx")
    parser.add_argument(
        "--logmel-model",
        type=str,
        default=None,
        help=(
            "Optional: path to log-mel-input ONNX (CNN-only) model. "
            "If set, compute log-mel in Python and feed this model instead of --model."
        ),
    )
    parser.add_argument(
        "--frontend-model",
        type=str,
        default="models/model.onnx",
        help=(
            "Waveform-input ONNX used only to load exact frontend constants (window/RFFT/mel). "
            "Usually the original YAMNet waveform model."
        ),
    )
    parser.add_argument(
        "--expected-num-samples",
        type=int,
        default=None,
        help="If set, pad/trim waveform to exactly this many samples before inference (static input)",
    )
    parser.add_argument(
        "--force-batch-dim",
        action="store_true",
        help="Always feed input as (1, N). Useful for fixed-shape ONNX exported with batch dim.",
    )
    parser.add_argument(
        "--force-logmel-batch-dim",
        action="store_true",
        help="Always feed log-mel as (1, 96, 64) when using --logmel-model.",
    )
    parser.add_argument("--labels", type=str, default="models/yamnet_class_map.csv")
    parser.add_argument("--max-windows", type=int, default=4)
    args = parser.parse_args()

    # Fail fast if onnxruntime isn't installed.
    try:
        importlib.import_module("onnxruntime")
    except ModuleNotFoundError as exc:
        print(
            "onnxruntime is not installed. Install it first, e.g.:\n"
            "  pip install onnxruntime\n",
            file=sys.stderr,
        )
        raise SystemExit(2) from exc

    if args.logmel_model is not None:
        try:
            importlib.import_module("onnx")
        except ModuleNotFoundError as exc:
            print(
                "onnx is not installed (required for the Python log-mel frontend). Install it first, e.g.:\n"
                "  pip install onnx\n",
                file=sys.stderr,
            )
            raise SystemExit(2) from exc

    settings = Settings(
        audio_sample_rate_hz=16000,
        audio_channels=1,
        audio_dtype="float32",
        ring_buffer_seconds=10.0,
        sed_score_timestamp="window_end",
    )

    wiring = build_runtime(settings)
    ctx = ThreadContext(stop_event=threading.Event())

    if args.logmel_model is not None:
        model = OnnxYamnetLogMelSedModel(
            OnnxYamnetLogMelConfig(
                model_path=Path(args.logmel_model),
                frontend_model_path=Path(args.frontend_model),
                class_map_path=Path(args.labels),
                expected_sample_rate_hz=settings.audio_sample_rate_hz,
                force_batch_dim=bool(args.force_logmel_batch_dim),
            )
        )
    else:
        model = OnnxYamnetSedModel(
            OnnxYamnetConfig(
                model_path=Path(args.model),
                class_map_path=Path(args.labels),
                expected_sample_rate_hz=settings.audio_sample_rate_hz,
                expected_num_samples=args.expected_num_samples,
                force_batch_dim=bool(args.force_batch_dim),
            )
        )

    # Feed deterministic (but not meaningful) audio for wiring validation.
    # Real accuracy validation is out of scope for smoke.
    duration_s = 3.0
    frames = int(settings.audio_sample_rate_hz * duration_s)
    rng = np.random.default_rng(0)
    pcm = (0.01 * rng.standard_normal(frames, dtype=np.float32)).reshape(-1, 1)

    # Two appends to exercise timestamp mapping.
    wiring.ring_buffer.append(pcm[: settings.audio_sample_rate_hz], stream_ts=0.0)
    wiring.ring_buffer.append(pcm[settings.audio_sample_rate_hz :], stream_ts=1.0)

    run_sed_thread(
        ctx,
        ring_buffer=wiring.ring_buffer,
        model=model,
        sed_score_queue=wiring.sed_score_queue,
        on_system_event=wiring.system_bus.emit,
        params=SedWindowParams(
            window_seconds=settings.sed_window_seconds,
            hop_seconds=settings.sed_hop_seconds,
            score_timestamp=settings.sed_score_timestamp,
        ),
        thread_name="smoke_sed_onnx",
        max_windows=int(args.max_windows),
    )

    msgs: list[dict] = []
    while True:
        try:
            msgs.append(wiring.sed_score_queue.get_nowait())
        except queue.Empty:
            break

    assert len(msgs) == int(args.max_windows), f"expected {args.max_windows} messages, got {len(msgs)}"
    assert all(m.get("type") == "sed_score" for m in msgs)
    assert all(isinstance(m.get("class_scores"), dict) and len(m["class_scores"]) > 0 for m in msgs)
    assert all(isinstance(m.get("peak"), (int, float)) for m in msgs)
    assert all(isinstance(m.get("rms"), (int, float)) for m in msgs)
    assert all(isinstance(m.get("peak_dbfs"), (int, float)) for m in msgs)
    assert all(isinstance(m.get("rms_dbfs"), (int, float)) for m in msgs)

    print("phase3 sed_thread onnx smoke ok", list(msgs[0]["class_scores"])[:3])


if __name__ == "__main__":
    main()
