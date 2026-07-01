from __future__ import annotations

import argparse
import os
from pathlib import Path
import sys
import time

import numpy as np


# Allow running this script directly without installing the package.
_REPO_ROOT = Path(__file__).resolve().parents[1]
if str(_REPO_ROOT) not in sys.path:
    sys.path.insert(0, str(_REPO_ROOT))


def _load_waveform(args: argparse.Namespace) -> np.ndarray:
    if args.wav_npy:
        x = np.load(args.wav_npy)
        x = np.asarray(x, dtype=np.float32)
        if x.ndim == 2 and x.shape[1] == 1:
            x = x[:, 0]
        if x.ndim != 1:
            raise ValueError(f"wav_npy must be 1-D (or (N,1)); got {x.shape}")
        return x

    rng = np.random.default_rng(args.seed)
    # Default: 0.975s patch (15600 samples) so we exercise the exact frontend.
    n = int(args.num_samples)
    return rng.standard_normal(n, dtype=np.float32)


def _timeit(fn, iters: int) -> float:
    t0 = time.perf_counter()
    for _ in range(iters):
        fn()
    t1 = time.perf_counter()
    return (t1 - t0) / max(1, iters)


def main() -> int:
    ap = argparse.ArgumentParser(description="Benchmark YAMNet log-mel frontend backends")
    ap.add_argument("--model", default="models/model.onnx", help="Waveform-input ONNX used only to load frontend constants")
    ap.add_argument("--iters", type=int, default=200, help="Iterations per backend")
    ap.add_argument("--warmup", type=int, default=20, help="Warmup iterations")
    ap.add_argument("--wav-npy", type=str, default="", help="Optional .npy waveform to use")
    ap.add_argument("--num-samples", type=int, default=15600, help="Used when --wav-npy is not provided")
    ap.add_argument("--seed", type=int, default=0)
    ap.add_argument("--show-numpy-config", action="store_true")
    args = ap.parse_args()

    if args.show_numpy_config:
        np.show_config()

    from acu_sed.logmel_frontend import (
        YamnetFrontendConfig,
        _compute_logmel_from_patch_fft,
        _compute_logmel_from_patch_matmul,
        _extract_patch,
        _load_weights,
    )

    cfg = YamnetFrontendConfig(model_path=Path(args.model))
    w = _load_weights(str(cfg.model_path))

    wave = _load_waveform(args)
    patch = _extract_patch(np.ascontiguousarray(wave, dtype=np.float32), patch_samples=cfg.patch_samples)

    # Correctness check
    lm_mm = _compute_logmel_from_patch_matmul(patch, cfg=cfg, w=w)
    lm_fft = _compute_logmel_from_patch_fft(patch, cfg=cfg, w=w)
    diff = lm_fft - lm_mm

    print("backend env ACU_LOGMEL_BACKEND=", os.environ.get("ACU_LOGMEL_BACKEND", ""))
    print("logmel shape", lm_mm.shape, "dtype", lm_mm.dtype)
    print("diff max_abs", float(np.max(np.abs(diff))))
    print("diff mean_abs", float(np.mean(np.abs(diff))))
    print("diff p99_abs", float(np.quantile(np.abs(diff), 0.99)))

    # Timing
    def run_mm():
        _compute_logmel_from_patch_matmul(patch, cfg=cfg, w=w)

    def run_fft():
        _compute_logmel_from_patch_fft(patch, cfg=cfg, w=w)

    for _ in range(max(0, int(args.warmup))):
        run_mm()
        run_fft()

    mm_s = _timeit(run_mm, int(args.iters))
    fft_s = _timeit(run_fft, int(args.iters))

    print("matmul ms", 1000.0 * mm_s)
    print("fft    ms", 1000.0 * fft_s)
    if fft_s > 0:
        print("speedup x", mm_s / fft_s)

    return 0


if __name__ == "__main__":
    raise SystemExit(main())
