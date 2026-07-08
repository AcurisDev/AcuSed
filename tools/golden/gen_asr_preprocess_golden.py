"""Golden fixture generator — ASR 전처리 exact parity (006).

Python 원본(acu_sed.asr_preprocess.preprocess_for_asr)을 **import만** 하여(원본 불변)
결정적 합성 PCM 시나리오를 돌리고, 프레임별 (입력·config·출력)을 Go parity 테스트가
대조할 골든으로 덤프한다.

- 전처리에는 FFT가 없다(RMS·dBFS·슬라이싱). parity 리스크는 낮지만 numpy 순서·float64·
  정수 절단·경계 인덱스를 그대로 맞춰 **샘플 ±1e-6, 트리밍 길이/인덱스 정확일치**를 목표한다(GD-009).
- PCM은 float32 LE 바이트를 base64로 덤프(비트 정확 재현). 트리밍/게이팅 출력은 입력의
  슬라이스·복사·0/나눗셈이라 사실상 exact.

실행(conda py310, numpy 필요):
    conda activate py310 && python3 tools/golden/gen_asr_preprocess_golden.py
"""

from __future__ import annotations

import base64
import dataclasses
import json
import sys
from pathlib import Path

import numpy as np

_REPO_ROOT = Path(__file__).resolve().parents[2]
_PY_SRC = _REPO_ROOT / "Python" / "src"
if str(_PY_SRC) not in sys.path:
    sys.path.insert(0, str(_PY_SRC))

from acu_sed.asr_config import AsrPreprocessConfig  # noqa: E402
from acu_sed.asr_preprocess import preprocess_for_asr  # noqa: E402

OUT_ROOT = _REPO_ROOT / "go_port" / "testdata" / "asr_preprocess"


def _b64(pcm: np.ndarray) -> str:
    """float32 mono PCM → base64(float32 LE bytes)."""
    return base64.b64encode(np.asarray(pcm, dtype="<f4").tobytes()).decode("ascii")


def _sil(rng: np.random.Generator, n: int, amp: float = 1e-4) -> np.ndarray:
    """묵음: 저잡음(RMS ~amp → 매우 낮은 dBFS)."""
    return (amp * rng.standard_normal(n)).astype(np.float32)


def _speech(rng: np.random.Generator, n: int, sr: int, freq: float = 300.0, amp: float = 0.3) -> np.ndarray:
    """음성 유사: 톤 + 소량 잡음(RMS ~0.21 → 약 -13.5 dBFS, 임계 위)."""
    t = np.arange(n, dtype=np.float32) / float(sr)
    return (amp * np.sin(2 * np.pi * freq * t) + 0.02 * rng.standard_normal(n)).astype(np.float32)


def _cfg(**over) -> AsrPreprocessConfig:
    return dataclasses.replace(AsrPreprocessConfig(), **over)


def scenarios():
    """(name, sample_rate_hz, config, input_pcm) 목록.

    잡음/음성 레벨을 임계값에서 크게 떨어뜨려(-13 vs -80 dBFS, 임계 -30/-45) 경계 flip이
    나지 않게 한다 — 판정은 boolean, 출력 샘플은 슬라이스/0/나눗셈이라 exact.
    """
    sr = 16000

    # ① 기본: trim만(default config). 중앙 speech + 양끝 묵음.
    #    margin(0.3*16000=4800)보다 큰 묵음(8000)이라 실제 길이 축소·index 절단을 exercise.
    rng = np.random.default_rng(1)
    pcm = np.concatenate([_sil(rng, 8000), _speech(rng, 6000, sr), _sil(rng, 8000)])
    yield "basic_trim", sr, _cfg(), pcm.astype(np.float32)

    # ② 전부 묵음: trim → 원본 그대로 반환(ASR 모델이 판단).
    rng = np.random.default_rng(2)
    pcm = _sil(rng, 3000)
    yield "all_silence", sr, _cfg(), pcm.astype(np.float32)

    # ③ sub-frame-length 입력(num_frames=0 경로). speech이지만 n<512.
    rng = np.random.default_rng(3)
    pcm = _speech(rng, 300, sr)
    yield "sub_frame", sr, _cfg(), pcm.astype(np.float32)

    # ④ noise_gate on(trim/normalize off): 프레임 zeroing + 꼬리 프레임 zeroing.
    #    speech,sil,speech,sil + 묵음 꼬리(100). num_frames=4, tail=100.
    rng = np.random.default_rng(4)
    pcm = np.concatenate([
        _speech(rng, 512, sr), _sil(rng, 512),
        _speech(rng, 512, sr), _sil(rng, 512),
        _sil(rng, 100),
    ])
    yield "noise_gate", sr, _cfg(noise_gate_enabled=True, trim_silence=False), pcm.astype(np.float32)

    # ⑤ normalize_peak on(trim/gate off): peak(~0.3) → 1.0.
    rng = np.random.default_rng(5)
    pcm = _speech(rng, 500, sr, amp=0.3)
    yield "normalize_peak", sr, _cfg(normalize_peak=True, trim_silence=False), pcm.astype(np.float32)

    # ⑥ 3단계 모두 on(default 임계/margin/frame_length): gate→trim→normalize 조합.
    rng = np.random.default_rng(6)
    pcm = np.concatenate([_sil(rng, 8000), _speech(rng, 6000, sr), _sil(rng, 8000)])
    yield "all_on", sr, _cfg(noise_gate_enabled=True, trim_silence=True, normalize_peak=True), pcm.astype(np.float32)

    # ⑦ 꼬리 프레임 경계(n이 frame_length 배수 아님) + trim 에너지 꼬리 샘플 버림.
    #    sil(1000)+speech(3000)+sil(600)=4600. 4600/512 → num_frames=8, tail=504.
    rng = np.random.default_rng(7)
    pcm = np.concatenate([_sil(rng, 1000), _speech(rng, 3000, sr), _sil(rng, 600)])
    yield "tail_boundary", sr, _cfg(), pcm.astype(np.float32)


def main() -> None:
    OUT_ROOT.mkdir(parents=True, exist_ok=True)
    manifest = []
    for name, sr, cfg, pcm in scenarios():
        out_dir = OUT_ROOT / name
        out_dir.mkdir(parents=True, exist_ok=True)

        out = preprocess_for_asr(pcm, sample_rate_hz=sr, config=cfg)
        out = np.asarray(out, dtype=np.float32)

        (out_dir / "config.json").write_text(
            json.dumps(
                {
                    "sample_rate_hz": sr,
                    "normalize_peak": cfg.normalize_peak,
                    "noise_gate_enabled": cfg.noise_gate_enabled,
                    "noise_gate_threshold_db": cfg.noise_gate_threshold_db,
                    "trim_silence": cfg.trim_silence,
                    "trim_threshold_db": cfg.trim_threshold_db,
                    "trim_margin_s": cfg.trim_margin_s,
                    "trim_frame_length": cfg.trim_frame_length,
                },
                indent=2,
            ),
            encoding="utf-8",
        )
        (out_dir / "input.json").write_text(
            json.dumps({"num_samples": int(len(pcm)), "pcm_b64": _b64(pcm)}),
            encoding="utf-8",
        )
        (out_dir / "expected.json").write_text(
            json.dumps({"num_samples": int(len(out)), "pcm_b64": _b64(out)}),
            encoding="utf-8",
        )

        manifest.append({"scenario": name, "in_samples": int(len(pcm)), "out_samples": int(len(out))})
        print(f"  [{name}] in={len(pcm)} → out={len(out)} samples ({out_dir.relative_to(_REPO_ROOT)})")

    (OUT_ROOT / "manifest.json").write_text(json.dumps(manifest, indent=2), encoding="utf-8")
    print(f"asr_preprocess golden generated: {len(manifest)} scenario(s)")


if __name__ == "__main__":
    main()
