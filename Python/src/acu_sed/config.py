from __future__ import annotations

from dataclasses import dataclass


@dataclass(frozen=True)
class Settings:
    """런타임 기본 설정.

    Phase 1에서는 "정책/규약"을 코드로 고정하되, 숫자 파라미터는
    설정으로 노출해 Phase 2+에서 조정 가능하게 둔다.
    """

    # Queue sizes (bounded)
    sed_score_queue_maxsize: int = 64
    event_output_queue_maxsize: int = 256
    system_event_queue_maxsize: int = 256

    # Segment commands are higher value (DEC-002)
    segment_cmd_queue_maxsize: int = 512

    # ASR queues
    asr_trigger_queue_maxsize: int = 16
    asr_output_queue_maxsize: int = 64

    # Thread naming
    thread_name_prefix: str = "acu_sed"

    # Audio format (Phase 2)
    # NOTE: YAMNet은 16kHz mono가 일반적이므로 기본값을 16kHz/mono로 둔다.
    audio_sample_rate_hz: int = 16000
    audio_channels: int = 1
    audio_dtype: str = "float32"

    # Ring buffer capacity
    ring_buffer_seconds: float = 10.0

    # SED streaming (Phase 3)
    # YAMNet defaults: 0.96s patch with 0.48s hop (50% overlap) at 16kHz.
    sed_window_seconds: float = 0.96
    sed_hop_seconds: float = 0.48
    # sed_window_seconds: float = 0.7
    # sed_hop_seconds: float = 0.35
    sed_score_timestamp: str = "window_end"  # 'window_end' | 'window_mid'
