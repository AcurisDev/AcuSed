from __future__ import annotations

import argparse
import ctypes
import importlib
import os
import sys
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

from acu_sed.logmel_frontend import yamnet_log_mel_from_waveform


def main() -> None:
    p = argparse.ArgumentParser(
        description=(
            "Smoke-test that the pure-numpy log-mel frontend matches the ONNX model's internal output_2."
        )
    )
    p.add_argument("--model", type=str, default="models/model_fixed_15360.onnx")
    p.add_argument("--iters", type=int, default=5)
    p.add_argument("--seed", type=int, default=0)
    p.add_argument("--atol", type=float, default=1e-5)
    p.add_argument("--rtol", type=float, default=1e-5)
    args = p.parse_args()

    try:
        importlib.import_module("onnxruntime")
    except ModuleNotFoundError as exc:
        print(
            "onnxruntime is not installed. Install it first, e.g.:\n"
            "  pip install onnxruntime\n",
            file=sys.stderr,
        )
        raise SystemExit(2) from exc

    import onnxruntime as ort

    model_path = Path(args.model)
    if not model_path.exists():
        raise SystemExit(f"model not found: {model_path}")

    sess = ort.InferenceSession(str(model_path), providers=["CPUExecutionProvider"])
    in_name = sess.get_inputs()[0].name

    rng = np.random.default_rng(int(args.seed))

    for i in range(int(args.iters)):
        wav = (0.01 * rng.standard_normal(15360)).astype(np.float32)

        # ONNX internal log-mel
        onnx_logmel = np.asarray(sess.run(["output_2"], {in_name: wav})[0])
        np_logmel = yamnet_log_mel_from_waveform(wav, model_path=str(model_path))

        if onnx_logmel.shape != np_logmel.shape:
            raise SystemExit(f"shape mismatch: onnx={onnx_logmel.shape} np={np_logmel.shape}")

        if not np.allclose(onnx_logmel, np_logmel, rtol=float(args.rtol), atol=float(args.atol)):
            diff = np.max(np.abs(onnx_logmel - np_logmel))
            raise SystemExit(f"mismatch at iter={i}: max_abs_diff={diff}")

    print("logmel preprocess matches onnx (output_2)")


if __name__ == "__main__":
    main()
