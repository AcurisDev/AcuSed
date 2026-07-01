from __future__ import annotations

import csv
import os
import sys
from dataclasses import dataclass
from pathlib import Path
import time
from typing import Optional

import numpy as np

try:
    from rknnlite.api import RKNNLite  # type: ignore[import-not-found]
except ImportError:  # pragma: no cover
    RKNNLite = None


@dataclass(frozen=True)
class RknnYamnetLogMelConfig:
    """Configuration for a log-mel-input YAMNet RKNN model.

    Notes:
    - The RKNN model is assumed to take log-mel features (96, 64) or (1, 96, 64).
    - We still need the original waveform-input ONNX (frontend_model_path) to load
      exact frontend constants (window/RFFT/mel weights) used by this repo.
    """

    model_path: Path
    frontend_model_path: Path
    class_map_path: Optional[Path] = None
    expected_sample_rate_hz: int = 16000
    # Most log-mel-input RKNN models in this repo expect unbatched (96, 64).
    # Set True only if your RKNN model was built to accept (1, 96, 64).
    force_batch_dim: bool = False
    streaming_hop_seconds: float = 0.48
    # Optional core mask passed to RKNN runtime (platform-dependent).
    core_mask: Optional[int] = None


class RknnYamnetLogMelSedModel:
    """YAMNet SED wrapper using Rockchip NPU via rknn-toolkit-lite2.

    Computes log-mel in Python and feeds the provided `.rknn` model.
    """

    def __init__(self, cfg: RknnYamnetLogMelConfig) -> None:
        self._cfg = cfg
        self._class_names: list[str] = []
        self._rknn = None
        self._logmel_streamer = None

        self._predict_calls: int = 0
        self._profile_every_n: int = 0

        # Profiling window accumulators (only used when ACU_PROFILE_EVERY>0).
        self._prof_window_calls: int = 0
        self._prof_wall_t0: float = 0.0
        self._prof_wave_s: float = 0.0
        self._prof_logmel_s: float = 0.0
        self._prof_infer_s: float = 0.0
        self._prof_post_s: float = 0.0
        self._prof_total_s: float = 0.0
        self._prof_npu_us_sum: float = 0.0
        self._prof_npu_us_n: int = 0

        env_p = os.environ.get("ACU_PROFILE_EVERY", "").strip()
        if env_p:
            try:
                self._profile_every_n = max(0, int(env_p))
            except ValueError:
                self._profile_every_n = 0

        self._load_class_map()
        self._load_rknn()

        if int(self._profile_every_n) > 0:
            # One-time runtime info to make profiling logs easier to interpret.
            try:
                print(
                    "[ACU runtime] backend=rknn "
                    f"force_batch_dim={bool(self._cfg.force_batch_dim)} core_mask={self._cfg.core_mask} "
                    f"hop_s={float(self._cfg.streaming_hop_seconds):.3f}",
                    file=sys.stderr,
                )
            except Exception:
                pass

    @property
    def class_names(self) -> list[str]:
        return list(self._class_names)

    def _load_class_map(self) -> None:
        path = self._cfg.class_map_path
        if path is None or not path.exists():
            self._class_names = []
            return

        class_names: list[str] = []
        with path.open("r", encoding="utf-8") as f:
            reader = csv.reader(f)
            next(reader, None)
            for row in reader:
                if len(row) >= 3:
                    class_names.append(row[2])
                elif len(row) >= 1:
                    class_names.append(row[0])
        self._class_names = class_names

    def _load_rknn(self) -> None:
        if RKNNLite is None:
            raise ImportError(
                "rknn-toolkit-lite2 is required for RKNN inference. Install it first, e.g.: pip install rknn-toolkit-lite2"
            )

        if not self._cfg.model_path.exists():
            raise FileNotFoundError(f"RKNN model not found: {self._cfg.model_path}")

        rknn = RKNNLite(verbose=False)
        ret = rknn.load_rknn(str(self._cfg.model_path))
        if ret != 0:
            raise RuntimeError(f"RKNNLite.load_rknn failed: {ret}")

        # init_runtime signature varies a bit by version; keep it defensive.
        if self._cfg.core_mask is None:
            ret = rknn.init_runtime()
        else:
            try:
                ret = rknn.init_runtime(core_mask=int(self._cfg.core_mask))
            except TypeError:
                # Older API variants may not support core_mask
                ret = rknn.init_runtime()

        if ret != 0:
            raise RuntimeError(
                "RKNNLite.init_runtime failed: "
                f"{ret}. Make sure the Rockchip NPU driver is loaded and the device node exists "
                "(e.g. /dev/rknpu), then retry."
            )

        self._rknn = rknn

    def _prepare_logmel_input(self, log_mel: np.ndarray) -> np.ndarray:
        lm = np.asarray(log_mel, dtype=np.float32)
        if lm.ndim == 3 and lm.shape[0] == 1:
            lm = lm[0]
        if lm.ndim != 2 or tuple(lm.shape) != (96, 64):
            raise ValueError(f"log_mel must have shape (96, 64); got {lm.shape}")

        if self._cfg.force_batch_dim:
            lm = lm.reshape(1, 96, 64)
        return np.ascontiguousarray(lm, dtype=np.float32)

    def predict(self, pcm: np.ndarray, *, sample_rate_hz: int) -> dict[str, float]:
        if self._rknn is None:
            raise RuntimeError("RKNN runtime not initialized")

        if int(sample_rate_hz) != int(self._cfg.expected_sample_rate_hz):
            raise ValueError(
                f"sample_rate_hz={sample_rate_hz} not supported; expected {self._cfg.expected_sample_rate_hz}"
            )

        try:
            from .logmel_frontend import YamnetLogMelStreamer
        except Exception as exc:  # pragma: no cover
            raise ImportError(
                "log-mel frontend requires the optional 'onnx' dependency: pip install onnx"
            ) from exc

        if self._logmel_streamer is None:
            self._logmel_streamer = YamnetLogMelStreamer(
                model_path=self._cfg.frontend_model_path,
                sample_rate_hz=int(sample_rate_hz),
                hop_seconds=float(self._cfg.streaming_hop_seconds),
            )

        self._predict_calls += 1
        prof_enabled = int(self._profile_every_n) > 0

        t0 = time.perf_counter() if prof_enabled else 0.0

        # Convert pcm (frames, channels) -> mono float32 waveform like ONNX wrapper.
        if pcm.ndim != 2:
            raise ValueError("pcm must have shape (frames, channels)")
        x = pcm.astype(np.float32, copy=False)
        if x.shape[1] == 1:
            mono = x[:, 0]
        else:
            mono = np.mean(x, axis=1)
        mono = np.ascontiguousarray(mono, dtype=np.float32)
        t1 = time.perf_counter() if prof_enabled else 0.0

        log_mel = self._logmel_streamer.compute_from_waveform(mono)
        inp = self._prepare_logmel_input(log_mel)
        t2 = time.perf_counter() if prof_enabled else 0.0

        # RKNNLite.inference typically returns a list of numpy arrays.
        try:
            outputs = self._rknn.inference(inputs=[inp])
        except TypeError:
            outputs = self._rknn.inference([inp])

        # Some RKNN models accept (96,64) only (2D). If we fed (1,96,64) and the runtime
        # returned no outputs due to an input-rank mismatch, retry with unbatched input.
        if (outputs is None or outputs == []) and inp.ndim == 3 and inp.shape[0] == 1:
            inp2 = np.ascontiguousarray(inp[0], dtype=np.float32)
            try:
                outputs = self._rknn.inference(inputs=[inp2])
            except TypeError:
                outputs = self._rknn.inference([inp2])

        t3 = time.perf_counter() if prof_enabled else 0.0

        if not outputs:
            raise RuntimeError("RKNN inference returned no outputs")

        scores = np.asarray(outputs[0])
        if scores.ndim == 2 and scores.shape[0] == 1:
            vec = scores[0]
        elif scores.ndim == 1:
            vec = scores
        else:
            vec = scores.reshape(-1)

        vec = vec.astype(np.float32, copy=False)

        num_classes = int(vec.shape[0])
        if self._class_names and len(self._class_names) >= num_classes:
            names = self._class_names[:num_classes]
        else:
            names = [f"class_{i}" for i in range(num_classes)]

        out_dict = {names[i]: float(vec[i]) for i in range(num_classes)}
        t4 = time.perf_counter() if prof_enabled else 0.0

        if prof_enabled:
            # Best-effort NPU runtime time (typically microseconds) reported by the driver/runtime.
            npu_us = None
            try:
                rt = getattr(self._rknn, "rknn_runtime", None)
                if rt is not None and hasattr(rt, "get_run_perf"):
                    npu_us = rt.get_run_perf()
            except Exception:
                npu_us = None

            if self._prof_window_calls == 0:
                self._prof_wall_t0 = float(t0)

            self._prof_window_calls += 1
            self._prof_wave_s += float(t1 - t0)
            self._prof_logmel_s += float(t2 - t1)
            self._prof_infer_s += float(t3 - t2)
            self._prof_post_s += float(t4 - t3)
            self._prof_total_s += float(t4 - t0)

            if npu_us is not None:
                try:
                    self._prof_npu_us_sum += float(npu_us)
                    self._prof_npu_us_n += 1
                except (TypeError, ValueError):
                    pass

            every = int(self._profile_every_n)
            if every > 0 and (self._prof_window_calls % every) == 0:
                calls = max(1, int(self._prof_window_calls))
                wave_ms = 1000.0 * self._prof_wave_s / calls
                logmel_ms = 1000.0 * self._prof_logmel_s / calls
                infer_ms = 1000.0 * self._prof_infer_s / calls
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

                npu_suffix = ""
                if int(self._prof_npu_us_n) > 0:
                    npu_us_avg = self._prof_npu_us_sum / float(self._prof_npu_us_n)
                    npu_suffix = f" npu_us={npu_us_avg:.1f}"

                print(
                    "[ACU profile] "
                    f"backend=rknn call={self._predict_calls} every={every} "
                    f"logmel_backend={logmel_backend} "
                    f"wave_ms={wave_ms:.3f} logmel_ms={logmel_ms:.3f} infer_ms={infer_ms:.3f} "
                    f"post_ms={post_ms:.3f} total_ms={total_ms:.3f} fps={fps:.2f}{rtf_str}{npu_suffix}",
                    file=sys.stderr,
                )

                self._prof_window_calls = 0
                self._prof_wall_t0 = 0.0
                self._prof_wave_s = 0.0
                self._prof_logmel_s = 0.0
                self._prof_infer_s = 0.0
                self._prof_post_s = 0.0
                self._prof_total_s = 0.0
                self._prof_npu_us_sum = 0.0
                self._prof_npu_us_n = 0

        return out_dict


__all__ = [
    "RknnYamnetLogMelConfig",
    "RknnYamnetLogMelSedModel",
]
