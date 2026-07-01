from __future__ import annotations

import argparse
import ctypes
import importlib
import logging
import math
import os
import queue
import sys
import threading
import time
from collections import Counter, defaultdict
from dataclasses import replace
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


# Default to the faster FFT log-mel frontend unless explicitly overridden.
os.environ.setdefault("ACU_LOGMEL_BACKEND", "fft")


def _configure_blas_threads_from_env() -> None:
    """Optional BLAS/OpenMP thread control.

    This must run before importing numpy so underlying runtimes can pick up the
    environment variables on first initialization.

    Usage:
      ACU_BLAS_THREADS=1  (reduce jitter/CPU for real-time)
      ACU_BLAS_THREADS=4  (may improve throughput on some builds)
      ACU_BLAS_THREADS=auto  (use all CPU cores)
    """

    raw = os.environ.get("ACU_BLAS_THREADS", "").strip()
    # If unset: default to 1 *only if* the user didn't already configure the
    # underlying BLAS/OpenMP thread env vars.
    if not raw:
        already_set = any(
            os.environ.get(k, "").strip()
            for k in (
                "OPENBLAS_NUM_THREADS",
                "OMP_NUM_THREADS",
                "MKL_NUM_THREADS",
                "NUMEXPR_NUM_THREADS",
                "VECLIB_MAXIMUM_THREADS",
            )
        )
        if already_set:
            return
        n = 1
    elif raw.lower() == "auto":
        n = os.cpu_count() or 1
    else:
        try:
            n = int(raw)
        except ValueError:
            return
        if n <= 0:
            return

    for k in (
        "OPENBLAS_NUM_THREADS",
        "OMP_NUM_THREADS",
        "MKL_NUM_THREADS",
        "NUMEXPR_NUM_THREADS",
        "VECLIB_MAXIMUM_THREADS",
    ):
        os.environ.setdefault(k, str(n))


_configure_blas_threads_from_env()

import numpy as np


def _print_runtime_threading_info() -> None:
    try:
        allowed = sorted(getattr(os, "sched_getaffinity")(0))  # type: ignore[attr-defined]
        allowed_s = f"{allowed[0]}-{allowed[-1]}" if allowed else "(none)"
    except Exception:
        allowed_s = "(unknown)"

    keys = (
        "ACU_LOGMEL_BACKEND",
        "ACU_BLAS_THREADS",
        "OPENBLAS_NUM_THREADS",
        "OMP_NUM_THREADS",
        "MKL_NUM_THREADS",
        "NUMEXPR_NUM_THREADS",
        "VECLIB_MAXIMUM_THREADS",
    )
    env = {k: os.environ.get(k, "") for k in keys}
    pretty = " ".join(f"{k}={env[k] or '-'}" for k in keys)
    print(f"[ACU] cpu_allowed={allowed_s} {pretty}")


_print_runtime_threading_info()


# ---------------------------------------------------------------------------
# ANSI Status Bar
# ---------------------------------------------------------------------------

_SEVERITY_COLORS = {
    "NORMAL": "\033[1;32m",      # green
    "ATTENTION": "\033[1;33m",   # yellow
    "WARNING": "\033[1;38;5;208m",  # orange
    "EMERGENCY": "\033[1;31m",   # red
}
_RESET = "\033[0m"
_BAR_WIDTH = 20
_DB_MIN = -60.0
_DB_MAX = 0.0


def _db_bar(db: float | None, width: int = _BAR_WIDTH) -> str:
    """Convert dBFS value to a visual bar string."""
    if db is None or math.isnan(db) or math.isinf(db):
        return "░" * width + "  ---dB"
    clamped = max(_DB_MIN, min(_DB_MAX, float(db)))
    ratio = (clamped - _DB_MIN) / (_DB_MAX - _DB_MIN)
    filled = int(round(ratio * width))
    bar = "▓" * filled + "░" * (width - filled)
    return f"{bar} {db:6.1f}dB"


def _render_status_bar(
    *,
    peak_dbfs: float | None,
    rms_dbfs: float | None,
    severity: str,
    agg_score: float,
    class_states: dict[str, dict],
) -> str:
    """Build multi-line ANSI status bar string."""
    lines: list[str] = []

    # Audio level bars
    lines.append(f"  peak {_db_bar(peak_dbfs)}   rms {_db_bar(rms_dbfs)}")

    # Severity level
    color = _SEVERITY_COLORS.get(severity, "")
    lines.append(f"  {color}[{severity}]{_RESET}  agg={agg_score:.2f}")

    # Per-category class states (only non-IDLE)
    if class_states:
        by_cat: dict[str, list[str]] = defaultdict(list)
        for label, info in class_states.items():
            cat = info.get("category", "?")
            state = info.get("state", "IDLE")
            score = info.get("score", 0.0)
            by_cat[cat].append(f"{label}({state} {score:.2f})")
        for cat, items in sorted(by_cat.items()):
            lines.append(f"    {cat}: {' | '.join(items)}")

    return "\n".join(lines)


_status_line_count = 0


def _print_status(bar_text: str) -> None:
    """Print status bar to stderr, overwriting previous output."""
    global _status_line_count
    if _status_line_count > 0:
        sys.stderr.write(f"\033[{_status_line_count}A\033[J")
    sys.stderr.write(bar_text + "\n")
    sys.stderr.flush()
    _status_line_count = bar_text.count("\n") + 1


def _clear_status() -> None:
    """Clear status bar from stderr."""
    global _status_line_count
    if _status_line_count > 0:
        sys.stderr.write(f"\033[{_status_line_count}A\033[J")
        sys.stderr.flush()
        _status_line_count = 0


from acu_sed.config import Settings
from acu_sed.runtime_wiring import build_runtime
from acu_sed.sed_model_onnx import OnnxYamnetLogMelConfig, OnnxYamnetLogMelSedModel
from acu_sed.sed_model_rknn import RknnYamnetLogMelConfig, RknnYamnetLogMelSedModel
from acu_sed.threading_runtime import ThreadContext
from acu_sed.threads.sed_thread import SedWindowParams, run_sed_thread
from acu_sed.threads.event_detection_thread import run_event_detection_thread
from acu_sed.event_detection_config import (
    EventDetectionConfig,
    default_emergency_categories,
    load_config_from_yaml,
)


def _override_subpattern_bonus(
    config: EventDetectionConfig,
    *,
    enabled: bool,
) -> tuple[EventDetectionConfig, int]:
    """Toggle subpattern bonus globally across all class specs."""

    changed = 0
    new_categories = []
    for cat in config.categories:
        cat_changed = False
        new_classes = []
        for cls in cat.classes:
            cur = cls.subpattern_bonus
            if bool(cur.enabled) != bool(enabled):
                cls = replace(cls, subpattern_bonus=replace(cur, enabled=bool(enabled)))
                changed += 1
                cat_changed = True
            new_classes.append(cls)
        if cat_changed:
            new_categories.append(replace(cat, classes=tuple(new_classes)))
        else:
            new_categories.append(cat)

    if changed <= 0:
        return config, 0
    return replace(config, categories=tuple(new_categories)), changed


def _require(module_name: str, pip_hint: str) -> None:
    try:
        importlib.import_module(module_name)
    except ModuleNotFoundError as exc:
        print(
            f"{module_name} is not installed. Install it first, e.g.:\n  {pip_hint}\n",
            file=sys.stderr,
        )
        raise SystemExit(2) from exc


def _check_rknpu_device_best_effort() -> None:
    candidates = ["/dev/rknn", "/dev/rknpu", "/dev/rknpu0", "/dev/rknpu1", "/dev/rknpu2"]
    found = [p for p in candidates if os.path.exists(p)]
    if not found:
        print(
            "RKNN backend selected but no Rockchip NPU device node found.\n"
            "Expected one of: /dev/rknn, /dev/rknpu, /dev/rknpu0, /dev/rknpu1, /dev/rknpu2\n"
            "Continuing best-effort (may fail at init_runtime).\n",
            file=sys.stderr,
        )
        return

    for p in found:
        rp = os.path.realpath(p)
        if os.access(rp, os.R_OK | os.W_OK):
            return

    pretty = ", ".join(sorted(set(found + [os.path.realpath(p) for p in found])))
    print(
        "RKNN backend selected but the NPU device node exists without R/W permission.\n"
        f"Found: {pretty}\n"
        "Continuing best-effort (may fail at init_runtime).\n",
        file=sys.stderr,
    )


def _resample_to_16k(x: np.ndarray, *, src_sr: int) -> np.ndarray:
    """Resample x (frames, channels) float32 to 16kHz."""

    if int(src_sr) == 16000:
        return np.asarray(x, dtype=np.float32)

    # Prefer scipy's polyphase resampler if available.
    try:
        from scipy.signal import resample_poly  # type: ignore

        g = math.gcd(int(src_sr), 16000)
        up = 16000 // g
        down = int(src_sr) // g
        y = resample_poly(np.asarray(x, dtype=np.float32), up, down, axis=0)
        return np.asarray(y, dtype=np.float32)
    except ModuleNotFoundError:
        pass

    # Fallback: linear interpolation (good enough for smoke / basic usage).
    xx = np.asarray(x, dtype=np.float32)
    n_in = int(xx.shape[0])
    if n_in <= 1:
        return np.zeros((0, int(xx.shape[1])), dtype=np.float32)

    n_out = int(round((n_in * 16000) / float(src_sr)))
    n_out = max(1, n_out)

    t_in = np.linspace(0.0, 1.0, num=n_in, endpoint=False, dtype=np.float64)
    t_out = np.linspace(0.0, 1.0, num=n_out, endpoint=False, dtype=np.float64)

    out = np.empty((n_out, int(xx.shape[1])), dtype=np.float32)
    for ch in range(int(xx.shape[1])):
        out[:, ch] = np.interp(t_out, t_in, xx[:, ch]).astype(np.float32)
    return out


def _quantize_to_int16_and_back(x: np.ndarray) -> tuple[np.ndarray, np.ndarray]:
    """Force 16-bit PCM semantics: float32 -> int16 -> float32."""

    xf = np.asarray(x, dtype=np.float32)
    xf = np.clip(xf, -1.0, 1.0)
    xi16 = np.round(xf * np.float32(32767.0)).astype(np.int16)
    # Convert back to float32 in [-1, 1] (approx).
    xback = (xi16.astype(np.float32) / np.float32(32768.0)).astype(np.float32)
    return xi16, xback


def _load_wav_as_pcm_16k_16bit_f32(path: Path) -> tuple[np.ndarray, dict[str, object]]:
    """Load WAV and convert to 16kHz + int16 semantics, returning float32 (frames, 1)."""

    if not path.exists():
        raise SystemExit(f"wav not found: {path}")

    # Try soundfile first (supports many WAV encodings).
    data = None
    sr = None
    backend = None
    try:
        import soundfile as sf  # type: ignore

        d, s = sf.read(str(path), dtype="float32", always_2d=True)
        data = np.asarray(d, dtype=np.float32)
        sr = int(s)
        backend = "soundfile"
    except ModuleNotFoundError:
        backend = "wave"
    except Exception as exc:
        # If soundfile is present but fails, fall back to wave for PCM16.
        backend = f"soundfile_failed({exc!r})->wave"

    if data is None or sr is None:
        import wave

        with wave.open(str(path), "rb") as wf:
            sr = int(wf.getframerate())
            nchan = int(wf.getnchannels())
            sampwidth = int(wf.getsampwidth())
            nframes = int(wf.getnframes())
            if sampwidth != 2:
                raise SystemExit(
                    f"wave backend supports only 16-bit PCM (sampwidth=2). got sampwidth={sampwidth} bytes. "
                    "Install 'soundfile' for broader WAV support: pip install soundfile"
                )
            raw = wf.readframes(nframes)
            pcm_i16 = np.frombuffer(raw, dtype="<i2").reshape(-1, nchan)
            data = (pcm_i16.astype(np.float32) / np.float32(32768.0)).astype(np.float32)

    assert data is not None and sr is not None

    # Convert to mono.
    if data.ndim != 2:
        raise SystemExit(f"unexpected wav data shape: {data.shape}")
    if int(data.shape[1]) == 1:
        mono = data
    else:
        mono = np.mean(data, axis=1, keepdims=True).astype(np.float32)

    # Resample to 16kHz.
    mono_16k = _resample_to_16k(mono, src_sr=int(sr))

    # Enforce int16 semantics.
    pcm_i16, pcm_f32 = _quantize_to_int16_and_back(mono_16k)

    info = {
        "path": str(path),
        "backend": backend,
        "src_sr_hz": int(sr),
        "dst_sr_hz": 16000,
        "src_channels": int(data.shape[1]),
        "dst_channels": 1,
        "dst_dtype": "int16->float32",
        "dst_frames": int(pcm_f32.shape[0]),
        "duration_s": float(pcm_f32.shape[0]) / 16000.0,
        "peak": float(np.max(np.abs(pcm_f32))) if pcm_f32.size else 0.0,
    }

    # Return float32 (frames, 1)
    return np.ascontiguousarray(pcm_f32.reshape(-1, 1), dtype=np.float32), info


def _run_wav_playback_thread(
    ctx: ThreadContext,
    *,
    ring_buffer,
    pcm_f32_16k_mono: np.ndarray,
    start_offset_s: float,
    max_duration_s: float | None,
    block_size: int,
    realtime: bool,
    speed: float,
) -> None:
    """Append file PCM into RingBuffer as if it were live mic audio."""

    sr = 16000
    if speed <= 0:
        speed = 1.0

    start_sample = int(round(max(0.0, float(start_offset_s)) * sr))
    end_sample = int(pcm_f32_16k_mono.shape[0])
    if max_duration_s is not None:
        end_sample = min(end_sample, start_sample + int(round(float(max_duration_s) * sr)))

    if start_sample >= end_sample:
        # Nothing to play.
        return

    t0 = time.monotonic()
    stream_ts = 0.0
    idx = int(start_sample)

    # Ensure block size is sane.
    bs = max(1, int(block_size))

    while not ctx.stop_event.is_set() and idx < end_sample:
        blk = pcm_f32_16k_mono[idx : min(idx + bs, end_sample), :]
        frames = int(blk.shape[0])
        if frames <= 0:
            break

        ring_buffer.append(blk, stream_ts=float(stream_ts))
        idx += frames
        stream_ts += float(frames) / float(sr)

        if realtime:
            # Pace to real-time (or speed-adjusted time).
            target = t0 + (stream_ts / float(speed))
            now = time.monotonic()
            if target > now:
                time.sleep(target - now)


def main() -> None:
    parser = argparse.ArgumentParser(
        description=(
            "Phase 3 file playback: wav -> (16kHz/16bit normalize) -> RingBuffer + SED thread (ONNX or RKNN) -> sed_score_queue\n\n"
            "This script intentionally requires external Python log-mel processing (log-mel-input models)."
        )
    )
    parser.add_argument("--wav", type=str, required=True, help="Path to input wav file")
    parser.add_argument("--start-offset", type=float, default=0.0, help="seconds offset into wav")
    parser.add_argument(
        "--duration",
        type=float,
        default=None,
        help="Optional max seconds to play from the file (default: until EOF)",
    )
    parser.add_argument("--block-size", type=int, default=1024, help="frames per append (mic-like)")
    parser.add_argument("--ring-buffer-seconds", type=float, default=10.0)
    parser.add_argument(
        "--realtime",
        action="store_true",
        help="Pace playback to wall clock like real-time input (default: on)",
    )
    parser.add_argument(
        "--no-realtime",
        action="store_true",
        help="Disable real-time pacing (runs as fast as possible)",
    )
    parser.add_argument(
        "--speed",
        type=float,
        default=1.0,
        help="Playback speed factor when --realtime is used (1.0 = real-time)",
    )

    parser.add_argument(
        "--backend",
        type=str,
        default="onnx",
        choices=("onnx", "rknn"),
        help="Inference backend: 'onnx' (onnxruntime) or 'rknn' (Rockchip NPU via rknn-toolkit-lite2)",
    )

    # Model options: log-mel models only (external frontend required).
    parser.add_argument(
        "--logmel-model",
        type=str,
        default="models/model_logmel_in_96x64.onnx",
        help="Path to log-mel-input ONNX (CNN-only) model (required for ONNX backend)",
    )
    parser.add_argument(
        "--rknn-model",
        type=str,
        default="models/model_logmel_in_96x64.rknn",
        help="Path to log-mel-input RKNN model (.rknn) (required for RKNN backend)",
    )
    parser.add_argument(
        "--rknn-core-mask",
        type=lambda s: int(s, 0),
        default=None,
        help="Optional RKNN runtime core mask (decimal or hex, e.g. 1, 0x1, 0x3)",
    )
    parser.add_argument(
        "--frontend-model",
        type=str,
        default="models/model.onnx",
        help=(
            "Waveform-input ONNX used only to load exact frontend constants (window/RFFT/mel). "
            "Usually the original YAMNet waveform model. (Required for Python log-mel frontend.)"
        ),
    )
    parser.add_argument(
        "--force-logmel-batch-dim",
        action="store_true",
        help="Always feed log-mel as (1, 96, 64) instead of (96, 64)",
    )

    parser.add_argument("--labels", type=str, default="models/yamnet_class_map.csv")
    parser.add_argument("--min-messages", type=int, default=3)
    parser.add_argument("--top-k", type=int, default=3)
    parser.add_argument(
        "--min-rms",
        type=float,
        default=1e-4,
        help="minimum RMS level required to consider input non-silent",
    )
    parser.add_argument(
        "--min-peak",
        type=float,
        default=1e-3,
        help="minimum peak(abs) required to consider input non-silent",
    )
    parser.add_argument(
        "--enable-events",
        action="store_true",
        help="Start EventDetection thread (EMA + FSM) and print severity changes",
    )
    parser.add_argument(
        "--event-config",
        type=str,
        default=None,
        help="Path to event detection YAML config (default: built-in preset). "
             "See configs/event_detection.yaml for format.",
    )
    parser.add_argument(
        "--no-subpattern-bonus",
        action="store_true",
        help="Disable subpattern bonus scoring (default: enabled by YAML/config)",
    )
    parser.add_argument(
        "--log-level",
        type=str,
        default="WARNING",
        choices=("CRITICAL", "ERROR", "WARNING", "INFO", "DEBUG"),
        help="Python logging level for runtime logs (set INFO to see FSM transition details)",
    )
    parser.add_argument(
        "--status-bar",
        action="store_true",
        help="Show real-time ANSI status bar (audio levels + FSM state) on stderr",
    )
    parser.add_argument(
        "--gui",
        action="store_true",
        help="Open a matplotlib GUI monitor window (requires matplotlib)",
    )
    parser.add_argument(
        "--enable-asr",
        action="store_true",
        help="Start ASR thread (requires --enable-events). "
             "Speech detected by YAMNet triggers transcription.",
    )
    parser.add_argument(
        "--asr-model",
        type=str,
        default=None,
        help="Path to NeMo ONNX ASR model (default: use DummyAsrModel for testing)",
    )

    args = parser.parse_args()

    logging.basicConfig(
        level=getattr(logging, str(args.log_level).upper(), logging.WARNING),
        format="%(levelname)s:%(name)s:%(message)s",
    )

    wav_path = Path(args.wav)
    pcm_f32, wav_info = _load_wav_as_pcm_16k_16bit_f32(wav_path)
    print(
        "Loaded wav:",
        f"backend={wav_info['backend']} src_sr={wav_info['src_sr_hz']}Hz src_ch={wav_info['src_channels']} -> 16000Hz mono",
        f"duration_s={wav_info['duration_s']:.2f} peak={wav_info['peak']:.3f}",
    )

    # External log-mel requires onnx weights.
    _require("onnx", "pip install onnx")

    if args.backend == "onnx":
        _require("onnxruntime", "pip install onnxruntime")
        logmel_model_path = Path(args.logmel_model)
        if not logmel_model_path.exists():
            raise SystemExit(
                f"logmel-input ONNX model not found: {logmel_model_path}\n"
                "Hint: build one via scripts/make_logmel_input_yamnet_onnx.py"
            )
    else:
        _require("rknnlite", "pip install rknn-toolkit-lite2")
        # _check_rknpu_device_best_effort()
        rknn_model_path = Path(args.rknn_model)
        if not rknn_model_path.exists():
            raise SystemExit(f"rknn model not found: {rknn_model_path}")

    settings = Settings(
        audio_sample_rate_hz=16000,
        audio_channels=1,
        audio_dtype="float32",
        ring_buffer_seconds=float(args.ring_buffer_seconds),
        # sed_window_seconds / sed_hop_seconds default to YAMNet defaults
        sed_score_timestamp="window_end",
    )

    wiring = build_runtime(settings)

    # Build model (always log-mel external processing).
    if args.backend == "rknn":
        model = RknnYamnetLogMelSedModel(
            RknnYamnetLogMelConfig(
                model_path=Path(args.rknn_model),
                frontend_model_path=Path(args.frontend_model),
                class_map_path=Path(args.labels),
                expected_sample_rate_hz=settings.audio_sample_rate_hz,
                force_batch_dim=bool(args.force_logmel_batch_dim),
                core_mask=args.rknn_core_mask,
            )
        )
    else:
        model = OnnxYamnetLogMelSedModel(
            OnnxYamnetLogMelConfig(
                model_path=Path(args.logmel_model),
                frontend_model_path=Path(args.frontend_model),
                class_map_path=Path(args.labels),
                expected_sample_rate_hz=settings.audio_sample_rate_hz,
                force_batch_dim=bool(args.force_logmel_batch_dim),
            )
        )

    if model.class_names:
        print(f"Loaded {len(model.class_names)} class labels from {args.labels}")
    else:
        print("No class map loaded; labels will be class_0..")

    ctx = ThreadContext(stop_event=threading.Event())

    realtime = True
    if bool(args.no_realtime):
        realtime = False
    if bool(args.realtime):
        realtime = True

    playback_t = threading.Thread(
        target=_run_wav_playback_thread,
        kwargs={
            "ctx": ctx,
            "ring_buffer": wiring.ring_buffer,
            "pcm_f32_16k_mono": pcm_f32,
            "start_offset_s": float(args.start_offset),
            "max_duration_s": float(args.duration) if args.duration is not None else None,
            "block_size": int(args.block_size),
            "realtime": bool(realtime),
            "speed": float(args.speed),
        },
        daemon=True,
        name="file_playback",
    )

    sed_t = threading.Thread(
        target=run_sed_thread,
        kwargs={
            "ctx": ctx,
            "ring_buffer": wiring.ring_buffer,
            "model": model,
            "sed_score_queue": wiring.sed_score_queue,
            "on_system_event": wiring.system_bus.emit,
            "params": SedWindowParams(
                window_seconds=settings.sed_window_seconds,
                hop_seconds=settings.sed_hop_seconds,
                score_timestamp=settings.sed_score_timestamp,
            ),
            "thread_name": f"{settings.thread_name_prefix}.sed",
        },
        daemon=True,
        name="sed_thread",
    )

    evt_t = None
    if args.enable_events:
        if args.event_config is not None:
            evt_config = load_config_from_yaml(args.event_config)
            print(f"Loaded event config from {args.event_config} "
                  f"({len(evt_config.categories)} categories)")
        else:
            evt_config = EventDetectionConfig(
                categories=default_emergency_categories(),
            )

        use_subpattern_bonus = not bool(args.no_subpattern_bonus)
        evt_config, changed_cnt = _override_subpattern_bonus(
            evt_config,
            enabled=use_subpattern_bonus,
        )
        if use_subpattern_bonus:
            print("Subpattern bonus: ON")
        else:
            print(f"Subpattern bonus: OFF (overrode {changed_cnt} class specs)")

        evt_kwargs = {
            "ctx": ctx,
            "sed_score_queue": wiring.sed_score_queue,
            "event_output_queue": wiring.event_output_queue,
            "on_system_event": wiring.system_bus.emit,
            "config": evt_config,
            "thread_name": f"{settings.thread_name_prefix}.event_detection",
        }

    # --- ASR thread (requires event detection) ---
    asr_t = None
    if args.enable_asr:
        if not args.enable_events:
            print("WARNING: --enable-asr requires --enable-events; ignoring", file=sys.stderr)
        else:
            from acu_sed.asr_config import AsrConfig, AsrPreprocessConfig
            from acu_sed.asr_model import DummyAsrModel, OnnxNemoAsrModel, OnnxNemoAsrConfig
            from acu_sed.threads.asr_thread import run_asr_thread

            if args.asr_model is not None:
                asr_model = OnnxNemoAsrModel(OnnxNemoAsrConfig(
                    model_path=Path(args.asr_model),
                ))
                print(f"ASR model: NeMo ONNX ({args.asr_model})")
            else:
                asr_model = DummyAsrModel()
                print("ASR model: DummyAsrModel (for pipeline testing)")

            asr_config = AsrConfig(enabled=True)
            asr_preprocess_config = AsrPreprocessConfig()

            evt_kwargs["asr_trigger_queue"] = wiring.asr_trigger_queue

            _detector_holder: list = []
            evt_kwargs["detector_holder"] = _detector_holder

            trigger_cat = asr_config.trigger_category

            def _get_trigger_active() -> bool:
                if _detector_holder:
                    return _detector_holder[0].is_category_active(trigger_cat)
                return False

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
                    "preprocess_config": asr_preprocess_config,
                    "sample_rate_hz": settings.audio_sample_rate_hz,
                    "thread_name": f"{settings.thread_name_prefix}.asr",
                    "get_trigger_active": _get_trigger_active,
                },
                daemon=True,
                name="asr_thread",
            )

    if args.enable_events:
        evt_t = threading.Thread(
            target=run_event_detection_thread,
            kwargs=evt_kwargs,
            daemon=True,
            name="event_detection",
        )

    playback_t.start()
    sed_t.start()
    if evt_t is not None:
        evt_t.start()
        print("EventDetection thread started (EMA + FSM → severity)")
    if asr_t is not None:
        asr_t.start()
        print("ASR thread started")

    # Display mode
    use_gui = bool(args.gui) and bool(args.enable_events)
    use_status_bar = bool(args.status_bar) and bool(args.enable_events) and not use_gui

    # Shared state (written by drain loop, read by GUI/status bar)
    state = {
        "severity": "NORMAL",
        "agg_score": 0.0,
        "class_states": {},       # label → {state, score, category}
        "yamnet_top": [],         # [(label, score), ...] raw YAMNet top scores
        "peak_dbfs": None,
        "rms_dbfs": None,
        "received": 0,
        "max_rms": 0.0,
        "max_peak": 0.0,
    }
    top1_counts: Counter[str] = Counter()
    score_sums: dict[str, float] = defaultdict(float)
    score_counts: Counter[str] = Counter()
    last_status_time = 0.0

    print(
        "Running file playback ("
        f"window={settings.sed_window_seconds:.2f}s, hop={settings.sed_hop_seconds:.2f}s, "
        f"realtime={realtime}, speed={float(args.speed):.2f}x)..."
    )

    def _drain_once() -> None:
        """One iteration of the drain loop. Updates shared state."""
        nonlocal last_status_time

        # Surface any system events.
        evt = wiring.system_bus.try_get()
        if evt is not None:
            print(f"system_event: {evt.kind} {evt.detail}", file=sys.stderr)

        # Track input energy from latest available audio (best-effort).
        win = wiring.ring_buffer.available_window()
        if win is not None:
            _oldest_ts, newest_ts = win
            start_ts = max(0.0, float(newest_ts) - float(settings.sed_window_seconds))
            pcm_recent = wiring.ring_buffer.read_range(
                start_ts, float(newest_ts), allow_partial=True,
            )
            if pcm_recent is not None and pcm_recent.size > 0:
                x = pcm_recent.astype(np.float32, copy=False)
                peak = float(np.max(np.abs(x)))
                rms = float(np.sqrt(np.mean(np.square(x))))
                if peak > state["max_peak"]:
                    state["max_peak"] = peak
                if rms > state["max_rms"]:
                    state["max_rms"] = rms
                state["peak_dbfs"] = 20.0 * math.log10(max(peak, 1e-10))
                state["rms_dbfs"] = 20.0 * math.log10(max(rms, 1e-10))

        # --- Drain event_output_queue when event detection is enabled ---
        if args.enable_events:
            while True:
                try:
                    evt_msg = wiring.event_output_queue.get_nowait()
                except queue.Empty:
                    break

                evt_ts = float(evt_msg.get("stream_ts", 0.0) or 0.0)
                hop_s = float(settings.sed_hop_seconds)
                if hop_s > 0.0:
                    frame_idx = max(1, int(round(evt_ts / hop_s)))
                else:
                    frame_idx = 0
                frame_prefix = f"[F{frame_idx:05d}]"
                msg_type = evt_msg.get("type")

                # Update tracked state
                if msg_type == "severity_change":
                    state["severity"] = str(evt_msg.get("new_level", "NORMAL"))
                    state["agg_score"] = float(evt_msg.get("aggregate_score", 0.0))
                elif msg_type == "severity_status":
                    state["severity"] = str(evt_msg.get("level", "NORMAL"))
                    state["agg_score"] = float(evt_msg.get("aggregate_score", 0.0))
                elif msg_type == "class_event":
                    label = evt_msg.get("label", "")
                    new_state = str(evt_msg.get("new_state", "IDLE"))
                    if new_state == "IDLE":
                        state["class_states"].pop(label, None)
                    else:
                        state["class_states"][label] = {
                            "state": new_state,
                            "score": float(evt_msg.get("smoothed_score", 0.0)),
                            "category": evt_msg.get("category", ""),
                        }
                elif msg_type == "yamnet_scores":
                    state["yamnet_top"] = list(evt_msg.get("top_scores", []))
                    continue  # no text log for raw scores

                # Print text log (clear status bar first if active)
                if use_status_bar:
                    _clear_status()

                if msg_type == "severity_change":
                    print(
                        "\033[1;31m{} [SEVERITY] {} → {}  agg={:.2f}  cats={}  ts={:.3f}\033[0m".format(
                            frame_prefix,
                            evt_msg.get("prev_level"),
                            evt_msg.get("new_level"),
                            evt_msg.get("aggregate_score", 0.0),
                            evt_msg.get("active_categories", {}),
                            evt_ts,
                        )
                    )
                elif msg_type == "severity_status":
                    if not use_status_bar and not use_gui:
                        print(
                            "\033[1;34m{} [SEVERITY-STATE] level={}  agg={:.2f}  cats={}  ts={:.3f}\033[0m".format(
                                frame_prefix,
                                evt_msg.get("level", "NORMAL"),
                                evt_msg.get("aggregate_score", 0.0),
                                evt_msg.get("active_categories", {}),
                                evt_ts,
                            )
                        )
                elif msg_type == "class_event":
                    print(
                        "{} [CLASS] {} ({}) {} → {}  score={:.3f}  ts={:.3f}".format(
                            frame_prefix,
                            evt_msg.get("label"),
                            evt_msg.get("category"),
                            evt_msg.get("prev_state"),
                            evt_msg.get("new_state"),
                            evt_msg.get("smoothed_score", 0.0),
                            evt_ts,
                        )
                    )

        # --- Drain asr_output_queue (when ASR is enabled) ---
        if asr_t is not None:
            while True:
                try:
                    asr_msg = wiring.asr_output_queue.get_nowait()
                except queue.Empty:
                    break
                asr_ts = float(asr_msg.get("stream_ts", 0.0) or 0.0)
                if use_status_bar:
                    _clear_status()
                print(
                    "\033[1;32m[ASR] \"{}\""
                    "  lang={}  conf={:.2f}  seg=[{:.1f}-{:.1f}s]  ts={:.3f}\033[0m".format(
                        asr_msg.get("text", ""),
                        asr_msg.get("language", "?"),
                        asr_msg.get("confidence", -1.0),
                        asr_msg.get("segment_start_ts", 0.0),
                        asr_msg.get("segment_end_ts", 0.0),
                        asr_ts,
                    )
                )

            # --- Periodic status bar render ---
            if use_status_bar:
                now = time.monotonic()
                if now - last_status_time >= 0.5:
                    last_status_time = now
                    bar = _render_status_bar(
                        peak_dbfs=state["peak_dbfs"],
                        rms_dbfs=state["rms_dbfs"],
                        severity=state["severity"],
                        agg_score=state["agg_score"],
                        class_states=state["class_states"],
                    )
                    _print_status(bar)

        # --- Drain sed_score_queue (only when NOT consumed by event detection) ---
        if not args.enable_events:
            try:
                msg = wiring.sed_score_queue.get_nowait()
            except queue.Empty:
                return

            state["received"] = state.get("received", 0) + 1
            scores = msg.get("class_scores", {})
            if isinstance(scores, dict) and scores:
                items = [(k, float(v)) for k, v in scores.items() if v is not None]
                items = [(k, v) for (k, v) in items if not np.isnan(v)]
                items.sort(key=lambda kv: kv[1], reverse=True)
                top = items[: int(args.top_k)]
                if top:
                    top1_counts[top[0][0]] += 1
                for k, v in top:
                    score_sums[k] += float(v)
                    score_counts[k] += 1
            else:
                top = []

            peak_val = msg.get("peak")
            rms_val = msg.get("rms")
            peak_dbfs = msg.get("peak_dbfs")
            rms_dbfs = msg.get("rms_dbfs")

            print(
                "sed_score[{}] ts={} lag_s={} pk={} rms={} pk_dbfs={} rms_dbfs={} top={}".format(
                    state["received"],
                    msg.get("stream_ts"),
                    msg.get("lag_s"),
                    None if peak_val is None else round(float(peak_val), 4),
                    None if rms_val is None else round(float(rms_val), 4),
                    None if peak_dbfs is None else round(float(peak_dbfs), 1),
                    None if rms_dbfs is None else round(float(rms_dbfs), 1),
                    [(k, round(v, 4)) for (k, v) in top],
                )
            )
        else:
            state["received"] = state.get("received", 0) + 1

    # --- GUI mode: drain in background thread, GUI in main thread ---
    if use_gui:
        from monitor_gui import MonitorGui

        gui = MonitorGui()
        gui.set_stop_event(ctx.stop_event)
        def _gui_snapshot() -> dict:
            s = dict(state)
            s["class_states"] = dict(s.get("class_states", {}))
            s["yamnet_top"] = list(s.get("yamnet_top", []))
            return s

        gui.set_update_callback(_gui_snapshot)

        def _drain_loop() -> None:
            grace_deadline: float | None = None
            while not ctx.stop_event.is_set():
                try:
                    _drain_once()
                except Exception as e:
                    print(f"drain error: {e}", file=sys.stderr)

                if not playback_t.is_alive() and grace_deadline is None:
                    grace_deadline = time.monotonic() + 1.0
                if grace_deadline is not None and time.monotonic() >= grace_deadline:
                    break

                time.sleep(0.02)
            gui.request_stop()

        drain_t = threading.Thread(target=_drain_loop, daemon=True, name="drain_loop")

        try:
            drain_t.start()
            gui.run()  # blocks until window closed
        finally:
            ctx.stop_event.set()
            drain_t.join(timeout=2.0)
            playback_t.join(timeout=2.0)
            sed_t.join(timeout=2.0)
            if evt_t is not None:
                evt_t.join(timeout=2.0)
            if asr_t is not None:
                asr_t.join(timeout=2.0)

    # --- Normal mode: drain in main thread ---
    else:
        grace_deadline: float | None = None

        try:
            while True:
                _drain_once()

                if not playback_t.is_alive() and grace_deadline is None:
                    grace_deadline = time.monotonic() + 1.0
                if grace_deadline is not None and time.monotonic() >= grace_deadline:
                    break

                time.sleep(0.02)
        finally:
            if use_status_bar:
                _clear_status()
            ctx.stop_event.set()
            playback_t.join(timeout=2.0)
            sed_t.join(timeout=2.0)
            if evt_t is not None:
                evt_t.join(timeout=2.0)
            if asr_t is not None:
                asr_t.join(timeout=2.0)

    received = state.get("received", 0)
    max_rms = state["max_rms"]
    max_peak = state["max_peak"]

    if received < int(args.min_messages):
        print(
            f"phase3 file smoke failed: expected >= {args.min_messages} messages, got {received}",
            file=sys.stderr,
        )
        raise SystemExit(1)

    if max_rms < float(args.min_rms) and max_peak < float(args.min_peak):
        print(
            "phase3 file smoke failed: audio appears silent "
            f"(max_rms={max_rms:.2e} < {float(args.min_rms):.2e} and "
            f"max_peak={max_peak:.2e} < {float(args.min_peak):.2e})",
            file=sys.stderr,
        )
        raise SystemExit(1)

    print(f"audio levels ok: max_rms={max_rms:.2e} max_peak={max_peak:.2e}")

    if top1_counts:
        most_common = top1_counts.most_common(10)
        summary = []
        for label, cnt in most_common:
            avg = score_sums[label] / max(1, score_counts[label])
            summary.append((label, cnt, round(float(avg), 4)))
        print(f"top-1 label summary (label, count, avg_score): {summary}")

    print(f"phase3 file smoke ok ({received} messages)")


if __name__ == "__main__":
    main()
