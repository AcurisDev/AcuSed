from __future__ import annotations

import queue
from dataclasses import dataclass
from enum import Enum
from typing import Callable, Generic, Optional, TypeVar

from .events import SystemEvent, SystemEventKind
from .metrics import MetricsRegistry

T = TypeVar("T")


class DropPolicy(str, Enum):
    DROP_NEW = "drop_new"
    DROP_OLD = "drop_old"  # drop one old item to keep latest


OnSystemEvent = Callable[[SystemEvent], None]


@dataclass(frozen=True)
class QueueSpec:
    name: str
    maxsize: int
    drop_policy: DropPolicy
    emit_queue_full_event: bool = False


class BoundedDropQueue(Generic[T]):
    """bounded + non-blocking put + drop 정책(DEC-002).

    - Queue full 시 절대 block 하지 않는다.
    - DROP_OLD: 하나 꺼내 버리고 새 항목을 넣어 최신을 유지한다.
    - DROP_NEW: 새 항목을 드롭한다.

    `emit_queue_full_event=True`이면 full 상태를 SystemEvent로 보고한다.
    (segment_cmd_queue에 권장)
    """

    def __init__(
        self,
        spec: QueueSpec,
        *,
        metrics: Optional[MetricsRegistry] = None,
        on_system_event: Optional[OnSystemEvent] = None,
    ) -> None:
        self._spec = spec
        self._q: queue.Queue[T] = queue.Queue(maxsize=spec.maxsize)
        self._metrics = metrics
        self._on_system_event = on_system_event

    @property
    def name(self) -> str:
        return self._spec.name

    def qsize(self) -> int:
        return self._q.qsize()

    def get_nowait(self) -> T:
        return self._q.get_nowait()

    def put_nowait(self, item: T, *, stream_ts: float, thread_name: Optional[str] = None) -> bool:
        """성공 시 True, 드롭 시 False."""

        try:
            self._q.put_nowait(item)
            return True
        except queue.Full:
            if self._spec.emit_queue_full_event and self._on_system_event is not None:
                self._on_system_event(
                    SystemEvent(
                        kind=SystemEventKind.QUEUE_FULL,
                        stream_ts=float(stream_ts),
                        detail={"queue": self._spec.name, "maxsize": self._spec.maxsize},
                        thread_name=thread_name,
                    )
                )

            if self._spec.drop_policy == DropPolicy.DROP_NEW:
                if self._metrics:
                    self._metrics.inc_drop_new(self._spec.name)
                return False

            if self._spec.drop_policy == DropPolicy.DROP_OLD:
                try:
                    _ = self._q.get_nowait()
                    if self._metrics:
                        self._metrics.inc_drop_old(self._spec.name)
                except queue.Empty:
                    # Race: became empty; fall through to retry put.
                    pass

                try:
                    self._q.put_nowait(item)
                    return True
                except queue.Full:
                    # Still full; drop newest.
                    if self._metrics:
                        self._metrics.inc_drop_new(self._spec.name)
                    return False

            # Defensive default
            if self._metrics:
                self._metrics.inc_drop_new(self._spec.name)
            return False
