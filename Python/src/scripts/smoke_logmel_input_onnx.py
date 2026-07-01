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


def main() -> None:
    p = argparse.ArgumentParser(
        description=(
            "Smoke-test a log-mel-input YAMNet ONNX by comparing its outputs to the "
            "original waveform-input model using the original model's internal log-mel output."
        )
    )
    p.add_argument("--waveform-model", type=str, default="models/model_fixed_15360.onnx")
    p.add_argument("--logmel-model", type=str, required=True)
    p.add_argument("--logmel-output-name", type=str, default="output_2")
    p.add_argument(
        "--outputs",
        type=str,
        default="output_0,output_1",
        help="Comma-separated outputs to compare",
    )
    p.add_argument(
        "--atol",
        type=float,
        default=1e-4,
        help="absolute tolerance for output comparison",
    )
    p.add_argument(
        "--rtol",
        type=float,
        default=1e-4,
        help="relative tolerance for output comparison",
    )
    args = p.parse_args()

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

    import onnxruntime as ort

    wf_model = Path(args.waveform_model)
    lm_model = Path(args.logmel_model)
    if not wf_model.exists():
        raise SystemExit(f"waveform model not found: {wf_model}")
    if not lm_model.exists():
        raise SystemExit(f"logmel model not found: {lm_model}")

    out_names = [s.strip() for s in str(args.outputs).split(",") if s.strip()]
    if not out_names:
        raise SystemExit("--outputs must not be empty")

    wf_sess = ort.InferenceSession(str(wf_model), providers=["CPUExecutionProvider"])
    lm_sess = ort.InferenceSession(str(lm_model), providers=["CPUExecutionProvider"])

    wf_in = wf_sess.get_inputs()[0]
    wf_shape = wf_in.shape

    # Create a deterministic waveform.
    rng = np.random.default_rng(0)
    if len(wf_shape) == 2:
        n = int(wf_shape[1])
        wav = (0.01 * rng.standard_normal((1, n))).astype(np.float32)
    else:
        n = int(wf_shape[0])
        wav = (0.01 * rng.standard_normal((n,))).astype(np.float32)

    # Run waveform model to get internal log-mel and target outputs.
    wf_fetch = [args.logmel_output_name] + out_names
    wf_res = wf_sess.run(wf_fetch, {wf_in.name: wav})
    logmel = np.asarray(wf_res[0])
    wf_outs = {name: np.asarray(val) for name, val in zip(out_names, wf_res[1:], strict=True)}

    # Prepare log-mel input for extracted model.
    lm_in = lm_sess.get_inputs()[0]
    lm_shape = lm_in.shape
    if len(lm_shape) == 3:
        # Expect [1, 96, 64]
        if logmel.ndim == 2:
            logmel_in = logmel.reshape(1, *logmel.shape).astype(np.float32)
        else:
            logmel_in = logmel.astype(np.float32)
    else:
        # Expect [96, 64]
        if logmel.ndim == 3 and int(logmel.shape[0]) == 1:
            logmel_in = logmel[0].astype(np.float32)
        else:
            logmel_in = logmel.astype(np.float32)

    lm_res = lm_sess.run(out_names, {lm_in.name: logmel_in})
    lm_outs = {name: np.asarray(val) for name, val in zip(out_names, lm_res, strict=True)}

    # Compare
    for name in out_names:
        a = wf_outs[name]
        b = lm_outs[name]
        if a.shape != b.shape:
            raise SystemExit(f"shape mismatch for {name}: waveform={a.shape} logmel={b.shape}")
        if not np.allclose(a, b, rtol=float(args.rtol), atol=float(args.atol)):
            diff = np.max(np.abs(a - b))
            raise SystemExit(f"output mismatch for {name}: max_abs_diff={diff}")

    print("logmel-input ONNX smoke ok", out_names)


if __name__ == "__main__":
    main()
