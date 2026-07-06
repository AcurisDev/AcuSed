"""CNN-only(log-mel 입력) ONNX 골든 생성(import-only, 원본 불변).

정본: OnnxYamnetLogMelSedModel(model_logmel_in_96x64.onnx = **fp32**, backend=fft).
Go sed.Run과 동일하게 연속 윈도우(window 0.96s / hop 0.48s)를 스트리머로 통과 →
프레임별 {waveform window → expected class_scores} 덤프. Go(logmel→CNN)와 ±1e-4 대조.

출력: go_port/testdata/sed_logmel/<scenario>/{config.json,input.jsonl,expected.jsonl}+manifest.
모델(fp32)/상수는 gitignore 로컬 아티팩트 — 파일명+sha256 기록(GD-021).

실행: conda activate py310 && python3 tools/logmel/gen_logmel_onnx_golden.py
"""

from __future__ import annotations

import hashlib
import json
import sys
from pathlib import Path

import numpy as np

_REPO = Path(__file__).resolve().parents[2]
_PY_SRC = _REPO / "Python" / "src"
if str(_PY_SRC) not in sys.path:
    sys.path.insert(0, str(_PY_SRC))

from acu_sed.sed_model_onnx import OnnxYamnetLogMelConfig, OnnxYamnetLogMelSedModel  # noqa: E402

MODELS = _PY_SRC / "models"
CNN_MODEL = MODELS / "model_logmel_in_96x64.onnx"       # fp32 CNN-only
FRONTEND_MODEL = MODELS / "model.onnx"                  # log-mel 상수 로딩용(waveform)
CLASS_MAP = MODELS / "yamnet_class_map.csv"
SR = 16000
WINDOW = 15360  # 0.96s
HOP = 7680      # 0.48s
OUT_ROOT = _REPO / "go_port" / "testdata" / "sed_logmel"


def _sha256(p: Path) -> str:
    h = hashlib.sha256()
    h.update(p.read_bytes())
    return h.hexdigest()


def _synth_stream(seed: int, n_windows: int) -> np.ndarray:
    total = WINDOW + HOP * (n_windows - 1)
    rng = np.random.default_rng(seed)
    t = np.arange(total, dtype=np.float32) / SR
    # 시간에 따라 진폭이 변하는 톤 + 노이즈(윈도우마다 스코어가 달라지게).
    env = 0.2 + 0.2 * np.sin(2 * np.pi * 0.3 * t)
    sig = env * np.sin(2 * np.pi * 440.0 * t) + 0.1 * env * np.sin(2 * np.pi * 1500.0 * t)
    sig = sig + 0.03 * rng.standard_normal(total)
    return sig.astype(np.float32)


def main() -> None:
    if not CNN_MODEL.exists():
        raise SystemExit(f"CNN model not found: {CNN_MODEL}")

    model = OnnxYamnetLogMelSedModel(OnnxYamnetLogMelConfig(
        model_path=CNN_MODEL,
        frontend_model_path=FRONTEND_MODEL,
        class_map_path=CLASS_MAP,
        streaming_hop_seconds=HOP / SR,
    ))

    OUT_ROOT.mkdir(parents=True, exist_ok=True)
    manifest = []
    for name, seed, n_windows in [("stream_4", 1, 4)]:
        out_dir = OUT_ROOT / name
        out_dir.mkdir(parents=True, exist_ok=True)
        sig = _synth_stream(seed, n_windows)

        (out_dir / "config.json").write_text(json.dumps({
            "cnn_model": CNN_MODEL.name, "cnn_model_sha256": _sha256(CNN_MODEL),
            "class_map": CLASS_MAP.name,
            "sample_rate": SR, "window": WINDOW, "hop": HOP,
        }, indent=2), encoding="utf-8")

        with (out_dir / "input.jsonl").open("w") as fin, \
             (out_dir / "expected.jsonl").open("w") as fout:
            for k in range(n_windows):
                start = k * HOP
                win = sig[start:start + WINDOW]
                scores = model.predict(win.reshape(-1, 1), sample_rate_hz=SR)  # {label: score}
                # 순서 안정: 라벨 정렬로 저장(비교는 라벨 dict).
                fin.write(json.dumps({"frame": k, "pcm": [float(x) for x in win]}) + "\n")
                fout.write(json.dumps({"frame": k, "class_scores": {k2: float(v) for k2, v in scores.items()}}) + "\n")

        manifest.append({"scenario": name, "frames": n_windows, "dir": str(out_dir.relative_to(_REPO))})
        print(f"  [{name}] {n_windows} windows → {out_dir.relative_to(_REPO)}")

    (OUT_ROOT / "manifest.json").write_text(json.dumps(manifest, indent=2), encoding="utf-8")
    print(f"sed_logmel golden: {len(manifest)} scenario(s) (CNN {CNN_MODEL.name})")


if __name__ == "__main__":
    main()
