from __future__ import annotations

import argparse
from pathlib import Path

import numpy as np


def _parse_args() -> argparse.Namespace:
    p = argparse.ArgumentParser(
        description=(
            "Create a YAMNet ONNX that takes precomputed log-mel as input, by extracting the "
            "subgraph after the internal Log-mel stage."
        )
    )
    p.add_argument("--input", type=str, required=True, help="Source ONNX model (waveform input)")
    p.add_argument("--output", type=str, required=True, help="Output ONNX model (log-mel input)")
    p.add_argument(
        "--logmel-output-name",
        type=str,
        default="output_2",
        help=(
            "Tensor name to treat as the log-mel feature output in the source model. "
            "In this repo's YAMNet exports it is typically 'output_2'."
        ),
    )
    p.add_argument(
        "--outputs",
        type=str,
        default="output_0,output_1",
        help="Comma-separated output tensor names to keep (e.g. output_0,output_1)",
    )
    p.add_argument(
        "--batch",
        action="store_true",
        help="Make the new model accept batched log-mel input [1, 96, 64] (inserts Squeeze(axis=0))",
    )
    p.add_argument(
        "--freeze-outputs",
        action="store_true",
        help="Run a dummy inference on the extracted model and freeze output shapes",
    )
    p.add_argument(
        "--providers",
        type=str,
        default="CPUExecutionProvider",
        help="Comma-separated onnxruntime providers used for dummy inference",
    )
    return p.parse_args()


def _get_main_opset_version(model) -> int:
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


def _elem_type_float() -> int:
    # onnx.TensorProto.FLOAT
    return 1


def _build_value_info(name: str, dims: list[int]):
    from onnx import helper

    return helper.make_tensor_value_info(name, _elem_type_float(), dims)


def _slice_model_at_tensor(*, src_model, cut_tensor: str, new_input: str, keep_outputs: list[str]):
    """Create a new model that treats `cut_tensor` as an input boundary.

    Keeps the subgraph required to compute `keep_outputs` from `cut_tensor`.
    """

    import onnx
    from onnx import helper

    graph = src_model.graph

    produced_by: dict[str, onnx.NodeProto] = {}
    for node in graph.node:
        for out in node.output:
            if out:
                produced_by[out] = node

    initializer_names = {t.name for t in graph.initializer}
    graph_input_names = {vi.name for vi in graph.input}

    required_nodes: set[int] = set()
    required_tensors: set[str] = set()

    def visit_tensor(t: str) -> None:
        if not t or t in required_tensors:
            return
        required_tensors.add(t)

        if t == cut_tensor:
            return
        if t in initializer_names:
            return
        if t in graph_input_names:
            return

        node = produced_by.get(t)
        if node is None:
            return

        required_nodes.add(id(node))
        for inp in node.input:
            visit_tensor(inp)

    for out_name in keep_outputs:
        visit_tensor(out_name)

    # Keep nodes in original order for stability.
    kept_nodes: list[onnx.NodeProto] = []
    for node in graph.node:
        if id(node) in required_nodes:
            kept_nodes.append(node)

    # Collect initializers referenced by kept nodes.
    kept_initializer_names: set[str] = set()
    for node in kept_nodes:
        for inp in node.input:
            if inp in initializer_names:
                kept_initializer_names.add(inp)

    kept_initializers = [t for t in graph.initializer if t.name in kept_initializer_names]

    # Outputs: copy value_info from original graph outputs.
    out_map = {vi.name: vi for vi in graph.output}
    new_outputs: list[onnx.ValueInfoProto] = []
    for name in keep_outputs:
        if name not in out_map:
            raise ValueError(f"requested output not found in source graph outputs: {name}")
        new_outputs.append(out_map[name])

    # Rename cut tensor usages in kept nodes to the new input name.
    new_nodes: list[onnx.NodeProto] = []
    for node in kept_nodes:
        n2 = onnx.NodeProto()
        n2.CopyFrom(node)
        for i, v in enumerate(n2.input):
            if v == cut_tensor:
                n2.input[i] = new_input
        new_nodes.append(n2)

    new_graph = helper.make_graph(
        nodes=new_nodes,
        name=str(graph.name) + "__acu_logmel_input",
        inputs=[_build_value_info(new_input, dims=[1])],  # placeholder; caller sets real shape
        outputs=new_outputs,
        initializer=kept_initializers,
    )

    new_model = helper.make_model(new_graph)
    new_model.ir_version = src_model.ir_version
    new_model.opset_import.extend(src_model.opset_import)
    return new_model


def _insert_batch_squeeze(*, model, input_name: str, squeezed_name: str) -> None:
    """Insert Squeeze(axis=0) at model input and rewire consumers."""

    from onnx import helper, numpy_helper

    opset = _get_main_opset_version(model)

    # Rewire consumers of input_name to squeezed_name.
    for node in model.graph.node:
        for i, v in enumerate(node.input):
            if v == input_name:
                node.input[i] = squeezed_name

    if opset >= 13:
        axes_name = "__acu_axes_squeeze0"
        axes_tensor = numpy_helper.from_array(np.asarray([0], dtype=np.int64), name=axes_name)
        model.graph.initializer.extend([axes_tensor])
        node = helper.make_node(
            "Squeeze",
            inputs=[input_name, axes_name],
            outputs=[squeezed_name],
            name="__acu_squeeze_batch0",
        )
    else:
        node = helper.make_node(
            "Squeeze",
            inputs=[input_name],
            outputs=[squeezed_name],
            name="__acu_squeeze_batch0",
            axes=[0],
        )

    model.graph.node.insert(0, node)


def _set_input_shape(*, model, dims: list[int]) -> None:
    tt = model.graph.input[0].type.tensor_type
    del tt.shape.dim[:]
    for d in dims:
        dim = tt.shape.dim.add()
        dim.dim_value = int(d)


def _freeze_outputs_with_dummy_inference(
    *,
    model_path: Path,
    input_name: str,
    input_array: np.ndarray,
    providers: list[str],
) -> dict[str, tuple[str, tuple[int, ...]]]:
    import onnx
    import onnxruntime as ort

    sess = ort.InferenceSession(str(model_path), providers=providers)
    outputs = sess.run(None, {input_name: input_array})
    names = [o.name for o in sess.get_outputs()]

    model = onnx.load(str(model_path))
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

    onnx.save(model, str(model_path))
    return out_meta


def main() -> None:
    args = _parse_args()

    src = Path(args.input)
    dst = Path(args.output)
    if not src.exists():
        raise SystemExit(f"input ONNX not found: {src}")

    outputs = [s.strip() for s in str(args.outputs).split(",") if s.strip()]
    if not outputs:
        raise SystemExit("--outputs must not be empty")

    import onnx

    src_model = onnx.load(str(src))

    # 1) Slice model: treat source's log-mel tensor as new input boundary.
    cut_tensor = str(args.logmel_output_name)
    new_in = "log_mel"
    model = _slice_model_at_tensor(
        src_model=src_model,
        cut_tensor=cut_tensor,
        new_input=new_in,
        keep_outputs=outputs,
    )

    # Determine expected log-mel shape by running the source model once.
    # This ensures we match the export's feature layout (e.g. 96x64).
    import onnxruntime as ort

    providers = [p.strip() for p in str(args.providers).split(",") if p.strip()]
    src_sess = ort.InferenceSession(str(src), providers=providers)
    src_in = src_sess.get_inputs()[0]

    # Build a dummy waveform input. If the source expects a batch dim, include it.
    src_shape = src_in.shape
    if len(src_shape) == 2:
        # [1, N]
        n = int(src_shape[1])
        wav = np.zeros((1, n), dtype=np.float32)
    else:
        # [N]
        # Prefer a fixed N if present, otherwise default to 15360.
        n = int(src_shape[0]) if isinstance(src_shape[0], int) else 15360
        wav = np.zeros((n,), dtype=np.float32)

    # Run and pick the logmel tensor by name.
    out = src_sess.run([cut_tensor], {src_in.name: wav})
    logmel = np.asarray(out[0])

    if args.batch:
        # External input: [1, 96, 64] -> squeeze -> [96, 64]
        if logmel.ndim == 2:
            dims = [1, int(logmel.shape[0]), int(logmel.shape[1])]
        elif logmel.ndim == 3 and int(logmel.shape[0]) == 1:
            dims = [1, int(logmel.shape[1]), int(logmel.shape[2])]
            logmel = logmel[0]
        else:
            raise SystemExit(f"unexpected logmel shape from source model: {logmel.shape}")

        # Set input to [1, 96, 64], then squeeze to 2-D for the original CNN stack.
        model.graph.input[0].type.tensor_type.elem_type = _elem_type_float()
        _set_input_shape(model=model, dims=dims)
        _insert_batch_squeeze(model=model, input_name=new_in, squeezed_name="__acu_logmel_2d")

        dummy_in = np.zeros(dims, dtype=np.float32)
    else:
        if logmel.ndim == 3 and int(logmel.shape[0]) == 1:
            logmel = logmel[0]
        if logmel.ndim != 2:
            raise SystemExit(f"unexpected logmel shape from source model: {logmel.shape}")
        dims = [int(logmel.shape[0]), int(logmel.shape[1])]
        model.graph.input[0].type.tensor_type.elem_type = _elem_type_float()
        _set_input_shape(model=model, dims=dims)
        dummy_in = np.zeros(dims, dtype=np.float32)

    onnx.save(model, str(dst))

    print(f"wrote: {dst}")
    print(f"input: {new_in} shape: {dims}")
    print(f"outputs: {outputs}")

    if args.freeze_outputs:
        out_meta = _freeze_outputs_with_dummy_inference(
            model_path=dst,
            input_name=new_in,
            input_array=dummy_in,
            providers=providers,
        )
        print("froze outputs:")
        for k, v in out_meta.items():
            print(" ", k, v)


if __name__ == "__main__":
    main()
