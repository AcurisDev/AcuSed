from __future__ import annotations

import argparse
import ctypes
import importlib
import logging
import math
from collections import Counter, defaultdict
from dataclasses import replace
import queue
import sys
import threading
import time
from pathlib import Path
import os


# Allow running this script directly without installing the package.
_REPO_ROOT = Path(__file__).resolve().parents[1]
if str(_REPO_ROOT) not in sys.path:
    sys.path.insert(0, str(_REPO_ROOT))


def _preload_conda_libstdcxx() -> None:
    """Preload conda's libstdc++ to avoid CXXABI mismatches on aarch64.

    On some aarch64 setups, importing numpy/vendor SDK libraries can cause the
    system libstdc++.so.6 to be loaded first. Later importing `onnx` (a C++
    extension) can then fail with `CXXABI_* not found`.
    """

    prefix = os.environ.get("CONDA_PREFIX", "").strip()
    if not prefix:
        return

    lib_path = Path(prefix) / "lib" / "libstdc++.so.6"
    if not lib_path.exists():
        return

    try:
        ctypes.CDLL(str(lib_path), mode=ctypes.RTLD_GLOBAL)
    except OSError:
        # Best-effort; if this fails we continue and may still hit an ImportError.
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

    # Set only if not already explicitly provided by the user.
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
    # Move cursor up to clear previous status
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


from acu_sed.audio_source import SoundDeviceConfig, SoundDeviceSource
from acu_sed.config import Settings
from acu_sed.runtime_wiring import build_runtime
from acu_sed.sed_model_onnx import (
    OnnxYamnetConfig,
    OnnxYamnetLogMelConfig,
    OnnxYamnetLogMelSedModel,
    OnnxYamnetSedModel,
)
from acu_sed.sed_model_rknn import RknnYamnetLogMelConfig, RknnYamnetLogMelSedModel
from acu_sed.threading_runtime import ThreadContext
from acu_sed.threads.audio_input_thread import RetryPolicy, run_audio_input_thread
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


def _check_rknpu_device_or_exit() -> None:
    # Device node names vary by BSP/kernel packaging.
    # - Common: /dev/rknpu, /dev/rknpu0, /dev/rknpu1, ...
    # - Some boards expose NPU via a render node; /dev/rknn may be a symlink to /dev/dri/renderD*.
    candidates: list[str] = []
    candidates.append("/dev/rknn")
    candidates.append("/dev/rknpu")
    candidates.append("/dev/rknpu0")
    candidates.append("/dev/rknpu1")
    candidates.append("/dev/rknpu2")

    found: list[str] = []
    for p in candidates:
        if os.path.exists(p):
            found.append(p)

    if not found:
        print(
            "RKNN backend selected but no Rockchip NPU device node found.\n"
            "Expected one of: /dev/rknn, /dev/rknpu, /dev/rknpu0, /dev/rknpu1, /dev/rknpu2\n\n"
            "This usually means the NPU driver is not loaded (or the BSP uses a different node name).\n"
            "Fix: load the NPU driver module (platform-specific), then retry.\n",
            file=sys.stderr,
        )
        # raise SystemExit(2)

    # Best-effort permission check (resolve symlinks like /dev/rknn -> /dev/dri/renderD*).
    resolved: list[str] = []
    for p in found:
        rp = os.path.realpath(p)
        resolved.append(rp)
        if os.access(rp, os.R_OK | os.W_OK):
            return

    pretty = ", ".join(sorted(set(found + resolved)))
    print(
        "RKNN backend selected but the NPU device node exists without R/W permission.\n"
        f"Found: {pretty}\n\n"
        "Fix: adjust device permissions (udev rules) or run with sufficient privileges.\n",
        file=sys.stderr,
    )
    #raise SystemExit(2)


def _clear_temp_record() -> None:
    """Remove all files in temp_record/ to start with a clean slate."""
    d = Path("temp_record")
    if d.is_dir():
        import shutil
        shutil.rmtree(d)
    d.mkdir(exist_ok=True)


def _set_mic_volume(percent: int = 90) -> None:
    """Set ALSA capture volume via amixer (Linux only, best-effort)."""
    import platform
    import subprocess

    if platform.system() != "Linux":
        return
    try:
        subprocess.run(
            ["amixer", "set", "Capture", f"{percent}%"],
            capture_output=True,
            timeout=5,
        )
        print(f"[ACU] mic capture volume set to {percent}%")
    except FileNotFoundError:
        pass  # amixer not available
    except Exception as e:
        print(f"[ACU] mic volume set failed: {e}")


def main() -> None:
    _clear_temp_record()
    _set_mic_volume(90)

    parser = argparse.ArgumentParser(
        description=(
            "Phase 3 live smoke: mic -> RingBuffer + SED thread (ONNX or RKNN) -> sed_score_queue"
        )
    )
    parser.add_argument("--duration", type=float, default=6.0, help="seconds to run")
    parser.add_argument("--device", type=int, default=None)
    parser.add_argument("--block-size", type=int, default=1024)
    parser.add_argument("--ring-buffer-seconds", type=float, default=10.0)
    parser.add_argument("--model", type=str, default="models/model.onnx")
    parser.add_argument(
        "--backend",
        type=str,
        default="onnx",
        choices=("onnx", "rknn"),
        help="Inference backend: 'onnx' (onnxruntime) or 'rknn' (Rockchip NPU via rknn-toolkit-lite2)",
    )
    parser.add_argument(
        "--logmel-model",
        type=str,
        default=None,
        help=(
            "Optional: path to log-mel-input ONNX (CNN-only) model. "
            "If set, compute log-mel in Python and feed this model instead of --model."
            " (ONNX backend only)"
        ),
    )
    parser.add_argument(
        "--rknn-model",
        type=str,
        default="models/model_logmel_in_96x64.rknn",
        help=(
            "Path to log-mel-input RKNN model (.rknn). "
            "This repo provides an INT8-quantized model at models/model_logmel_in_96x64.rknn"
        ),
    )
    parser.add_argument(
        "--rknn-core-mask",
        type=lambda s: int(s, 0),
        default=None,
        help=(
            "Optional RKNN runtime core mask (platform-dependent). "
            "Accepts decimal or hex (e.g. 1, 0x1, 0x3)."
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
    parser.add_argument("--min-messages", type=int, default=3)
    parser.add_argument("--top-k", type=int, default=3)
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

    _require("sounddevice", "pip install sounddevice")

    if args.backend == "onnx":
        _require("onnxruntime", "pip install onnxruntime")
        if args.logmel_model is not None:
            _require("onnx", "pip install onnx")
    else:
        # RKNN backend always uses the Python log-mel frontend.
        if args.logmel_model is not None:
            print(
                "--logmel-model is for the ONNX backend. For RKNN use --rknn-model instead.\n",
                file=sys.stderr,
            )
            raise SystemExit(2)
        _require("onnx", "pip install onnx")
        _require("rknnlite", "pip install rknn-toolkit-lite2")
        _check_rknpu_device_or_exit()

    settings = Settings(
        audio_sample_rate_hz=16000,
        audio_channels=1,
        audio_dtype="float32",
        ring_buffer_seconds=float(args.ring_buffer_seconds),
        # sed_window_seconds / sed_hop_seconds default to YAMNet defaults in Settings
        sed_score_timestamp="window_end",
    )

    wiring = build_runtime(settings)

    cfg = SoundDeviceConfig(
        sample_rate_hz=settings.audio_sample_rate_hz,
        channels=settings.audio_channels,
        dtype=settings.audio_dtype,
        block_size=int(args.block_size),
        device=args.device,
    )
    source = SoundDeviceSource(cfg)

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

    if model.class_names:
        print(f"Loaded {len(model.class_names)} class labels from {args.labels}")
    else:
        print("No class map loaded; labels will be class_0..")

    ctx = ThreadContext(stop_event=threading.Event())

    audio_t = threading.Thread(
        target=run_audio_input_thread,
        kwargs={
            "ctx": ctx,
            "ring_buffer": wiring.ring_buffer,
            "source": source,
            "on_system_event": wiring.system_bus.emit,
            "retry": RetryPolicy(max_retries=3),
            "thread_name": f"{settings.thread_name_prefix}.audio_input",
        },
        daemon=True,
        name="smoke_audio_input",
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
        name="smoke_sed",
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

            # EventDetector 공유: 쓰레드 시작 후 detector가 채워짐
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
                name="smoke_asr",
            )

    if args.enable_events:
        evt_t = threading.Thread(
            target=run_event_detection_thread,
            kwargs=evt_kwargs,
            daemon=True,
            name="smoke_event_detection",
        )

    audio_t.start()
    sed_t.start()
    if evt_t is not None:
        evt_t.start()
        print("EventDetection thread started (EMA + FSM → severity)")
    if asr_t is not None:
        asr_t.start()
        print("ASR thread started")

    deadline = time.monotonic() + float(args.duration)
    received = 0
    max_rms = 0.0
    max_peak = 0.0
    top1_counts: Counter[str] = Counter()
    score_sums: dict[str, float] = defaultdict(float)
    score_counts: Counter[str] = Counter()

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
        "asr_results": [],        # recent ASR results (list of dicts)
    }
    top1_counts: Counter[str] = Counter()
    score_sums: dict[str, float] = defaultdict(float)
    score_counts: Counter[str] = Counter()
    last_status_time = 0.0

    print(
        f"Running for {args.duration:.1f}s (window={settings.sed_window_seconds:.2f}s, hop={settings.sed_hop_seconds:.2f}s)..."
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

                # Store for GUI
                asr_entry = {
                    "text": asr_msg.get("text", ""),
                    "language": asr_msg.get("language", "?"),
                    "confidence": float(asr_msg.get("confidence", -1.0)),
                    "segment_start_ts": float(
                        asr_msg.get("segment_start_ts", 0.0)),
                    "segment_end_ts": float(
                        asr_msg.get("segment_end_ts", 0.0)),
                    "stream_ts": asr_ts,
                }
                asr_list = state["asr_results"]
                asr_list.append(asr_entry)
                # Keep last 10 results
                if len(asr_list) > 10:
                    state["asr_results"] = asr_list[-10:]

                if use_status_bar:
                    _clear_status()
                print(
                    "\033[1;34m[ASR] \"{}\""
                    "  lang={}  conf={:.2f}"
                    "  seg=[{:.1f}-{:.1f}s]"
                    "  ts={:.3f}\033[0m".format(
                        asr_entry["text"],
                        asr_entry["language"],
                        asr_entry["confidence"],
                        asr_entry["segment_start_ts"],
                        asr_entry["segment_end_ts"],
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

            peak = msg.get("peak")
            rms = msg.get("rms")
            peak_dbfs = msg.get("peak_dbfs")
            rms_dbfs = msg.get("rms_dbfs")

            print(
                "sed_score[{}] ts={} lag_s={} pk={} rms={} pk_dbfs={} rms_dbfs={} top={}".format(
                    state["received"],
                    msg.get("stream_ts"),
                    msg.get("lag_s"),
                    None if peak is None else round(float(peak), 4),
                    None if rms is None else round(float(rms), 4),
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
            s["asr_results"] = list(s.get("asr_results", []))
            return s

        gui.set_update_callback(_gui_snapshot)

        def _drain_loop() -> None:
            deadline_bg = time.monotonic() + float(args.duration)
            drain_iter = 0
            last_hb = time.monotonic()
            while not ctx.stop_event.is_set() and time.monotonic() < deadline_bg:
                try:
                    _drain_once()
                except Exception as e:
                    print(f"drain error: {e}", file=sys.stderr)
                drain_iter += 1
                now = time.monotonic()
                if now - last_hb >= 5.0:
                    last_hb = now
                time.sleep(0.05)
            # Duration expired → request GUI close
            gui.request_stop()

        drain_t = threading.Thread(target=_drain_loop, daemon=True, name="drain_loop")

        try:
            drain_t.start()
            gui.run()  # blocks until window closed
        finally:
            ctx.stop_event.set()
            drain_t.join(timeout=2.0)
            audio_t.join(timeout=2.0)
            sed_t.join(timeout=2.0)
            if evt_t is not None:
                evt_t.join(timeout=2.0)
            if asr_t is not None:
                asr_t.join(timeout=2.0)

    # --- Normal mode: drain in main thread ---
    else:
        try:
            while time.monotonic() < deadline:
                _drain_once()
                time.sleep(0.05)
        finally:
            if use_status_bar:
                _clear_status()
            ctx.stop_event.set()
            audio_t.join(timeout=2.0)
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
            f"phase3 live onnx smoke failed: expected >= {args.min_messages} messages, got {received}",
            file=sys.stderr,
        )
        raise SystemExit(1)

    if max_rms < float(args.min_rms) and max_peak < float(args.min_peak):
        print(
            "phase3 live onnx smoke failed: audio appears silent "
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

    print(f"phase3 live onnx smoke ok ({received} messages)")


if __name__ == "__main__":
    main()
