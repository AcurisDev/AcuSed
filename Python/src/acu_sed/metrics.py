from __future__ import annotations

from dataclasses import dataclass
from threading import Lock
from typing import Dict


@dataclass
class DropMetrics:
    dropped_new: int = 0
    dropped_old: int = 0


class MetricsRegistry:
    """최소 메트릭 레지스트리(Phase 1): 드롭 카운트 등."""

    def __init__(self) -> None:
        self._lock = Lock()
        self._drops: Dict[str, DropMetrics] = {}

    def inc_drop_new(self, name: str, n: int = 1) -> None:
        with self._lock:
            self._drops.setdefault(name, DropMetrics()).dropped_new += n

    def inc_drop_old(self, name: str, n: int = 1) -> None:
        with self._lock:
            self._drops.setdefault(name, DropMetrics()).dropped_old += n

    def snapshot(self) -> Dict[str, DropMetrics]:
        with self._lock:
            return {k: DropMetrics(v.dropped_new, v.dropped_old) for k, v in self._drops.items()}
