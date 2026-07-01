from __future__ import annotations

# pylint: disable=broad-exception-caught

import threading
import traceback
from dataclasses import dataclass
from typing import Callable, Optional

from .events import SystemEvent, SystemEventKind


@dataclass(frozen=True)
class ThreadContext:
    stop_event: threading.Event


OnSystemEvent = Callable[[SystemEvent], None]


class ManagedThread:
    """thread 예외를 SystemEvent로 보고하는 최소 런너(Phase 1)."""

    def __init__(
        self,
        *,
        name: str,
        target: Callable[[ThreadContext], None],
        stop_event: threading.Event,
        on_system_event: Optional[OnSystemEvent] = None,
        daemon: bool = True,
    ) -> None:
        self._name = name
        self._target = target
        self._stop_event = stop_event
        self._on_system_event = on_system_event
        self._thread = threading.Thread(target=self._run, name=name, daemon=daemon)

    @property
    def name(self) -> str:
        return self._name

    def start(self) -> None:
        self._thread.start()

    def join(self, timeout: Optional[float] = None) -> None:
        self._thread.join(timeout=timeout)

    def is_alive(self) -> bool:
        return self._thread.is_alive()

    def _run(self) -> None:
        try:
            self._target(ThreadContext(stop_event=self._stop_event))
        except Exception:
            if self._on_system_event is not None:
                self._on_system_event(
                    SystemEvent(
                        kind=SystemEventKind.THREAD_DIED,
                        stream_ts=0.0,
                        detail={
                            "thread": self._name,
                            "traceback": traceback.format_exc(),
                        },
                        thread_name=self._name,
                    )
                )
            # Do not re-raise; keep process alive for Supervisor to decide.
