#!/usr/bin/env python3
"""speech_fsm 파라미터 2차원 그리드 탐색 (016).

**왜 별도 스크립트인가**: `acu-sed-eval sweep`은 detect 카테고리 파라미터
(`onset_threshold`/`active_threshold`/`severity_weight`) **전용**이고 1차원이다.
이번에 풀 결함(`speech_weak_cut`: detect는 발화로 잡는데 Speech FSM은 못 자름)은
**두 파라미터를 함께** 움직여야 풀린다:

    0002의 EMA 궤적(α=0.25): 0.40 → 0.30 → 0.225 → 0.169
      candidate_hold_steps만 2→1  → step1의 0.30 < enter 0.35 라 실패
      enter_threshold만 0.35→0.30 → hold 2를 채우는 step2의 0.225 < 0.30 이라 실패

speech 파라미터는 4개뿐이고 자주 건드리는 곳이 아니라, sweep 도구를 2차원으로 키우는 대신
이 스크립트로 탐색하고 **결과표를 history에 남긴다**(GD-072).

판정은 PASS/FAIL이 아니라 **클립별 세그먼트 수 원값**을 본다 — 기준선은 수정 *전* 동작에
고정돼 있어 PASS/FAIL로는 개선을 읽을 수 없다.

사용법:
    ORT_DYLIB_PATH=<libonnxruntime.dylib> python3 tools/eval/sweep_speech.py \
        [--manifest testdata/eval/speech_clips.yaml] [--jobs 1]
"""

from __future__ import annotations

import argparse
import itertools
import json
import os
import re
import subprocess
import sys
import tempfile
from pathlib import Path

REPO = Path(__file__).resolve().parents[2]
GO_PORT = REPO  # 2026-11-27: go.mod가 저장소 루트로 이동(GD-094)
ENGINE_RULES = GO_PORT / "configs" / "engine"  # 4개 파일(GD-097) — 이어 붙여 한 파일 형식으로 쓴다
MODEL = REPO / "Python" / "src" / "models" / "model_fixed_b1_15360.onnx"
CLASS_MAP = REPO / "Python" / "src" / "models" / "yamnet_class_map.csv"

# 그리드. exit_threshold는 0.20 고정(enter > exit 제약, 로더가 검증).
GRID = {
    "ema_alpha": [0.25, 0.35, 0.45],
    "enter_threshold": [0.25, 0.30, 0.35],
    "candidate_hold_steps": [1, 2],
}


def patch_speech_fsm(text: str, overrides: dict) -> str:
    """`speech_fsm:` 블록 안의 지정 키만 값 치환한다(주석·나머지 보존)."""
    lines = text.split("\n")
    start = next((i for i, l in enumerate(lines) if l.startswith("speech_fsm:")), None)
    if start is None:
        raise SystemExit("speech_fsm: 섹션을 찾지 못했다")
    # 블록 끝 = 다음 최상위 키(들여쓰기 0, 주석/빈 줄 아님)
    end = len(lines)
    for i in range(start + 1, len(lines)):
        l = lines[i]
        if l and not l[0].isspace() and not l.startswith("#"):
            end = i
            break
    seen = set()
    for i in range(start + 1, end):
        m = re.match(r"^(\s*)([a-z_]+):(\s*)([^#]*)(#.*)?$", lines[i])
        if not m:
            continue
        indent, key, _, _, comment = m.groups()
        if key in overrides:
            seen.add(key)
            lines[i] = f"{indent}{key}: {overrides[key]}" + (f"   {comment}" if comment else "")
    missing = set(overrides) - seen
    if missing:
        raise SystemExit(f"speech_fsm에서 키를 못 찾았다: {sorted(missing)}")
    return "\n".join(lines)


def run_eval(cfg_path: Path, manifest: Path) -> dict[str, int]:
    """evaluate를 돌려 클립별 세그먼트 수를 반환한다."""
    with tempfile.NamedTemporaryFile(suffix=".json", delete=False) as tf:
        out_json = Path(tf.name)
    cmd = [
        "go", "run", "-tags", "onnx", "./cmd/acu-sed-eval", "evaluate",
        "--manifest", str(manifest),
        "--config", str(cfg_path),
        "--model", str(MODEL),
        "--class-map", str(CLASS_MAP),
        "--json", str(out_json),
    ]
    env = dict(os.environ, CGO_ENABLED="1")
    proc = subprocess.run(cmd, cwd=GO_PORT, env=env, capture_output=True, text=True)
    # evaluate는 FAIL이 있으면 exit 1이다 — 기준선이 수정 전에 고정돼 있으므로 정상이다.
    if not out_json.exists() or out_json.stat().st_size == 0:
        sys.stderr.write(proc.stdout + proc.stderr)
        raise SystemExit("evaluate가 JSON을 내지 못했다")
    data = json.loads(out_json.read_text())
    out_json.unlink(missing_ok=True)
    return {Path(c["observed"]["Wav"]).name: c["observed"]["SegmentCmds"] for c in data}


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--manifest", type=Path, default=Path("testdata/eval/speech_clips.yaml"))
    args = ap.parse_args()

    if not MODEL.exists():
        print(f"모델 없음: {MODEL}", file=sys.stderr)
        return 1
    base = "\n".join((ENGINE_RULES / f).read_text() for f in ("detect.yaml", "speech.yaml", "asr.yaml", "composite.yaml"))

    keys = list(GRID)
    combos = list(itertools.product(*(GRID[k] for k in keys)))
    print(f"조합 {len(combos)}개 × 매니페스트 {args.manifest.name}\n")

    rows = []
    clip_names: list[str] = []
    with tempfile.TemporaryDirectory() as td:
        for n, values in enumerate(combos, 1):
            ov = dict(zip(keys, values))
            cfg = Path(td) / f"cfg_{n}.yaml"
            cfg.write_text(patch_speech_fsm(base, ov))
            segs = run_eval(cfg, args.manifest)
            if not clip_names:
                clip_names = sorted(segs)
            rows.append((ov, segs))
            desc = " ".join(f"{k}={v}" for k, v in ov.items())
            print(f"[{n:2d}/{len(combos)}] {desc:58s} " +
                  " ".join(f"{Path(c).stem.replace('speech_',''):9s}={segs.get(c,0)}" for c in clip_names))

    print("\n" + "=" * 100)
    hdr = f"{'ema':>5} {'enter':>6} {'hold':>5} | " + " ".join(f"{Path(c).stem.replace('speech_',''):>10}" for c in clip_names)
    print(hdr)
    print("-" * len(hdr))
    for ov, segs in rows:
        print(f"{ov['ema_alpha']:>5} {ov['enter_threshold']:>6} {ov['candidate_hold_steps']:>5} | " +
              " ".join(f"{segs.get(c, 0):>10}" for c in clip_names))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
