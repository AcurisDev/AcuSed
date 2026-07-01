from __future__ import annotations

import queue
from typing import Optional

from .events import SystemEvent
from .queues import BoundedDropQueue, DropPolicy, QueueSpec


class SystemEventBus:
    """SystemEvent 발행/수신 버스(Phase 1).

    - 직접 호출 대신, system_event_queue를 통해 Supervisor가 관측한다.
    """

    def __init__(self, *, maxsize: int) -> None:
        self._queue = BoundedDropQueue[SystemEvent](
            QueueSpec(
                name="system_event_queue",
                maxsize=maxsize,
                drop_policy=DropPolicy.DROP_OLD,
                emit_queue_full_event=False,
            )
        )

    @property
    def queue(self) -> BoundedDropQueue[SystemEvent]:
        return self._queue

    def emit(self, event: SystemEvent) -> None:
        # In Phase 1, we accept drop if queue is full.
        self._queue.put_nowait(event, stream_ts=event.stream_ts, thread_name=event.thread_name)

    def try_get(self) -> Optional[SystemEvent]:
        try:
            return self._queue.get_nowait()
        except queue.Empty:
            return None
