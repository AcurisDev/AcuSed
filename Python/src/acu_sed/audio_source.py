"""_summary_
    (pcm, stream_ts) 블록을 생성
Raises:
    ImportError: _description_
"""

from __future__ import annotations

# pylint: disable=import-error

import time
from dataclasses import dataclass
from typing import Callable, Optional, Protocol

import numpy as np


OnAudioBlock = Callable[[np.ndarray, float], None]


class AudioSource(Protocol):
    """오디오 입력 소스 추상화.

    Phase 2에서는 '실시간 입력 보호'를 위해, AudioSource는 callback에
    (pcm, stream_ts)를 전달하는 형태를 표준으로 한다.

    - pcm: (frames, channels) np.ndarray
    - stream_ts: DEC-001의 stream_ts (stream start 기준 monotonic seconds)
    """

    def start(self, on_block: OnAudioBlock) -> None:
        ...

    def stop(self) -> None:
        ...


@dataclass(frozen=True)
class SoundDeviceConfig:
    sample_rate_hz: int
    channels: int
    dtype: str = "float32"
    block_size: int = 1024
    device: Optional[int] = None


class SoundDeviceSource:
    """sounddevice 기반 입력(선택적 의존성).

    - sounddevice가 설치되어 있지 않으면 ImportError를 발생시킨다.
    - callback 내부에서는 block 전달만 수행해야 한다(블로킹 금지).
    """

    def __init__(self, cfg: SoundDeviceConfig) -> None:
        self._cfg = cfg
        self._stream = None
        self._on_block: Optional[OnAudioBlock] = None
        self._t0 = None

    def start(self, on_block: OnAudioBlock) -> None:
        try:
            import sounddevice as sd  # type: ignore
        except Exception as e:
            raise ImportError(
                "sounddevice is required for SoundDeviceSource; install it or use a mock source"
            ) from e

        self._on_block = on_block
        self._t0 = time.monotonic()

        def callback(indata, _frames, _time_info, _status):
            # NOTE: must be fast / non-blocking
            if self._on_block is None or self._t0 is None:
                return

            # Convert to numpy array (sounddevice provides np.ndarray)
            pcm = np.asarray(indata)
            stream_ts = time.monotonic() - self._t0
            self._on_block(pcm, float(stream_ts))

        self._stream = sd.InputStream(
            samplerate=self._cfg.sample_rate_hz,
            channels=self._cfg.channels,
            dtype=self._cfg.dtype,
            blocksize=self._cfg.block_size,
            device=self._cfg.device,
            callback=callback,
        )
        self._stream.start()

    def stop(self) -> None:
        if self._stream is not None:
            self._stream.stop()
            self._stream.close()
            self._stream = None
            self._on_block = None
            self._t0 = None
