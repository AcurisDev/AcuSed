from __future__ import annotations

from typing import Any, Dict, Literal, Mapping, TypedDict

from .types import JsonDict, set_if_absent


SCHEMA_VERSION_V1 = 1


class BaseMessage(TypedDict, total=False):
    type: str
    schema_version: int
    stream_ts: float


class SedScoreMessage(TypedDict, total=False):
    type: Literal["sed_score"]
    schema_version: int
    stream_ts: float
    window_start_ts: float
    window_end_ts: float
    peak: float
    rms: float
    peak_dbfs: float
    rms_dbfs: float
    class_scores: Dict[str, float]
    lag_s: float


class SegmentCmd(TypedDict, total=False):
    type: Literal["segment_cmd"]
    schema_version: int
    stream_ts: float
    segment_type: Literal["speech"]
    start_ts: float
    end_ts: float
    reason: str
    meta: Dict[str, Any]


class EventMessage(TypedDict, total=False):
    type: Literal["event"]
    schema_version: int
    stream_ts: float
    event_name: str
    state: Literal["start", "end", "pulse"]
    score: float
    meta: Dict[str, Any]


class ClassEventMessage(TypedDict, total=False):
    """종류별 FSM 상태 전이 메시지."""

    type: Literal["class_event"]
    schema_version: int
    stream_ts: float
    label: str              # YAMNet class display_name
    category: str           # category name (e.g. "siren", "gunshot_explosion")
    prev_state: str         # ClassFsmState.value
    new_state: str          # ClassFsmState.value
    smoothed_score: float
    raw_score: float


class SeverityChangeMessage(TypedDict, total=False):
    """종합 FSM severity 전이 메시지."""

    type: Literal["severity_change"]
    schema_version: int
    stream_ts: float
    prev_level: str                    # SeverityLevel.value
    new_level: str                     # SeverityLevel.value
    aggregate_score: float
    active_categories: Dict[str, str]  # category_name → best ClassFsmState.value


class SeverityStatusMessage(TypedDict, total=False):
    """종합 FSM 현재 상태 스냅샷 메시지(프레임 단위)."""

    type: Literal["severity_status"]
    schema_version: int
    stream_ts: float
    level: str                         # SeverityLevel.value
    aggregate_score: float
    active_categories: Dict[str, str]  # category_name → best ClassFsmState.value


class AsrResultMessage(TypedDict, total=False):
    """ASR 음성인식 결과 메시지."""

    type: Literal["asr_result"]
    schema_version: int
    stream_ts: float
    text: str                   # 인식된 텍스트
    language: str               # 언어 코드 (e.g. "ko", "en")
    confidence: float           # 평균 신뢰도 (0.0~1.0), 미제공 시 -1.0
    segment_start_ts: float     # 오디오 구간 시작 stream_ts
    segment_end_ts: float       # 오디오 구간 끝 stream_ts
    duration_s: float           # 처리된 오디오 길이 (초)


class SystemEventMessage(TypedDict, total=False):
    type: Literal["system_event"]
    schema_version: int
    stream_ts: float
    kind: str
    detail: Dict[str, Any]


def normalize_message(msg: Mapping[str, Any], *, msg_type: str, stream_ts: float) -> JsonDict:
    """DEC-003: 공통 필드(type/schema_version/stream_ts) 보장.

    스레드 간 전달은 dict(JSON 직렬화 가능)을 기준으로 한다.
    """

    out: JsonDict = dict(msg)  # shallow copy
    set_if_absent(out, "type", msg_type)
    set_if_absent(out, "schema_version", SCHEMA_VERSION_V1)
    set_if_absent(out, "stream_ts", float(stream_ts))
    return out
