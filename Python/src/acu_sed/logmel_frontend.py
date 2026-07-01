from __future__ import annotations

from dataclasses import dataclass
from functools import lru_cache
import os
from pathlib import Path
import sys
import ctypes

import numpy as np


@dataclass(frozen=True)
class YamnetFrontendConfig:
    model_path: Path
    sample_rate_hz: int = 16000
    # YAMNet export in this repo uses a 0.975s patch (15600 samples) internally.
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


def _select_logmel_backend(backend: str | None) -> str:
    b = (backend or os.environ.get("ACU_LOGMEL_BACKEND", "fft")).strip().lower()
    if b in ("fft", "rfft"):
        return "fft"
    if b in ("matmul", "const", "onnx"):
        return "matmul"
    raise ValueError(f"unknown logmel backend: {backend!r} (use 'fft' or 'matmul')")


def _require_shape(arr: np.ndarray, shape: tuple[int, ...], name: str) -> None:
    if tuple(arr.shape) != tuple(shape):
        raise ValueError(f"{name} has shape {arr.shape}, expected {shape}")


def _prefer_conda_libs_for_cpp_extensions() -> None:
    """Best-effort fix for C++ extension imports under Conda on some ARM images.

    In some execution contexts (e.g. editor-run without full conda activation),
    importing the `onnx` C++ extension may accidentally resolve `libstdc++.so.6`
    from the system instead of the conda environment, causing CXXABI errors.

    Prepending the interpreter's `<prefix>/lib` to `LD_LIBRARY_PATH` is a
    pragmatic workaround.
    """

    try:
        prefix = os.environ.get("CONDA_PREFIX", "").strip()
        if not prefix:
            # Infer conda/venv prefix from the current interpreter location.
            # For conda: <prefix>/bin/python
            prefix = str(Path(sys.executable).resolve().parent.parent)

        libdir_path = (Path(prefix) / "lib").resolve()
        libdir = str(libdir_path)
        if not libdir_path.exists():
            return

        # Most robust: preload conda's libstdc++ into the global namespace.
        # This avoids CXXABI symbol errors when the loader accidentally resolves
        # system libstdc++ first.
        try:
            libstdcpp = libdir_path / "libstdc++.so.6"
            if libstdcpp.exists():
                ctypes.CDLL(str(libstdcpp), mode=ctypes.RTLD_GLOBAL)
        except OSError:
            pass

        ld = os.environ.get("LD_LIBRARY_PATH", "")
        parts = [p for p in ld.split(":") if p]
        if libdir in parts:
            return
        os.environ["LD_LIBRARY_PATH"] = ":".join([libdir, *parts])
    except Exception:
        # Never let this break normal imports.
        return


@lru_cache(maxsize=8)
def _load_weights(model_path: str) -> YamnetFrontendWeights:
    _prefer_conda_libs_for_cpp_extensions()

    import onnx
    from onnx import numpy_helper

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

    # Precompute the transpose used in the hot path.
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
        # Fallback: any (400,) initializer that looks like a Hann window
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
        # Streaming-friendly: keep the most recent samples.
        return x[-patch_samples:].astype(np.float32, copy=False)
    return x


def _frame_signal(x: np.ndarray, *, frame_length: int, frame_step: int, num_frames: int) -> np.ndarray:
    # Create a (num_frames, frame_length) view.
    # Assumes x is long enough (callers ensure padding/cropping).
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
    backend: str | None = None,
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

    b = _select_logmel_backend(backend)
    if b == "fft":
        return _compute_logmel_from_patch_fft(patch, cfg=cfg, w=w)
    return _compute_logmel_from_patch_matmul(patch, cfg=cfg, w=w)


def _compute_logmel_from_patch_matmul(
    patch: np.ndarray,
    *,
    cfg: YamnetFrontendConfig,
    w: YamnetFrontendWeights,
) -> np.ndarray:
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
    frames_512 = np.zeros((num_frames, cfg.fft_length), dtype=np.float32)
    frames_512[:, : cfg.stft_frame_length] = frames

    real = frames_512 @ w.rfft_const_t[0]
    imag = frames_512 @ w.rfft_const_t[1]

    mag = np.sqrt(real * real + imag * imag).astype(np.float32)
    mel = (mag @ w.mel_weights).astype(np.float32)
    log_mel = np.log(mel + np.float32(cfg.log_epsilon)).astype(np.float32)
    _require_shape(log_mel, (96, 64), "log_mel")
    return log_mel


def _compute_logmel_from_patch_fft(
    patch: np.ndarray,
    *,
    cfg: YamnetFrontendConfig,
    w: YamnetFrontendWeights,
) -> np.ndarray:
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

    if cfg.fft_length < cfg.stft_frame_length:
        raise ValueError("fft_length must be >= frame_length")
    frames_512 = np.zeros((num_frames, cfg.fft_length), dtype=np.float32)
    frames_512[:, : cfg.stft_frame_length] = frames

    # RFFT via pocketfft (NumPy). This replaces the expensive (96x512)@const matmuls.
    spec = np.fft.rfft(frames_512, n=int(cfg.fft_length), axis=1)
    mag = np.abs(spec).astype(np.float32, copy=False)

    mel = (mag @ w.mel_weights).astype(np.float32, copy=False)
    log_mel = np.log(mel + np.float32(cfg.log_epsilon)).astype(np.float32, copy=False)
    _require_shape(log_mel, (96, 64), "log_mel")
    return log_mel


def _compute_logmel_frames_from_patch_matmul(
    patch: np.ndarray,
    *,
    cfg: YamnetFrontendConfig,
    w: YamnetFrontendWeights,
    start_frame: int,
    num_frames: int,
    frames_512_scratch: np.ndarray,
) -> np.ndarray:
    if start_frame < 0 or num_frames <= 0:
        raise ValueError("invalid frame range")

    # Frame i starts at sample i*frame_step.
    start_sample = int(start_frame) * int(cfg.stft_frame_step)
    x = patch[start_sample:]
    frames = _frame_signal(
        x,
        frame_length=cfg.stft_frame_length,
        frame_step=cfg.stft_frame_step,
        num_frames=num_frames,
    )
    frames = frames * w.window.reshape(1, -1)

    # Reuse a scratch buffer to reduce allocations.
    if frames_512_scratch.shape != (num_frames, cfg.fft_length):
        raise ValueError("frames_512_scratch has wrong shape")
    frames_512_scratch.fill(np.float32(0.0))
    frames_512_scratch[:, : cfg.stft_frame_length] = frames

    real = frames_512_scratch @ w.rfft_const_t[0]
    imag = frames_512_scratch @ w.rfft_const_t[1]

    mag = np.sqrt(real * real + imag * imag).astype(np.float32)
    mel = (mag @ w.mel_weights).astype(np.float32)
    log_mel = np.log(mel + np.float32(cfg.log_epsilon)).astype(np.float32)
    _require_shape(log_mel, (num_frames, 64), "log_mel")
    return log_mel


def _compute_logmel_frames_from_patch_fft(
    patch: np.ndarray,
    *,
    cfg: YamnetFrontendConfig,
    w: YamnetFrontendWeights,
    start_frame: int,
    num_frames: int,
    frames_512_scratch: np.ndarray,
) -> np.ndarray:
    if start_frame < 0 or num_frames <= 0:
        raise ValueError("invalid frame range")

    start_sample = int(start_frame) * int(cfg.stft_frame_step)
    x = patch[start_sample:]
    frames = _frame_signal(
        x,
        frame_length=cfg.stft_frame_length,
        frame_step=cfg.stft_frame_step,
        num_frames=num_frames,
    )
    frames = frames * w.window.reshape(1, -1)

    if frames_512_scratch.shape != (num_frames, cfg.fft_length):
        raise ValueError("frames_512_scratch has wrong shape")
    frames_512_scratch.fill(np.float32(0.0))
    frames_512_scratch[:, : cfg.stft_frame_length] = frames

    spec = np.fft.rfft(frames_512_scratch, n=int(cfg.fft_length), axis=1)
    mag = np.abs(spec).astype(np.float32, copy=False)
    mel = (mag @ w.mel_weights).astype(np.float32, copy=False)
    log_mel = np.log(mel + np.float32(cfg.log_epsilon)).astype(np.float32, copy=False)
    _require_shape(log_mel, (num_frames, 64), "log_mel")
    return log_mel


class YamnetLogMelStreamer:
    """Streaming log-mel frontend for YAMNet-like pipelines.

    Uses overlap between consecutive inference windows (e.g. SED hop=0.48s) to
    reuse previously computed log-mel frames, computing only the newly exposed
    tail frames.

    The fast-path requires:
    - fixed sample rate
    - hop_samples divisible by stft_frame_step (160)
    - consecutive calls that are exactly hop_samples apart (bitwise-equal overlap)
    """

    def __init__(
        self,
        *,
        model_path: Path | str,
        sample_rate_hz: int = 16000,
        hop_seconds: float = 0.48,
        backend: str | None = None,
    ) -> None:
        self._cfg = YamnetFrontendConfig(model_path=Path(model_path), sample_rate_hz=int(sample_rate_hz))
        if int(sample_rate_hz) != int(self._cfg.sample_rate_hz):
            raise ValueError(
                f"sample_rate_hz={sample_rate_hz} not supported; expected {self._cfg.sample_rate_hz}"
            )

        self._w = _load_weights(str(self._cfg.model_path))

        self._backend = _select_logmel_backend(backend)

        self._hop_samples = int(round(float(hop_seconds) * float(sample_rate_hz)))
        if self._hop_samples <= 0:
            raise ValueError("hop_seconds must be positive")

        # Fast-path only works when hop aligns to the STFT frame grid.
        if self._hop_samples % int(self._cfg.stft_frame_step) == 0:
            self._hop_frames: int | None = self._hop_samples // int(self._cfg.stft_frame_step)
        else:
            self._hop_frames = None

        self._prev_patch: np.ndarray | None = None
        self._prev_logmel: np.ndarray | None = None
        self._prev_wave: np.ndarray | None = None

        self._calls: int = 0
        self._fast_calls: int = 0
        self._full_calls: int = 0
        self._last_mode: str = "init"  # 'fast' | 'full' | 'init'
        self._last_fallback_reason: str | None = None

        # Scratch for tail computation (allocated lazily once hop_frames is known).
        self._frames_512_scratch: np.ndarray | None = None

    def reset(self) -> None:
        self._prev_patch = None
        self._prev_logmel = None
        self._prev_wave = None
        self._calls = 0
        self._fast_calls = 0
        self._full_calls = 0
        self._last_mode = "init"
        self._last_fallback_reason = None

    def stats(self) -> dict[str, object]:
        calls = int(self._calls)
        fast = int(self._fast_calls)
        full = int(self._full_calls)
        rate = (float(fast) / float(calls)) if calls > 0 else 0.0
        return {
            "backend": str(self._backend),
            "calls": calls,
            "fast_calls": fast,
            "full_calls": full,
            "fast_rate": rate,
            "last_mode": self._last_mode,
            "last_fallback_reason": self._last_fallback_reason,
            "hop_samples": int(self._hop_samples),
            "hop_frames": int(self._hop_frames) if self._hop_frames is not None else None,
        }

    def compute_from_waveform(self, pcm: np.ndarray) -> np.ndarray:
        self._calls += 1
        wave = _to_mono_waveform(pcm)
        patch = _extract_patch(wave, patch_samples=self._cfg.patch_samples)
        patch = np.ascontiguousarray(patch, dtype=np.float32)

        if self._prev_patch is None or self._prev_logmel is None:
            self._last_mode = "full"
            self._last_fallback_reason = "cold_start"
            self._full_calls += 1
            out = (
                _compute_logmel_from_patch_fft(patch, cfg=self._cfg, w=self._w)
                if self._backend == "fft"
                else _compute_logmel_from_patch_matmul(patch, cfg=self._cfg, w=self._w)
            )
            self._prev_patch = patch
            self._prev_logmel = out
            self._prev_wave = wave
            return out

        hop_frames = self._hop_frames
        if hop_frames is None or hop_frames <= 0 or hop_frames >= 96:
            self._last_mode = "full"
            self._last_fallback_reason = "hop_not_aligned"
            self._full_calls += 1
            out = (
                _compute_logmel_from_patch_fft(patch, cfg=self._cfg, w=self._w)
                if self._backend == "fft"
                else _compute_logmel_from_patch_matmul(patch, cfg=self._cfg, w=self._w)
            )
            self._prev_patch = patch
            self._prev_logmel = out
            return out

        # Verify overlap (prefer exact equality; fallback to tiny tolerance).
        prev = self._prev_patch
        prev_wave = self._prev_wave
        if prev.shape != patch.shape:
            self.reset()
            self._calls = 1
            self._last_mode = "full"
            self._last_fallback_reason = "shape_mismatch"
            self._full_calls = 1
            out = (
                _compute_logmel_from_patch_fft(patch, cfg=self._cfg, w=self._w)
                if self._backend == "fft"
                else _compute_logmel_from_patch_matmul(patch, cfg=self._cfg, w=self._w)
            )
            self._prev_patch = patch
            self._prev_logmel = out
            self._prev_wave = wave
            return out

        hs = int(self._hop_samples)
        if hs <= 0 or hs >= int(self._cfg.patch_samples):
            self._last_mode = "full"
            self._last_fallback_reason = "invalid_hop_samples"
            self._full_calls += 1
            out = (
                _compute_logmel_from_patch_fft(patch, cfg=self._cfg, w=self._w)
                if self._backend == "fft"
                else _compute_logmel_from_patch_matmul(patch, cfg=self._cfg, w=self._w)
            )
            self._prev_patch = patch
            self._prev_logmel = out
            return out

        # IMPORTANT: for this repo's common live path, the input window is 15360 samples (0.96s),
        # but the log-mel frontend internally pads to 15600 to match 96 STFT frames. That means
        # the *padded patch* does NOT shift by hop_samples between calls. Therefore we must check
        # overlap on the *unpadded waveform window*.
        overlap_ok = False
        if prev_wave is not None and prev_wave.shape == wave.shape and hs < int(wave.shape[0]):
            overlap_ok = np.array_equal(prev_wave[hs:], wave[:-hs])
            if not overlap_ok:
                overlap_ok = np.allclose(prev_wave[hs:], wave[:-hs], rtol=0.0, atol=1e-7)

        if not overlap_ok:
            # If we missed alignment (e.g. resync), fall back to full compute.
            self._last_mode = "full"
            self._last_fallback_reason = "overlap_mismatch"
            self._full_calls += 1
            out = (
                _compute_logmel_from_patch_fft(patch, cfg=self._cfg, w=self._w)
                if self._backend == "fft"
                else _compute_logmel_from_patch_matmul(patch, cfg=self._cfg, w=self._w)
            )
            self._prev_patch = patch
            self._prev_logmel = out
            self._prev_wave = wave
            return out

        # Reuse the overlapping frames and compute only the newly exposed frames.
        # When wave is shorter than patch_samples, the patch has a fixed zero-pad tail.
        # That padding affects the last few STFT frames. Those frames must NOT be reused.
        wave_len = int(wave.shape[0])
        pad_samples = max(0, int(self._cfg.patch_samples) - wave_len)
        if pad_samples > 0:
            # Count STFT frames that touch the padded tail.
            # Frame i uses samples [i*step, i*step+frame_length). It touches padding if end > wave_len.
            step = int(self._cfg.stft_frame_step)
            fl = int(self._cfg.stft_frame_length)
            first_bad = int((wave_len - fl) // step + 1) if wave_len > fl else 0
            pad_frames = max(0, 96 - first_bad)
        else:
            pad_frames = 0

        prev_logmel = self._prev_logmel
        new_logmel = np.empty((96, 64), dtype=np.float32)

        head_len = 96 - hop_frames
        # We'll recompute a tail block starting at start_recompute, which includes:
        # - the new tail frames (hop_frames)
        # - plus any pad-affected frames that were (incorrectly) in the reused head.
        extra = min(int(pad_frames), int(head_len))
        start_recompute = int(head_len - extra)
        if start_recompute > 0:
            new_logmel[:start_recompute] = prev_logmel[hop_frames : hop_frames + start_recompute]

        num_recompute = 96 - start_recompute
        if self._frames_512_scratch is None or self._frames_512_scratch.shape != (
            num_recompute,
            int(self._cfg.fft_length),
        ):
            self._frames_512_scratch = np.zeros((num_recompute, int(self._cfg.fft_length)), dtype=np.float32)

        block = (
            _compute_logmel_frames_from_patch_fft(
                patch,
                cfg=self._cfg,
                w=self._w,
                start_frame=start_recompute,
                num_frames=num_recompute,
                frames_512_scratch=self._frames_512_scratch,
            )
            if self._backend == "fft"
            else _compute_logmel_frames_from_patch_matmul(
                patch,
                cfg=self._cfg,
                w=self._w,
                start_frame=start_recompute,
                num_frames=num_recompute,
                frames_512_scratch=self._frames_512_scratch,
            )
        )
        new_logmel[start_recompute:] = block

        self._prev_patch = patch
        self._prev_logmel = new_logmel
        self._prev_wave = wave
        self._last_mode = "fast"
        self._last_fallback_reason = None
        self._fast_calls += 1
        return new_logmel
