"""Golden fixture generator — ASR ONNX end-to-end parity (008, OnnxNemoAsrModel).

Python 원본(acu_sed.asr_model.OnnxNemoAsrModel / _compute_mel_features / _softmax)을
**import/호출만** 하여(원본 불변) 결정적 합성 웨이브폼에 대한 ONNX 추론 결과(logits/probs/
top-K/top1 라벨·텍스트)를 Go parity 테스트가 대조할 골든으로 덤프한다.

- ONNX 세션은 실제 모델(models/iitp_model.onnx, gitignore 아티팩트)로 연다. 모델/라벨 파일명 +
  sha256을 config.json에 기록해 재현자가 동일 파일을 쓰게 한다(GD-011/021). 모델은 리포에 없다.
- 라벨은 sidecar(iitp_model.labels.json, 소형 텍스트라 추적 유지)에서 로드.
- top-K는 numpy argsort(-probs)[:k]. Go는 확률 desc·동점 index asc(안정)로 대조(GD-061).
- feats([1,64,T])는 mel 골든(007)이 이미 검증 → 여기선 logits/probs/top1 라벨의 end-to-end 대조에 집중.

실행(conda py310, onnxruntime + numpy 필요):
    conda activate py310 && python3 tools/golden/gen_asr_onnx_golden.py
"""

from __future__ import annotations

import base64
import hashlib
import json
import sys
from pathlib import Path

import numpy as np

_REPO_ROOT = Path(__file__).resolve().parents[2]
_PY_SRC = _REPO_ROOT / "Python" / "src"
if str(_PY_SRC) not in sys.path:
    sys.path.insert(0, str(_PY_SRC))

from acu_sed.asr_model import (  # noqa: E402
    OnnxNemoAsrConfig,
    OnnxNemoAsrModel,
    _compute_mel_features,
    _softmax,
)

MODELS = _PY_SRC / "models"
MODEL_FILE = "iitp_model.onnx"
LABELS_FILE = "iitp_model.labels.json"
SAMPLE_RATE = 16000
TOP_K = 3

OUT_ROOT = _REPO_ROOT / "go_port" / "testdata" / "asr_onnx"


def _b64(arr: np.ndarray) -> str:
    return base64.b64encode(np.asarray(arr, dtype="<f4").tobytes()).decode("ascii")


def _sha256(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def _synth(name: str, n: int) -> np.ndarray:
    """결정적 합성 mono 웨이브폼(16k, float32). KWS 의미와 무관 — 수치 parity 대조용."""
    t = np.arange(n, dtype=np.float64) / SAMPLE_RATE
    if name == "sine_440":
        wav = 0.3 * np.sin(2 * np.pi * 440.0 * t)
    elif name == "multi_tone":
        wav = 0.2 * np.sin(2 * np.pi * 300.0 * t) + 0.1 * np.sin(2 * np.pi * 1200.0 * t)
    elif name == "white_noise":
        rng = np.random.default_rng(7)
        wav = 0.2 * rng.standard_normal(n)
    elif name == "speech_like":
        rng = np.random.default_rng(3)
        wav = 0.25 * np.sin(2 * np.pi * 500.0 * t) + 0.02 * rng.standard_normal(n)
    else:
        raise ValueError(name)
    return wav.astype(np.float32)


def scenarios():
    # (name, num_samples). ASR min_segment(0.5s=8000)보다 길게(0.75~1.5s).
    yield "sine_440", 16000
    yield "multi_tone", 20000
    yield "white_noise", 12000
    yield "speech_like", 24000


def main() -> None:
    model_path = MODELS / MODEL_FILE
    labels_path = MODELS / LABELS_FILE
    if not model_path.exists():
        raise SystemExit(f"model not found: {model_path} (gitignore 아티팩트 — 로컬에 두고 재실행)")

    cfg = OnnxNemoAsrConfig(
        model_path=model_path,
        labels_path=labels_path,
        expected_sample_rate_hz=SAMPLE_RATE,
        top_k=TOP_K,
        confidence_threshold=0.0,
    )
    model = OnnxNemoAsrModel(cfg)
    model._ensure_session()  # 원본 호출만(수정 없음): 세션+라벨 로드
    labels = model._labels
    session = model._session

    OUT_ROOT.mkdir(parents=True, exist_ok=True)
    manifest = []

    for name, n in scenarios():
        pcm = _synth(name, n)

        feats, feat_len = _compute_mel_features(pcm, sample_rate=SAMPLE_RATE)
        logits = session.run(
            None,
            {"processed_signal": feats, "processed_signal_length": feat_len},
        )[0]  # [1, C]
        probs = _softmax(logits)[0]
        C = int(probs.shape[0])
        T = int(feats.shape[-1])

        idx_sorted = [int(i) for i in np.argsort(-probs)[:TOP_K]]
        top1_idx = idx_sorted[0]
        top1_prob = float(probs[top1_idx])

        # 원본 transcribe로 텍스트/confidence도 함께 덤프(Go Transcribe 대조).
        res = model.transcribe(pcm, sample_rate_hz=SAMPLE_RATE)

        scn_dir = OUT_ROOT / name
        scn_dir.mkdir(parents=True, exist_ok=True)
        (scn_dir / "input.json").write_text(
            json.dumps({"num_samples": int(n), "pcm_b64": _b64(pcm)}), encoding="utf-8"
        )
        (scn_dir / "expected.json").write_text(
            json.dumps(
                {
                    "num_classes": C,
                    "num_frames": T,
                    "logits_b64": _b64(logits[0]),
                    "probs_b64": _b64(probs),
                    "topk_idx": idx_sorted,
                    "top1_idx": top1_idx,
                    "top1_label": labels[top1_idx] if top1_idx < len(labels) else f"class_{top1_idx}",
                    "top1_prob": top1_prob,
                    "text": res.text,
                    "confidence": float(res.confidence),
                    "language": res.language,
                    "duration_s": float(res.duration_s),
                },
                ensure_ascii=False,
            ),
            encoding="utf-8",
        )
        manifest.append({"scenario": name, "num_samples": int(n), "num_frames": T})
        print(f"  {name}: T={T} C={C} top1={top1_idx}({top1_prob:.4f}) '{res.text[:40]}...'")

    (OUT_ROOT / "manifest.json").write_text(
        json.dumps(manifest, ensure_ascii=False, indent=2), encoding="utf-8"
    )
    (OUT_ROOT / "config.json").write_text(
        json.dumps(
            {
                "model_file": MODEL_FILE,
                "model_sha256": _sha256(model_path),
                "labels_file": LABELS_FILE,
                "labels_sha256": _sha256(labels_path),
                "num_labels": len(labels),
                "sample_rate_hz": SAMPLE_RATE,
                "top_k": TOP_K,
                "confidence_threshold": 0.0,
            },
            ensure_ascii=False,
            indent=2,
        ),
        encoding="utf-8",
    )
    print(f"  wrote {len(manifest)} scenarios + config.json to {OUT_ROOT}")


if __name__ == "__main__":
    main()
