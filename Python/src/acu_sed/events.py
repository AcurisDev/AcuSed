from __future__ import annotations

from dataclasses import dataclass
from enum import Enum
from typing import Any, Dict, Optional


class SystemEventKind(str, Enum):
    AUDIO_ERROR = "AUDIO_ERROR"
    AUDIO_FATAL = "AUDIO_FATAL"
    THREAD_DIED = "THREAD_DIED"
    QUEUE_FULL = "QUEUE_FULL"


@dataclass(frozen=True)
class SystemEvent:
    """내부 시스템 이벤트(DEC-003의 system_event 메시지와 1:1로 매핑 가능)."""

    kind: SystemEventKind
    stream_ts: float
    detail: Dict[str, Any]
    thread_name: Optional[str] = None
