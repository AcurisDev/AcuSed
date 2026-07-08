"""Golden fixture generator — ASR mel feature exact parity (007).

Python 원본(acu_sed.asr_model._compute_mel_features)을 **import/호출만** 하여(원본 불변)
결정적 합성 웨이브폼의 log-mel feature를 torchaudio 경로로 계산해 Go parity 테스트가
대조할 골든을 만든다. 아울러 Go가 embed할 **상수 자산(hann window 320, slaney mel
filterbank 257×64)**을 동일 torchaudio 설정에서 추출한다.

- **기준 구현 = torchaudio**(GD-056): 원본은 torchaudio→librosa 폴백이지만 py310에 librosa가
  없어 프로덕션 경로는 항상 torchaudio다. 실제 모델이 먹는 입력도 torchaudio라 앵커로 확정.
- 자산/골든 모두 float32 LE 바이트를 base64(골든) / 원시 .bin(자산)으로 덤프.
- 입력은 ≤256 샘플이면 center reflect pad(256)가 torchaudio에서 실패하므로 시나리오는 >256만.

실행(conda py310, torch/torchaudio/numpy 필요):
    conda activate py310 && python3 tools/golden/gen_asr_mel_golden.py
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

import torch  # noqa: E402
import torchaudio  # noqa: E402

from acu_sed.asr_model import (  # noqa: E402
    _compute_mel_features,
    _HIGHFREQ,
    _HOP_LENGTH,
    _LOWFREQ,
    _MEL_NORM,
    _N_MELS,
    _next_pow2,
    _WIN_LENGTH,
)

ASSETS_DIR = _REPO_ROOT / "go_port" / "internal" / "asr" / "assets"
OUT_ROOT = _REPO_ROOT / "go_port" / "testdata" / "asr_mel"

N_FFT = _next_pow2(_WIN_LENGTH)  # 512
RFFT_BINS = N_FFT // 2 + 1       # 257
SAMPLE_RATE = 16000


def _b64(arr: np.ndarray) -> str:
    return base64.b64encode(np.asarray(arr, dtype="<f4").tobytes()).decode("ascii")


def _sha256(b: bytes) -> str:
    return hashlib.sha256(b).hexdigest()


def extract_assets() -> None:
    """torchaudio MelSpectrogram에서 hann window(320)·slaney filterbank(257×64) 추출.

    _compute_mel_features와 **동일한 파라미터**로 MelSpectrogram을 만들고 내부 상수만 꺼낸다.
    """
    ASSETS_DIR.mkdir(parents=True, exist_ok=True)
    mel = torchaudio.transforms.MelSpectrogram(
        sample_rate=SAMPLE_RATE,
        win_length=_WIN_LENGTH,
        hop_length=_HOP_LENGTH,
        n_mels=_N_MELS,
        n_fft=N_FFT,
        f_min=_LOWFREQ,
        f_max=_HIGHFREQ,
        mel_scale="slaney",
        norm=_MEL_NORM,
        window_fn=torch.hann_window,
        wkwargs={"periodic": False},
    )
    window = mel.spectrogram.window.numpy().astype("<f4")          # [320]
    fb = mel.mel_scale.fb.numpy().astype("<f4")                    # [257, 64] (freq, mel)
    assert window.shape == (_WIN_LENGTH,), window.shape
    assert fb.shape == (RFFT_BINS, _N_MELS), fb.shape

    win_bytes = window.tobytes()
    fb_bytes = fb.tobytes()  # row-major [freq][mel]
    (ASSETS_DIR / "asr_hann_320.bin").write_bytes(win_bytes)
    (ASSETS_DIR / "asr_mel_fb_257x64.bin").write_bytes(fb_bytes)

    (ASSETS_DIR / "PROVENANCE.txt").write_text(
        "ASR mel 상수 자산 provenance (GD-057)\n"
        f"source: torchaudio.transforms.MelSpectrogram (torch {torch.__version__}, "
        f"torchaudio {torchaudio.__version__})\n"
        f"params: sr={SAMPLE_RATE} win_length={_WIN_LENGTH} hop={_HOP_LENGTH} "
        f"n_fft={N_FFT} n_mels={_N_MELS} f_min={_LOWFREQ} f_max=sr/2 "
        f'mel_scale=slaney norm={_MEL_NORM} window=hann(periodic=False)\n'
        f"asr_hann_320.bin: float32[{_WIN_LENGTH}] little-endian, "
        f"sha256 {_sha256(win_bytes)}\n"
        f"asr_mel_fb_257x64.bin: float32[{RFFT_BINS}*{_N_MELS}] row-major [freq][mel] "
        f"little-endian, sha256 {_sha256(fb_bytes)}\n"
        "생성: tools/golden/gen_asr_mel_golden.py (Python 원본 import/호출만).\n",
        encoding="utf-8",
    )
    print(f"  assets: hann_320 sha256={_sha256(win_bytes)[:12]}… "
          f"fb_257x64 sha256={_sha256(fb_bytes)[:12]}…")


def _synth(name: str, n: int) -> np.ndarray:
    t = np.arange(n, dtype=np.float64) / SAMPLE_RATE
    if name == "sine_440":
        wav = 0.3 * np.sin(2 * np.pi * 440.0 * t)
    elif name == "multi_tone":
        wav = 0.2 * np.sin(2 * np.pi * 300.0 * t) + 0.1 * np.sin(2 * np.pi * 1200.0 * t)
    elif name == "white_noise":
        rng = np.random.default_rng(7)
        wav = 0.2 * rng.standard_normal(n)
    elif name == "silence":
        # 실제 묵음은 bit-zero가 아니라 노이즈 플로어. bit-zero면 torch z-score가 float32 mean 반올림
        # 잡음(±0.03)만 내는 degenerate 케이스라, 현실적 저잡음(≈-80 dBFS)으로 둔다(GD-058 한계 회피).
        rng = np.random.default_rng(11)
        wav = 1e-4 * rng.standard_normal(n)
    elif name == "speech_like":
        rng = np.random.default_rng(3)
        wav = 0.25 * np.sin(2 * np.pi * 500.0 * t) + 0.02 * rng.standard_normal(n)
    elif name == "short_gt_win":
        wav = 0.3 * np.sin(2 * np.pi * 440.0 * t)
    else:
        raise ValueError(name)
    return wav.astype(np.float32)


def scenarios():
    # (name, num_samples). center reflect pad(256) 때문에 전부 >256.
    yield "sine_440", 8000
    yield "multi_tone", 6400
    yield "white_noise", 4800
    yield "silence", 4000
    yield "speech_like", 5600
    yield "short_gt_win", 320


def main() -> None:
    extract_assets()

    OUT_ROOT.mkdir(parents=True, exist_ok=True)
    manifest = []
    for name, n in scenarios():
        out_dir = OUT_ROOT / name
        out_dir.mkdir(parents=True, exist_ok=True)

        wav = _synth(name, n)
        feats, feat_len = _compute_mel_features(wav, sample_rate=SAMPLE_RATE)  # torchaudio 경로
        feats = np.asarray(feats, dtype=np.float32)  # [1, 64, T]
        assert feats.shape[0] == 1 and feats.shape[1] == _N_MELS, feats.shape
        T = int(feats.shape[2])
        assert int(feat_len[0]) == T

        (out_dir / "config.json").write_text(
            json.dumps({"sample_rate_hz": SAMPLE_RATE, "n_mels": _N_MELS}, indent=2),
            encoding="utf-8",
        )
        (out_dir / "input.json").write_text(
            json.dumps({"num_samples": int(n), "pcm_b64": _b64(wav)}),
            encoding="utf-8",
        )
        # feats는 [1,64,T] → row-major flat([mel*T + t]) 로 덤프(1 배치 제거).
        (out_dir / "expected.json").write_text(
            json.dumps({"n_mels": _N_MELS, "num_frames": T, "feats_b64": _b64(feats.reshape(-1))}),
            encoding="utf-8",
        )
        manifest.append({"scenario": name, "num_samples": int(n), "num_frames": T})
        print(f"  [{name}] n={n} → feats[1,{_N_MELS},{T}] "
              f"min={feats.min():.4f} max={feats.max():.4f}")

    (OUT_ROOT / "manifest.json").write_text(json.dumps(manifest, indent=2), encoding="utf-8")
    print(f"asr_mel golden generated: {len(manifest)} scenario(s)")


if __name__ == "__main__":
    main()
