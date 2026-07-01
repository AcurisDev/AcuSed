from __future__ import annotations

import argparse
from dataclasses import dataclass
from functools import lru_cache
from pathlib import Path

import numpy as np


@dataclass(frozen=True)
class YamnetFrontendConfig:
    model_path: Path
    sample_rate_hz: int = 16000
    # NOTE:
    # - Many pipelines talk about a "0.96s" window (15360 samples @ 16kHz).
    # - But to produce 96 STFT frames with (frame_length=400, step=160), the exact patch length is:
    #     (96 - 1) * 160 + 400 = 15600 samples  (~0.975s)
    # This repo's YAMNet ONNX computes log-mel using this 15600-sample patch. If you provide only
    # 15360 samples (0.96s), it is effectively zero-padded to 15600 before framing so outputs match.
    patch_samples: int = 15600
    stft_frame_length: int = 400
    stft_frame_step: int = 160
    fft_length: int = 512
    mel_bins: int = 64
    # The ONNX graph uses log(mel + 1e-3) (verified from silence output -6.907755 ~= ln(1e-3)).
    log_epsilon: float = 1e-3


@dataclass(frozen=True)
class YamnetFrontendWeights:
    rfft_const: np.ndarray  # shape (2, 257, 512)
    rfft_const_t: np.ndarray  # shape (2, 512, 257) (pre-transposed for matmul)
    window: np.ndarray  # shape (400,)
    mel_weights: np.ndarray  # shape (257, 64)


def export_frontend_constants_npz(
    *,
    model_path: Path | str,
    out_npz: Path | str,
) -> Path:
    """Extract frontend constants from a waveform-input YAMNet ONNX and save them to `.npz`.

    This lets other projects avoid shipping the ONNX just to compute log-mel, and also avoids
    requiring the `onnx` Python package at runtime.
    """

    model_path = Path(model_path)
    out_npz = Path(out_npz)

    w = _load_weights(str(model_path))

    np.savez(
        str(out_npz),
        # store the pre-transposed constant for fast matmul
        rfft_const_t=np.asarray(w.rfft_const_t, dtype=np.float32),
        window=np.asarray(w.window, dtype=np.float32),
        mel_weights=np.asarray(w.mel_weights, dtype=np.float32),
        # config fields needed to guarantee identical framing
        sample_rate_hz=np.asarray([16000], dtype=np.int32),
        patch_samples=np.asarray([15600], dtype=np.int32),
        stft_frame_length=np.asarray([400], dtype=np.int32),
        stft_frame_step=np.asarray([160], dtype=np.int32),
        fft_length=np.asarray([512], dtype=np.int32),
        mel_bins=np.asarray([64], dtype=np.int32),
        log_epsilon=np.asarray([1e-3], dtype=np.float32),
    )
    return out_npz


def _load_frontend_constants_npz(npz_path: Path | str) -> tuple[YamnetFrontendConfig, YamnetFrontendWeights]:
    p = Path(npz_path)
    data = np.load(str(p))

    def _scalar_int(name: str) -> int:
        v = np.asarray(data[name]).reshape(-1)
        if v.size != 1:
            raise ValueError(f"{name} must be a scalar in {p}")
        return int(v[0])

    def _scalar_float(name: str) -> float:
        v = np.asarray(data[name]).reshape(-1)
        if v.size != 1:
            raise ValueError(f"{name} must be a scalar in {p}")
        return float(v[0])

    cfg = YamnetFrontendConfig(
        model_path=p,
        sample_rate_hz=_scalar_int("sample_rate_hz"),
        patch_samples=_scalar_int("patch_samples"),
        stft_frame_length=_scalar_int("stft_frame_length"),
        stft_frame_step=_scalar_int("stft_frame_step"),
        fft_length=_scalar_int("fft_length"),
        mel_bins=_scalar_int("mel_bins"),
        log_epsilon=_scalar_float("log_epsilon"),
    )

    rfft_const_t = np.asarray(data["rfft_const_t"], dtype=np.float32)
    window = np.asarray(data["window"], dtype=np.float32)
    mel_weights = np.asarray(data["mel_weights"], dtype=np.float32)

    _require_shape(rfft_const_t, (2, 512, 257), "rfft_const_t")
    _require_shape(window, (400,), "window")
    _require_shape(mel_weights, (257, 64), "mel_weights")

    w = YamnetFrontendWeights(
        rfft_const=np.empty((0,), dtype=np.float32),
        rfft_const_t=np.ascontiguousarray(rfft_const_t),
        window=np.ascontiguousarray(window),
        mel_weights=np.ascontiguousarray(mel_weights),
    )
    return cfg, w


class YamnetLogMelFrontend:
    """Import-friendly log-mel frontend that matches this repo's YAMNet ONNX.

    Typical usage in another project (after copying this file):

        from yamnet_logmel_standalone import YamnetLogMelFrontend

        fe = YamnetLogMelFrontend(model_path="waveform_yamnet.onnx")
        logmel = fe.compute(waveform_float32_16khz)
        fe.save_npy(logmel, "sample_logmel.npy")
    """

    def __init__(
        self,
        *,
        model_path: Path | str | None = None,
        constants_npz: Path | str | None = None,
        sample_rate_hz: int = 16000,
    ) -> None:
        """Create a frontend.

        Provide either:
        - model_path: waveform-input YAMNet ONNX (loads constants from initializers), or
        - constants_npz: `.npz` file created by `export_frontend_constants_npz`.
        """

        if (model_path is None) == (constants_npz is None):
            raise ValueError("provide exactly one of model_path or constants_npz")

        if constants_npz is not None:
            cfg, w = _load_frontend_constants_npz(constants_npz)
            if int(sample_rate_hz) != int(cfg.sample_rate_hz):
                raise ValueError(f"sample_rate_hz={sample_rate_hz} not supported; expected {cfg.sample_rate_hz}")
            self._cfg = cfg
            self._weights = w
            return

        assert model_path is not None
        self._cfg = YamnetFrontendConfig(model_path=Path(model_path), sample_rate_hz=int(sample_rate_hz))
        if int(self._cfg.sample_rate_hz) != 16000:
            raise ValueError(f"sample_rate_hz={sample_rate_hz} not supported; expected 16000")

        self._weights = _load_weights(str(self._cfg.model_path))

    @classmethod
    def from_npz(cls, *, constants_npz: Path | str, sample_rate_hz: int = 16000) -> "YamnetLogMelFrontend":
        return cls(constants_npz=constants_npz, sample_rate_hz=sample_rate_hz)

    @property
    def sample_rate_hz(self) -> int:
        return int(self._cfg.sample_rate_hz)

    @property
    def patch_samples(self) -> int:
        return int(self._cfg.patch_samples)

    def compute(self, pcm: np.ndarray) -> np.ndarray:
        """Compute log-mel features.

        Args:
            pcm: np.ndarray shaped (frames,) or (frames, channels), float/int.

        Returns:
            log_mel: float32 array shaped (96, 64)
        """

        x = _to_mono_waveform(pcm)
        patch = _extract_patch(x, patch_samples=self._cfg.patch_samples)
        return _compute_logmel_from_patch(patch, cfg=self._cfg, w=self._weights)

    def compute_batched(self, pcm: np.ndarray) -> np.ndarray:
        """Compute log-mel with an explicit batch dim: (1, 96, 64)."""

        logmel = self.compute(pcm)
        return logmel.reshape(1, *logmel.shape)

    def save_npy(self, logmel: np.ndarray, out_path: Path | str, *, overwrite: bool = False) -> Path:
        """Save a log-mel tensor to a float32 `.npy` file."""

        p = Path(out_path)
        if p.exists() and not overwrite:
            raise FileExistsError(f"output exists (use overwrite=True): {p}")

        arr = np.asarray(logmel, dtype=np.float32)
        if arr.shape not in ((96, 64), (1, 96, 64)):
            raise ValueError(f"logmel must have shape (96,64) or (1,96,64); got {arr.shape}")

        np.save(str(p), arr.astype(np.float32, copy=False))
        return p


def save_logmel_npy(
    logmel: np.ndarray,
    out_path: Path | str,
    *,
    overwrite: bool = False,
) -> Path:
    """Convenience function for saving log-mel tensors to `.npy`."""

    p = Path(out_path)
    if p.exists() and not overwrite:
        raise FileExistsError(f"output exists (use overwrite=True): {p}")

    arr = np.asarray(logmel, dtype=np.float32)
    if arr.shape not in ((96, 64), (1, 96, 64)):
        raise ValueError(f"logmel must have shape (96,64) or (1,96,64); got {arr.shape}")

    np.save(str(p), arr.astype(np.float32, copy=False))
    return p


def _require_shape(arr: np.ndarray, shape: tuple[int, ...], name: str) -> None:
    if tuple(arr.shape) != tuple(shape):
        raise ValueError(f"{name} has shape {arr.shape}, expected {shape}")


@lru_cache(maxsize=8)
def _load_weights(model_path: str) -> YamnetFrontendWeights:
    try:
        import onnx
        from onnx import numpy_helper
    except ModuleNotFoundError as exc:
        raise ModuleNotFoundError(
            "onnx is required to load the exact YAMNet frontend constants from the model. "
            "Install it with: pip install onnx"
        ) from exc

    m = onnx.load(model_path)
    init = {t.name: t for t in m.graph.initializer}

    # RFFT constant
    rfft_name = None
    for k in init:
        if k.lower().startswith("cst_rfft_512"):
            rfft_name = k
            break
    if rfft_name is None:
        # Fallback: any initializer matching (2,257,512)
        for k, t in init.items():
            if tuple(t.dims) == (2, 257, 512):
                rfft_name = k
                break
    if rfft_name is None:
        raise ValueError("could not find rfft constant initializer (expected shape (2,257,512))")

    rfft_const = numpy_helper.to_array(init[rfft_name]).astype(np.float32, copy=False)
    _require_shape(rfft_const, (2, 257, 512), "rfft_const")

    rfft_const_t = np.transpose(rfft_const, (0, 2, 1)).astype(np.float32, copy=False)
    _require_shape(rfft_const_t, (2, 512, 257), "rfft_const_t")
    rfft_const_t = np.ascontiguousarray(rfft_const_t)

    # Hann window used before FFT (periodic Hann, length 400)
    window_name = None
    for k, t in init.items():
        if tuple(t.dims) == (400,) and k.endswith("/Mul_3/y:0"):
            window_name = k
            break
    if window_name is None:
        # Fallback: any (400,)
        for k, t in init.items():
            if tuple(t.dims) == (400,):
                window_name = k
                break
    if window_name is None:
        raise ValueError("could not find window initializer (expected shape (400,))")

    window = numpy_helper.to_array(init[window_name]).astype(np.float32, copy=False)
    _require_shape(window, (400,), "window")

    # Mel weight matrix used in MatMul (257 -> 64)
    mel_name = None
    for k, t in init.items():
        if tuple(t.dims) == (257, 64) and "MatMul/b" in k:
            mel_name = k
            break
    if mel_name is None:
        # Fallback: any (257,64)
        for k, t in init.items():
            if tuple(t.dims) == (257, 64):
                mel_name = k
                break
    if mel_name is None:
        raise ValueError("could not find mel weight initializer (expected shape (257,64))")

    mel_weights = numpy_helper.to_array(init[mel_name]).astype(np.float32, copy=False)
    _require_shape(mel_weights, (257, 64), "mel_weights")

    return YamnetFrontendWeights(
        rfft_const=rfft_const,
        rfft_const_t=rfft_const_t,
        window=window,
        mel_weights=mel_weights,
    )


def _to_mono_waveform(pcm: np.ndarray) -> np.ndarray:
    x = np.asarray(pcm, dtype=np.float32)
    if x.ndim == 1:
        return np.ascontiguousarray(x)
    if x.ndim != 2:
        raise ValueError("pcm must have shape (frames,) or (frames, channels)")
    if x.shape[1] == 1:
        mono = x[:, 0]
    else:
        mono = np.mean(x, axis=1)
    return np.ascontiguousarray(mono, dtype=np.float32)


def _extract_patch(x: np.ndarray, *, patch_samples: int) -> np.ndarray:
    if x.shape[0] < patch_samples:
        pad = patch_samples - int(x.shape[0])
        return np.pad(x, (0, pad), mode="constant").astype(np.float32, copy=False)
    if x.shape[0] > patch_samples:
        return x[-patch_samples:].astype(np.float32, copy=False)
    return x


def _frame_signal(x: np.ndarray, *, frame_length: int, frame_step: int, num_frames: int) -> np.ndarray:
    if x.shape[0] < (num_frames - 1) * frame_step + frame_length:
        raise ValueError("signal too short for requested framing")

    shape = (num_frames, frame_length)
    strides = (x.strides[0] * frame_step, x.strides[0])
    framed = np.lib.stride_tricks.as_strided(x, shape=shape, strides=strides)
    return np.ascontiguousarray(framed, dtype=np.float32)


def yamnet_log_mel_from_waveform(
    pcm: np.ndarray,
    *,
    sample_rate_hz: int = 16000,
    model_path: Path | str = "models/model.onnx",
) -> np.ndarray:
    """Compute log-mel features that match this repo's YAMNet ONNX (output_2).

    Returns:
        log_mel: np.ndarray with shape (96, 64), dtype float32

    Notes:
    - Uses the exact window, RFFT constant and mel weight matrix embedded in the ONNX.
    - Matches the ONNX graph's magnitude-spectrogram (not power) + log(mel + 1e-3).
    - Operates on the most-recent 15600 samples (0.975s) to match the export.
    """

    cfg = YamnetFrontendConfig(model_path=Path(model_path), sample_rate_hz=sample_rate_hz)
    if int(sample_rate_hz) != int(cfg.sample_rate_hz):
        raise ValueError(f"sample_rate_hz={sample_rate_hz} not supported; expected {cfg.sample_rate_hz}")

    w = _load_weights(str(cfg.model_path))

    x = _to_mono_waveform(pcm)
    patch = _extract_patch(x, patch_samples=cfg.patch_samples)

    # Framing: patch=15600, frame_length=400, step=160 => 96 frames.
    num_frames = 1 + (cfg.patch_samples - cfg.stft_frame_length) // cfg.stft_frame_step
    if num_frames != 96:
        raise RuntimeError(f"unexpected num_frames={num_frames}; expected 96")

    frames = _frame_signal(
        patch,
        frame_length=cfg.stft_frame_length,
        frame_step=cfg.stft_frame_step,
        num_frames=num_frames,
    )

    frames = frames * w.window.reshape(1, -1)

    # Zero-pad to fft_length=512.
    if cfg.fft_length < cfg.stft_frame_length:
        raise ValueError("fft_length must be >= frame_length")
    if cfg.fft_length != cfg.stft_frame_length:
        frames_512 = np.zeros((num_frames, cfg.fft_length), dtype=np.float32)
        frames_512[:, : cfg.stft_frame_length] = frames
        frames = frames_512

    real = frames @ w.rfft_const_t[0]
    imag = frames @ w.rfft_const_t[1]

    mag = np.sqrt(real * real + imag * imag).astype(np.float32)
    mel = (mag @ w.mel_weights).astype(np.float32)
    log_mel = np.log(mel + np.float32(cfg.log_epsilon)).astype(np.float32)
    _require_shape(log_mel, (96, 64), "log_mel")
    return log_mel


def _compute_logmel_from_patch(
    patch: np.ndarray,
    *,
    cfg: YamnetFrontendConfig,
    w: YamnetFrontendWeights,
) -> np.ndarray:
    num_frames = 1 + (cfg.patch_samples - cfg.stft_frame_length) // cfg.stft_frame_step
    if num_frames != 96:
        raise RuntimeError(f"unexpected num_frames={num_frames}; expected 96")

    frames = _frame_signal(
        patch,
        frame_length=cfg.stft_frame_length,
        frame_step=cfg.stft_frame_step,
        num_frames=num_frames,
    )

    frames = frames * w.window.reshape(1, -1)

    if cfg.fft_length < cfg.stft_frame_length:
        raise ValueError("fft_length must be >= frame_length")
    frames_512 = np.zeros((num_frames, cfg.fft_length), dtype=np.float32)
    frames_512[:, : cfg.stft_frame_length] = frames

    real = frames_512 @ w.rfft_const_t[0]
    imag = frames_512 @ w.rfft_const_t[1]

    mag = np.sqrt(real * real + imag * imag).astype(np.float32)
    mel = (mag @ w.mel_weights).astype(np.float32)
    log_mel = np.log(mel + np.float32(cfg.log_epsilon)).astype(np.float32)
    _require_shape(log_mel, (96, 64), "log_mel")
    return log_mel


def load_wav_mono(path: Path | str) -> tuple[np.ndarray, int]:
    """Load a WAV file as float32 mono.

    Prefers `soundfile` if installed; otherwise falls back to `wave` (PCM only).
    Returns (waveform, sample_rate_hz).
    """

    p = Path(path)

    # Best-effort path: soundfile handles many WAV encodings.
    try:
        import soundfile as sf  # type: ignore

        data, sr = sf.read(str(p), dtype="float32", always_2d=True)
        # data: (frames, channels)
        if data.shape[1] == 1:
            mono = data[:, 0]
        else:
            mono = np.mean(data, axis=1)
        return np.ascontiguousarray(mono, dtype=np.float32), int(sr)
    except ModuleNotFoundError:
        pass

    import wave

    with wave.open(str(p), "rb") as wf:
        sr = int(wf.getframerate())
        channels = int(wf.getnchannels())
        sampwidth = int(wf.getsampwidth())
        nframes = int(wf.getnframes())
        raw = wf.readframes(nframes)

    if channels <= 0:
        raise ValueError("invalid channel count")

    # Decode PCM samples.
    if sampwidth == 2:
        x = np.frombuffer(raw, dtype="<i2").reshape(-1, channels).astype(np.float32)
        x *= 1.0 / 32768.0
    elif sampwidth == 3:
        b = np.frombuffer(raw, dtype=np.uint8)
        if (b.size % (channels * 3)) != 0:
            raise ValueError("invalid 24-bit PCM byte length")
        b = b.reshape(-1, channels, 3)
        # Little-endian 24-bit -> int32 with sign extension.
        v = (b[..., 0].astype(np.int32) | (b[..., 1].astype(np.int32) << 8) | (b[..., 2].astype(np.int32) << 16))
        sign_bit = 1 << 23
        v = (v ^ sign_bit) - sign_bit
        x = v.astype(np.float32) * (1.0 / float(1 << 23))
    elif sampwidth == 4:
        # Standard PCM int32.
        x = np.frombuffer(raw, dtype="<i4").reshape(-1, channels).astype(np.float32)
        x *= 1.0 / float(1 << 31)
    else:
        raise ValueError(
            f"unsupported WAV sample width: {sampwidth} bytes. "
            "Install soundfile for broader WAV support: pip install soundfile"
        )

    if x.shape[1] == 1:
        mono = x[:, 0]
    else:
        mono = np.mean(x, axis=1)
    return np.ascontiguousarray(mono, dtype=np.float32), sr


def _iter_inputs(input_path: Path, glob_pat: str) -> list[Path]:
    if input_path.is_file():
        return [input_path]
    if not input_path.is_dir():
        raise SystemExit(f"input path not found: {input_path}")

    files = sorted(input_path.glob(glob_pat))
    return [p for p in files if p.is_file()]


def _parse_args() -> argparse.Namespace:
    p = argparse.ArgumentParser(
        description=(
            "Standalone (copyable) log-mel frontend that matches acu_sed/acu_sed/logmel_frontend.py. "
            "Useful for building INT8 calibration datasets for log-mel-input YAMNet models."
        )
    )
    p.add_argument("--input", type=str, default="", help="WAV file or directory")
    p.add_argument("--glob", type=str, default="*.wav", help="Glob pattern when --input is a directory")
    p.add_argument("--out-dir", type=str, default="", help="Output directory for .npy files")
    p.add_argument(
        "--model",
        type=str,
        default="models/model.onnx",
        help="Waveform-input YAMNet ONNX used only to load frontend constants",
    )
    p.add_argument(
        "--constants-npz",
        type=str,
        default="",
        help=(
            "Optional: load frontend constants from a .npz (created by --export-constants-npz). "
            "If set, --model is not needed and the `onnx` package is not required."
        ),
    )
    p.add_argument(
        "--export-constants-npz",
        type=str,
        default="",
        help="If set, export frontend constants from --model to this .npz and exit",
    )
    p.add_argument("--sample-rate", type=int, default=16000, help="Expected sample rate (must match WAV)")
    p.add_argument(
        "--batch",
        action="store_true",
        help="Save with leading batch dim: (1, 96, 64) instead of (96, 64)",
    )
    p.add_argument(
        "--suffix",
        type=str,
        default="_logmel",
        help="Suffix added to output filename stem (before .npy)",
    )
    p.add_argument("--overwrite", action="store_true", help="Overwrite existing .npy outputs")
    p.add_argument(
        "--dataset-txt",
        type=str,
        default="",
        help="If set, write a dataset manifest text file listing generated .npy paths",
    )
    p.add_argument("--max-files", type=int, default=0, help="Optional limit when --input is a directory")
    return p.parse_args()


def main() -> None:
    args = _parse_args()

    if args.export_constants_npz:
        model_path = Path(args.model)
        if not model_path.exists():
            raise SystemExit(f"model not found: {model_path}")
        out_npz = export_frontend_constants_npz(model_path=model_path, out_npz=Path(args.export_constants_npz))
        print(f"wrote frontend constants: {out_npz}")
        return

    if not args.input:
        raise SystemExit("--input is required unless --export-constants-npz is used")
    if not args.out_dir:
        raise SystemExit("--out-dir is required unless --export-constants-npz is used")

    input_path = Path(args.input)
    out_dir = Path(args.out_dir)
    out_dir.mkdir(parents=True, exist_ok=True)

    if args.constants_npz:
        fe = YamnetLogMelFrontend.from_npz(constants_npz=Path(args.constants_npz), sample_rate_hz=int(args.sample_rate))
    else:
        model_path = Path(args.model)
        if not model_path.exists():
            raise SystemExit(f"model not found: {model_path}")
        fe = YamnetLogMelFrontend(model_path=model_path, sample_rate_hz=int(args.sample_rate))

    inputs = _iter_inputs(input_path, str(args.glob))
    if int(args.max_files) > 0:
        inputs = inputs[: int(args.max_files)]

    if not inputs:
        raise SystemExit("no input files found")

    written: list[Path] = []

    for wav_path in inputs:
        wav, sr = load_wav_mono(wav_path)
        if int(sr) != int(args.sample_rate):
            raise SystemExit(f"sample rate mismatch for {wav_path}: got {sr} expected {args.sample_rate}")

        logmel_to_save = fe.compute_batched(wav) if args.batch else fe.compute(wav)

        out_path = out_dir / f"{wav_path.stem}{args.suffix}.npy"
        if out_path.exists() and not args.overwrite:
            raise SystemExit(f"output exists (use --overwrite): {out_path}")

        fe.save_npy(logmel_to_save, out_path, overwrite=True)
        written.append(out_path)

    if args.dataset_txt:
        dataset_path = Path(args.dataset_txt)
        dataset_path.parent.mkdir(parents=True, exist_ok=True)
        dataset_path.write_text("\n".join(str(p) for p in written) + "\n", encoding="utf-8")

    print(f"wrote {len(written)} files to {out_dir}")


if __name__ == "__main__":
    main()
