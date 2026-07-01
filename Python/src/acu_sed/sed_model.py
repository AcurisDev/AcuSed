from __future__ import annotations

from dataclasses import dataclass
from typing import Protocol

import numpy as np


class SedModel(Protocol):
    """Sound Event Detection model interface (Phase 3).

    The concrete implementation can wrap YAMNet (or any other model).

    Input:
    - pcm: float32 array shaped (frames, channels)
    - sample_rate_hz: sampling rate of pcm

    Output:
    - class_scores: mapping from class label to score in [0, 1] (convention)
    """

    def predict(self, pcm: np.ndarray, *, sample_rate_hz: int) -> dict[str, float]:
        ...


@dataclass(frozen=True)
class DummySedModel:
    """Deterministic stub model.

    Useful for wiring/tests until a real YAMNet wrapper is plugged in.
    """

    class_name: str = "sed_dummy"

    def predict(self, pcm: np.ndarray, *, sample_rate_hz: int) -> dict[str, float]:
        _ = (pcm, sample_rate_hz)
        return {self.class_name: 0.0}
