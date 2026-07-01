from __future__ import annotations

# pylint: disable=broad-exception-caught

import time
from dataclasses import dataclass
from typing import Optional

import numpy as np

from ..audio_source import AudioSource
from ..events import SystemEvent, SystemEventKind
from ..ring_buffer import RingBuffer
from ..threading_runtime import ThreadContext


@dataclass(frozen=True)
class RetryPolicy:
    max_retries: int = 5
    base_backoff_s: float = 0.25
    max_backoff_s: float = 5.0


def _backoff_seconds(attempt: int, base: float, max_s: float) -> float:
    # exponential backoff: base * 2^(attempt-1)
    s = base * (2 ** max(0, attempt - 1))
    return min(s, max_s)


def run_audio_input_thread(
    ctx: ThreadContext,
    *,
    ring_buffer: RingBuffer,
    source: AudioSource,
    on_system_event,
    retry: RetryPolicy = RetryPolicy(),
    thread_name: Optional[str] = None,
) -> None:
    """Audio Input Thread main.

    Constraints:
    - 오디오 callback/입력 루프에서는 블로킹 작업을 하지 않는다.
    - 모델 실행/파일 IO/대용량 큐 통신 금지.

    Error handling:
    - start() 실패 시 backoff retry
    - max_retries 초과 시 AUDIO_FATAL 이벤트
    """

    def on_block(pcm: np.ndarray, stream_ts: float) -> None:
        # Keep this minimal and non-blocking.
        try:
            if pcm.ndim == 1:
                pcm2 = pcm.reshape((-1, 1))
            else:
                pcm2 = pcm
            ring_buffer.append(pcm2, stream_ts=stream_ts)
        except Exception as e:
            # Non-fatal: report and keep going.
            on_system_event(
                SystemEvent(
                    kind=SystemEventKind.AUDIO_ERROR,
                    stream_ts=float(stream_ts),
                    detail={"error": repr(e)},
                    thread_name=thread_name,
                )
            )

    attempts = 0
    while not ctx.stop_event.is_set():
        try:
            source.start(on_block)
            # Run until stopped
            while not ctx.stop_event.is_set():
                time.sleep(0.05)
            break
        except Exception as e:
            attempts += 1
            now_ts = 0.0
            on_system_event(
                SystemEvent(
                    kind=SystemEventKind.AUDIO_ERROR,
                    stream_ts=float(now_ts),
                    detail={"attempt": attempts, "error": repr(e)},
                    thread_name=thread_name,
                )
            )

            if attempts >= retry.max_retries:
                on_system_event(
                    SystemEvent(
                        kind=SystemEventKind.AUDIO_FATAL,
                        stream_ts=float(now_ts),
                        detail={"attempts": attempts, "error": repr(e)},
                        thread_name=thread_name,
                    )
                )
                break

            time.sleep(_backoff_seconds(attempts, retry.base_backoff_s, retry.max_backoff_s))
        finally:
            try:
                source.stop()
            except Exception:
                pass
