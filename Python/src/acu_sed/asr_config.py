"""ASR (음성인식) 설정."""

from __future__ import annotations

from dataclasses import dataclass


@dataclass(frozen=True)
class AsrConfig:
    """ASR 쓰레드 동작 설정.

    Attributes:
        enabled: ASR 기능 활성화 여부.
        trigger_category: 트리거 대상 EventDetection 카테고리.
        max_audio_seconds: ASR에 넘길 최대 오디오 길이 (초).
        lookback_seconds: ONSET 시점 이전 lookback (hop 지연 보상).
        min_segment_seconds: 이보다 짧은 구간은 스킵.
        collect_timeout_seconds: COLLECTING 상태 최대 대기 시간.
        tail_margin_seconds: 마지막 이벤트 이후 추가 읽기 마진 (hop 지연 보상).
        cooldown_seconds: 연속 ASR 실행 방지 쿨다운.
        poll_timeout_s: 큐 폴링 타임아웃.
    """

    enabled: bool = False
    trigger_category: str = "human_speech"
    max_audio_seconds: float = 2.5
    lookback_seconds: float = 1.5       # window(0.96) + onset_hold(0.48) + margin, 앞부분 잘림 방지
    tail_margin_seconds: float = 0.5    # hop(0.48s) 1회분, 뒷부분 잘림 방지
    min_segment_seconds: float = 0.5
    collect_timeout_seconds: float = 2.5
    cooldown_seconds: float = 1.0
    poll_timeout_s: float = 0.1


@dataclass(frozen=True)
class AsrPreprocessConfig:
    """ASR 전처리 파이프라인 설정.

    Attributes:
        normalize_peak: peak normalization 적용 여부.
        noise_gate_enabled: 에너지 기반 노이즈 게이팅 활성화.
        noise_gate_threshold_db: 게이팅 임계값 (dBFS).
        trim_silence: 선행/후행 묵음 트리밍 활성화.
        trim_threshold_db: 트리밍 임계값 (dBFS).
        trim_margin_s: 트리밍 후 양쪽 마진 (초).
        trim_frame_length: 에너지 계산 프레임 크기 (samples).
    """

    normalize_peak: bool = False
    noise_gate_enabled: bool = False
    noise_gate_threshold_db: float = -30.0
    trim_silence: bool = True
    trim_threshold_db: float = -45.0
    trim_margin_s: float = 0.3
    trim_frame_length: int = 512
