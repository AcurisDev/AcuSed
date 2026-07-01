from __future__ import annotations

import csv
import os
import sys
import time
from dataclasses import dataclass
from pathlib import Path
from typing import Optional, Sequence

import numpy as np

try:
    import onnxruntime as ort  # type: ignore[import-not-found]
except ImportError:  # pragma: no cover
    ort = None


@dataclass(frozen=True)
class OnnxYamnetConfig:
    model_path: Path
    class_map_path: Optional[Path] = None
    providers: Sequence[str] = ("CPUExecutionProvider",)
    expected_sample_rate_hz: int = 16000
    # If set, the wrapper will pad/trim the mono waveform to exactly this length.
    # Useful when targeting runtimes that require static input shapes.
    expected_num_samples: Optional[int] = None
    # If True, always feed the model with shape (1, N). If False, try (N,) then
    # retry with (1, N). For fixed-shape models exported with an explicit batch
    # dimension, set this True.
    force_batch_dim: bool = False
    aggregation: str = "max"  # 'max' | 'mean'


@dataclass(frozen=True)
class OnnxYamnetLogMelConfig:
    """Configuration for a log-mel-input YAMNet ONNX model.

    This is intended for NPU toolchains where DSP ops inside the graph (RFFT/mel/log)
    may trigger CPU fallback. In that case, we compute log-mel in Python and feed a
    CNN-only ONNX that takes log-mel as input.
    """

    # CNN-only model produced by scripts/make_logmel_input_yamnet_onnx.py
    model_path: Path
    # Waveform model used only to load the exact frontend constants (window/RFFT/mel weights).
    frontend_model_path: Path
    class_map_path: Optional[Path] = None
    providers: Sequence[str] = ("CPUExecutionProvider",)
    expected_sample_rate_hz: int = 16000
    # If True, always feed log-mel as (1, 96, 64). If False, infer from model input rank.
    force_batch_dim: bool = False
    # Expected hop between consecutive inference windows (seconds). Used to enable
    # streaming log-mel computation (reuse overlapping frames).
    streaming_hop_seconds: float = 0.48


class OnnxYamnetSedModel:
    """YAMNet ONNX wrapper implementing the SedModel interface.

    Notes:
    - Uses `onnxruntime` (optional dependency).
    - Expects mono float32 audio in range roughly [-1, 1].
    - If the ONNX output is frame-wise (T x C), we aggregate to a single score per class.
    """

    def __init__(self, cfg: OnnxYamnetConfig) -> None:
        self._cfg = cfg
        self._session = None
        self._input_name: Optional[str] = None
        self._output_names: list[str] = []
        self._class_names: list[str] = []

        self._load_class_map()
        self._load_onnx_session()

    @property
    def class_names(self) -> list[str]:
        return list(self._class_names)

    def _load_onnx_session(self) -> None:
        if ort is None:
            raise ImportError("onnxruntime is required: pip install onnxruntime")

        if not self._cfg.model_path.exists():
            raise FileNotFoundError(f"ONNX model not found: {self._cfg.model_path}")

        self._session = ort.InferenceSession(
            str(self._cfg.model_path),
            providers=list(self._cfg.providers),
        )

        inputs = self._session.get_inputs()
        outputs = self._session.get_outputs()
        if not inputs:
            raise RuntimeError("ONNX model has no inputs")
        if not outputs:
            raise RuntimeError("ONNX model has no outputs")

        self._input_name = inputs[0].name
        self._output_names = [o.name for o in outputs]

    def _load_class_map(self) -> None:
        path = self._cfg.class_map_path
        if path is None:
            self._class_names = []
            return

        if not path.exists():
            # Keep empty; we will fallback to class_{i} based on output size.
            self._class_names = []
            return

        class_names: list[str] = []
        with path.open("r", encoding="utf-8") as f:
            reader = csv.reader(f)
            # Skip header if present
            next(reader, None)
            for row in reader:
                if len(row) >= 3:
                    class_names.append(row[2])
                elif len(row) >= 1:
                    class_names.append(row[0])
        self._class_names = class_names

    def _prepare_waveform(self, pcm: np.ndarray, *, sample_rate_hz: int) -> np.ndarray:
        if sample_rate_hz != self._cfg.expected_sample_rate_hz:
            raise ValueError(
                f"sample_rate_hz={sample_rate_hz} not supported; expected {self._cfg.expected_sample_rate_hz}"
            )

        if pcm.ndim != 2:
            raise ValueError("pcm must have shape (frames, channels)")

        x = pcm.astype(np.float32, copy=False)
        if x.shape[1] == 1:
            mono = x[:, 0]
        else:
            mono = np.mean(x, axis=1)

        if self._cfg.expected_num_samples is not None:
            n = int(self._cfg.expected_num_samples)
            if n <= 0:
                raise ValueError("expected_num_samples must be > 0")

            if mono.shape[0] < n:
                pad = n - int(mono.shape[0])
                mono = np.pad(mono, (0, pad), mode="constant")
            elif mono.shape[0] > n:
                # Keep the most recent samples (streaming-friendly).
                mono = mono[-n:]

        # YAMNet typically takes 1-D float32 waveform.
        return np.ascontiguousarray(mono, dtype=np.float32)

    def _select_scores(self, outputs: list[np.ndarray]) -> np.ndarray:
        # Prefer output that looks like class scores.
        for arr in outputs:
            if isinstance(arr, np.ndarray) and arr.ndim in (1, 2, 3) and arr.size > 0:
                # Common YAMNet exports: (T, C) or (1, T, C) or (1, C)
                return arr
        raise RuntimeError("could not find a usable output tensor")

    def _aggregate_scores(self, scores: np.ndarray) -> np.ndarray:
        s = np.asarray(scores)
        # Normalize to (T, C)
        if s.ndim == 1:
            s2 = s.reshape(1, -1)
        elif s.ndim == 2:
            s2 = s
        elif s.ndim == 3:
            # assume (B, T, C) or (B, C, T) - default to (B, T, C)
            if s.shape[0] == 1:
                s2 = s[0]
            else:
                s2 = s.reshape(-1, s.shape[-1])
        else:
            raise RuntimeError(f"unexpected scores ndim={s.ndim}")

        if self._cfg.aggregation == "mean":
            agg = np.mean(s2, axis=0)
        else:
            agg = np.max(s2, axis=0)
        return agg.astype(np.float32, copy=False)

    def predict(self, pcm: np.ndarray, *, sample_rate_hz: int) -> dict[str, float]:
        if self._session is None or self._input_name is None:
            raise RuntimeError("ONNX session not initialized")

        waveform = self._prepare_waveform(pcm, sample_rate_hz=sample_rate_hz)

        # Feed waveform either as (N,) or (1, N) depending on model.
        if self._cfg.force_batch_dim:
            feed = {self._input_name: waveform.reshape(1, -1)}
            try:
                outputs = self._session.run(self._output_names, feed)  # type: ignore[union-attr]
            except Exception as exc:  # pylint: disable=broad-exception-caught
                raise RuntimeError(f"onnx inference failed: {exc!r}") from exc
        else:
            feed = {self._input_name: waveform}
            try:
                outputs = self._session.run(self._output_names, feed)  # type: ignore[union-attr]
            except (TypeError, ValueError) as exc:
                # Retry with batch dimension
                feed = {self._input_name: waveform.reshape(1, -1)}
                try:
                    outputs = self._session.run(self._output_names, feed)  # type: ignore[union-attr]
                except Exception as exc2:  # pylint: disable=broad-exception-caught
                    raise RuntimeError(f"onnx inference failed: {exc2!r}") from exc

        scores_tensor = self._select_scores([np.asarray(o) for o in outputs])
        agg = self._aggregate_scores(scores_tensor)

        num_classes = int(agg.shape[0])
        if self._class_names and len(self._class_names) >= num_classes:
            names = self._class_names[:num_classes]
        else:
            names = [f"class_{i}" for i in range(num_classes)]

        return {names[i]: float(agg[i]) for i in range(num_classes)}


class OnnxYamnetLogMelSedModel:
    """YAMNet ONNX wrapper that computes log-mel in Python and feeds a log-mel-input ONNX."""

    def __init__(self, cfg: OnnxYamnetLogMelConfig) -> None:
        self._cfg = cfg
        self._session = None
        self._input_name: Optional[str] = None
        self._input_rank: Optional[int] = None
        self._output_names: list[str] = []
        self._class_names: list[str] = []
        self._logmel_streamer = None
        self._predict_calls: int = 0
        self._logmel_stats_every_n: int = 0

        self._profile_every_n: int = 0
        self._prof_window_calls: int = 0
        self._prof_wall_t0: float = 0.0
        self._prof_wave_s: float = 0.0
        self._prof_logmel_s: float = 0.0
        self._prof_onnx_s: float = 0.0
        self._prof_post_s: float = 0.0
        self._prof_total_s: float = 0.0

        # Optional debug: print log-mel streaming reuse rate every N calls.
        # Keep it off by default to avoid changing normal UX.
        env_n = os.environ.get("ACU_LOGMEL_STATS_EVERY", "").strip()
        if env_n:
            try:
                self._logmel_stats_every_n = max(0, int(env_n))
            except ValueError:
                self._logmel_stats_every_n = 0

        env_p = os.environ.get("ACU_PROFILE_EVERY", "").strip()
        if env_p:
            try:
                self._profile_every_n = max(0, int(env_p))
            except ValueError:
                self._profile_every_n = 0

        # Reuse class-map parsing logic.
        tmp = OnnxYamnetSedModel(
            OnnxYamnetConfig(
                model_path=cfg.model_path,
                class_map_path=cfg.class_map_path,
                providers=cfg.providers,
                expected_sample_rate_hz=cfg.expected_sample_rate_hz,
            )
        )
        self._class_names = tmp.class_names

        # Load session for log-mel-input model.
        if ort is None:
            raise ImportError("onnxruntime is required: pip install onnxruntime")
        if not self._cfg.model_path.exists():
            raise FileNotFoundError(f"ONNX model not found: {self._cfg.model_path}")

        self._session = ort.InferenceSession(
            str(self._cfg.model_path),
            providers=list(self._cfg.providers),
        )
        inputs = self._session.get_inputs()
        outputs = self._session.get_outputs()
        if not inputs:
            raise RuntimeError("ONNX model has no inputs")
        if not outputs:
            raise RuntimeError("ONNX model has no outputs")

        self._input_name = inputs[0].name
        try:
            self._input_rank = len(inputs[0].shape)
        except (TypeError, AttributeError):  # pragma: no cover
            self._input_rank = None
        self._output_names = [o.name for o in outputs]

        if int(self._profile_every_n) > 0:
            # One-time runtime info to make profiling logs easier to interpret.
            try:
                providers = self._session.get_providers()
                print(
                    "[ACU runtime] backend=onnx "
                    f"providers={providers} input_rank={self._input_rank} "
                    f"force_batch_dim={bool(self._cfg.force_batch_dim)} hop_s={float(self._cfg.streaming_hop_seconds):.3f}",
                    file=sys.stderr,
                )
            except Exception:
                pass

    @property
    def class_names(self) -> list[str]:
        return list(self._class_names)

    def _prepare_waveform(self, pcm: np.ndarray, *, sample_rate_hz: int) -> np.ndarray:
        if sample_rate_hz != self._cfg.expected_sample_rate_hz:
            raise ValueError(
                f"sample_rate_hz={sample_rate_hz} not supported; expected {self._cfg.expected_sample_rate_hz}"
            )

        if pcm.ndim != 2:
            raise ValueError("pcm must have shape (frames, channels)")

        x = pcm.astype(np.float32, copy=False)
        if x.shape[1] == 1:
            mono = x[:, 0]
        else:
            mono = np.mean(x, axis=1)
        return np.ascontiguousarray(mono, dtype=np.float32)

    def _prepare_logmel_input(self, log_mel: np.ndarray) -> np.ndarray:
        lm = np.asarray(log_mel, dtype=np.float32)
        if lm.ndim == 3 and lm.shape[0] == 1:
            lm = lm[0]
        if lm.ndim != 2:
            raise ValueError(f"log_mel must have shape (96, 64); got {lm.shape}")

        want_batch = bool(self._cfg.force_batch_dim)
        if not want_batch and self._input_rank is not None:
            want_batch = self._input_rank == 3

        if want_batch:
            return lm.reshape(1, *lm.shape).astype(np.float32, copy=False)
        return lm

    def predict(self, pcm: np.ndarray, *, sample_rate_hz: int) -> dict[str, float]:
        if self._session is None or self._input_name is None:
            raise RuntimeError("ONNX session not initialized")

        try:
            from .logmel_frontend import YamnetLogMelStreamer
        except Exception as exc:  # pragma: no cover
            raise ImportError(
                "log-mel frontend requires the optional 'onnx' dependency: pip install onnx"
            ) from exc

        self._predict_calls += 1
        prof_enabled = int(self._profile_every_n) > 0
        t0 = time.perf_counter() if prof_enabled else 0.0

        waveform = self._prepare_waveform(pcm, sample_rate_hz=sample_rate_hz)
        t1 = time.perf_counter() if prof_enabled else 0.0

        if self._logmel_streamer is None:
            self._logmel_streamer = YamnetLogMelStreamer(
                model_path=self._cfg.frontend_model_path,
                sample_rate_hz=int(sample_rate_hz),
                hop_seconds=float(self._cfg.streaming_hop_seconds),
            )
        log_mel = self._logmel_streamer.compute_from_waveform(waveform)
        t2 = time.perf_counter() if prof_enabled else 0.0

        n = int(self._logmel_stats_every_n)
        if n > 0 and (self._predict_calls % n) == 0:
            try:
                st = self._logmel_streamer.stats()
                fr = st.get("fast_rate")
                fast_rate = float(fr) if isinstance(fr, (int, float)) else 0.0
                print(
                    "logmel_stream "
                    f"calls={st.get('calls')} fast={st.get('fast_calls')} full={st.get('full_calls')} "
                    f"fast_rate={fast_rate:.3f} "
                    f"last_mode={st.get('last_mode')} last_fallback={st.get('last_fallback_reason')}",
                    file=sys.stderr,
                )
            except (OSError, ValueError, TypeError):
                # Never let debug logging break inference.
                pass
        inp = self._prepare_logmel_input(log_mel)
        outputs = self._session.run(self._output_names, {self._input_name: inp})  # type: ignore[union-attr]
        t3 = time.perf_counter() if prof_enabled else 0.0

        # Postprocess (includes numpy reshape and Python dict building)
        scores = np.asarray(outputs[0])
        if scores.ndim == 2 and scores.shape[0] == 1:
            vec = scores[0]
        elif scores.ndim == 1:
            vec = scores
        else:
            # Fallback: try to flatten a trailing class dimension.
            vec = scores.reshape(-1)

        num_classes = int(vec.shape[0])
        if self._class_names and len(self._class_names) >= num_classes:
            names = self._class_names[:num_classes]
        else:
            names = [f"class_{i}" for i in range(num_classes)]

        out_dict = {names[i]: float(vec[i]) for i in range(num_classes)}
        t4 = time.perf_counter() if prof_enabled else 0.0

        if prof_enabled:
            # Start wall-clock window on first call in the window.
            if self._prof_window_calls == 0:
                self._prof_wall_t0 = float(t0)

            self._prof_window_calls += 1
            self._prof_wave_s += float(t1 - t0)
            self._prof_logmel_s += float(t2 - t1)
            self._prof_onnx_s += float(t3 - t2)
            self._prof_post_s += float(t4 - t3)
            self._prof_total_s += float(t4 - t0)

            every = int(self._profile_every_n)
            if every > 0 and (self._prof_window_calls % every) == 0:
                calls = max(1, int(self._prof_window_calls))
                wave_ms = 1000.0 * self._prof_wave_s / calls
                logmel_ms = 1000.0 * self._prof_logmel_s / calls
                infer_ms = 1000.0 * self._prof_onnx_s / calls
                post_ms = 1000.0 * self._prof_post_s / calls
                total_ms = 1000.0 * self._prof_total_s / calls

                wall_s = max(1e-9, float(t4) - float(self._prof_wall_t0))
                fps = float(calls) / wall_s

                hop_s = float(self._cfg.streaming_hop_seconds)
                rtf = (total_ms / 1000.0) / hop_s if hop_s > 0 else 0.0
                rtf_str = f" rtf={rtf:.3f}x" if hop_s > 0 else ""

                logmel_backend = "?"
                try:
                    if self._logmel_streamer is not None:
                        st = self._logmel_streamer.stats()
                        b = st.get("backend")
                        if isinstance(b, str) and b:
                            logmel_backend = b
                except Exception:
                    logmel_backend = "?"

                print(
                    "[ACU profile] "
                    f"backend=onnx call={self._predict_calls} every={every} "
                    f"logmel_backend={logmel_backend} "
                    f"wave_ms={wave_ms:.3f} logmel_ms={logmel_ms:.3f} infer_ms={infer_ms:.3f} "
                    f"post_ms={post_ms:.3f} total_ms={total_ms:.3f} fps={fps:.2f}{rtf_str}",
                    file=sys.stderr,
                )

                # Reset window accumulators so you can see changes over time.
                self._prof_window_calls = 0
                self._prof_wall_t0 = 0.0
                self._prof_wave_s = 0.0
                self._prof_logmel_s = 0.0
                self._prof_onnx_s = 0.0
                self._prof_post_s = 0.0
                self._prof_total_s = 0.0

        return out_dict
