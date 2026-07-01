from __future__ import annotations

import threading
from dataclasses import dataclass
from typing import Optional

import numpy as np


@dataclass(frozen=True)
class AudioFormat:
    sample_rate_hz: int
    channels: int
    dtype: np.dtype


class RingBuffer:
    """Single-writer / multi-reader ring buffer for PCM samples.

    - DEC-001: 모든 timestamp는 stream 시작 기준 초 단위(`stream_ts`).
    - PRD: 오디오 데이터는 Queue로 전달하지 않고 RingBuffer로만 공유한다.

    Storage model:
    - Writer appends contiguous blocks.
    - Buffer holds last `capacity_seconds` of audio.
    - Readers request by time range via `read_range(start_ts, end_ts)`.

    Threading:
    - Single writer, multi-reader.
    - A short lock protects metadata + copies.
    """

    def __init__(
        self,
        *,
        audio_format: AudioFormat,
        capacity_seconds: float,
    ) -> None:
        if audio_format.sample_rate_hz <= 0:
            raise ValueError("sample_rate_hz must be positive")
        if audio_format.channels <= 0:
            raise ValueError("channels must be positive")
        if capacity_seconds <= 0:
            raise ValueError("capacity_seconds must be positive")

        self._fmt = audio_format
        self._capacity_samples = int(round(capacity_seconds * audio_format.sample_rate_hz))
        if self._capacity_samples < audio_format.sample_rate_hz:
            # Keep at least 1 second worth for sanity.
            self._capacity_samples = audio_format.sample_rate_hz

        self._buf = np.zeros((self._capacity_samples, audio_format.channels), dtype=audio_format.dtype)
        self._lock = threading.Lock()

        # stream-time mapping via absolute sample index
        self._total_samples_written: int = 0
        self._stream_start_ts: Optional[float] = None

    @property
    def audio_format(self) -> AudioFormat:
        return self._fmt

    @property
    def capacity_samples(self) -> int:
        return self._capacity_samples

    def _ts_to_abs_sample(self, ts: float) -> int:
        # Requires stream start ts known
        assert self._stream_start_ts is not None
        rel = float(ts) - float(self._stream_start_ts)
        return int(round(rel * self._fmt.sample_rate_hz))

    def _abs_sample_to_ts(self, abs_sample: int) -> float:
        assert self._stream_start_ts is not None
        return float(self._stream_start_ts) + (float(abs_sample) / float(self._fmt.sample_rate_hz))

    def available_window(self) -> Optional[tuple[float, float]]:
        """Return (oldest_ts, newest_ts) currently available, or None if empty."""
        with self._lock:
            if self._stream_start_ts is None or self._total_samples_written == 0:
                return None
            newest_abs = self._total_samples_written
            oldest_abs = max(0, newest_abs - self._capacity_samples)
            return (self._abs_sample_to_ts(oldest_abs), self._abs_sample_to_ts(newest_abs))

    def append(self, pcm: np.ndarray, *, stream_ts: float) -> None:
        """Append a block of PCM.

        - `pcm` shape: (frames, channels)
        - `stream_ts`: timestamp corresponding to *start* of pcm[0]

        Note: This function should be fast; Audio Input callback will call it.
        """

        if pcm.ndim != 2 or pcm.shape[1] != self._fmt.channels:
            raise ValueError(f"pcm must be 2D with shape (frames, {self._fmt.channels})")
        if pcm.dtype != self._fmt.dtype:
            pcm = pcm.astype(self._fmt.dtype, copy=False)

        frames = int(pcm.shape[0])
        if frames <= 0:
            return

        with self._lock:
            if self._stream_start_ts is None:
                # First write defines stream start mapping.
                self._stream_start_ts = float(stream_ts)

            write_start_abs = self._total_samples_written
            write_end_abs = write_start_abs + frames

            # Write into ring via modulo indices
            start_idx = write_start_abs % self._capacity_samples
            end_idx = write_end_abs % self._capacity_samples

            if start_idx < end_idx and frames <= self._capacity_samples:
                self._buf[start_idx:end_idx, :] = pcm
            else:
                # Wrap or oversized write: keep last capacity_samples
                if frames >= self._capacity_samples:
                    # Keep last `capacity_samples` *and* preserve correct modulo alignment.
                    pcm_tail = pcm[-self._capacity_samples :, :]
                    tail_start_abs = write_end_abs - self._capacity_samples
                    tail_start_idx = tail_start_abs % self._capacity_samples
                    tail_end_idx = write_end_abs % self._capacity_samples

                    if tail_start_idx < tail_end_idx:
                        self._buf[tail_start_idx:tail_end_idx, :] = pcm_tail
                    else:
                        first = self._capacity_samples - tail_start_idx
                        self._buf[tail_start_idx:, :] = pcm_tail[:first, :]
                        self._buf[:tail_end_idx, :] = pcm_tail[first:, :]
                else:
                    first = self._capacity_samples - start_idx
                    self._buf[start_idx:, :] = pcm[:first, :]
                    self._buf[:end_idx, :] = pcm[first:, :]

            self._total_samples_written = write_end_abs

    def read_range(
        self,
        start_ts: float,
        end_ts: float,
        *,
        allow_partial: bool = False,
    ) -> Optional[np.ndarray]:
        """Read PCM for [start_ts, end_ts).

        Returns:
        - np.ndarray with shape (frames, channels) if available
        - None if not available (unless allow_partial=True)

        Policy:
        - If data is partially missing (overwritten or not yet written):
          - allow_partial=False -> None
          - allow_partial=True -> returns intersection of requested range with available window
        """

        if end_ts <= start_ts:
            return np.zeros((0, self._fmt.channels), dtype=self._fmt.dtype)

        with self._lock:
            if self._stream_start_ts is None or self._total_samples_written == 0:
                return None

            newest_abs = self._total_samples_written
            oldest_abs = max(0, newest_abs - self._capacity_samples)

            req_start_abs = self._ts_to_abs_sample(start_ts)
            req_end_abs = self._ts_to_abs_sample(end_ts)

            if not allow_partial:
                if req_start_abs < oldest_abs or req_end_abs > newest_abs:
                    return None
                read_start_abs = req_start_abs
                read_end_abs = req_end_abs
            else:
                read_start_abs = max(req_start_abs, oldest_abs)
                read_end_abs = min(req_end_abs, newest_abs)
                if read_end_abs <= read_start_abs:
                    return None

            frames = int(read_end_abs - read_start_abs)
            start_idx = read_start_abs % self._capacity_samples
            end_idx = read_end_abs % self._capacity_samples

            if start_idx < end_idx and frames <= self._capacity_samples:
                out = self._buf[start_idx:end_idx, :].copy()
            else:
                if frames >= self._capacity_samples:
                    # Requested more than capacity: return last capacity window.
                    out = self._buf[:, :].copy()
                else:
                    a = self._buf[start_idx:, :]
                    b = self._buf[:end_idx, :]
                    out = np.concatenate([a, b], axis=0).copy()

            return out
