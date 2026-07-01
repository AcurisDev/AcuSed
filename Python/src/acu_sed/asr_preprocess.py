"""ASR 전처리 파이프라인 -- RingBuffer 원시 PCM → ASR 모델 입력용 전처리."""

from __future__ import annotations

import logging

import numpy as np

from .asr_config import AsrPreprocessConfig

log = logging.getLogger(__name__)


def _rms_energy_frames(
    pcm: np.ndarray,
    frame_length: int,
) -> np.ndarray:
    """PCM을 frame_length 단위로 잘라 각 프레임의 RMS 에너지를 반환.

    Returns:
        1-D float64 array, shape ``(num_frames,)``.
    """
    mono = pcm[:, 0] if pcm.ndim == 2 else pcm
    n = len(mono)
    num_frames = n // frame_length
    if num_frames == 0:
        return np.array([np.sqrt(np.mean(mono ** 2))], dtype=np.float64)
    trimmed = mono[: num_frames * frame_length].reshape(num_frames, frame_length)
    return np.sqrt(np.mean(trimmed ** 2, axis=1))


def _linear_to_dbfs(linear: np.ndarray) -> np.ndarray:
    """Linear amplitude → dBFS (0 dBFS = 1.0)."""
    return 20.0 * np.log10(np.maximum(linear, 1e-10))


def _normalize_peak(pcm: np.ndarray) -> np.ndarray:
    """Peak normalization to [-1.0, 1.0]."""
    peak = np.max(np.abs(pcm))
    if peak < 1e-10:
        return pcm
    return pcm / peak


def _noise_gate(
    pcm: np.ndarray,
    threshold_db: float,
    frame_length: int,
) -> np.ndarray:
    """에너지 기반 노이즈 게이팅 -- 임계값 이하 프레임을 0으로."""
    mono = pcm[:, 0] if pcm.ndim == 2 else pcm
    n = len(mono)
    num_frames = n // frame_length
    if num_frames == 0:
        rms = np.sqrt(np.mean(mono ** 2))
        if _linear_to_dbfs(np.array([rms]))[0] < threshold_db:
            return np.zeros_like(pcm)
        return pcm

    result = pcm.copy()
    mono_out = result[:, 0] if result.ndim == 2 else result

    for i in range(num_frames):
        start = i * frame_length
        end = start + frame_length
        frame = mono[start:end]
        rms = np.sqrt(np.mean(frame ** 2))
        if _linear_to_dbfs(np.array([rms]))[0] < threshold_db:
            mono_out[start:end] = 0.0

    # 남은 꼬리 프레임 처리
    tail_start = num_frames * frame_length
    if tail_start < n:
        tail = mono[tail_start:]
        rms = np.sqrt(np.mean(tail ** 2))
        if _linear_to_dbfs(np.array([rms]))[0] < threshold_db:
            mono_out[tail_start:] = 0.0

    if result.ndim == 2:
        result[:, 0] = mono_out
    return result


def _trim_silence(
    pcm: np.ndarray,
    sample_rate_hz: int,
    threshold_db: float,
    margin_s: float,
    frame_length: int,
) -> np.ndarray:
    """선행/후행 묵음 트리밍 -- 양쪽 margin_s 여유 포함."""
    mono = pcm[:, 0] if pcm.ndim == 2 else pcm
    energies = _rms_energy_frames(mono, frame_length)
    energies_db = _linear_to_dbfs(energies)

    above = np.where(energies_db >= threshold_db)[0]
    if len(above) == 0:
        # 전부 묵음 → 원본 반환 (ASR 모델이 판단하도록)
        return pcm

    first_frame = above[0]
    last_frame = above[-1]

    margin_samples = int(margin_s * sample_rate_hz)
    start_sample = max(0, first_frame * frame_length - margin_samples)
    end_sample = min(len(mono), (last_frame + 1) * frame_length + margin_samples)

    if pcm.ndim == 2:
        return pcm[start_sample:end_sample]
    return pcm[start_sample:end_sample]


def preprocess_for_asr(
    pcm: np.ndarray,
    sample_rate_hz: int,
    config: AsrPreprocessConfig,
) -> np.ndarray:
    """RingBuffer에서 읽은 원시 PCM → ASR 모델 입력용 전처리.

    Pipeline:
        1. 에너지 기반 노이즈 게이팅 (선택) — 원본 레벨에서 소음 제거
        2. 선행/후행 묵음 트리밍 (선택)
        3. Peak normalization (선택) — 깨끗한 신호만 정규화

    Args:
        pcm: float32 PCM, shape ``(frames,)`` or ``(frames, channels)``.
        sample_rate_hz: 샘플레이트 (보통 16000).
        config: 전처리 설정.

    Returns:
        전처리된 float32 PCM (shape 동일 형태, 길이는 트리밍에 따라 변경 가능).
    """
    result = pcm.copy()

    # 1. Noise gate (원본 레벨에서 소음 프레임 제거)
    if config.noise_gate_enabled:
        result = _noise_gate(
            result,
            threshold_db=config.noise_gate_threshold_db,
            frame_length=config.trim_frame_length,
        )

    # 2. Trim silence (앞뒤 묵음 트리밍)
    if config.trim_silence:
        result = _trim_silence(
            result,
            sample_rate_hz=sample_rate_hz,
            threshold_db=config.trim_threshold_db,
            margin_s=config.trim_margin_s,
            frame_length=config.trim_frame_length,
        )

    # 3. Peak normalization (깨끗한 신호만 정규화)
    if config.normalize_peak:
        result = _normalize_peak(result)

    return result
