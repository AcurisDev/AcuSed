# Module Summary — acu_sed

이 문서는 현재 구현된 코드/스크립트 기준으로, 각 모듈의 역할/핵심 함수/주요 I/O/의존 관계를 한눈에 파악하기 위한 요약이다.

- SSoT(요구사항/정책): [docs/prd.md](docs/prd.md), [docs/decision.md](docs/decision.md), [docs/plan.md](docs/plan.md), [docs/todo.md](docs/todo.md)

---

## 1) 전체 아키텍처(현재 구현 범위)

### 핵심 원칙(요약)

- 오디오 데이터는 Queue로 전달하지 않고 RingBuffer로만 공유한다.
- Thread 간 직접 호출 없이, 공유는 RingBuffer/Queue로만 한다.
- 모든 Queue는 bounded이며, full 시 block 금지 + drop 정책으로 실시간 입력을 보호한다.
- 시간축(timebase)은 `stream_ts`(stream 시작 기준 seconds)로 통일한다.

### 데이터 플로우(현재)

1. **AudioSource** (예: `sounddevice`)가 (pcm, stream_ts) 블록을 생성
2. **Audio Input Thread**가 `RingBuffer.append(pcm, stream_ts=...)`로 저장
3. **SED Thread**가 `RingBuffer.read_range(...)`로 window를 읽고 모델 추론
4. **sed_score_queue**에 `sed_score` 메시지(dict)를 발행
5. (미구현) Phase 4/5/6에서 FSM / Event Analyzer / Segment Extractor가 `sed_score_queue` 또는 RingBuffer를 소비

---

## 2) 패키지 엔트리 포인트

### [acu_sed/__init__.py](acu_sed/__init__.py)

- **모듈 역할**: 외부에서 사용하기 좋은 최소 public API re-export.
- **중요 항목**
  - `Settings`
  - `RingBuffer`, `AudioFormat`
  - `SedModel`, `DummySedModel`
  - `OnnxYamnetConfig`, `OnnxYamnetSedModel`
- **주요 I/O**: 직접 I/O 없음(심볼 export).
- **연관 모듈**: [acu_sed/config.py](acu_sed/config.py), [acu_sed/ring_buffer.py](acu_sed/ring_buffer.py), [acu_sed/sed_model.py](acu_sed/sed_model.py), [acu_sed/sed_model_onnx.py](acu_sed/sed_model_onnx.py)

---

## 3) 설정/타입/메시지 스키마

### [acu_sed/config.py](acu_sed/config.py)

- **모듈 역할**: 런타임 파라미터(큐 크기/오디오 포맷/버퍼 용량/SED windowing 등) 정의.
- **중요 클래스**
  - `Settings`
- **중요 필드(예)**
  - 오디오: `audio_sample_rate_hz`, `audio_channels`, `audio_dtype`
  - RingBuffer: `ring_buffer_seconds`
  - SED: `sed_window_seconds`, `sed_hop_seconds`, `sed_score_timestamp`
  - 큐: `sed_score_queue_maxsize`, `event_output_queue_maxsize`, `system_event_queue_maxsize`, `segment_cmd_queue_maxsize`
- **주요 I/O**: (설정값 컨테이너)
- **연관 모듈**: 대부분의 런타임 구성/스모크 스크립트가 `Settings`를 사용

### [acu_sed/types.py](acu_sed/types.py)

- **모듈 역할**: JSON-serializable dict 타입/헬퍼.
- **중요 함수**
  - `require_keys(d, keys)`
  - `set_if_absent(target, key, value)`
- **주요 I/O**: dict 입력/출력
- **연관 모듈**: [acu_sed/messages.py](acu_sed/messages.py)

### [acu_sed/messages.py](acu_sed/messages.py)

- **모듈 역할**: 스레드 간 메시지(dict) 스키마(DEC-003) + 정규화.
- **중요 상수/타입**
  - `SCHEMA_VERSION_V1`
  - `SedScoreMessage`, `SegmentCmd`, `EventMessage`, `SystemEventMessage`
- **중요 함수**
  - `normalize_message(msg, msg_type, stream_ts) -> JsonDict`
- **주요 I/O**
  - 입력: `Mapping[str, Any]`
  - 출력: JSON 가능한 dict (`type`, `schema_version`, `stream_ts` 보장)
- **연관 모듈**: [acu_sed/threads/sed_thread.py](acu_sed/threads/sed_thread.py)

---

## 4) 이벤트/메트릭/큐(실시간 보호 핵심)

### [acu_sed/events.py](acu_sed/events.py)

- **모듈 역할**: 내부 시스템 이벤트 타입 정의(오류/큐 full/스레드 사망 등).
- **중요 항목**
  - `SystemEventKind`: `AUDIO_ERROR`, `AUDIO_FATAL`, `THREAD_DIED`, `QUEUE_FULL`
  - `SystemEvent`: `(kind, stream_ts, detail, thread_name)`
- **주요 I/O**
  - 입력: 이벤트 생성자 파라미터
  - 출력: `SystemEvent` 인스턴스(Queue로 전달 가능)
- **연관 모듈**: [acu_sed/system_bus.py](acu_sed/system_bus.py), [acu_sed/threads/audio_input_thread.py](acu_sed/threads/audio_input_thread.py), [acu_sed/threads/sed_thread.py](acu_sed/threads/sed_thread.py)

### [acu_sed/metrics.py](acu_sed/metrics.py)

- **모듈 역할**: Queue drop 카운터 등 최소 메트릭 저장.
- **중요 클래스**
  - `MetricsRegistry` (`inc_drop_new`, `inc_drop_old`, `snapshot`)
  - `DropMetrics`
- **주요 I/O**: (메모리 내 카운터)
- **연관 모듈**: [acu_sed/queues.py](acu_sed/queues.py), [acu_sed/runtime_wiring.py](acu_sed/runtime_wiring.py)

### [acu_sed/queues.py](acu_sed/queues.py)

- **모듈 역할**: bounded + non-blocking put + drop 정책(DEC-002) 구현.
- **중요 타입/클래스**
  - `DropPolicy`: `DROP_NEW`, `DROP_OLD`
  - `QueueSpec`: `(name, maxsize, drop_policy, emit_queue_full_event)`
  - `BoundedDropQueue[T]`
- **중요 메서드**
  - `put_nowait(item, stream_ts, thread_name) -> bool` (성공/드롭)
  - `get_nowait() -> T`
  - `qsize()`
- **주요 I/O**
  - 입력: item(임의 타입), `stream_ts`
  - 출력: 드롭 여부(bool) / item
  - side-effect: drop metrics 증가, (옵션) `SystemEvent(QUEUE_FULL)` 발행
- **연관 모듈**: [acu_sed/runtime_wiring.py](acu_sed/runtime_wiring.py), [acu_sed/system_bus.py](acu_sed/system_bus.py)

### [acu_sed/system_bus.py](acu_sed/system_bus.py)

- **모듈 역할**: `SystemEvent` 발행/수신 버스(실제로는 내부 bounded queue 래핑).
- **중요 클래스/메서드**
  - `SystemEventBus.emit(event)`
  - `SystemEventBus.try_get() -> Optional[SystemEvent]`
- **주요 I/O**
  - 입력: `SystemEvent`
  - 출력: `SystemEvent` (poll 기반)
- **연관 모듈**: [acu_sed/events.py](acu_sed/events.py), [acu_sed/queues.py](acu_sed/queues.py)

---

## 5) 런타임 wiring / thread 런너

### [acu_sed/runtime_wiring.py](acu_sed/runtime_wiring.py)

- **모듈 역할**: `Settings`를 받아 런타임의 공유 리소스(RingBuffer/Queues/SystemBus/Metrics)를 한 번에 구성.
- **중요 함수/클래스**
  - `build_runtime(settings) -> RuntimeWiring`
  - `RuntimeWiring`: `ring_buffer`, `sed_score_queue`, `segment_cmd_queue`, `event_output_queue`, `system_bus`, `metrics`, `stop_event`
- **주요 I/O**
  - 입력: `Settings`
  - 출력: 런타임 wiring 객체
- **연관 모듈**: [acu_sed/ring_buffer.py](acu_sed/ring_buffer.py), [acu_sed/queues.py](acu_sed/queues.py), [acu_sed/system_bus.py](acu_sed/system_bus.py), [acu_sed/metrics.py](acu_sed/metrics.py)

### [acu_sed/threading_runtime.py](acu_sed/threading_runtime.py)

- **모듈 역할**: thread 공통 컨텍스트/예외 보고용 최소 런너.
- **중요 클래스/타입**
  - `ThreadContext(stop_event)`
  - `ManagedThread` (예외를 `SystemEvent(THREAD_DIED)`로 변환)
- **주요 I/O**
  - 입력: `target(ctx)` callable
  - 출력: thread 실행/조인
- **연관 모듈**: [acu_sed/events.py](acu_sed/events.py)

---

## 6) 오디오 입력(Phase 2)

### [acu_sed/audio_source.py](acu_sed/audio_source.py)

- **모듈 역할**: 오디오 입력 소스 추상화 + `sounddevice` 구현(선택 의존성).
- **중요 항목**
  - `AudioSource`(Protocol): `start(on_block)`, `stop()`
  - `SoundDeviceConfig`
  - `SoundDeviceSource`
- **중요 I/O**
  - callback 시그니처: `on_block(pcm: np.ndarray, stream_ts: float)`
  - pcm shape: `(frames, channels)`
  - stream_ts: monotonic seconds (stream start 기준)
- **연관 모듈**: [acu_sed/threads/audio_input_thread.py](acu_sed/threads/audio_input_thread.py)

### [acu_sed/ring_buffer.py](acu_sed/ring_buffer.py)

- **모듈 역할**: Single-writer / multi-reader PCM 공유 버퍼(시간 기반 read).
- **중요 클래스/메서드**
  - `AudioFormat(sample_rate_hz, channels, dtype)`
  - `RingBuffer.append(pcm, stream_ts)`
  - `RingBuffer.available_window() -> Optional[(oldest_ts, newest_ts)]`
  - `RingBuffer.read_range(start_ts, end_ts, allow_partial=False) -> Optional[np.ndarray]`
- **중요 I/O**
  - 입력 pcm: `(frames, channels)`
  - 출력 pcm: `(frames, channels)` 또는 None
  - 정책: overwrite 허용, window 미존재/유실 시 None 또는 partial
- **연관 모듈**: [acu_sed/threads/audio_input_thread.py](acu_sed/threads/audio_input_thread.py), [acu_sed/threads/sed_thread.py](acu_sed/threads/sed_thread.py)

### [acu_sed/threads/audio_input_thread.py](acu_sed/threads/audio_input_thread.py)

- **모듈 역할**: AudioSource로부터 블록을 받아 RingBuffer에 기록(블로킹 금지).
- **중요 함수/클래스**
  - `run_audio_input_thread(ctx, ring_buffer, source, on_system_event, retry, thread_name)`
  - `RetryPolicy(max_retries, base_backoff_s, max_backoff_s)`
- **주요 I/O**
  - 입력: `AudioSource.start(on_block)`로 받은 pcm 블록
  - 출력: `ring_buffer.append(...)`
  - 이벤트: 예외/장치 오류 시 `SystemEvent(AUDIO_ERROR)` 또는 `AUDIO_FATAL`
- **연관 모듈**: [acu_sed/audio_source.py](acu_sed/audio_source.py), [acu_sed/ring_buffer.py](acu_sed/ring_buffer.py), [acu_sed/events.py](acu_sed/events.py)

---

## 7) SED 모델/스레드(Phase 3)

### [acu_sed/sed_model.py](acu_sed/sed_model.py)

- **모듈 역할**: SED 모델 인터페이스(Protocol) + 더미 모델.
- **중요 항목**
  - `SedModel.predict(pcm, sample_rate_hz) -> dict[str, float]`
  - `DummySedModel`
- **주요 I/O**
  - 입력: window pcm
  - 출력: class_scores dict
- **연관 모듈**: [acu_sed/threads/sed_thread.py](acu_sed/threads/sed_thread.py)

### [acu_sed/sed_model_onnx.py](acu_sed/sed_model_onnx.py)

- **모듈 역할**: ONNX YAMNet 래퍼(onnxruntime 사용)로 `SedModel` 구현.
- **중요 클래스/메서드**
  - `OnnxYamnetConfig(model_path, class_map_path, providers, expected_sample_rate_hz, aggregation)`
  - `OnnxYamnetSedModel.predict(pcm, sample_rate_hz) -> dict[str, float]`
  - `OnnxYamnetSedModel.class_names`
- **주요 I/O**
  - 입력: pcm `(frames, channels)` float32 (mono 또는 multi-channel)
  - 변환: mono waveform `(N,)` float32
  - 출력: `{label: score}` (aggregation: max/mean)
  - 외부 파일: `models/model.onnx`, `models/yamnet_class_map.csv`
- **연관 모듈**: [acu_sed/sed_model.py](acu_sed/sed_model.py), [scripts/smoke_phase3_sed_thread_onnx.py](scripts/smoke_phase3_sed_thread_onnx.py)

### [acu_sed/threads/sed_thread.py](acu_sed/threads/sed_thread.py)

- **모듈 역할**: RingBuffer에서 sliding window로 오디오를 읽고 모델 추론 후 `sed_score` 메시지 발행.
- **중요 클래스/함수**
  - `SedWindowParams(window_seconds, hop_seconds, score_timestamp)`
  - `run_sed_thread(ctx, ring_buffer, model, sed_score_queue, on_system_event, params, ...)`
- **주요 I/O**
  - 입력: `RingBuffer.read_range(window_start_ts, window_end_ts)`
  - 출력: `sed_score_queue.put_nowait(msg, stream_ts=...)`
  - 메시지 내용: `window_start_ts`, `window_end_ts`, `class_scores`, `lag_s` + (DEC-003 공통 필드)
  - 이벤트: 예외 발생 시 `SystemEvent(THREAD_DIED)` 발행(스레드는 계속 실행)
- **연관 모듈**: [acu_sed/ring_buffer.py](acu_sed/ring_buffer.py), [acu_sed/messages.py](acu_sed/messages.py), [acu_sed/events.py](acu_sed/events.py)

---

## 8) 스모크/검증 스크립트

### [scripts/smoke_phase2_live_audio_input.py](scripts/smoke_phase2_live_audio_input.py)

- **역할**: 실제 마이크 입력으로 RingBuffer가 채워지는지 확인 + 무음(RMS/peak) 체크.
- **중요 I/O**
  - 입력: sounddevice 장치/설정 + duration
  - 출력: ring buffer window, peak/rms 출력
  - 실패 조건: AUDIO_FATAL, ring buffer empty, silent audio
- **연관 모듈**: [acu_sed/audio_source.py](acu_sed/audio_source.py), [acu_sed/threads/audio_input_thread.py](acu_sed/threads/audio_input_thread.py), [acu_sed/runtime_wiring.py](acu_sed/runtime_wiring.py)

### [scripts/smoke_phase3_sed_thread.py](scripts/smoke_phase3_sed_thread.py)

- **역할**: 더미 모델 + 합성 입력으로 `run_sed_thread()`가 일정 메시지를 내고 종료되는지 검증.
- **중요 I/O**
  - 입력: 합성 pcm (정해진 샘플)
  - 출력: `sed_score_queue`에 `SMOKE_MAX_WINDOWS`만큼 메시지
- **연관 모듈**: [acu_sed/threads/sed_thread.py](acu_sed/threads/sed_thread.py), [acu_sed/sed_model.py](acu_sed/sed_model.py)

### [scripts/smoke_phase3_sed_thread_onnx.py](scripts/smoke_phase3_sed_thread_onnx.py)

- **역할**: ONNX YAMNet + 합성 입력으로 wiring/추론 경로만 빠르게 확인.
- **중요 I/O**
  - 입력: `--model`, `--labels`, `--max-windows`
  - 출력: `sed_score` 메시지 N개 + 일부 라벨 프린트
- **연관 모듈**: [acu_sed/sed_model_onnx.py](acu_sed/sed_model_onnx.py), [acu_sed/threads/sed_thread.py](acu_sed/threads/sed_thread.py)

### [scripts/smoke_phase3_live_sed_onnx.py](scripts/smoke_phase3_live_sed_onnx.py)

- **역할**: 실제 마이크 스트림에서 Audio Input Thread + ONNX YAMNet SED Thread를 동시에 구동.
- **중요 I/O**
  - 입력: `--duration`, `--device`, `--block-size`, `--model`, `--labels`, `--min-rms`, `--min-peak`
  - 출력: window별 top-k(label, score), top-1 라벨 요약, audio RMS/peak
  - 실패 조건: 메시지 부족, 무음 판정
- **연관 모듈**: [acu_sed/audio_source.py](acu_sed/audio_source.py), [acu_sed/threads/audio_input_thread.py](acu_sed/threads/audio_input_thread.py), [acu_sed/threads/sed_thread.py](acu_sed/threads/sed_thread.py), [acu_sed/sed_model_onnx.py](acu_sed/sed_model_onnx.py)

---

## 9) 리포지토리 내 기타 파일

### [models/model.onnx](models/model.onnx)

- **역할**: YAMNet 계열 ONNX 모델 파일(추론용).
- **I/O**: `OnnxYamnetSedModel`이 `onnxruntime.InferenceSession`으로 로드.

### [models/yamnet_class_map.csv](models/yamnet_class_map.csv)

- **역할**: 클래스 라벨 맵(일반적으로 YAMNet 521 classes).
- **I/O**: `OnnxYamnetSedModel`이 label list로 로드.

### [sample_code/load_onnx.model.txt](sample_code/load_onnx.model.txt)

- **역할**: ONNX 로딩/라벨 파싱 참고용 샘플.

### [torch_test.py](torch_test.py)

- **역할**: Apple MPS에서 Torch 행렬곱 부하 테스트(본 파이프라인과 직접 연관 없음).

---

## 10) “어디를 보면 되나” 빠른 가이드

- **실시간 입력 보호/드롭 정책**: [acu_sed/queues.py](acu_sed/queues.py), [acu_sed/runtime_wiring.py](acu_sed/runtime_wiring.py)
- **오디오 공유(시간 기반 read/write)**: [acu_sed/ring_buffer.py](acu_sed/ring_buffer.py)
- **Phase 3 windowing/메시지 발행**: [acu_sed/threads/sed_thread.py](acu_sed/threads/sed_thread.py), [acu_sed/messages.py](acu_sed/messages.py)
- **YAMNet ONNX 추론 래퍼**: [acu_sed/sed_model_onnx.py](acu_sed/sed_model_onnx.py)
- **실제 마이크에서 end-to-end 확인**: [scripts/smoke_phase3_live_sed_onnx.py](scripts/smoke_phase3_live_sed_onnx.py)
