from __future__ import annotations

import threading
from dataclasses import dataclass

from .config import Settings
from .metrics import MetricsRegistry
from .queues import BoundedDropQueue, DropPolicy, QueueSpec
from .system_bus import SystemEventBus
from . import ring_buffer
import numpy as np


@dataclass(frozen=True)
class RuntimeWiring:
    stop_event: threading.Event
    metrics: MetricsRegistry
    system_bus: SystemEventBus

    ring_buffer: ring_buffer.RingBuffer

    sed_score_queue: BoundedDropQueue[dict]
    segment_cmd_queue: BoundedDropQueue[dict]
    event_output_queue: BoundedDropQueue[dict]
    asr_trigger_queue: BoundedDropQueue[dict]
    asr_output_queue: BoundedDropQueue[dict]


def build_runtime(settings: Settings) -> RuntimeWiring:
    stop_event = threading.Event()
    metrics = MetricsRegistry()
    system_bus = SystemEventBus(maxsize=settings.system_event_queue_maxsize)

    rb = ring_buffer.RingBuffer(
        audio_format=ring_buffer.AudioFormat(
            sample_rate_hz=settings.audio_sample_rate_hz,
            channels=settings.audio_channels,
            dtype=np.dtype(settings.audio_dtype),
        ),
        capacity_seconds=settings.ring_buffer_seconds,
    )

    sed_score_queue = BoundedDropQueue[dict](
        QueueSpec(
            name="sed_score_queue",
            maxsize=settings.sed_score_queue_maxsize,
            drop_policy=DropPolicy.DROP_OLD,  # keep latest
        ),
        metrics=metrics,
        on_system_event=system_bus.emit,
    )

    event_output_queue = BoundedDropQueue[dict](
        QueueSpec(
            name="event_output_queue",
            maxsize=settings.event_output_queue_maxsize,
            drop_policy=DropPolicy.DROP_OLD,  # keep latest
        ),
        metrics=metrics,
        on_system_event=system_bus.emit,
    )

    segment_cmd_queue = BoundedDropQueue[dict](
        QueueSpec(
            name="segment_cmd_queue",
            maxsize=settings.segment_cmd_queue_maxsize,
            drop_policy=DropPolicy.DROP_NEW,  # keep oldest; drop new when overloaded
            emit_queue_full_event=True,       # DEC-002: full is abnormal -> SystemEvent
        ),
        metrics=metrics,
        on_system_event=system_bus.emit,
    )

    asr_trigger_queue = BoundedDropQueue[dict](
        QueueSpec(
            name="asr_trigger_queue",
            maxsize=settings.asr_trigger_queue_maxsize,
            drop_policy=DropPolicy.DROP_OLD,  # keep latest triggers
        ),
        metrics=metrics,
        on_system_event=system_bus.emit,
    )

    asr_output_queue = BoundedDropQueue[dict](
        QueueSpec(
            name="asr_output_queue",
            maxsize=settings.asr_output_queue_maxsize,
            drop_policy=DropPolicy.DROP_OLD,  # keep latest results
        ),
        metrics=metrics,
        on_system_event=system_bus.emit,
    )

    return RuntimeWiring(
        stop_event=stop_event,
        metrics=metrics,
        system_bus=system_bus,
        ring_buffer=rb,
        sed_score_queue=sed_score_queue,
        segment_cmd_queue=segment_cmd_queue,
        event_output_queue=event_output_queue,
        asr_trigger_queue=asr_trigger_queue,
        asr_output_queue=asr_output_queue,
    )
