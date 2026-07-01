#!/usr/bin/env python3
from __future__ import annotations

import argparse
import ctypes
import os
import sys
from pathlib import Path


def _preload_conda_libstdcxx() -> None:
    """Preload conda's libstdc++ to avoid CXXABI mismatches on aarch64.

    Some combinations of packages (notably numpy / vendor SDK libs) may cause the
    system's older libstdc++.so.6 to be loaded first. Later importing `onnx` can
    then fail with e.g. missing `CXXABI_1.3.15`.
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

# Allow running this script directly without installing the package.
_REPO_ROOT = Path(__file__).resolve().parents[1]
if str(_REPO_ROOT) not in sys.path:
    sys.path.insert(0, str(_REPO_ROOT))

_preload_conda_libstdcxx()

import numpy as np

from acu_sed.logmel_frontend import YamnetLogMelStreamer, yamnet_log_mel_from_waveform


def _require(module_name: str, pip_hint: str) -> None:
    try:
        __import__(module_name)
    except ModuleNotFoundError as exc:
        print(f"{module_name} is not installed. Install it first, e.g.:\n  {pip_hint}\n", file=sys.stderr)
        raise SystemExit(2) from exc


def _diff_stats(a: np.ndarray, b: np.ndarray) -> dict[str, float]:
    aa = np.asarray(a, dtype=np.float32)
    bb = np.asarray(b, dtype=np.float32)
    if aa.shape != bb.shape:
        raise ValueError(f"shape mismatch: {aa.shape} vs {bb.shape}")
    d = aa - bb
    absd = np.abs(d)
    denom = np.maximum(np.abs(bb), np.float32(1e-12))
    rel = absd / denom
    return {
        "max_abs": float(np.max(absd)),
        "mean_abs": float(np.mean(absd)),
        "rmse": float(np.sqrt(np.mean(d * d))),
        "max_rel": float(np.max(rel)),
        "mean_rel": float(np.mean(rel)),
    }


def _print_stats(prefix: str, stats: dict[str, float]) -> None:
    print(
        f"{prefix} max_abs={stats['max_abs']:.3e} mean_abs={stats['mean_abs']:.3e} "
        f"rmse={stats['rmse']:.3e} max_rel={stats['max_rel']:.3e} mean_rel={stats['mean_rel']:.3e}"
    )


def _prepare_onnx_waveform_input(wav_1d: np.ndarray, input_shape: list[object]) -> np.ndarray:
    """Prepare waveform to match ONNX input rank/length.

    Returns an array ready to feed (either shape (N,) or (1,N)).
    """

    w = np.asarray(wav_1d, dtype=np.float32)
    if w.ndim != 1:
        w = w.reshape(-1)

    # Normalize shape info: onnxruntime uses None / 'N' for dynamic dims.
    if len(input_shape) == 2:
        # (1, N) expected
        n_dim = input_shape[1]
        if isinstance(n_dim, int):
            n = int(n_dim)
            if w.shape[0] < n:
                w = np.pad(w, (0, n - int(w.shape[0])), mode="constant")
            elif w.shape[0] > n:
                w = w[-n:]
        return np.ascontiguousarray(w.reshape(1, -1), dtype=np.float32)

    # (N,) expected
    if len(input_shape) == 1:
        n_dim = input_shape[0]
        if isinstance(n_dim, int):
            n = int(n_dim)
            if w.shape[0] < n:
                w = np.pad(w, (0, n - int(w.shape[0])), mode="constant")
            elif w.shape[0] > n:
                w = w[-n:]
        return np.ascontiguousarray(w, dtype=np.float32)

    # Fallback: just feed as 1-D.
    return np.ascontiguousarray(w, dtype=np.float32)


def _quantize_affine(x: np.ndarray, *, scale: float, zp: int, dtype) -> np.ndarray:
    """Affine quantization: q = round(x/scale + zp)."""

    if scale == 0.0:
        raise ValueError("scale must be non-zero")
    xf = np.asarray(x, dtype=np.float32)
    q = np.rint(xf / np.float32(scale) + np.float32(zp)).astype(np.float32)

    if dtype == np.uint8:
        q = np.clip(q, 0.0, 255.0)
        return np.ascontiguousarray(q.astype(np.uint8))
    if dtype == np.int8:
        q = np.clip(q, -128.0, 127.0)
        return np.ascontiguousarray(q.astype(np.int8))

    raise ValueError(f"unsupported dtype for quantization: {dtype}")


def _try_rknn_infer(rknn, inp: np.ndarray):
    try:
        return rknn.inference([inp])
    except TypeError:
        return rknn.inference(inputs=[inp])


def _rknn_tensor_attrs_best_effort(rt, *, is_output: bool) -> list[dict[str, object]]:
    """Best-effort enumeration of RKNN tensor attributes.

    Different rknnlite versions expose slightly different APIs. We try indices
    sequentially until it fails.
    """

    if rt is None or not hasattr(rt, "get_tensor_attr"):
        return []

    attrs: list[dict[str, object]] = []
    for idx in range(16):
        try:
            a = rt.get_tensor_attr(idx, is_output=bool(is_output))
        except Exception:
            break

        dims = [int(a.dims[i]) for i in range(int(a.n_dims))]
        attrs.append(
            {
                "index": int(idx),
                "name": a.name,
                "n_dims": int(a.n_dims),
                "dims": dims,
                "type": int(a.type),
                "fmt": int(a.fmt),
                "qnt_type": int(a.qnt_type),
                "zp": int(a.zp),
                "scale": float(a.scale),
            }
        )
    return attrs


def _maybe_dequantize_output(raw: np.ndarray, *, qnt: dict[str, object] | None) -> np.ndarray:
    """Dequantize RKNN output if it is integer-typed and quant info is available."""

    arr = np.asarray(raw)
    if qnt is None:
        return arr.astype(np.float32, copy=False)

    qnt_type = int(qnt.get("qnt_type", 0))
    scale = float(qnt.get("scale", 0.0))
    zp = int(qnt.get("zp", 0))

    if arr.dtype in (np.uint8, np.int8, np.int16, np.uint16, np.int32, np.uint32):
        if scale == 0.0:
            return arr.astype(np.float32, copy=False)
        # Affine dequant: x = (q - zp) * scale
        return ((arr.astype(np.float32) - np.float32(zp)) * np.float32(scale)).astype(np.float32)

    # Already float.
    if qnt_type != 0:
        # Some runtimes may already dequantize to float32 even when qnt_type != 0.
        return arr.astype(np.float32, copy=False)
    return arr.astype(np.float32, copy=False)


def _topk(vec: np.ndarray, k: int) -> list[tuple[int, float]]:
    v = np.asarray(vec).reshape(-1)
    kk = max(1, min(int(k), int(v.shape[0])))
    idx = np.argpartition(-v, kk - 1)[:kk]
    idx = idx[np.argsort(-v[idx])]
    return [(int(i), float(v[i])) for i in idx]


def _as_flat_f32(x: object) -> np.ndarray:
    arr = np.asarray(x)
    return arr.reshape(-1).astype(np.float32, copy=False)


def main() -> int:
    p = argparse.ArgumentParser(
        description=(
            "Check that (1) log-mel is produced as (96,64) from a 0.96s (15360 sample) waveform window "
            "and (2) the RKNN model input tensor matches that shape/dtype expectations. "
            "Optionally compares RKNN outputs vs logmel-input ONNX outputs on the same log-mel input."
        )
    )
    p.add_argument("--frontend-model", type=Path, default=Path("models/model.onnx"))
    p.add_argument("--rknn-model", type=Path, default=Path("models/model_logmel_in_96x64.rknn"))
    p.add_argument("--onnx-logmel-model", type=Path, default=Path("models/model_logmel_in_96x64.onnx"))
    p.add_argument(
        "--verify-onnx-frontend",
        action="store_true",
        help=(
            "Also run the waveform-input ONNX frontend model and compare its internal log-mel tensor "
            "(default output_2) to the pure-numpy frontend. This is the most direct check that the "
            "RKNN/ONNX pipelines receive identical log-mel."
        ),
    )
    p.add_argument(
        "--onnx-logmel-output-name",
        type=str,
        default="output_2",
        help="Name of the internal ONNX log-mel output tensor (default: output_2)",
    )
    p.add_argument("--seed", type=int, default=0)
    p.add_argument(
        "--iters",
        type=int,
        default=3,
        help="Number of random windows to test (more gives more confidence)",
    )
    p.add_argument(
        "--dump-dir",
        type=Path,
        default=None,
        help="Optional directory to dump wav/logmel tensors as .npy for offline inspection.",
    )

    p.add_argument(
        "--rknn-input-mode",
        type=str,
        default="float32",
        choices=["float32", "quant_auto", "quant_uint8", "quant_int8"],
        help=(
            "How to feed log-mel into RKNN. 'float32' feeds float32. 'quant_*' quantizes log-mel "
            "using RKNN input tensor scale/zp and feeds uint8/int8. 'quant_auto' tries uint8 then int8."
        ),
    )
    p.add_argument(
        "--compare-to-onnx",
        action="store_true",
        help="Also run the logmel-input ONNX model and compare outputs to RKNN.",
    )

    p.add_argument(
        "--compare-all-outputs",
        action="store_true",
        help=(
            "When comparing to ONNX, compare all outputs (e.g. output_0 scores and output_1 embeddings). "
            "By default only output_0 is compared."
        ),
    )

    p.add_argument(
        "--topk",
        type=int,
        default=5,
        help="When comparing outputs, print top-k classes for ONNX/RKNN (default: 5).",
    )

    p.add_argument(
        "--rknn-dequant-output",
        action="store_true",
        help=(
            "If RKNN output is quantized (integer dtype), dequantize using RKNN output tensor scale/zp "
            "before comparing to ONNX."
        ),
    )
    args = p.parse_args()

    if not args.frontend_model.exists():
        raise SystemExit(f"frontend model not found: {args.frontend_model}")
    if not args.rknn_model.exists():
        raise SystemExit(f"rknn model not found: {args.rknn_model}")

    # IMPORTANT (RK356x / aarch64 common issue):
    # rknn-toolkit-lite2 may load a system libstdc++ first. If that happens, importing
    # `onnx` later can fail with a CXXABI version error. Since our log-mel frontend
    # depends on `onnx`, import it early so the conda-provided libstdc++ is selected.
    _require("onnx", "pip install onnx")
    import onnx as _onnx  # noqa: F401

    sess = None
    onnx_in = None
    onnx_out_names: list[str] | None = None
    if args.compare_to_onnx:
        if not args.onnx_logmel_model.exists():
            raise SystemExit(f"onnx logmel model not found: {args.onnx_logmel_model}")
        _require("onnxruntime", "pip install onnxruntime")
        import onnxruntime as ort

        sess = ort.InferenceSession(str(args.onnx_logmel_model), providers=["CPUExecutionProvider"])
        onnx_in = sess.get_inputs()[0].name
        onnx_out_names = [o.name for o in sess.get_outputs()]

    # Optional: verify frontend log-mel against ONNX internal output_2.
    frontend_sess = None
    frontend_in = None
    frontend_in_shape: list[object] | None = None
    if args.verify_onnx_frontend:
        _require("onnxruntime", "pip install onnxruntime")
        import onnxruntime as ort

        frontend_sess = ort.InferenceSession(str(args.frontend_model), providers=["CPUExecutionProvider"])
        frontend_in = frontend_sess.get_inputs()[0]
        frontend_in_shape = list(frontend_in.shape)

        # Best-effort check that the requested output exists.
        out_names = {o.name for o in frontend_sess.get_outputs()}
        if str(args.onnx_logmel_output_name) not in out_names:
            print(
                f"WARNING: requested --onnx-logmel-output-name={args.onnx_logmel_output_name} not found in {args.frontend_model}.\n"
                f"Available outputs: {sorted(out_names)}\n"
                "Skipping ONNX-frontend verification."
            )
            frontend_sess = None
            frontend_in = None
            frontend_in_shape = None

    # Now that onnx is imported safely, we can import and initialize RKNN runtime.
    _require("rknnlite", "pip install rknn-toolkit-lite2")

    from rknnlite.api import RKNNLite

    # Init RKNN runtime and query input tensor attributes.
    rknn = RKNNLite(verbose=False)
    ret = rknn.load_rknn(str(args.rknn_model))
    if ret != 0:
        raise SystemExit(f"RKNNLite.load_rknn failed: {ret}")
    ret = rknn.init_runtime()
    if ret != 0:
        raise SystemExit(f"RKNNLite.init_runtime failed: {ret}")

    rt = getattr(rknn, "rknn_runtime", None)
    in_attrs = _rknn_tensor_attrs_best_effort(rt, is_output=False)
    out_attrs = _rknn_tensor_attrs_best_effort(rt, is_output=True)

    # Keep the first input/output attr handy.
    if in_attrs:
        in0 = in_attrs[0]
        in_dims = list(in0["dims"])  # type: ignore[list-item]
        in_type = int(in0["type"])  # type: ignore[arg-type]
        qnt = {
            "qnt_type": int(in0["qnt_type"]),
            "zp": int(in0["zp"]),
            "scale": float(in0["scale"]),
            "fmt": int(in0["fmt"]),
            "name": in0["name"],
        }
    else:
        print("WARNING: RKNNRuntime.get_tensor_attr not available; cannot query input metadata.")
        in_dims = None
        in_type = None
        qnt = None

    print("RKNN input tensor:")
    print(f"- path: {args.rknn_model}")
    if in_dims is not None:
        print(f"- dims: {in_dims} (n_dims={len(in_dims)})")
    if qnt is not None:
        print(f"- name: {qnt['name']}")
        print(f"- type(code): {in_type}  fmt(code): {qnt['fmt']}")
        print(f"- qnt_type(code): {qnt['qnt_type']}  zp: {qnt['zp']}  scale: {qnt['scale']}")

    if out_attrs:
        print("RKNN output tensor(s):")
        for oa in out_attrs:
            dims = oa.get("dims")
            print(
                f"- idx={oa.get('index')} name={oa.get('name')} dims={dims} type(code)={oa.get('type')} fmt(code)={oa.get('fmt')} "
                f"qnt_type(code)={oa.get('qnt_type')} zp={oa.get('zp')} scale={oa.get('scale')}"
            )

    rng = np.random.default_rng(int(args.seed))

    # Use the exact same frontend path as runtime (streamer).
    streamer = YamnetLogMelStreamer(model_path=args.frontend_model, sample_rate_hz=16000, hop_seconds=0.48)

    if args.dump_dir is not None:
        os.makedirs(str(args.dump_dir), exist_ok=True)
        print(f"Dumping tensors to: {args.dump_dir}")

    for i in range(int(args.iters)):
        # Simulate a 0.96s SED window (15360 samples) from the RingBuffer.
        wav = (0.01 * rng.standard_normal(15360)).astype(np.float32)

        logmel_stream = streamer.compute_from_waveform(wav)
        logmel_np = yamnet_log_mel_from_waveform(wav, model_path=args.frontend_model)

        if logmel_stream.shape != (96, 64):
            raise SystemExit(f"logmel_stream shape mismatch: {logmel_stream.shape}")
        if logmel_np.shape != (96, 64):
            raise SystemExit(f"logmel_np shape mismatch: {logmel_np.shape}")

        if not np.isfinite(logmel_stream).all():
            raise SystemExit("logmel_stream contains NaN/Inf")

        print(
            f"iter={i} wav_len={wav.shape[0]} logmel=(96,64) "
            f"logmel_min={float(logmel_stream.min()):.3f} max={float(logmel_stream.max()):.3f}"
        )
        _print_stats("  stream_vs_np:", _diff_stats(logmel_stream, logmel_np))

        if frontend_sess is not None and frontend_in is not None and frontend_in_shape is not None:
            feed = _prepare_onnx_waveform_input(wav, frontend_in_shape)
            out = frontend_sess.run([str(args.onnx_logmel_output_name)], {frontend_in.name: feed})
            onnx_logmel = np.asarray(out[0])
            # Normalize to (96,64)
            if onnx_logmel.ndim == 3 and onnx_logmel.shape[0] == 1:
                onnx_logmel = onnx_logmel[0]
            if onnx_logmel.ndim != 2:
                raise SystemExit(f"unexpected ONNX logmel ndim={onnx_logmel.ndim} shape={onnx_logmel.shape}")
            if tuple(onnx_logmel.shape) != (96, 64):
                raise SystemExit(f"unexpected ONNX logmel shape: {onnx_logmel.shape}")

            # Compare ONNX internal log-mel vs our numpy log-mel.
            _print_stats("  onnx_vs_np:", _diff_stats(onnx_logmel, logmel_np))
            _print_stats("  onnx_vs_stream:", _diff_stats(onnx_logmel, logmel_stream))

            if args.dump_dir is not None:
                np.save(str(args.dump_dir / f"iter_{i:03d}_onnx_internal_logmel.npy"), onnx_logmel)

        if args.dump_dir is not None:
            np.save(str(args.dump_dir / f"iter_{i:03d}_wav.npy"), wav)
            np.save(str(args.dump_dir / f"iter_{i:03d}_logmel_stream.npy"), logmel_stream)
            np.save(str(args.dump_dir / f"iter_{i:03d}_logmel_np.npy"), logmel_np)

        # RKNN inference: optionally quantize input according to the model's input tensor metadata.
        # Note: feeding quantized input is useful to test whether mismatch comes from input quantization.
        mode = str(args.rknn_input_mode)
        rknn_inp = None

        if mode == "float32":
            rknn_inp = np.ascontiguousarray(logmel_stream, dtype=np.float32)
        else:
            if qnt is None:
                raise SystemExit("RKNN input quantization metadata not available; cannot use quant_* modes")
            scale = float(qnt["scale"])
            zp = int(qnt["zp"])

            def build(dtype: np.dtype) -> np.ndarray:
                return _quantize_affine(logmel_stream, scale=scale, zp=zp, dtype=dtype)

            if mode == "quant_uint8":
                rknn_inp = build(np.uint8)
            elif mode == "quant_int8":
                rknn_inp = build(np.int8)
            elif mode == "quant_auto":
                # Try uint8 first (most common), then int8.
                tried: list[tuple[str, np.ndarray]] = [("uint8", build(np.uint8)), ("int8", build(np.int8))]
                rknn_inp = None
                for tag, cand in tried:
                    out_try = _try_rknn_infer(rknn, cand)
                    if out_try:
                        rknn_inp = cand
                        print(f"  rknn_input_mode=quant_auto selected {tag} (scale={scale:.6g} zp={zp})")
                        break
                if rknn_inp is None:
                    raise SystemExit("RKNN inference returned no outputs for quant_auto (tried uint8,int8)")
            else:
                raise SystemExit(f"unknown --rknn-input-mode: {mode}")

        out_rknn = _try_rknn_infer(rknn, rknn_inp)
        if not out_rknn:
            raise SystemExit("RKNN inference returned no outputs")

        raw_outputs = [np.asarray(o) for o in out_rknn]
        # Prepare output 0 (scores) for legacy print/dump and optional top-k.
        out0_qnt = None
        if out_attrs:
            out0_qnt = {
                "qnt_type": int(out_attrs[0]["qnt_type"]),
                "zp": int(out_attrs[0]["zp"]),
                "scale": float(out_attrs[0]["scale"]),
            }
        if args.rknn_dequant_output:
            y_rknn0 = _maybe_dequantize_output(raw_outputs[0], qnt=out0_qnt).reshape(-1)
        else:
            y_rknn0 = _as_flat_f32(raw_outputs[0])

        if args.dump_dir is not None:
            np.save(str(args.dump_dir / f"iter_{i:03d}_rknn_input.npy"), rknn_inp)
            np.save(str(args.dump_dir / f"iter_{i:03d}_rknn_output_raw.npy"), raw_outputs[0])
            np.save(str(args.dump_dir / f"iter_{i:03d}_rknn_output.npy"), y_rknn0)

        if sess is not None and onnx_in is not None:
            out_onnx = sess.run(None, {onnx_in: np.ascontiguousarray(logmel_stream, dtype=np.float32)})
            onnx_outputs = [np.asarray(o) for o in out_onnx]

            # Compare output_0 (scores) by default.
            y_onnx0 = _as_flat_f32(onnx_outputs[0])
            if y_onnx0.shape != y_rknn0.shape:
                raise SystemExit(f"output_0 shape mismatch: onnx={y_onnx0.shape} rknn={y_rknn0.shape}")

            stats0 = _diff_stats(y_onnx0, y_rknn0)
            print(
                f"  compare_to_onnx({mode}) output_0: dim={y_rknn0.shape[0]} "
                f"max_abs_diff={stats0['max_abs']:.4f} rmse={stats0['rmse']:.6f}"
            )

            k = int(args.topk)
            if k > 0:
                print(f"  topk_onnx(output_0): {_topk(y_onnx0, k)}")
                print(f"  topk_rknn(output_0): {_topk(y_rknn0, k)}")

            if args.compare_all_outputs:
                # Compare remaining outputs in order.
                n = min(len(onnx_outputs), len(raw_outputs))
                for j in range(1, n):
                    # Dequantize output j if requested.
                    qj = None
                    if out_attrs and j < len(out_attrs):
                        qj = {
                            "qnt_type": int(out_attrs[j]["qnt_type"]),
                            "zp": int(out_attrs[j]["zp"]),
                            "scale": float(out_attrs[j]["scale"]),
                        }
                    y_rknn_j = (
                        _maybe_dequantize_output(raw_outputs[j], qnt=qj).reshape(-1)
                        if args.rknn_dequant_output
                        else _as_flat_f32(raw_outputs[j])
                    )
                    y_onnx_j = _as_flat_f32(onnx_outputs[j])
                    if y_onnx_j.shape != y_rknn_j.shape:
                        raise SystemExit(
                            f"output_{j} shape mismatch: onnx={y_onnx_j.shape} rknn={y_rknn_j.shape}"
                        )
                    sj = _diff_stats(y_onnx_j, y_rknn_j)
                    name = None
                    if onnx_out_names is not None and j < len(onnx_out_names):
                        name = onnx_out_names[j]
                    suffix = f" ({name})" if name else ""
                    print(
                        f"  compare_to_onnx({mode}) output_{j}{suffix}: dim={y_rknn_j.shape[0]} "
                        f"max_abs={sj['max_abs']:.4f} rmse={sj['rmse']:.6f}"
                    )

            if args.dump_dir is not None:
                np.save(str(args.dump_dir / f"iter_{i:03d}_onnx_output.npy"), y_onnx0)

    print("OK: log-mel shape matches (96,64) from 15360-sample windows, and RKNN model accepts that input.")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
