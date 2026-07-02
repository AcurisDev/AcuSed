"""log-mel 골든 생성(import-only, 원본 불변).

결정적 합성 16k mono 윈도우 → Python 프론트엔드 log-mel(fft/matmul) + CNN-only 모델 class_scores 참조.
Go 대조용. 상수는 model.onnx initializer(= 커밋 자산 npz와 bit-identical 확인됨) 사용.

출력: go_port/testdata/logmel/<scenario>/
  config.json      : 파라미터 + 모델 파일명/sha256(GD-021)
  input.jsonl      : {frame, pcm[]}  (mono float32 윈도우)
  expected_fft.jsonl / expected_matmul.jsonl : {frame, log_mel[96*64]}  (row-major)
  expected_scores_fft.jsonl : {frame, class_scores{521}}  (Python fft log-mel → CNN)

실행: conda activate py310 && python3 tools/logmel/gen_logmel_golden.py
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

from acu_sed.logmel_frontend import yamnet_log_mel_from_waveform  # noqa: E402

MODELS = _PY_SRC / "models"
WAVE_MODEL = MODELS / "model.onnx"           # 상수 로딩용(waveform)
CNN_MODEL = MODELS / "model_logmel_in_96x64.onnx"  # log-mel 입력 CNN
OUT_ROOT = _REPO / "go_port" / "testdata" / "logmel"


def _sha256(p: Path) -> str:
    h = hashlib.sha256()
    h.update(p.read_bytes())
    return h.hexdigest()


def _synth(seed: int, n: int) -> np.ndarray:
    rng = np.random.default_rng(seed)
    t = np.arange(n, dtype=np.float32) / 16000.0
    tone = 0.3 * np.sin(2 * np.pi * 440.0 * t) + 0.15 * np.sin(2 * np.pi * 1200.0 * t)
    noise = 0.05 * rng.standard_normal(n).astype(np.float32)
    return (tone + noise).astype(np.float32)


def scenarios():
    yield "exact_15600", 3, 15600
    yield "pad_8000", 5, 8000


def main() -> None:
    import onnxruntime as ort

    cnn = ort.InferenceSession(str(CNN_MODEL), providers=["CPUExecutionProvider"])
    cnn_in = cnn.get_inputs()[0].name
    cnn_out = cnn.get_outputs()[0].name

    OUT_ROOT.mkdir(parents=True, exist_ok=True)
    manifest = []
    for name, seed, n in scenarios():
        out_dir = OUT_ROOT / name
        out_dir.mkdir(parents=True, exist_ok=True)
        wav = _synth(seed, n)

        lm_fft = yamnet_log_mel_from_waveform(wav.reshape(-1, 1), model_path=WAVE_MODEL, backend="fft")
        lm_mm = yamnet_log_mel_from_waveform(wav.reshape(-1, 1), model_path=WAVE_MODEL, backend="matmul")
        assert lm_fft.shape == (96, 64) and lm_mm.shape == (96, 64)

        scores = cnn.run([cnn_out], {cnn_in: lm_fft.astype(np.float32)})[0].reshape(-1)  # (521,)

        (out_dir / "config.json").write_text(json.dumps({
            "wave_model": WAVE_MODEL.name, "wave_model_sha256": _sha256(WAVE_MODEL),
            "cnn_model": CNN_MODEL.name, "cnn_model_sha256": _sha256(CNN_MODEL),
            "sample_rate": 16000, "patch_samples": 15600, "input_samples": n,
        }, indent=2), encoding="utf-8")
        with (out_dir / "input.jsonl").open("w") as f:
            f.write(json.dumps({"frame": 0, "pcm": [float(x) for x in wav]}) + "\n")
        with (out_dir / "expected_fft.jsonl").open("w") as f:
            f.write(json.dumps({"frame": 0, "log_mel": [float(x) for x in lm_fft.reshape(-1)]}) + "\n")
        with (out_dir / "expected_matmul.jsonl").open("w") as f:
            f.write(json.dumps({"frame": 0, "log_mel": [float(x) for x in lm_mm.reshape(-1)]}) + "\n")
        with (out_dir / "expected_scores_fft.jsonl").open("w") as f:
            f.write(json.dumps({"frame": 0, "class_scores": [float(x) for x in scores]}) + "\n")

        # fft vs matmul 참조 간 차이(정보성).
        d = float(np.max(np.abs(lm_fft - lm_mm)))
        manifest.append({"scenario": name, "input_samples": n, "fft_vs_matmul_maxabs": d,
                         "dir": str(out_dir.relative_to(_REPO))})
        print(f"  [{name}] n={n} fft_vs_matmul_maxabs={d:.3e}")

    (OUT_ROOT / "manifest.json").write_text(json.dumps(manifest, indent=2), encoding="utf-8")
    print(f"logmel golden: {len(manifest)} scenario(s) → {OUT_ROOT.relative_to(_REPO)}")


if __name__ == "__main__":
    main()
