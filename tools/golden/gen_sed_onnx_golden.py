"""Golden fixture generator — SED waveform-input ONNX parity (M6).

Python 원본(acu_sed.sed_model_onnx.OnnxYamnetSedModel)을 **import만** 하여(원본 불변)
결정적 합성 16k mono 웨이브폼을 추론하고, 프레임별 {input pcm, expected class_scores}를 덤프한다.

- waveform-input 모델(GD-011)만 사용한다(log-mel/RKNN 아님).
- 입력은 리샘플/실오디오 비결정성을 피하려고 seed 고정 합성 신호(16k mono).
- 모델/가중치는 리포에 없다(gitignore). 사용한 모델 파일명 + sha256을 config.json에 기록해 재현자가 동일 파일을 쓰게 한다.

실행(conda py310, onnxruntime 필요):
    conda activate py310 && python3 tools/golden/gen_sed_onnx_golden.py
"""

from __future__ import annotations

import hashlib
import json
import sys
from pathlib import Path

import numpy as np

_REPO_ROOT = Path(__file__).resolve().parents[2]
_PY_SRC = _REPO_ROOT / "Python" / "src"
if str(_PY_SRC) not in sys.path:
    sys.path.insert(0, str(_PY_SRC))

from acu_sed.sed_model_onnx import OnnxYamnetConfig, OnnxYamnetSedModel  # noqa: E402

MODELS = _PY_SRC / "models"
MODEL_FILE = "model_fixed_b1_15360.onnx"  # waveform 입력, (1,15360)
CLASS_MAP_FILE = "yamnet_class_map.csv"
EXPECTED_NUM_SAMPLES = 15360
FORCE_BATCH_DIM = True
AGGREGATION = "max"

OUT_ROOT = _REPO_ROOT / "go_port" / "testdata" / "sed_onnx"


def _sha256(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def _synth(seed: int, n: int) -> np.ndarray:
    """결정적 합성 mono 웨이브폼(16k, float32, 대략 [-1,1])."""
    rng = np.random.default_rng(seed)
    # 저잡음 + 몇 개 톤 → 클래스 점수가 0만은 아니게.
    t = np.arange(n, dtype=np.float32) / 16000.0
    tone = 0.2 * np.sin(2 * np.pi * 440.0 * t) + 0.1 * np.sin(2 * np.pi * 1000.0 * t)
    noise = 0.05 * rng.standard_normal(n).astype(np.float32)
    return (tone + noise).astype(np.float32)


def scenarios():
    # (name, seed, num_input_samples). 15360=정확, 8000=pad 경로.
    yield "exact_15360", 7, 15360
    yield "pad_8000", 11, 8000


def main() -> None:
    model_path = MODELS / MODEL_FILE
    class_map_path = MODELS / CLASS_MAP_FILE
    if not model_path.exists():
        raise SystemExit(f"model not found: {model_path} (gitignore 로컬 아티팩트)")

    cfg = OnnxYamnetConfig(
        model_path=model_path,
        class_map_path=class_map_path,
        expected_num_samples=EXPECTED_NUM_SAMPLES,
        force_batch_dim=FORCE_BATCH_DIM,
        aggregation=AGGREGATION,
    )
    model = OnnxYamnetSedModel(cfg)
    model_sha = _sha256(model_path)

    OUT_ROOT.mkdir(parents=True, exist_ok=True)
    manifest = []
    for name, seed, n in scenarios():
        out_dir = OUT_ROOT / name
        out_dir.mkdir(parents=True, exist_ok=True)

        (out_dir / "config.json").write_text(
            json.dumps(
                {
                    "model_file": MODEL_FILE,
                    "class_map_file": CLASS_MAP_FILE,
                    "model_sha256": model_sha,
                    "expected_sample_rate_hz": 16000,
                    "expected_num_samples": EXPECTED_NUM_SAMPLES,
                    "force_batch_dim": FORCE_BATCH_DIM,
                    "aggregation": AGGREGATION,
                },
                indent=2,
            ),
            encoding="utf-8",
        )

        wave = _synth(seed, n)  # mono float32
        scores = model.predict(wave.reshape(-1, 1), sample_rate_hz=16000)

        with (out_dir / "input.jsonl").open("w", encoding="utf-8") as fin:
            fin.write(json.dumps({"frame": 0, "sample_rate_hz": 16000, "pcm": [float(x) for x in wave]}) + "\n")
        with (out_dir / "expected.jsonl").open("w", encoding="utf-8") as fout:
            fout.write(json.dumps({"frame": 0, "class_scores": {k: float(v) for k, v in scores.items()}}) + "\n")

        manifest.append({"scenario": name, "frames": 1, "dir": str(out_dir.relative_to(_REPO_ROOT))})
        print(f"  [{name}] input={n} samples → {out_dir.relative_to(_REPO_ROOT)}")

    (OUT_ROOT / "manifest.json").write_text(json.dumps(manifest, indent=2), encoding="utf-8")
    print(f"sed_onnx golden generated: {len(manifest)} scenario(s) (model {MODEL_FILE} sha256={model_sha[:12]}…)")


if __name__ == "__main__":
    main()
