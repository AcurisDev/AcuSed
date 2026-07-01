from __future__ import annotations

import argparse
from pathlib import Path

import numpy as np


def _parse_args() -> argparse.Namespace:
    p = argparse.ArgumentParser(
        description=(
            "Create a fixed-input YAMNet ONNX by rewriting the input tensor shape. "
            "Optionally also freezes output shapes based on a single dummy inference."
        )
    )
    p.add_argument("--input", type=str, default="models/model.onnx")
    p.add_argument("--output", type=str, default=None)
    p.add_argument(
        "--num-samples",
        type=int,
        default=15360,
        help="Fixed waveform length in samples (0.96s @ 16kHz = 15360)",
    )
    p.add_argument(
        "--batch",
        action="store_true",
        help="Force input shape to [1, N] instead of [N]",
    )
    p.add_argument(
        "--batch-outputs",
        action="store_true",
        help=(
            "If --batch is set, also ensure outputs have a leading batch dimension. "
            "This wraps outputs that appear to be missing batch with Unsqueeze(axis=0)."
        ),
    )
    p.add_argument(
        "--freeze-outputs",
        action="store_true",
        help="Also rewrite graph output shapes using shapes from a dummy inference",
    )
    p.add_argument(
        "--providers",
        type=str,
        default="CPUExecutionProvider",
        help="Comma-separated onnxruntime providers used for dummy inference",
    )
    return p.parse_args()


def _default_output_path(inp: Path, *, num_samples: int, batch: bool) -> Path:
    stem = inp.stem
    tag = f"fixed_{'b1_' if batch else ''}{num_samples}"
    return inp.with_name(f"{stem}_{tag}{inp.suffix}")


def _get_main_opset_version(model) -> int:
    # Domain '' is the main ai.onnx opset.
    versions = [op.version for op in model.opset_import if op.domain in ("", "ai.onnx")]
    return int(max(versions)) if versions else 0


def _replace_tensor_name_in_graph(*, model, old: str, new: str) -> None:
    for node in model.graph.node:
        for i, v in enumerate(node.input):
            if v == old:
                node.input[i] = new
        for i, v in enumerate(node.output):
            if v == old:
                node.output[i] = new


def _insert_output_batch_unsqueeze(*, model) -> int:
    """Ensure outputs have a batch dim, without changing public output names.

    Returns number of outputs wrapped.
    """

    from onnx import helper, numpy_helper

    opset = _get_main_opset_version(model)
    wrapped = 0

    # We will extend initializers if needed.
    for out_vi in model.graph.output:
        tt = out_vi.type.tensor_type
        if not tt.HasField("shape"):
            continue

        dims = tt.shape.dim
        if len(dims) < 2:
            continue

        # If first dim is already 1 (static), assume batched.
        if dims[0].HasField("dim_value") and int(dims[0].dim_value) == 1:
            continue

        # For our fixed-shape YAMNet, missing batch typically manifests as [T, ...].
        # Only wrap if the first dim is a concrete value != 1.
        if not dims[0].HasField("dim_value"):
            continue

        public_name = out_vi.name
        internal_name = f"{public_name}__acu_unbatched"

        # Rename the producer output (and any consumers) to internal_name.
        _replace_tensor_name_in_graph(model=model, old=public_name, new=internal_name)

        # Insert Unsqueeze(internal_name) -> public_name
        if opset >= 13:
            axes_name = f"__acu_axes_unsq_{wrapped}"
            axes_tensor = numpy_helper.from_array(np.asarray([0], dtype=np.int64), name=axes_name)
            model.graph.initializer.extend([axes_tensor])
            node = helper.make_node(
                "Unsqueeze",
                inputs=[internal_name, axes_name],
                outputs=[public_name],
                name=f"__acu_unsqueeze_out_{wrapped}",
            )
        else:
            node = helper.make_node(
                "Unsqueeze",
                inputs=[internal_name],
                outputs=[public_name],
                name=f"__acu_unsqueeze_out_{wrapped}",
                axes=[0],
            )

        model.graph.node.append(node)

        # Update declared output shape to include batch=1.
        old_shape = []
        for d in dims:
            if d.HasField("dim_value"):
                old_shape.append(int(d.dim_value))
            else:
                old_shape.append(None)

        del tt.shape.dim[:]
        b = tt.shape.dim.add()
        b.dim_value = 1
        for v in old_shape:
            dim = tt.shape.dim.add()
            if v is None:
                dim.dim_param = "unk"
            else:
                dim.dim_value = int(v)

        wrapped += 1

    return wrapped


def _insert_batch_squeeze(*, model, input_name: str, squeezed_name: str) -> None:
    """Make the model accept a batch dimension without changing internal rank expectations.

    Many TF-exported YAMNet ONNX graphs expect a 1-D waveform. If we change the
    input to rank-2 directly, some shape inference / Split nodes fail.

    This inserts: squeezed = Squeeze(input_name, axis=0)
    and rewires all consumers of input_name to use squeezed_name.
    """

    from onnx import helper, numpy_helper

    opset = _get_main_opset_version(model)
    squeeze_inputs = [input_name]
    initializers_to_add = []

    if opset >= 13:
        axes_name = "__acu_axes_squeeze0"
        axes_tensor = numpy_helper.from_array(np.asarray([0], dtype=np.int64), name=axes_name)
        initializers_to_add.append(axes_tensor)
        squeeze_inputs = [input_name, axes_name]
        squeeze_node = helper.make_node(
            "Squeeze",
            inputs=squeeze_inputs,
            outputs=[squeezed_name],
            name="__acu_squeeze_batch0",
        )
    else:
        squeeze_node = helper.make_node(
            "Squeeze",
            inputs=squeeze_inputs,
            outputs=[squeezed_name],
            name="__acu_squeeze_batch0",
            axes=[0],
        )

    # Prepend initializers if needed.
    if initializers_to_add:
        model.graph.initializer.extend(initializers_to_add)

    # Rewire consumers: any node input matching input_name -> squeezed_name.
    for node in model.graph.node:
        for i, n_inp in enumerate(node.input):
            if n_inp == input_name:
                node.input[i] = squeezed_name

    # Insert squeeze node at the start, and undo rewiring for the squeeze itself.
    # (We want squeeze to consume the original input_name.)
    model.graph.node.insert(0, squeeze_node)

    # ONNX checker can be strict about topological ordering in some tools.
    # Keep graph simple: no extra value_info required.


def _rewrite_input_shape(*, model, input_name: str, dims: list[int]) -> None:
    def _set_value_info_shape(value_info, new_dims: list[int]) -> None:
        tt = value_info.type.tensor_type
        if not tt.HasField("shape"):
            tt.shape.SetInParent()  # pragma: no cover
        # Clear existing dims
        del tt.shape.dim[:]
        for d in new_dims:
            dim = tt.shape.dim.add()
            dim.dim_value = int(d)

    found = False
    for vi in model.graph.input:
        if vi.name == input_name:
            _set_value_info_shape(vi, dims)
            found = True
            break

    if not found:
        raise ValueError(f"input tensor not found in graph inputs: {input_name!r}")

    # Also patch graph initializers? (not needed here)


def _freeze_output_shapes_with_dummy_inference(
    *,
    output_path: Path,
    input_name: str,
    input_array: np.ndarray,
    providers: list[str],
) -> dict[str, tuple[str, tuple[int, ...]]]:
    import onnx
    import onnxruntime as ort

    sess = ort.InferenceSession(str(output_path), providers=providers)
    outputs = sess.run(None, {input_name: input_array})
    names = [o.name for o in sess.get_outputs()]

    model = onnx.load(str(output_path))

    # Map output name -> (dtype_string, shape)
    out_meta: dict[str, tuple[str, tuple[int, ...]]] = {}
    for name, arr in zip(names, outputs, strict=True):
        a = np.asarray(arr)
        out_meta[name] = (str(a.dtype), tuple(int(x) for x in a.shape))

    name_to_vi = {vi.name: vi for vi in model.graph.output}
    for out_name, (_dtype, shape) in out_meta.items():
        if out_name not in name_to_vi:
            continue
        vi = name_to_vi[out_name]
        tt = vi.type.tensor_type
        del tt.shape.dim[:]
        for d in shape:
            dim = tt.shape.dim.add()
            dim.dim_value = int(d)

    onnx.save(model, str(output_path))
    return out_meta


def _batch_outputs_with_meta(*, output_path: Path, out_meta: dict[str, tuple[str, tuple[int, ...]]]) -> int:
    """Wrap outputs missing batch dim, using dummy-inference shapes as truth."""

    import onnx

    model = onnx.load(str(output_path))

    # Only wrap outputs that appear to be missing batch: shape[0] != 1
    # (e.g. (96, 64) -> (1, 96, 64)).
    to_wrap: set[str] = set()
    for name, (_dtype, shape) in out_meta.items():
        if len(shape) >= 2 and int(shape[0]) != 1:
            to_wrap.add(name)

    if not to_wrap:
        return 0

    from onnx import helper, numpy_helper

    opset = _get_main_opset_version(model)
    wrapped = 0
    for out_vi in model.graph.output:
        if out_vi.name not in to_wrap:
            continue

        public_name = out_vi.name
        internal_name = f"{public_name}__acu_unbatched"

        _replace_tensor_name_in_graph(model=model, old=public_name, new=internal_name)

        if opset >= 13:
            axes_name = f"__acu_axes_unsq_out_{wrapped}"
            axes_tensor = numpy_helper.from_array(np.asarray([0], dtype=np.int64), name=axes_name)
            model.graph.initializer.extend([axes_tensor])
            node = helper.make_node(
                "Unsqueeze",
                inputs=[internal_name, axes_name],
                outputs=[public_name],
                name=f"__acu_unsqueeze_out_{wrapped}",
            )
        else:
            node = helper.make_node(
                "Unsqueeze",
                inputs=[internal_name],
                outputs=[public_name],
                name=f"__acu_unsqueeze_out_{wrapped}",
                axes=[0],
            )

        model.graph.node.append(node)

        # Update declared output shape to include batch=1.
        tt = out_vi.type.tensor_type
        if tt.HasField("shape"):
            dims = tt.shape.dim
            old_shape = []
            for d in dims:
                if d.HasField("dim_value"):
                    old_shape.append(int(d.dim_value))
                elif d.HasField("dim_param"):
                    old_shape.append(d.dim_param)
                else:
                    old_shape.append("unk")

            del tt.shape.dim[:]
            b = tt.shape.dim.add()
            b.dim_value = 1
            for v in old_shape:
                dim = tt.shape.dim.add()
                if isinstance(v, int):
                    dim.dim_value = int(v)
                else:
                    dim.dim_param = str(v)

        wrapped += 1

    onnx.save(model, str(output_path))
    return wrapped


def main() -> None:
    args = _parse_args()

    inp = Path(args.input)
    if not inp.exists():
        raise SystemExit(f"input ONNX not found: {inp}")

    out = Path(args.output) if args.output else _default_output_path(inp, num_samples=args.num_samples, batch=bool(args.batch))

    import onnx

    model = onnx.load(str(inp))

    # Choose input name. This project expects 'waveform' as the first input.
    if not model.graph.input:
        raise SystemExit("model has no graph inputs")

    input_name = model.graph.input[0].name

    squeezed_name = "__acu_waveform_1d"
    if args.batch:
        # Accept (1, N) externally, but squeeze to 1-D for the original graph.
        dims = [1, int(args.num_samples)]
        _rewrite_input_shape(model=model, input_name=input_name, dims=dims)
        _insert_batch_squeeze(model=model, input_name=input_name, squeezed_name=squeezed_name)

        if args.batch_outputs:
            wrapped = _insert_output_batch_unsqueeze(model=model)
            print(f"wrapped_outputs_with_batch: {wrapped}")
    else:
        dims = [int(args.num_samples)]
        _rewrite_input_shape(model=model, input_name=input_name, dims=dims)

    onnx.save(model, str(out))

    print(f"wrote: {out}")
    print(f"input_name: {input_name}")
    print(f"fixed_input_shape: {dims}")

    if args.freeze_outputs:
        providers = [p.strip() for p in str(args.providers).split(",") if p.strip()]
        x = np.zeros(dims, dtype=np.float32)
        out_meta = _freeze_output_shapes_with_dummy_inference(
            output_path=out,
            input_name=input_name,
            input_array=x,
            providers=providers,
        )
        print("froze outputs:")
        for k, v in out_meta.items():
            print(" ", k, v)

        if args.batch and args.batch_outputs:
            wrapped = _batch_outputs_with_meta(output_path=out, out_meta=out_meta)
            print(f"wrapped_outputs_with_batch: {wrapped}")

    elif args.batch and args.batch_outputs:
        # If user asked for batched outputs but didn't ask to freeze outputs, we still
        # need a dummy inference to know which outputs are missing batch.
        providers = [p.strip() for p in str(args.providers).split(",") if p.strip()]
        x = np.zeros(dims, dtype=np.float32)
        out_meta = _freeze_output_shapes_with_dummy_inference(
            output_path=out,
            input_name=input_name,
            input_array=x,
            providers=providers,
        )
        wrapped = _batch_outputs_with_meta(output_path=out, out_meta=out_meta)
        print(f"wrapped_outputs_with_batch: {wrapped}")


if __name__ == "__main__":
    main()
