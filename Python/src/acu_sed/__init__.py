"""acu_sed: Real-time Audio SED + FSM 기반 Segment Pipeline

Phase 1(골격/계약/런타임) 구현을 위한 최소 패키지.
"""

from .config import Settings
from .events import SystemEventKind, SystemEvent
from .ring_buffer import RingBuffer, AudioFormat
from .sed_model import SedModel, DummySedModel
from .sed_model_onnx import OnnxYamnetConfig, OnnxYamnetSedModel
from .sed_model_rknn import RknnYamnetLogMelConfig, RknnYamnetLogMelSedModel

__all__ = [
    "Settings",
    "SystemEventKind",
    "SystemEvent",
    "RingBuffer",
    "AudioFormat",
    "SedModel",
    "DummySedModel",
    "OnnxYamnetConfig",
    "OnnxYamnetSedModel",
    "RknnYamnetLogMelConfig",
    "RknnYamnetLogMelSedModel",
]
