from __future__ import annotations

from dataclasses import dataclass

import numpy as np


@dataclass(frozen=True)
class AudioLevels:
    peak: float
    rms: float
    peak_dbfs: float
    rms_dbfs: float


def _dbfs(x: float, *, floor_db: float = -120.0, eps: float = 1e-12) -> float:
    """Convert linear full-scale amplitude to dBFS.

    - Assumes input is in [-1, 1] full-scale domain.
    - Returns a finite value clipped to floor_db.
    """

    v = float(abs(x))
    if v <= 0.0:
        return float(floor_db)
    db = 20.0 * float(np.log10(np.float64(v) + np.float64(eps)))
    return float(max(float(floor_db), db))


def compute_audio_levels(pcm: np.ndarray) -> AudioLevels:
    """Compute peak/RMS levels for a PCM window.

    pcm can be shape (N,), (N,1), or (N,C). Values are expected to be float
    in approximately [-1, 1] domain.
    """

    x = np.asarray(pcm, dtype=np.float32)
    if x.size == 0:
        return AudioLevels(peak=0.0, rms=0.0, peak_dbfs=-120.0, rms_dbfs=-120.0)

    # Collapse channels if present.
    if x.ndim == 2:
        # (frames, channels) -> mono
        x = np.mean(x, axis=1, dtype=np.float32)
    elif x.ndim != 1:
        x = x.reshape(-1).astype(np.float32, copy=False)

    absx = np.abs(x)
    peak = float(np.max(absx))
    rms = float(np.sqrt(np.mean(np.square(x), dtype=np.float32)))

    return AudioLevels(
        peak=peak,
        rms=rms,
        peak_dbfs=_dbfs(peak),
        rms_dbfs=_dbfs(rms),
    )
