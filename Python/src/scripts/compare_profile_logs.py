#!/usr/bin/env python3
from __future__ import annotations

import argparse
import re
import statistics
from dataclasses import dataclass
from pathlib import Path
from typing import Iterable, Optional


@dataclass(frozen=True)
class Stats:
    n: int
    mean: float
    median: float
    p90: float
    min: float
    max: float


def _pctl(values: list[float], p: float) -> float:
    if not values:
        return float("nan")
    if len(values) == 1:
        return float(values[0])
    xs = sorted(values)
    # linear interpolation between closest ranks
    k = (len(xs) - 1) * p
    f = int(k)
    c = min(f + 1, len(xs) - 1)
    if f == c:
        return float(xs[f])
    return float(xs[f] + (xs[c] - xs[f]) * (k - f))


def _stats(values: list[float]) -> Stats:
    if not values:
        return Stats(n=0, mean=float("nan"), median=float("nan"), p90=float("nan"), min=float("nan"), max=float("nan"))
    return Stats(
        n=len(values),
        mean=float(statistics.fmean(values)),
        median=float(statistics.median(values)),
        p90=float(_pctl(values, 0.90)),
        min=float(min(values)),
        max=float(max(values)),
    )


_ONNX_PROFILE_RE = re.compile(
    r"\bprofile\s+avg_ms\s+total=(?P<total>[0-9.]+)\s+"
    r"wave=(?P<wave>[0-9.]+)\([^)]*\)\s+"
    r"logmel=(?P<logmel>[0-9.]+)\([^)]*\)\s+"
    r"onnx=(?P<onnx>[0-9.]+)\([^)]*\)"
)

_RKNN_PROFILE_RE = re.compile(
    r"\[RKNN profile\]\s+call=(?P<call>\d+)\s+"
    r"logmel_ms=(?P<logmel>[0-9.]+)\s+"
    r"infer_ms=(?P<infer>[0-9.]+)\s+"
    r"total_ms=(?P<total>[0-9.]+)"
    r"(?:,\s*npu_us=(?P<npu_us>\S+))?"
)


def _read_lines(path: Path) -> Iterable[str]:
    with path.open("r", encoding="utf-8", errors="replace") as f:
        yield from f


def parse_onnx_profile(path: Path) -> dict[str, list[float]]:
    out: dict[str, list[float]] = {"total_ms": [], "wave_ms": [], "logmel_ms": [], "onnx_ms": []}
    for line in _read_lines(path):
        m = _ONNX_PROFILE_RE.search(line)
        if not m:
            continue
        out["total_ms"].append(float(m.group("total")))
        out["wave_ms"].append(float(m.group("wave")))
        out["logmel_ms"].append(float(m.group("logmel")))
        out["onnx_ms"].append(float(m.group("onnx")))
    return out


def _parse_int_maybe(s: Optional[str]) -> Optional[int]:
    if not s:
        return None
    try:
        return int(s)
    except ValueError:
        return None


def parse_rknn_profile(path: Path) -> dict[str, list[float]]:
    out: dict[str, list[float]] = {"total_ms": [], "logmel_ms": [], "infer_ms": [], "npu_us": []}
    for line in _read_lines(path):
        m = _RKNN_PROFILE_RE.search(line)
        if not m:
            continue
        out["total_ms"].append(float(m.group("total")))
        out["logmel_ms"].append(float(m.group("logmel")))
        out["infer_ms"].append(float(m.group("infer")))
        npu_us = _parse_int_maybe(m.group("npu_us"))
        if npu_us is not None:
            out["npu_us"].append(float(npu_us))
    return out


def _fmt_stats(name: str, st: Stats, unit: str) -> str:
    if st.n == 0:
        return f"{name}: n=0"
    return (
        f"{name}: n={st.n} mean={st.mean:.2f}{unit} median={st.median:.2f}{unit} "
        f"p90={st.p90:.2f}{unit} min={st.min:.2f}{unit} max={st.max:.2f}{unit}"
    )


def _ratio(a: float, b: float) -> float:
    if b == 0 or (b != b):  # NaN check
        return float("nan")
    return float(a / b)


def main() -> int:
    p = argparse.ArgumentParser(
        description=(
            "Compare acu_sed profiling logs for ONNX (CPU) vs RKNN (NPU).\n\n"
            "Parses lines like:\n"
            "- ONNX:  profile avg_ms total=... wave=... logmel=... onnx=...\n"
            "- RKNN:  [RKNN profile] call=... logmel_ms=... infer_ms=... total_ms=..., npu_us=..."
        )
    )
    p.add_argument("--onnx-log", type=Path, required=True, help="Path to captured ONNX profiling output")
    p.add_argument("--rknn-log", type=Path, required=True, help="Path to captured RKNN profiling output")
    args = p.parse_args()

    onnx = parse_onnx_profile(args.onnx_log)
    rknn = parse_rknn_profile(args.rknn_log)

    print("ONNX (CPU) profile stats (ms):")
    for key, label in (
        ("total_ms", "total"),
        ("wave_ms", "wave"),
        ("logmel_ms", "logmel"),
        ("onnx_ms", "onnx"),
    ):
        print("-", _fmt_stats(label, _stats(onnx.get(key, [])), "ms"))

    print("\nRKNN (NPU) profile stats:")
    print("(ms are wall time in Python; npu_us is driver-reported run time in microseconds)")
    for key, label, unit in (
        ("total_ms", "total", "ms"),
        ("logmel_ms", "logmel", "ms"),
        ("infer_ms", "infer", "ms"),
        ("npu_us", "npu", "us"),
    ):
        print("-", _fmt_stats(label, _stats(rknn.get(key, [])), unit))

    # Speedup comparisons (mean-based)
    onnx_total = _stats(onnx.get("total_ms", [])).mean
    onnx_onnx = _stats(onnx.get("onnx_ms", [])).mean
    rknn_total = _stats(rknn.get("total_ms", [])).mean
    rknn_infer = _stats(rknn.get("infer_ms", [])).mean

    print("\nSpeedup (mean):")
    if onnx_total == onnx_total and rknn_total == rknn_total:
        print(f"- end-to-end total: {onnx_total:.2f}ms / {rknn_total:.2f}ms = {_ratio(onnx_total, rknn_total):.2f}x")
    else:
        print("- end-to-end total: (insufficient data)")

    if onnx_onnx == onnx_onnx and rknn_infer == rknn_infer:
        print(f"- model compute (CPU onnx vs RKNN call): {onnx_onnx:.2f}ms / {rknn_infer:.2f}ms = {_ratio(onnx_onnx, rknn_infer):.2f}x")
    else:
        print("- model compute: (insufficient data)")

    return 0


if __name__ == "__main__":
    raise SystemExit(main())
