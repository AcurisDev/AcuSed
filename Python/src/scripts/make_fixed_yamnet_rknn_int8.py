from __future__ import annotations

import argparse
import importlib
import sys
from dataclasses import dataclass
from pathlib import Path


@dataclass(frozen=True)
class OnnxIO:
    input_name: str
    input_shape: list[int]


def _require(module_name: str, pip_hint: str) -> None:
    try:
        importlib.import_module(module_name)
    except ModuleNotFoundError as exc:
        print(
            f"{module_name} is not installed. Install it first, e.g.:\n  {pip_hint}\n",
            file=sys.stderr,
        )
        raise SystemExit(2) from exc


def _parse_csv_ints(s: str) -> list[int]:
    parts = [p.strip() for p in s.split(",") if p.strip()]
    if not parts:
        raise ValueError("empty shape")
    out: list[int] = []
    for p in parts:
        v = int(p)
        if v <= 0:
            raise ValueError(f"shape dims must be positive ints, got: {v}")
        out.append(v)
    return out


def _infer_onnx_io(model_path: Path) -> OnnxIO:
    """Best-effort infer first real graph input name/shape.

    This uses `onnx` only for introspection (optional at runtime).
    """

    _require("onnx", "pip install onnx")
    import onnx  # type: ignore

    model = onnx.load(str(model_path))

    initializer_names = {init.name for init in model.graph.initializer}
    real_inputs = [vi for vi in model.graph.input if vi.name not in initializer_names]
    if not real_inputs:
        raise ValueError("no non-initializer inputs found in ONNX graph")

    vi = real_inputs[0]
    tt = vi.type.tensor_type
    if not tt.HasField("shape"):
        raise ValueError("ONNX input has no shape field")

    dims: list[int] = []
    for d in tt.shape.dim:
        if d.HasField("dim_value"):
            v = int(d.dim_value)
            if v <= 0:
                raise ValueError(f"invalid dim_value: {v}")
            dims.append(v)
        else:
            # Dynamic dim: RKNN typically requires static shape.
            raise ValueError(
                "ONNX input shape is not fully static. "
                "Use scripts/make_fixed_yamnet_onnx.py first, or pass --input-shape explicitly."
            )

    return OnnxIO(input_name=str(vi.name), input_shape=dims)


def _default_output_path(inp: Path, *, target: str) -> Path:
    stem = inp.stem
    return inp.with_name(f"{stem}_{target}_int8.rknn")


def _parse_args() -> argparse.Namespace:
    p = argparse.ArgumentParser(
        description=(
            "Convert a fixed-shape (static) YAMNet ONNX model to an INT8-quantized RKNN model. "
            "Requires rknn-toolkit2 (typically on x86_64 Linux)."
        )
    )
    p.add_argument("--onnx", type=str, default="models/model_fixed_15360.onnx")
    p.add_argument("--output", type=str, default=None)
    p.add_argument(
        "--dataset",
        type=str,
        required=True,
        help=(
            "Path to RKNN calibration dataset txt. "
            "Each line should point to an input sample file (e.g. .npy). "
            "For multi-input models, separate file paths with spaces."
        ),
    )
    p.add_argument(
        "--target",
        type=str,
        default="rk3588",
        help="Target platform, e.g. rk3566/rk3568/rk3588/rv1126 ...",
    )
    p.add_argument(
        "--input-name",
        type=str,
        default=None,
        help="Override ONNX input tensor name (default: infer first real input)",
    )
    p.add_argument(
        "--input-shape",
        type=str,
        default=None,
        help=(
            "Override ONNX input shape as comma-separated ints, e.g. '15360' or '1,15360'. "
            "Default: infer from ONNX (must be fully static)."
        ),
    )
    p.add_argument(
        "--optimization-level",
        type=int,
        default=3,
        help="RKNN optimization level (0..3).",
    )
    p.add_argument(
        "--quantized-algorithm",
        type=str,
        default="normal",
        help="Quantization algorithm (toolkit-dependent). Common value: normal",
    )
    p.add_argument(
        "--quantized-dtype",
        type=str,
        default="asymmetric_quantized-8",
        help="Quantized dtype. Common: asymmetric_quantized-8",
    )
    p.add_argument(
        "--no-quant",
        action="store_true",
        help="Build RKNN without quantization (debug only).",
    )
    return p.parse_args()


def main() -> None:
    args = _parse_args()

    onnx_path = Path(args.onnx)
    if not onnx_path.exists():
        raise SystemExit(f"ONNX not found: {onnx_path}")

    dataset_path = Path(args.dataset)
    if not dataset_path.exists():
        raise SystemExit(f"dataset not found: {dataset_path}")

    out_path = Path(args.output) if args.output else _default_output_path(onnx_path, target=str(args.target))

    # Import RKNN lazily so this script can exist on dev machines that don't have it.
    try:
        from rknn.api import RKNN  # type: ignore
    except ModuleNotFoundError as exc:
        print(
            "rknn-toolkit2 is not installed (or not available on this platform).\n"
            "Typically you install/run this on x86_64 Linux, e.g.:\n"
            "  pip install rknn-toolkit2\n",
            file=sys.stderr,
        )
        raise SystemExit(2) from exc

    # Determine input signature.
    if args.input_name is not None or args.input_shape is not None:
        if args.input_name is None or args.input_shape is None:
            raise SystemExit("--input-name and --input-shape must be provided together")
        onnx_io = OnnxIO(str(args.input_name), _parse_csv_ints(str(args.input_shape)))
    else:
        onnx_io = _infer_onnx_io(onnx_path)

    if not onnx_io.input_shape:
        raise SystemExit("invalid inferred input shape")

    # Build.
    rknn = RKNN(verbose=True)

    ret = rknn.config(
        target_platform=str(args.target),
        optimization_level=int(args.optimization_level),
        quantized_algorithm=str(args.quantized_algorithm),
        quantized_dtype=str(args.quantized_dtype),
    )
    if ret != 0:
        raise SystemExit(f"rknn.config failed: {ret}")

    ret = rknn.load_onnx(
        model=str(onnx_path),
        inputs=[onnx_io.input_name],
        input_size_list=[onnx_io.input_shape],
    )
    if ret != 0:
        raise SystemExit(f"rknn.load_onnx failed: {ret}")

    ret = rknn.build(
        do_quantization=not bool(args.no_quant),
        dataset=str(dataset_path),
    )
    if ret != 0:
        raise SystemExit(f"rknn.build failed: {ret}")

    ret = rknn.export_rknn(str(out_path))
    if ret != 0:
        raise SystemExit(f"rknn.export_rknn failed: {ret}")

    rknn.release()
    print(f"OK: exported {out_path}")


if __name__ == "__main__":
    main()
