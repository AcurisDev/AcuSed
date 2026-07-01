"""ASR Thread -- 음성 트리거 수신 → 오디오 수집 → 전처리 → 음성인식."""

from __future__ import annotations

import enum
import logging
import queue
import time
import wave
from pathlib import Path
from typing import Callable, Optional

import numpy as np

from ..asr_config import AsrConfig, AsrPreprocessConfig
from ..asr_model import AsrModel
from ..asr_preprocess import preprocess_for_asr
from ..events import SystemEvent, SystemEventKind
from ..messages import normalize_message
from ..queues import BoundedDropQueue
from ..ring_buffer import RingBuffer
from ..threading_runtime import ThreadContext

log = logging.getLogger(__name__)


class _AsrState(enum.Enum):
    IDLE = "IDLE"
    COLLECTING = "COLLECTING"
    PREPROCESSING = "PREPROCESSING"
    PROCESSING = "PROCESSING"


def run_asr_thread(
    ctx: ThreadContext,
    *,
    asr_trigger_queue: BoundedDropQueue[dict],
    ring_buffer: RingBuffer,
    asr_model: AsrModel,
    asr_output_queue: BoundedDropQueue[dict],
    on_system_event,
    config: AsrConfig,
    preprocess_config: AsrPreprocessConfig = AsrPreprocessConfig(),
    sample_rate_hz: int = 16_000,
    thread_name: Optional[str] = None,
    max_transcriptions: Optional[int] = None,
    get_trigger_active: Optional[Callable[[], bool]] = None,
) -> None:
    """ASR Thread main loop.

    ``asr_trigger_queue`` 에서 human_speech class_event 를 수신하고,
    오디오 구간을 수집한 뒤 전처리 → ASR 추론 → ``asr_output_queue`` 에 발행한다.

    States:
        IDLE → COLLECTING → PREPROCESSING → PROCESSING → IDLE

    Policies:
    - Queue empty → ``stop_event.wait(timeout)`` 로 cooperative shutdown.
    - 예외 → SystemEvent(THREAD_DIED) 발행 후 계속 실행.
    - ``max_transcriptions`` 설정 시 해당 횟수 처리 후 종료 (smoke test 용).
    """

    _name = thread_name or "asr_thread"
    state = _AsrState.IDLE
    transcribed = 0
    _wav_counter = 0
    _wav_dir = Path("temp_record")
    _wav_dir.mkdir(exist_ok=True)

    # Collecting state
    segment_start_ts: float = 0.0
    segment_latest_ts: float = 0.0
    collect_start_mono: float = 0.0

    # Cooldown
    last_asr_end_mono: float = 0.0
    # 음성 지속 시 재진입용 보류 메시지
    _pending_reentry: Optional[dict] = None

    log.info(
        "%s: ── ASR Thread 활성화 ──  config: max_audio=%.1fs, lookback=%.1fs, "
        "cooldown=%.1fs, collect_timeout=%.1fs, min_segment=%.1fs, poll=%.2fs",
        _name,
        config.max_audio_seconds,
        config.lookback_seconds,
        config.cooldown_seconds,
        config.collect_timeout_seconds,
        config.min_segment_seconds,
        config.poll_timeout_s,
    )
    log.info(
        "%s: preprocess: normalize_peak=%s, noise_gate=%s(%.0fdB), "
        "trim_silence=%s(%.0fdB, margin=%.2fs)",
        _name,
        preprocess_config.normalize_peak,
        preprocess_config.noise_gate_enabled,
        preprocess_config.noise_gate_threshold_db,
        preprocess_config.trim_silence,
        preprocess_config.trim_threshold_db,
        preprocess_config.trim_margin_s,
    )
    if max_transcriptions is not None:
        log.info("%s: max_transcriptions=%d (smoke test mode)", _name, max_transcriptions)

    while not ctx.stop_event.is_set():
        # ── IDLE ──────────────────────────────────────────────
        if state == _AsrState.IDLE:
            # 재진입 보류가 있으면 쿨다운 대기 후 최신 이벤트로 재시작
            if _pending_reentry is not None:
                _pending_reentry = None
                now = time.monotonic()
                cooldown_remaining = config.cooldown_seconds - (now - last_asr_end_mono)
                if cooldown_remaining > 0:
                    log.info(
                        "%s: [IDLE] 음성 지속 → 쿨다운 대기 %.2fs",
                        _name, cooldown_remaining,
                    )
                    if ctx.stop_event.wait(timeout=cooldown_remaining):
                        break

                # 쿨다운 완료 → 큐에 쌓인 것 중 최신 ACTIVE 찾기
                latest_active = None
                drained = 0
                while True:
                    try:
                        pending = asr_trigger_queue.get_nowait()
                        drained += 1
                        if pending.get("new_state") in ("ONSET", "ACTIVE"):
                            latest_active = pending
                    except queue.Empty:
                        break

                if latest_active is not None:
                    msg = latest_active
                    log.info(
                        "%s: [IDLE] 쿨다운 후 재진입 (drained=%d, "
                        "latest ts=%.3f)",
                        _name, drained,
                        float(msg.get("stream_ts", 0.0)),
                    )
                elif drained > 0:
                    # DECAY/IDLE 이벤트만 있었음 → 음성 이미 종료
                    log.info(
                        "%s: [IDLE] 쿨다운 후 음성 종료됨 "
                        "(drained=%d, ACTIVE 없음)",
                        _name, drained,
                    )
                    continue
                else:
                    # 큐가 완전히 비어있음 = 쿨다운 중 상태 전환 없었음
                    # ClassFSM이 아직 ACTIVE/ONSET인지 직접 확인
                    still_active = (
                        get_trigger_active is not None
                        and get_trigger_active()
                    )
                    if still_active:
                        avail = ring_buffer.available_window()
                        now_stream = avail[1] if avail is not None else None
                        if now_stream is not None and now_stream > 0:
                            log.info(
                                "%s: [IDLE] 쿨다운 후 큐 비어있음 → "
                                "ClassFSM 아직 ACTIVE → COLLECTING 재진입 (%.3f)",
                                _name, now_stream,
                            )
                            segment_start_ts = max(
                                0.0, now_stream - config.lookback_seconds,
                            )
                            segment_latest_ts = now_stream
                            collect_start_mono = time.monotonic()
                            state = _AsrState.COLLECTING
                            continue
                    log.info(
                        "%s: [IDLE] 쿨다운 후 큐 비어있음 → "
                        "ClassFSM 비활성, 정상 IDLE 폴링으로 전환",
                        _name,
                    )
                    continue
            else:
                try:
                    msg = asr_trigger_queue.get_nowait()
                except queue.Empty:
                    if ctx.stop_event.wait(timeout=config.poll_timeout_s):
                        break
                    continue

            new_state = msg.get("new_state", "")
            trigger_label = msg.get("label", "?")
            trigger_category = msg.get("category", "?")
            trigger_score = msg.get("smoothed_score", msg.get("raw_score", -1))
            trigger_ts = msg.get("stream_ts", 0.0)

            log.info(
                "%s: [IDLE] 트리거 수신 ← state=%s label=%s cat=%s "
                "score=%.3f stream_ts=%.3f",
                _name, new_state, trigger_label, trigger_category,
                float(trigger_score), float(trigger_ts),
            )

            if new_state not in ("ONSET", "ACTIVE"):
                log.info(
                    "%s: [IDLE] 무시 (new_state=%s, ONSET/ACTIVE 만 수용)",
                    _name, new_state,
                )
                continue

            # Cooldown 체크 (일반 경로 — 재진입이 아닌 경우)
            now = time.monotonic()
            cooldown_remaining = config.cooldown_seconds - (now - last_asr_end_mono)
            if cooldown_remaining > 0:
                log.info(
                    "%s: [IDLE] 쿨다운 중 → 무시 (남은 %.2fs)",
                    _name, cooldown_remaining,
                )
                continue

            # COLLECTING 진입
            onset_ts = float(msg.get("stream_ts", 0.0))
            segment_start_ts = max(0.0, onset_ts - config.lookback_seconds)
            segment_latest_ts = onset_ts
            collect_start_mono = now
            state = _AsrState.COLLECTING
            log.info(
                "%s: ▶ IDLE → COLLECTING  onset_ts=%.3f "
                "segment_start=%.3f (lookback=%.1fs)",
                _name, onset_ts, segment_start_ts, config.lookback_seconds,
            )

        # ── COLLECTING ────────────────────────────────────────
        elif state == _AsrState.COLLECTING:
            # 큐에서 추가 이벤트 수집 (non-blocking)
            try:
                msg = asr_trigger_queue.get_nowait()
                new_state = msg.get("new_state", "")
                event_ts = float(msg.get("stream_ts", 0.0))
                event_label = msg.get("label", "?")
                event_score = msg.get("smoothed_score", msg.get("raw_score", -1))

                log.info(
                    "%s: [COLLECTING] 추가 이벤트 ← state=%s label=%s "
                    "score=%.3f ts=%.3f",
                    _name, new_state, event_label,
                    float(event_score), event_ts,
                )

                if new_state in ("DECAY", "IDLE"):
                    # 음성 감쇠/종료 → PREPROCESSING 전환
                    segment_latest_ts = max(segment_latest_ts, event_ts)
                    state = _AsrState.PREPROCESSING
                    log.info(
                        "%s: ▶ COLLECTING → PREPROCESSING (음성 %s)  "
                        "구간=[%.3f ~ %.3f] (%.2fs)",
                        _name, new_state,
                        segment_start_ts, segment_latest_ts,
                        segment_latest_ts - segment_start_ts,
                    )
                elif new_state == "ACTIVE":
                    # 음성 지속 → 구간 연장
                    segment_latest_ts = max(segment_latest_ts, event_ts)
            except queue.Empty:
                pass

            # 타임아웃 체크
            elapsed = time.monotonic() - collect_start_mono
            if state == _AsrState.COLLECTING and elapsed >= config.collect_timeout_seconds:
                state = _AsrState.PREPROCESSING
                log.info(
                    "%s: ▶ COLLECTING → PREPROCESSING (타임아웃 %.1fs)  "
                    "구간=[%.3f ~ %.3f] (%.2fs)",
                    _name, elapsed,
                    segment_start_ts, segment_latest_ts,
                    segment_latest_ts - segment_start_ts,
                )

            # 최대 구간 길이 체크
            seg_dur = segment_latest_ts - segment_start_ts
            if state == _AsrState.COLLECTING and seg_dur >= config.max_audio_seconds:
                state = _AsrState.PREPROCESSING
                log.info(
                    "%s: ▶ COLLECTING → PREPROCESSING (최대 구간 %.1fs 도달)  "
                    "구간=[%.3f ~ %.3f]",
                    _name, seg_dur, segment_start_ts, segment_latest_ts,
                )

            # 아직 COLLECTING 이면 짧게 대기
            if state == _AsrState.COLLECTING:
                if ctx.stop_event.wait(timeout=config.poll_timeout_s):
                    break

        # ── PREPROCESSING ─────────────────────────────────────
        elif state == _AsrState.PREPROCESSING:
            # tail_margin 동안 대기 → 추가 오디오가 ring buffer에 쌓이도록
            if config.tail_margin_seconds > 0:
                if ctx.stop_event.wait(timeout=config.tail_margin_seconds):
                    break

            # ring buffer의 현재 기록 위치를 종료 경계로 사용
            # (segment_latest_ts는 FSM 전이 시에만 갱신되어 정체될 수 있으므로)
            avail = ring_buffer.available_window()
            buffer_newest_ts = avail[1] if avail is not None else segment_latest_ts

            segment_end_ts = min(
                buffer_newest_ts,
                segment_start_ts + config.max_audio_seconds,
            )

            log.info(
                "%s: [PREPROCESSING] 구간=[%.3f ~ %.3f] (%.2fs)  "
                "latest_event_ts=%.3f  buffer_newest=%.3f",
                _name, segment_start_ts, segment_end_ts,
                segment_end_ts - segment_start_ts,
                segment_latest_ts,
                buffer_newest_ts,
            )

            # 최소 구간 체크
            actual_speech = segment_latest_ts - segment_start_ts
            if actual_speech < config.min_segment_seconds:
                log.info(
                    "%s: [PREPROCESSING] ✗ 짧은 구간 스킵 (%.2fs < min %.2fs)",
                    _name, actual_speech, config.min_segment_seconds,
                )
                _flush_trigger_queue(asr_trigger_queue)
                state = _AsrState.IDLE
                continue

            # RingBuffer에서 오디오 읽기
            try:
                pcm = ring_buffer.read_range(
                    segment_start_ts, segment_end_ts, allow_partial=True,
                )
            except Exception as e:  # pylint: disable=broad-exception-caught
                log.warning("%s: [PREPROCESSING] ring_buffer.read_range 실패: %s", _name, e)
                _flush_trigger_queue(asr_trigger_queue)
                state = _AsrState.IDLE
                continue

            if pcm is None or len(pcm) == 0:
                log.warning(
                    "%s: [PREPROCESSING] 오디오 없음 [%.3f, %.3f]",
                    _name, segment_start_ts, segment_end_ts,
                )
                _flush_trigger_queue(asr_trigger_queue)
                state = _AsrState.IDLE
                continue

            # PCM 통계
            mono_for_stats = pcm[:, 0] if pcm.ndim == 2 else pcm
            pcm_peak = float(np.max(np.abs(mono_for_stats)))
            pcm_rms = float(np.sqrt(np.mean(mono_for_stats ** 2)))
            pcm_rms_db = 20.0 * np.log10(max(pcm_rms, 1e-10))
            log.info(
                "%s: [PREPROCESSING] RingBuffer 읽기 완료: %d samples (%.2fs), "
                "peak=%.4f, rms=%.4f (%.1f dBFS)",
                _name, len(pcm), len(pcm) / sample_rate_hz,
                pcm_peak, pcm_rms, pcm_rms_db,
            )

            # 전처리
            preprocess_t0 = time.monotonic()
            try:
                pcm_processed = preprocess_for_asr(pcm, sample_rate_hz, preprocess_config)
            except Exception as e:  # pylint: disable=broad-exception-caught
                log.warning("%s: [PREPROCESSING] 전처리 실패: %s → 원본 사용", _name, e)
                pcm_processed = pcm  # 전처리 실패 시 원본 사용
            preprocess_elapsed = time.monotonic() - preprocess_t0

            # 전처리 후 통계
            mono_pp = pcm_processed[:, 0] if pcm_processed.ndim == 2 else pcm_processed
            pp_peak = float(np.max(np.abs(mono_pp)))
            pp_rms = float(np.sqrt(np.mean(mono_pp ** 2)))
            pp_rms_db = 20.0 * np.log10(max(pp_rms, 1e-10))
            log.info(
                "%s: [PREPROCESSING] 전처리 완료 (%.1fms): %d→%d samples "
                "(%.2fs→%.2fs), peak=%.4f, rms=%.4f (%.1f dBFS)",
                _name,
                preprocess_elapsed * 1000,
                len(pcm), len(pcm_processed),
                len(pcm) / sample_rate_hz, len(pcm_processed) / sample_rate_hz,
                pp_peak, pp_rms, pp_rms_db,
            )

            # WAV 파일 저장 (디버깅용: raw + processed)
            _wav_counter += 1
            _save_debug_wav(
                _wav_dir / f"{_wav_counter:04d}_raw.wav",
                pcm, sample_rate_hz,
            )
            _save_debug_wav(
                _wav_dir / f"{_wav_counter:04d}_processed.wav",
                pcm_processed, sample_rate_hz,
            )
            log.info(
                "%s: [PREPROCESSING] WAV 저장: %04d_raw.wav / %04d_processed.wav",
                _name, _wav_counter, _wav_counter,
            )

            state = _AsrState.PROCESSING
            log.info(
                "%s: ▶ PREPROCESSING → PROCESSING  추론 시작",
                _name,
            )

        # ── PROCESSING ────────────────────────────────────────
        elif state == _AsrState.PROCESSING:
            infer_t0 = time.monotonic()
            try:
                log.info(
                    "%s: [PROCESSING] 추론 입력: %d samples (%.2fs), sr=%dHz",
                    _name, len(pcm_processed),
                    len(pcm_processed) / sample_rate_hz, sample_rate_hz,
                )

                result = asr_model.transcribe(pcm_processed, sample_rate_hz=sample_rate_hz)
                infer_elapsed = time.monotonic() - infer_t0

                # 결과 발행
                asr_msg = normalize_message(
                    {
                        "text": result.text,
                        "language": result.language,
                        "confidence": float(result.confidence),
                        "segment_start_ts": segment_start_ts,
                        "segment_end_ts": segment_end_ts,
                        "duration_s": float(result.duration_s),
                    },
                    msg_type="asr_result",
                    stream_ts=segment_latest_ts,
                )
                asr_output_queue.put_nowait(
                    asr_msg, stream_ts=segment_latest_ts, thread_name=_name,
                )

                log.info(
                    "%s: [PROCESSING] ✓ 추론 완료 (%.1fms)  "
                    "구간=[%.1f ~ %.1fs]  결과=\"%s\"  "
                    "언어=%s  신뢰도=%.3f  오디오=%.2fs",
                    _name,
                    infer_elapsed * 1000,
                    segment_start_ts,
                    segment_end_ts,
                    result.text[:120],
                    result.language,
                    result.confidence,
                    result.duration_s,
                )
            except Exception as e:  # pylint: disable=broad-exception-caught
                infer_elapsed = time.monotonic() - infer_t0
                on_system_event(
                    SystemEvent(
                        kind=SystemEventKind.THREAD_DIED,
                        stream_ts=segment_latest_ts,
                        detail={"error": repr(e), "where": _name},
                        thread_name=_name,
                    )
                )
                log.error(
                    "%s: [PROCESSING] ✗ 추론 실패 (%.1fms): %s",
                    _name, infer_elapsed * 1000, e,
                )

            last_asr_end_mono = time.monotonic()
            transcribed += 1

            # 잔여 트리거 flush — 단순히 비우기만 함
            # (class_event는 상태 전환 시에만 발생하므로,
            #  ACTIVE 지속 중에는 큐가 비어있을 수 있음)
            flushed = _flush_trigger_queue(asr_trigger_queue)
            if flushed > 0:
                log.info(
                    "%s: [PROCESSING] 잔여 트리거 %d건 flush",
                    _name, flushed,
                )

            # 항상 재진입 시도 — IDLE에서 쿨다운 후 큐 폴링으로 판단
            _pending_reentry = True  # type: ignore[assignment]
            log.info(
                "%s: [PROCESSING] 쿨다운(%.1fs) 후 음성 지속 여부 확인 예정",
                _name, config.cooldown_seconds,
            )

            # PCM 데이터 명시적 해제 (장시간 실행 시 메모리 절약)
            pcm = None  # type: ignore[assignment]
            pcm_processed = None  # type: ignore[assignment]

            state = _AsrState.IDLE
            log.info(
                "%s: ▶ PROCESSING → IDLE  (총 %d회 처리 완료)",
                _name, transcribed,
            )

            if max_transcriptions is not None and transcribed >= max_transcriptions:
                log.info(
                    "%s: max_transcriptions=%d 도달 → 종료",
                    _name, max_transcriptions,
                )
                break

    log.info("%s: stopped after %d transcriptions", _name, transcribed)


def _save_debug_wav(path: Path, pcm: np.ndarray, sample_rate_hz: int) -> None:
    """디버깅용 WAV 파일 저장."""
    try:
        mono = pcm[:, 0] if pcm.ndim == 2 else pcm
        # float32 → int16
        pcm_i16 = np.clip(mono * 32767.0, -32768, 32767).astype(np.int16)
        with wave.open(str(path), "wb") as wf:
            wf.setnchannels(1)
            wf.setsampwidth(2)
            wf.setframerate(sample_rate_hz)
            wf.writeframes(pcm_i16.tobytes())
    except Exception as e:  # pylint: disable=broad-exception-caught
        log.warning("WAV 저장 실패 (%s): %s", path, e)


def _flush_trigger_queue(q: BoundedDropQueue[dict]) -> int:
    """큐에 남은 메시지를 모두 버린다. 반환: 버린 메시지 수."""
    flushed = 0
    while True:
        try:
            q.get_nowait()
            flushed += 1
        except queue.Empty:
            break
    return flushed
