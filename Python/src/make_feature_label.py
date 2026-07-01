from __future__ import annotations

import argparse
import csv
import math
import sys
import time
from pathlib import Path
from typing import TYPE_CHECKING, Optional

if TYPE_CHECKING:
    import numpy as np


# Allow running this script directly without installing the package.
_REPO_ROOT = Path(__file__).resolve().parent
if str(_REPO_ROOT) not in sys.path:
    sys.path.insert(0, str(_REPO_ROOT))


def _require(module_name: str, pip_hint: str) -> None:
    try:
        __import__(module_name)
    except ModuleNotFoundError as exc:
        print(
            f"{module_name} is not installed. Install it first, e.g.:\n  {pip_hint}\n",
            file=sys.stderr,
        )
        raise SystemExit(2) from exc


def _resample_to_16k(x: np.ndarray, *, src_sr: int) -> np.ndarray:
    """Resample x (frames, channels) float32 to 16kHz."""

    import numpy as np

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

    # Fallback: linear interpolation.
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

    import numpy as np

    xf = np.asarray(x, dtype=np.float32)
    xf = np.clip(xf, -1.0, 1.0)
    xi16 = np.round(xf * np.float32(32767.0)).astype(np.int16)
    xback = (xi16.astype(np.float32) / np.float32(32768.0)).astype(np.float32)
    return xi16, xback


def _load_wav_as_pcm_16k_16bit_f32(path: Path) -> tuple[np.ndarray, dict[str, object]]:
    """Load WAV and convert to 16kHz + int16 semantics, returning float32 (frames, 1)."""

    import numpy as np

    if not path.exists():
        raise SystemExit(f"wav not found: {path}")

    data = None
    sr: Optional[int] = None
    backend: str = "unknown"

    # Try soundfile first (supports many WAV encodings).
    try:
        import soundfile as sf  # type: ignore

        d, s = sf.read(str(path), dtype="float32", always_2d=True)
        data = np.asarray(d, dtype=np.float32)
        sr = int(s)
        backend = "soundfile"
    except ModuleNotFoundError:
        backend = "wave"
    except (RuntimeError, ValueError, OSError) as exc:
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
    _pcm_i16, pcm_f32 = _quantize_to_int16_and_back(mono_16k)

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

    return np.ascontiguousarray(pcm_f32.reshape(-1, 1), dtype=np.float32), info


def _load_class_map(path: Path) -> list[str]:
    if not path.exists():
        return []

    names: list[str] = []
    with path.open("r", encoding="utf-8") as f:
        reader = csv.reader(f)
        # Skip header if present
        next(reader, None)
        for row in reader:
            if len(row) >= 3:
                names.append(row[2])
            elif len(row) >= 1:
                names.append(row[0])
    return names


def _topk(vec: np.ndarray, k: int) -> list[tuple[int, float]]:
    import numpy as np

    v = np.asarray(vec).reshape(-1)
    kk = max(1, min(int(k), int(v.shape[0])))
    idx = np.argpartition(-v, kk - 1)[:kk]
    idx = idx[np.argsort(-v[idx])]
    return [(int(i), float(v[i])) for i in idx]


def _select_scores_tensor(outputs: list[np.ndarray], *, num_classes: Optional[int]) -> np.ndarray:
    """Heuristically pick the class-score output.

    Typical YAMNet exports:
      - scores: (T, C) or (1, T, C)
      - embeddings: (T, D)
      - logmel: (T, 96, 64) or similar
    """

    import numpy as np

    candidates: list[np.ndarray] = []
    for arr in outputs:
        if not isinstance(arr, np.ndarray) or arr.size == 0:
            continue

        s = arr
        if s.ndim == 3 and s.shape[0] == 1:
            s = s[0]

        if s.ndim == 2:
            candidates.append(arr)

    if not candidates:
        # Last resort: first output.
        return outputs[0]

    if num_classes is not None:
        for arr in candidates:
            s = arr[0] if (arr.ndim == 3 and arr.shape[0] == 1) else arr
            if int(s.shape[-1]) == int(num_classes):
                return arr

    # Fall back to the candidate with the largest last dimension.
    best = max(candidates, key=lambda a: int((a[0] if (a.ndim == 3 and a.shape[0] == 1) else a).shape[-1]))
    return best


def _as_time_s(t: float) -> str:
    return f"{t:8.3f}s"


def _dbfs(x: float, *, floor_db: float = -120.0, eps: float = 1e-12) -> float:
    import numpy as np

    v = float(abs(x))
    if v <= 0.0:
        return float(floor_db)
    db = 20.0 * float(np.log10(np.float64(v) + np.float64(eps)))
    return float(max(float(floor_db), db))


def _window_levels(x: "np.ndarray") -> tuple[float, float, float, float]:
    """Return (peak, rms, peak_dbfs, rms_dbfs) for window x."""

    import numpy as np

    xx = np.asarray(x, dtype=np.float32).reshape(-1)
    if xx.size == 0:
        return 0.0, 0.0, -120.0, -120.0
    peak = float(np.max(np.abs(xx)))
    rms = float(np.sqrt(np.mean(np.square(xx), dtype=np.float32)))
    return peak, rms, _dbfs(peak), _dbfs(rms)


def main() -> int:
    p = argparse.ArgumentParser(
        description=(
            "Run YAMNet waveform-input ONNX on a WAV file and log the per-patch top-k predictions.\n\n"
            "- Default model: models/model.onnx (includes log-mel in the graph)\n"
            "- Output log: pattern_logs/<input_stem>.log (also prints to stdout)"
        )
    )
    p.add_argument("wav", type=Path, help="Path to input wav file")
    p.add_argument("--model", type=Path, default=Path("models/model.onnx"), help="Waveform-input YAMNet ONNX")
    p.add_argument(
        "--labels",
        type=Path,
        default=Path("models/yamnet_class_map.csv"),
        help="YAMNet class map CSV (used for label names)",
    )
    p.add_argument("--top-k", type=int, default=5, help="Top-k labels to print per patch")
    p.add_argument(
        "--hop-seconds",
        type=float,
        default=0.48,
        help="Assumed hop between consecutive YAMNet patches (for timestamps)",
    )
    p.add_argument(
        "--window-seconds",
        type=float,
        default=0.96,
        help="Assumed window length per YAMNet patch (for timestamps)",
    )
    p.add_argument(
        "--providers",
        type=str,
        default="CPUExecutionProvider",
        help="onnxruntime providers comma-separated (default: CPUExecutionProvider)",
    )

    args = p.parse_args()

    _require("numpy", "pip install numpy")
    _require("onnxruntime", "pip install onnxruntime")

    import numpy as np
    import onnxruntime as ort  # type: ignore

    wav_path: Path = args.wav
    model_path: Path = args.model

    if not model_path.exists():
        raise SystemExit(f"ONNX model not found: {model_path}")

    pcm_f32_16k_mono, info = _load_wav_as_pcm_16k_16bit_f32(wav_path)

    class_names = _load_class_map(Path(args.labels))
    num_classes = int(len(class_names)) if class_names else None

    out_dir = Path("pattern_logs")
    out_dir.mkdir(parents=True, exist_ok=True)
    out_path = out_dir / f"{wav_path.stem}.log"

    providers = [s.strip() for s in str(args.providers).split(",") if s.strip()]

    sess = ort.InferenceSession(str(model_path), providers=providers)
    inputs = sess.get_inputs()
    outputs_meta = sess.get_outputs()
    if not inputs:
        raise SystemExit("model has no inputs")
    if not outputs_meta:
        raise SystemExit("model has no outputs")

    input_name = inputs[0].name

    # Prepare waveform input.
    # pcm_f32_16k_mono: (frames, 1)
    mono = pcm_f32_16k_mono[:, 0].astype(np.float32, copy=False)

    # Match model input rank.
    in_shape = inputs[0].shape
    # Typical: [None] or [1, None]
    if len(in_shape) == 1:
        x = np.ascontiguousarray(mono, dtype=np.float32)
    else:
        x = np.ascontiguousarray(mono.reshape(1, -1), dtype=np.float32)

    t_start = time.monotonic()
    y_list = sess.run(None, {input_name: x})
    infer_ms = (time.monotonic() - t_start) * 1000.0

    # Select score tensor and normalize to (T, C)
    scores_raw = _select_scores_tensor([np.asarray(a) for a in y_list], num_classes=num_classes)
    scores = np.asarray(scores_raw)
    if scores.ndim == 3 and scores.shape[0] == 1:
        scores = scores[0]
    if scores.ndim == 1:
        scores = scores.reshape(1, -1)
    if scores.ndim != 2:
        # Last resort: flatten to (1, C)
        scores = scores.reshape(1, -1)

    # If class_names length mismatches, fall back to class_{i}
    if (num_classes is None) or (int(scores.shape[-1]) != int(num_classes)):
        class_names = [f"class_{i}" for i in range(int(scores.shape[-1]))]

    header_lines = [
        f"wav={wav_path}",
        f"wav_info={info}",
        f"model={model_path}",
        f"providers={providers}",
        f"input_name={input_name} input_shape={in_shape}",
        f"outputs={[o.name for o in outputs_meta]}",
        f"scores_shape={tuple(int(x) for x in scores.shape)} top_k={int(args.top_k)}",
        f"timing_infer_ms={infer_ms:.3f}",
        "",
        "# Per-patch predictions:",
        "# idx  [t0..t1]  levels: pk/rms (linear), pk_db/rms_db (dBFS)  topk: label=score, ...",
    ]

    with out_path.open("w", encoding="utf-8") as f:
        for line in header_lines:
            print(line)
            f.write(line + "\n")

        hop = float(args.hop_seconds)
        win = float(args.window_seconds)
        sr = 16000.0
        win_samples = int(round(win * sr))

        for i in range(int(scores.shape[0])):
            t0 = float(i) * hop
            t1 = t0 + win

            s0 = int(round(t0 * sr))
            s1 = s0 + win_samples
            s0 = max(0, min(int(mono.shape[0]), s0))
            s1 = max(0, min(int(mono.shape[0]), s1))
            w = mono[s0:s1]
            peak, rms, peak_db, rms_db = _window_levels(w)

            row = scores[i]
            items = _topk(row, int(args.top_k))
            pretty = ", ".join(f"{class_names[idx]}={score:.4f}" for idx, score in items)
            msg = (
                f"{i:04d} [{_as_time_s(t0)}..{_as_time_s(t1)}] "
                f"pk={peak:.4f} rms={rms:.4f} pk_db={peak_db:6.1f} rms_db={rms_db:6.1f} "
                f"{pretty}"
            )
            print(msg)
            f.write(msg + "\n")

    print(f"\nSaved: {out_path}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
