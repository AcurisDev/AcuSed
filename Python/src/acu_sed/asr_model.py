"""ASR (음성인식) 모델 인터페이스 및 구현체."""

from __future__ import annotations

import json
import math
from dataclasses import dataclass, field
from pathlib import Path
from typing import List, Optional, Protocol, Sequence, Tuple

import numpy as np


@dataclass(frozen=True)
class AsrResult:
    """ASR 추론 결과.

    Attributes:
        text: 인식된 텍스트.
        language: 감지된 언어 코드 (e.g., ``"ko"``, ``"en"``).
        confidence: 평균 신뢰도 (0.0 ~ 1.0). 모델이 제공하지 않으면 -1.0.
        duration_s: 처리된 오디오 길이 (초).
    """

    text: str
    language: str = ""
    confidence: float = -1.0
    duration_s: float = 0.0


class AsrModel(Protocol):
    """ASR 모델 인터페이스.

    Input:
    - pcm: float32 array shaped ``(frames,)`` or ``(frames, channels)``
    - sample_rate_hz: sampling rate of pcm (보통 16000)

    Output:
    - :class:`AsrResult` with transcribed text.
    """

    def transcribe(self, pcm: np.ndarray, *, sample_rate_hz: int) -> AsrResult:
        ...


# ---------------------------------------------------------------------------
# Dummy model (for smoke tests)
# ---------------------------------------------------------------------------


@dataclass(frozen=True)
class DummyAsrModel:
    """결정적 더미 ASR 모델 -- 입력 길이를 텍스트로 반환.

    스모크 테스트에서 파이프라인 검증용.
    """

    language: str = "dummy"

    def transcribe(self, pcm: np.ndarray, *, sample_rate_hz: int) -> AsrResult:
        mono = pcm[:, 0] if pcm.ndim == 2 else pcm
        duration = len(mono) / max(sample_rate_hz, 1)
        return AsrResult(
            text=f"[dummy] {len(mono)} samples ({duration:.2f}s)",
            language=self.language,
            confidence=1.0,
            duration_s=duration,
        )


# ---------------------------------------------------------------------------
# NeMo ONNX model (skeleton -- 구체적 추론 로직은 사용자 샘플 코드 제공 후 구현)
# ---------------------------------------------------------------------------


# ---------------------------------------------------------------------------
# Mel-spectrogram feature extraction (NeMo-compatible)
# ---------------------------------------------------------------------------

_PREEMPH = 0.97
_WIN_LENGTH = 320   # 20ms @ 16kHz
_HOP_LENGTH = 160   # 10ms @ 16kHz
_N_MELS = 64
_LOWFREQ = 0.0
_HIGHFREQ: Optional[float] = None
_LOG_ZERO_GUARD = 2 ** -24
_MEL_NORM = "slaney"


def _next_pow2(n: int) -> int:
    return 1 if n <= 1 else 2 ** math.ceil(math.log2(n))


def _compute_mel_features(
    wav: np.ndarray,
    sample_rate: int = 16_000,
) -> Tuple[np.ndarray, np.ndarray]:
    """Log-mel spectrogram with per-frequency z-score normalization.

    Tries torchaudio first, falls back to librosa.
    Returns ``(feats[1, 64, T], feat_len[1])``.
    """
    n_fft = _next_pow2(_WIN_LENGTH)

    try:
        import torch
        import torchaudio  # type: ignore[import-untyped]

        t = torch.from_numpy(wav)
        if t.dim() == 1:
            t = t.unsqueeze(0)

        # pre-emphasis
        padded = torch.nn.functional.pad(t, (1, 0))
        t = t - _PREEMPH * padded[:, :-1]

        mel = torchaudio.transforms.MelSpectrogram(
            sample_rate=sample_rate,
            win_length=_WIN_LENGTH,
            hop_length=_HOP_LENGTH,
            n_mels=_N_MELS,
            n_fft=n_fft,
            f_min=_LOWFREQ,
            f_max=_HIGHFREQ,
            mel_scale="slaney",
            norm=_MEL_NORM,
            window_fn=torch.hann_window,
            wkwargs={"periodic": False},
        )(t)

        mel = (mel + _LOG_ZERO_GUARD).log()
        T = mel.shape[-1]
        mean = mel.sum(dim=-1, keepdim=True) / T
        std = (
            (mel - mean)
            .pow(2.0)
            .sum(dim=-1, keepdim=True)
            .clamp(min=_LOG_ZERO_GUARD)
            .div(max(T - 1, 1))
            .sqrt()
        )
        mel = (mel - mean) / (std + 1e-5)

        feats = mel.numpy().astype(np.float32)
        feat_len = np.array([feats.shape[-1]], dtype=np.int64)
        return feats, feat_len

    except Exception:
        import librosa  # type: ignore[import-untyped]

        y = wav.astype(np.float32, copy=False)
        y = np.append(y[0:1], y[1:] - _PREEMPH * y[:-1])

        S = librosa.feature.melspectrogram(
            y=y,
            sr=sample_rate,
            n_fft=n_fft,
            hop_length=_HOP_LENGTH,
            win_length=_WIN_LENGTH,
            n_mels=_N_MELS,
            fmin=_LOWFREQ,
            fmax=_HIGHFREQ,
            window="hann",
            center=True,
            power=2.0,
            htk=False,
            norm=_MEL_NORM,
        )
        S = np.log(S + _LOG_ZERO_GUARD)
        T = S.shape[-1]
        mean = S.mean(axis=1, keepdims=True)
        var = ((S - mean) ** 2).sum(axis=1, keepdims=True) / max(T - 1, 1)
        std = np.sqrt(np.maximum(var, _LOG_ZERO_GUARD))
        S = (S - mean) / (std + 1e-5)

        feats = S[np.newaxis, ...].astype(np.float32)
        feat_len = np.array([feats.shape[-1]], dtype=np.int64)
        return feats, feat_len


def _softmax(logits: np.ndarray) -> np.ndarray:
    x = logits.astype(np.float32, copy=False)
    x = x - x.max(axis=1, keepdims=True)
    np.exp(x, out=x)
    x /= x.sum(axis=1, keepdims=True)
    return x


# ---------------------------------------------------------------------------
# NeMo ONNX model (KWS classification)
# ---------------------------------------------------------------------------


@dataclass(frozen=True)
class OnnxNemoAsrConfig:
    """NeMo ONNX ASR 모델 설정.

    Attributes:
        model_path: ONNX 모델 파일 경로.
        labels_path: 라벨 JSON 파일 경로 (``{"labels": [...]}``) 형식.
            ``None``이면 모델 경로 옆의 sidecar 파일을 자동 탐색.
        expected_sample_rate_hz: 기대 샘플레이트.
        providers: ONNX Runtime execution providers.
        language: 모델 언어 코드.
        top_k: 상위 K개 결과 반환 (로깅용).
        confidence_threshold: 이 값 미만이면 ``"unknown"`` 반환.
    """

    model_path: Path = Path("models/iitp_model.onnx")
    labels_path: Optional[Path] = None
    expected_sample_rate_hz: int = 16_000
    providers: Sequence[str] = ("CPUExecutionProvider",)
    language: str = "ko"
    top_k: int = 3
    confidence_threshold: float = 0.0


class OnnxNemoAsrModel:
    """NeMo KWS ONNX 모델 래퍼.

    PCM 웨이브폼 → mel-spectrogram → ONNX 추론 → softmax → 라벨 분류.

    모델 입력:
        - ``processed_signal``: ``[1, 64, T]`` float32 log-mel features
        - ``processed_signal_length``: ``[1]`` int64 프레임 수

    모델 출력:
        - logits ``[1, num_classes]`` → softmax → top-K 선택
    """

    def __init__(self, config: OnnxNemoAsrConfig) -> None:
        self._config = config
        self._session: Optional[object] = None
        self._labels: Optional[List[str]] = None

    def _ensure_session(self) -> None:
        """Lazy-load ONNX session and labels."""
        if self._session is not None:
            return
        import onnxruntime as ort  # type: ignore[import-untyped]

        self._session = ort.InferenceSession(
            str(self._config.model_path),
            providers=list(self._config.providers),
        )
        self._labels = self._load_labels()

    def _load_labels(self) -> List[str]:
        """라벨 JSON 파일 로드."""
        labels_path = self._config.labels_path
        if labels_path is None:
            # sidecar: model_path 옆의 <stem>.labels.json
            labels_path = self._config.model_path.with_suffix("").with_suffix(
                ".labels.json"
            )
        if not labels_path.exists():
            raise FileNotFoundError(
                f"Labels file not found: {labels_path}. "
                f"Provide labels_path in OnnxNemoAsrConfig."
            )
        with open(labels_path, "r", encoding="utf-8") as f:
            data = json.load(f)
        return data["labels"]

    def transcribe(self, pcm: np.ndarray, *, sample_rate_hz: int) -> AsrResult:
        """PCM 웨이브폼 → 키워드 분류.

        Args:
            pcm: float32 PCM, shape ``(frames,)`` or ``(frames, channels)``.
            sample_rate_hz: 샘플레이트.

        Returns:
            :class:`AsrResult` — ``text`` 는 top-1 라벨,
            ``confidence`` 는 top-1 확률.
        """
        self._ensure_session()
        assert self._session is not None
        assert self._labels is not None

        # mono 변환
        mono = pcm[:, 0] if pcm.ndim == 2 else pcm
        mono = mono.astype(np.float32)
        duration_s = len(mono) / max(sample_rate_hz, 1)

        # mel-spectrogram 추출
        feats, feat_len = _compute_mel_features(mono, sample_rate=sample_rate_hz)

        # ONNX 추론
        inputs = {
            "processed_signal": feats,           # [1, 64, T]
            "processed_signal_length": feat_len,  # [1]
        }
        logits = self._session.run(None, inputs)[0]  # type: ignore[union-attr]  # [1, C]

        # softmax → top-K
        probs = _softmax(logits)[0]
        k = min(self._config.top_k, len(probs))
        idx_sorted = np.argsort(-probs)[:k]

        top1_idx = int(idx_sorted[0])
        top1_prob = float(probs[top1_idx])

        # 라벨 매핑
        if top1_prob < self._config.confidence_threshold:
            label = "unknown"
        elif top1_idx < len(self._labels):
            label = self._labels[top1_idx]
        else:
            label = f"class_{top1_idx}"

        # top-K 정보를 텍스트에 포함 (디버깅/로깅용)
        top_items = []
        for i in idx_sorted:
            i = int(i)
            name = self._labels[i] if i < len(self._labels) else f"class_{i}"
            top_items.append(f"{name}({probs[i]:.3f})")
        text = f"{label} | top{k}: {', '.join(top_items)}"

        return AsrResult(
            text=text,
            language=self._config.language,
            confidence=top1_prob,
            duration_s=duration_s,
        )
