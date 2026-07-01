# CLAUDE_CHECK.md

## 프로그램 구조 완전 분석 문서

이 문서는 acu_sed 프로젝트의 모든 파일, 클래스, 함수에 대한 상세 설명을 제공합니다.

---

## 프로젝트 개요

**acu_sed**는 YAMNet 기반 실시간 오디오 Sound Event Detection (SED) 시스템입니다.
- CPU (ONNX) 및 NPU (Rockchip RKNN) 백엔드 지원
- 스레드 기반 아키텍처 + 링 버퍼를 통한 효율적인 오디오 스트리밍
- 라이브 마이크 입력 및 파일 재생 지원
- 기본 설정: 16kHz, 0.96s 윈도우, 0.48s 홉

---

## 핵심 설계 원칙

1. **DEC-001**: 모든 타임스탬프는 스트림 시작 이후 경과 시간(초) (`stream_ts`)
2. **DEC-002**: 명시적 큐 백프레셔 정책 (DROP_OLD vs DROP_NEW)
3. **DEC-003**: 모든 메시지는 `type`, `schema_version`, `stream_ts` 필드 보장
4. **링 버퍼 단독 사용**: 오디오 데이터는 큐를 통하지 않고 RingBuffer로만 공유
5. **비블로킹 큐**: 스레드는 절대 블로킹되지 않음; drop 정책 사용

---

## 코어 모듈 상세

### 1. acu_sed/config.py - 런타임 설정

#### 클래스: `Settings` (frozen dataclass)
**목적**: 모든 조정 가능한 파라미터의 중앙 설정

**필드**:

**큐 설정**:
- `sed_score_queue_maxsize: int = 64` - SED 스코어 큐 최대 크기
- `event_output_queue_maxsize: int = 256` - 이벤트 출력 큐 크기
- `system_event_queue_maxsize: int = 256` - 시스템 이벤트 큐 크기
- `segment_cmd_queue_maxsize: int = 512` - 세그먼트 명령 큐 크기 (높은 우선순위)

**스레드 설정**:
- `thread_name_prefix: str = "acu_sed"` - 스레드 이름 접두사

**오디오 포맷**:
- `audio_sample_rate_hz: int = 16000` - 샘플 레이트 (YAMNet 표준)
- `audio_channels: int = 1` - 채널 수 (모노)
- `audio_dtype: str = "float32"` - PCM 데이터 타입

**링 버퍼**:
- `ring_buffer_seconds: float = 10.0` - 링 버퍼 용량 (초)

**SED 스트리밍 (Phase 3)**:
- `sed_window_seconds: float = 0.96` - 분석 윈도우 길이 (YAMNet 기본값)
- `sed_hop_seconds: float = 0.48` - 윈도우 간 홉 크기 (50% 중첩)
- `sed_score_timestamp: str = "window_end"` - 타임스탬프 위치 ("window_end" | "window_mid")

---

### 2. acu_sed/types.py - 타입 정의

#### 타입 앨리어스:
- `JsonScalar = str | int | float | bool | None`
- `JsonValue = JsonScalar | list["JsonValue"] | Dict[str, "JsonValue"]`
- `JsonDict = Dict[str, JsonValue]`

#### 함수:

**`require_keys(d: Mapping, keys: set) -> None`**
- 필수 키 존재 확인
- 누락 시 ValueError 발생

**`set_if_absent(target: MutableMapping, key: str, value: Any) -> None`**
- 키가 없을 때만 값 설정
- 메시지 정규화에 사용

---

### 3. acu_sed/events.py - 시스템 이벤트

#### Enum: `SystemEventKind`
**값**:
- `AUDIO_ERROR` - 복구 가능한 오디오 문제
- `AUDIO_FATAL` - 복구 불가능한 오디오 장애
- `THREAD_DIED` - 스레드 예외 발생
- `QUEUE_FULL` - 큐 과부하 (설정 시 보고)

#### 클래스: `SystemEvent` (frozen dataclass)
**필드**:
- `kind: SystemEventKind` - 이벤트 종류
- `stream_ts: float` - 이벤트 발생 타임스탬프
- `detail: Dict[str, Any]` - 추가 컨텍스트 정보
- `thread_name: Optional[str]` - 발생 스레드 이름

---

### 4. acu_sed/messages.py - 메시지 스키마

#### 상수:
- `SCHEMA_VERSION_V1 = 1` - 현재 스키마 버전

#### 메시지 타입 (TypedDict):

**1. BaseMessage**
- `type: str` - 메시지 타입
- `schema_version: int` - 스키마 버전
- `stream_ts: float` - 스트림 타임스탬프

**2. SedScoreMessage** (sound event detection 결과)
- 기본 필드 (BaseMessage 상속)
- `window_start_ts: float` - 분석 윈도우 시작 시간
- `window_end_ts: float` - 분석 윈도우 종료 시간
- `peak: float` - 피크 진폭 (선형, [-1, 1])
- `rms: float` - RMS 레벨 (선형)
- `peak_dbfs: float` - 피크 dBFS
- `rms_dbfs: float` - RMS dBFS
- `class_scores: Dict[str, float]` - 클래스별 스코어 {클래스명: 점수}
- `lag_s: float` - 추론 지연 시간 (초)

**3. SegmentCmd** (오디오 세그먼트 명령)
- `segment_type: Literal["speech"]` - 세그먼트 종류
- `start_ts: float` - 세그먼트 시작 시간
- `end_ts: float` - 세그먼트 종료 시간
- `reason: str` - 세그먼트 생성 이유
- `meta: Dict[str, Any]` - 메타데이터

**4. EventMessage** (고수준 이벤트)
- `event_name: str` - 이벤트 이름
- `state: Literal["start", "end", "pulse"]` - 이벤트 상태
- `score: float` - 이벤트 스코어
- `meta: Dict[str, Any]` - 메타데이터

**5. SystemEventMessage** (시스템 에러/경고)
- `kind: str` - SystemEventKind 값
- `detail: Dict[str, Any]` - 상세 정보

#### 함수:

**`normalize_message(msg: Mapping[str, Any], *, msg_type: str, stream_ts: float) -> JsonDict`**
- DEC-003 규약: 공통 필드 보장
- `type`, `schema_version`, `stream_ts` 필드 자동 추가
- 스레드 간 메시지 전달 전 필수 호출

---

### 5. acu_sed/ring_buffer.py - PCM 링 버퍼

#### 클래스: `AudioFormat` (frozen dataclass)
**필드**:
- `sample_rate_hz: int` - 샘플 레이트
- `channels: int` - 채널 수
- `dtype: np.dtype` - 데이터 타입

#### 클래스: `RingBuffer`
**목적**: 단일 작성자/다중 읽기자 원형 버퍼

**생성자**:
- `audio_format: AudioFormat` - 오디오 포맷
- `capacity_seconds: float` - 버퍼 용량 (초 단위)

**속성**:
- `audio_format: AudioFormat` - 오디오 포맷 (읽기 전용)
- `capacity_samples: int` - 버퍼 용량 (샘플 수)

**메서드**:

**`append(pcm: np.ndarray, *, stream_ts: float) -> None`**
- PCM 블록 추가
- `pcm` 형태: `(frames, channels)` float32
- `stream_ts`: pcm[0] 시작 타임스탬프
- 비블로킹, 빠른 실행 (오디오 콜백에서 호출)
- 자동 래핑 처리

**`read_range(start_ts: float, end_ts: float, *, allow_partial: bool = False) -> Optional[np.ndarray]`**
- [start_ts, end_ts) 범위 PCM 읽기
- 반환: `(frames, channels)` ndarray 또는 None
- `allow_partial=False`: 데이터 누락 시 None 반환
- `allow_partial=True`: 사용 가능한 부분만 반환

**`available_window() -> Optional[tuple[float, float]]`**
- 현재 사용 가능한 (oldest_ts, newest_ts) 반환
- 버퍼 비어있으면 None

**스레드 안전성**:
- 짧은 락으로 메타데이터 보호
- 읽기/쓰기는 블로킹하지 않음
- 자동 오버라이트 처리

---

### 6. acu_sed/queues.py - 바운드 드롭 큐

#### Enum: `DropPolicy`
- `DROP_NEW` - 큐 풀 시 새 아이템 드롭
- `DROP_OLD` - 큐 풀 시 오래된 아이템 드롭하고 새 아이템 추가

#### 클래스: `QueueSpec` (frozen dataclass)
**필드**:
- `name: str` - 큐 이름
- `maxsize: int` - 최대 크기
- `drop_policy: DropPolicy` - 드롭 정책
- `emit_queue_full_event: bool` - 큐 오버플로우 시 SystemEvent 발생 여부

#### 클래스: `BoundedDropQueue[T]`
**목적**: DEC-002 규약 구현 - 비블로킹 바운드 큐

**메서드**:

**`qsize() -> int`**
- 현재 큐 크기 반환

**`get_nowait() -> T`**
- 비블로킹 아이템 가져오기
- 비어있으면 `queue.Empty` 예외 발생

**`put_nowait(item: T, stream_ts: float, thread_name: Optional[str]) -> bool`**
- 비블로킹 아이템 추가
- 반환: True (성공), False (드롭됨)
- 큐 풀 시 drop_policy에 따라 동작
- SystemEvent 발생 (설정 시)
- 절대 블로킹하지 않음

---

### 7. acu_sed/metrics.py - 성능 추적

#### 클래스: `DropMetrics` (dataclass)
**필드**:
- `dropped_new: int` - DROP_NEW로 드롭된 횟수
- `dropped_old: int` - DROP_OLD로 드롭된 횟수

#### 클래스: `MetricsRegistry`
**목적**: 큐별 드롭 통계 수집

**메서드**:

**`inc_drop_new(name: str, n: int = 1) -> None`**
- 새 아이템 드롭 카운트 증가

**`inc_drop_old(name: str, n: int = 1) -> None`**
- 오래된 아이템 드롭 카운트 증가

**`snapshot() -> Dict[str, DropMetrics]`**
- 스레드 안전 스냅샷 반환

---

### 8. acu_sed/system_bus.py - 이벤트 버스

#### 클래스: `SystemEventBus`
**목적**: 중앙 집중식 시스템 이벤트 큐

**생성자**:
- `maxsize: int` - 큐 최대 크기 (기본 256)

**속성**:
- `queue: BoundedDropQueue[SystemEvent]` - DROP_OLD 정책

**메서드**:

**`emit(event: SystemEvent) -> None`**
- 시스템 이벤트 발행

**`try_get() -> Optional[SystemEvent]`**
- 비블로킹 이벤트 수신
- 없으면 None 반환

---

### 9. acu_sed/runtime_wiring.py - 런타임 팩토리

#### 클래스: `RuntimeWiring` (frozen dataclass)
**목적**: 모든 공유 런타임 상태 보유

**필드**:
- `stop_event: threading.Event` - 전역 종료 신호
- `metrics: MetricsRegistry` - 메트릭 레지스트리
- `system_bus: SystemEventBus` - 시스템 이벤트 버스
- `ring_buffer: RingBuffer` - 공유 오디오 저장소
- `sed_score_queue: BoundedDropQueue[dict]` - SED 스코어 큐 (DROP_OLD)
- `segment_cmd_queue: BoundedDropQueue[dict]` - 세그먼트 명령 큐 (DROP_NEW)
- `event_output_queue: BoundedDropQueue[dict]` - 이벤트 출력 큐 (DROP_OLD)

#### 함수: `build_runtime(settings: Settings) -> RuntimeWiring`
**목적**: 일관된 Settings로 모든 컴포넌트 생성 및 연결

**동작**:
1. stop_event, metrics, system_bus 생성
2. RingBuffer 생성 (settings의 오디오 포맷 사용)
3. 각 큐 생성 (적절한 drop_policy 설정)
4. RuntimeWiring 객체로 패키징하여 반환

---

### 10. acu_sed/threading_runtime.py - 스레드 관리

#### 클래스: `ThreadContext` (frozen dataclass)
**필드**:
- `stop_event: threading.Event` - 모든 스레드 함수에 제공

#### 클래스: `ManagedThread`
**목적**: 예외 처리를 포함한 안전한 스레드 실행

**생성자 파라미터**:
- `name: str` - 스레드 이름
- `target: Callable[[ThreadContext], None]` - 스레드 진입점
- `stop_event: threading.Event` - 종료 신호
- `on_system_event: Callable[[SystemEvent], None] | None` - 시스템 이벤트 핸들러
- `daemon: bool` - 데몬 스레드 여부

**동작**:
- target 함수를 래핑하여 예외 캐치
- 예외 발생 시 `SystemEvent(kind=THREAD_DIED)` 발생
- 프로세스 유지 (supervisor가 결정)

**메서드**:
- `start()` - 스레드 시작
- `join(timeout: float | None)` - 스레드 대기
- `is_alive() -> bool` - 스레드 실행 상태

---

### 11. acu_sed/audio_source.py - 오디오 입력 추상화

#### 타입: `OnAudioBlock = Callable[[np.ndarray, float], None]`
- PCM 블록: 형태 `(frames, channels)`
- 타임스탬프: stream_ts (스트림 시작 이후 초)

#### 프로토콜: `AudioSource`
**메서드**:
- `start(on_block: OnAudioBlock) -> None` - 스트리밍 시작
- `stop() -> None` - 스트리밍 중지

#### 클래스: `SoundDeviceConfig` (frozen dataclass)
**필드**:
- `sample_rate_hz: int` - 샘플 레이트
- `channels: int` - 채널 수
- `dtype: str = "float32"` - 데이터 타입
- `block_size: int = 1024` - 블록 크기
- `device: int | None` - sounddevice 장치 ID

#### 클래스: `SoundDeviceSource` (AudioSource 구현)
**목적**: sounddevice 라이브러리를 통한 라이브 마이크 입력

**생성자**:
- `config: SoundDeviceConfig`

**메서드**:

**`start(on_block: OnAudioBlock) -> None`**
- 마이크 입력 스트림 시작
- 비블로킹 콜백으로 on_block 호출
- 스트림 시작 시점 기준 모노토닉 시간 추적

**`stop() -> None`**
- 스트림 중지

---

### 12. acu_sed/audio_levels.py - 오디오 메트릭

#### 클래스: `AudioLevels` (frozen dataclass)
**필드**:
- `peak: float` - 피크 진폭 [-1, 1]
- `rms: float` - RMS 레벨
- `peak_dbfs: float` - dBFS (최소값 -120)
- `rms_dbfs: float` - dBFS (최소값 -120)

#### 함수:

**`compute_audio_levels(pcm: np.ndarray) -> AudioLevels`**
- PCM에서 오디오 레벨 계산
- 1D, 2D 또는 재형성된 배열 처리
- 채널을 모노로 축소 (평균)
- 선형 도메인 사용 ([-1, 1] 가정)

**`_dbfs(x: float, floor_db: float = -120.0, eps: float = 1e-12) -> float`**
- 선형 진폭을 dBFS로 변환
- floor 클리핑 적용

---

### 13. acu_sed/sed_model.py - 모델 인터페이스

#### 프로토콜: `SedModel`
**목적**: Sound Event Detection 모델 인터페이스 정의

**메서드**:
**`predict(pcm: np.ndarray, *, sample_rate_hz: int) -> dict[str, float]`**
- 입력: `(frames, channels)` float32 PCM
- 출력: 클래스 레이블 → 스코어 매핑 (규약: [0, 1])

#### 클래스: `DummySedModel` (frozen dataclass, SedModel 구현)
**목적**: 테스트/와이어링용 결정론적 스텁 모델

**필드**:
- `class_name: str = "sed_dummy"` - 더미 클래스 이름

**메서드**:
- `predict(...)` - 항상 `{"sed_dummy": 0.0}` 반환

---

### 14. acu_sed/sed_model_onnx.py - ONNX 추론

#### 클래스: `OnnxYamnetConfig` (frozen dataclass)
**목적**: 전체 waveform 입력 YAMNet ONNX 모델 설정

**필드**:
- `model_path: Path` - ONNX 파일 위치
- `class_map_path: Optional[Path]` - CSV: index, display_name, class_name
- `providers: Sequence[str] = ("CPUExecutionProvider",)` - ONNX 실행 프로바이더
- `expected_sample_rate_hz: int = 16000` - 기대 샘플 레이트
- `expected_num_samples: Optional[int]` - 고정 길이로 패드/트림 (옵션)
- `force_batch_dim: bool = False` - 항상 (1, N) 형태로 변환
- `aggregation: str = "max"` - 프레임 스코어 결합 방법 ("max" | "mean")

#### 클래스: `OnnxYamnetLogMelConfig` (frozen dataclass)
**목적**: Log-mel 입력 YAMNet ONNX 모델 설정 (DSP 분리)

**필드**:
- `model_path: Path` - Log-mel 입력 CNN 모델
- `frontend_model_path: Path` - 상수 추출용 waveform ONNX
- `class_map_path: Optional[Path]`
- `providers: Sequence[str] = ("CPUExecutionProvider",)`
- `expected_sample_rate_hz: int = 16000`
- `force_batch_dim: bool = False` - (1, 96, 64) 형태
- `streaming_hop_seconds: float = 0.48` - YamnetLogMelStreamer용

#### 클래스: `OnnxYamnetSedModel` (SedModel 구현)
**목적**: 전체 waveform 입력 ONNX 모델 래퍼

**생성자**:
- `cfg: OnnxYamnetConfig`

**주요 메서드**:

**`__init__(cfg: OnnxYamnetConfig)`**
- ONNX 세션 로드
- 입력/출력 메타데이터 추출
- 클래스 맵 로드 (CSV)

**`predict(pcm: np.ndarray, *, sample_rate_hz: int) -> dict[str, float]`**
- Waveform 준비 (모노, 패드/트림, dtype)
- 동적/고정 형태 처리 (재시도)
- (T, C) 스코어를 1D로 집계
- {class_name: score, ...} 반환

#### 클래스: `OnnxYamnetLogMelSedModel` (SedModel 구현)
**목적**: Log-mel 입력 CNN ONNX 모델 래퍼

**생성자**:
- `cfg: OnnxYamnetLogMelConfig`

**주요 메서드**:

**`__init__(cfg: OnnxYamnetLogMelConfig)`**
- Log-mel 입력 CNN ONNX 로드
- YamnetLogMelStreamer 생성 (스트리밍 log-mel 재사용)
- 더미 OnnxYamnetSedModel에서 클래스 맵 파싱

**`predict(pcm: np.ndarray, *, sample_rate_hz: int) -> dict[str, float]`**
- PCM → 모노 변환
- 스트리머를 통한 log-mel 계산
- CNN ONNX에 피드
- 프로파일링: 호출별 타이밍 (wave, logmel, infer, post)
- 환경 변수:
  - `ACU_PROFILE_EVERY=N`: N번째마다 통계 출력
  - `ACU_LOGMEL_STATS_EVERY=N`: 스트리머 통계 출력

---

### 15. acu_sed/sed_model_rknn.py - Rockchip NPU 추론

#### 클래스: `RknnYamnetLogMelConfig` (frozen dataclass)
**목적**: RKNN INT8 양자화 모델 설정

**필드**:
- `model_path: Path` - .rknn 모델 파일
- `frontend_model_path: Path` - 상수 추출용 원본 ONNX
- `class_map_path: Optional[Path]`
- `expected_sample_rate_hz: int = 16000`
- `force_batch_dim: bool = False` - (1, 96, 64) 형태
- `streaming_hop_seconds: float = 0.48`
- `core_mask: Optional[int]` - 플랫폼별 NPU 코어 선택

#### 클래스: `RknnYamnetLogMelSedModel` (SedModel 구현)
**목적**: Rockchip NPU를 통한 YAMNet SED 래퍼

**요구사항**:
- `rknnlite.api.RKNNLite` (`pip install rknn-toolkit-lite2`)
- `/dev/rknpu*` 장치 노드

**주요 메서드**:

**`__init__(cfg: RknnYamnetLogMelConfig)`**
- .rknn 모델 로드
- 런타임 초기화
- 옵션 core_mask 처리 (버전별 API)
- YamnetLogMelStreamer 생성

**`predict(pcm: np.ndarray, *, sample_rate_hz: int) -> dict[str, float]`**
- PCM → log-mel (스트리밍)
- RKNN 추론
- 복원력: (1, 96, 64) → (96, 64) 자동 재시도
- 프로파일링: 호출별 타이밍 + NPU 마이크로초
- 환경 변수: `ACU_PROFILE_EVERY=N`

---

### 16. acu_sed/logmel_frontend.py - Log-Mel DSP 프론트엔드

#### 클래스: `YamnetFrontendConfig` (frozen dataclass)
**필드**:
- `model_path: Path` - 상수 추출용 원본 ONNX
- `sample_rate_hz: int = 16000`
- `patch_samples: int = 15600` - 0.975s @ 16kHz
- `stft_frame_length: int = 400`
- `stft_frame_step: int = 160`
- `fft_length: int = 512`
- `mel_bins: int = 64`
- `log_epsilon: float = 1e-3` - log 안정화

#### 클래스: `YamnetFrontendWeights` (frozen dataclass)
**필드**:
- `rfft_const: ndarray` - 형태 (2, 257, 512) [real, imag]
- `rfft_const_t: ndarray` - 형태 (2, 512, 257) [전치된 matmul용]
- `window: ndarray` - 형태 (400,) [Hann 윈도우]
- `mel_weights: ndarray` - 형태 (257, 64) [mel 필터뱅크]

#### 주요 함수:

**`_load_weights(model_path: str) -> YamnetFrontendWeights`**
- ONNX 로드, 프론트엔드 상수 추출
- `@lru_cache(maxsize=8)`로 캐싱
- 초기화자 네이밍 폴백 로직

**`yamnet_log_mel_from_waveform(pcm, sample_rate_hz=16000, model_path, backend=None) -> ndarray`**
- PCM → (96, 64) log-mel 변환
- 백엔드: "fft" (NumPy FFT, 기본) 또는 "matmul" (상수 matmul 기반)
- 환경 변수: `ACU_LOGMEL_BACKEND`

**`_compute_logmel_from_patch_fft(patch, cfg, w) -> ndarray`**
- 핫 패스: 프레임 → 윈도우 → FFT → 크기 → mel → log

**`_compute_logmel_from_patch_matmul(patch, cfg, w) -> ndarray`**
- 대안: 프레임 → 윈도우 → matmul 기반 RFFT (느리지만 결정론적)

**`_frame_signal(x, frame_length, frame_step, num_frames) -> ndarray`**
- NumPy stride tricks로 제로 카피 프레이밍

**`_extract_patch(x, patch_samples) -> ndarray`**
- 정확한 패치 크기로 패드 또는 트림 (스트리밍 친화적)

#### 클래스: `YamnetLogMelStreamer`
**목적**: 연속 윈도우 간 중첩 프레임 재사용으로 연산 감소

**생성자 파라미터**:
- `model_path: Path`
- `sample_rate_hz: int = 16000`
- `hop_seconds: float = 0.48` - SED 홉 크기
- `backend: str | None` - "fft" 또는 "matmul"

**주요 속성**:
- `_hop_samples`: 홉당 샘플 수
- `_hop_frames`: 홉당 프레임 수 (stft_frame_step에 정렬된 경우)
- `_prev_patch, _prev_logmel, _prev_wave`: 중첩 추적을 위한 상태
- `_calls, _fast_calls, _full_calls`: 통계
- `_last_mode, _last_fallback_reason`: 디버그 정보

**메서드**:

**`compute_from_waveform(pcm: ndarray) -> ndarray`**
- 빠른 경로: 중첩 검증, 오래된 프레임 재사용, 테일 계산
- 전체 경로: 콜드 스타트 또는 미스매치 시 전체 (96, 64) 재계산
- 폴백 이유: cold_start, hop_not_aligned, shape_mismatch, overlap_mismatch, invalid_hop_samples
- 테일의 패딩 유도 프레임 손상 처리

**`stats() -> dict[str, object]`**
- 반환: backend, calls, fast_calls, full_calls, fast_rate, last_mode, last_fallback_reason, hop_samples, hop_frames

**`reset() -> None`**
- 내부 상태 초기화

**성능**:
- 표준 0.48s 홉에서 빠른 경로 ~5배 빠름
- 미스매치 시 전체 계산으로 폴백

---

## 스레드 구현

### 17. acu_sed/threads/audio_input_thread.py - 오디오 캡처

#### 클래스: `RetryPolicy` (frozen dataclass)
**필드**:
- `max_retries: int = 5` - 최대 재시도 횟수
- `base_backoff_s: float = 0.25` - 기본 백오프 시간 (초)
- `max_backoff_s: float = 5.0` - 최대 백오프 시간 (초)

#### 함수: `run_audio_input_thread(...)`
**파라미터**:
- `ctx: ThreadContext`
- `ring_buffer: RingBuffer`
- `source: AudioSource`
- `on_system_event: Callable[[SystemEvent], None]`
- `retry: RetryPolicy = RetryPolicy()`
- `thread_name: Optional[str] = None`

**동작**:

**메인 루프**:
- `source.start(on_block)` 호출 (콜백 제공)
- 콜백이 링 버퍼에 PCM 작성 (비블로킹)
- `ctx.stop_event` 모니터링하여 종료
- 실행 중 0.05초마다 폴링

**에러 처리**:
- 콜백 에러 → `SystemEvent(AUDIO_ERROR)` 발생
- source.start() 에러 → 지수 백오프 재시도
- 최대 재시도 초과 → `SystemEvent(AUDIO_FATAL)` 발생
- 백오프 공식: `base * 2^(attempt-1)`, max_backoff_s로 제한

**정리**:
- 항상 `source.stop()` 호출

---

### 18. acu_sed/threads/sed_thread.py - SED 처리

#### 클래스: `SedWindowParams` (frozen dataclass)
**필드**:
- `window_seconds: float` - 윈도우 지속 시간
- `hop_seconds: float` - 윈도우 간 홉
- `score_timestamp: str = "window_end"` - 타임스탬프 모드 ("window_end" | "window_mid")

#### 함수: `_score_ts(start_ts: float, end_ts: float, mode: str) -> float`
- "window_mid" → `(start + end) / 2`
- "window_end" → `end`

#### 함수: `run_sed_thread(...)`
**파라미터**:
- `ctx: ThreadContext`
- `ring_buffer: RingBuffer`
- `model: SedModel`
- `sed_score_queue: BoundedDropQueue`
- `on_system_event: Callable[[SystemEvent], None]`
- `params: SedWindowParams`
- `thread_name: Optional[str] = None`
- `poll_sleep_s: float = 0.01`
- `max_windows: Optional[int] = None` - 유한 테스트 모드

**동작**:

**메인 루프**:
1. `ring_buffer.available_window()` 폴링 (oldest_ts, newest_ts)
2. 전체 윈도우 사용 가능할 때까지 대기 (poll_sleep_s로 sleep)
3. `ring_buffer.read_range(window_start, window_end)`로 PCM 읽기
4. `model.predict(pcm, sample_rate_hz)` 호출 → 스코어
5. `compute_audio_levels(pcm)` 계산 (peak, rms, dbfs)
6. `sed_score` 메시지를 큐에 발행
7. 홉만큼 윈도우 이동

**재동기화 로직**:
- `window_start < oldest_ts` → 앞으로 점프, 따라잡기
- 요청한 윈도우가 오버라이트됨 → 재시도 또는 재동기화
- 크래시 없이 우아한 처리

**메시지 포맷** (정규화됨):
```python
{
  "type": "sed_score",
  "schema_version": 1,
  "stream_ts": <msg_ts>,
  "window_start_ts": <float>,
  "window_end_ts": <float>,
  "peak": <float>,
  "rms": <float>,
  "peak_dbfs": <float>,
  "rms_dbfs": <float>,
  "class_scores": {<class>: <score>, ...},
  "lag_s": <float>  # newest_ts - msg_ts
}
```

**에러 처리**:
- 추론 중 예외 → `SystemEvent(THREAD_DIED)` 발생, 계속 실행
- `max_windows` 도달 또는 stop_event 설정될 때까지 종료하지 않음

**종료**:
- `ctx.stop_event.is_set()` → 우아한 종료
- `max_windows` 도달 → 유한 테스트 모드

---

## 스모크 테스트 스크립트

### 19. scripts/smoke_phase3_sed_thread.py
**목적**: 결정론적 SED 스레드 테스트

**동작**:
- 가짜 오디오 생성: 10Hz에서 3초 동안 30 샘플
- 1초 윈도우, 0.5초 홉 설정
- max_windows=4로 SED 스레드에 피드
- 4개의 sed_score 메시지 수신 확인
- 메시지 타입, schema_version, 타임스탬프 순서 검증

---

### 20. scripts/smoke_phase3_live_sed_onnx.py
**목적**: 라이브 마이크 + ONNX 추론

**주요 기능**:
- Conda libstdc++ 프리로딩 (aarch64 호환성)
- BLAS 스레드 설정 (`ACU_BLAS_THREADS`)
- CLI 인수:
  - `--duration`: 녹음 지속 시간 (초)
  - `--model`: ONNX 모델 경로
  - `--logmel-model`: Log-mel 입력 ONNX
  - `--frontend-model`: Waveform ONNX (상수용)
  - `--labels`: 클래스 맵 CSV
  - `--backend`: "onnx" 또는 "rknn"
  - `--rknn-model`: RKNN 모델 경로
  - `--min-peak`, `--min-rms`: 오디오 임계값 필터
  - `--device`: 오디오 장치 인덱스
  - `--block-size`: 오디오 블록 크기
  - `--top-k`: 출력할 상위 클래스 수
- 오디오 입력 스레드 + SED 스레드 실행
- 실시간 스코어, 타이밍, 이벤트 출력

---

### 21. scripts/smoke_phase3_file_sed_onnx.py
**목적**: WAV 파일 스트리밍 + ONNX 추론

**기능**:
- WAV 파일 읽기 (scipy.io.wavfile 또는 soundfile)
- 16kHz 모노로 리샘플링 (scipy.signal.resample_poly)
- int16 PCM 의미론 강제 (양자화)
- 링 버퍼에 블록 스트리밍
- 라이브와 동일한 스레딩/추론
- CLI 인수:
  - `--wav`: WAV 파일 경로
  - `--backend`: "onnx" 또는 "rknn"
  - `--start-offset`: 시작 오프셋 (초)
  - `--duration`: 재생 지속 시간 (초)
  - `--no-realtime`: 실시간 페이싱 건너뛰기
  - `--speed`: 속도 배수 (--realtime과 함께)
- 기본적으로 비실시간

---

### 22. scripts/smoke_phase3_sed_thread_onnx.py
**목적**: 결정론적 ONNX 통합 테스트

**동작**:
- ONNX 모델 로드
- SED 스레드에 가짜 오디오 피드
- 출력에서 클래스 스코어 검증

---

### 23. scripts/smoke_logmel_input_onnx.py
**목적**: Log-mel 입력 ONNX 추론 테스트

**동작**:
- Python에서 log-mel 계산
- log-mel 입력 ONNX 모델에 피드
- 출력 형태 및 값 검증

---

### 24. scripts/smoke_logmel_preprocess_matches_onnx.py
**목적**: Python log-mel이 ONNX와 일치하는지 검증

**동작**:
- log-mel을 두 가지 방법으로 계산:
  1. Python logmel_frontend
  2. 임베디드 DSP를 가진 Waveform ONNX
- 수치적 근접성 단언

---

### 25. scripts/bench_logmel_frontend.py
**목적**: Log-mel 스트리머 성능 벤치마크

**동작**:
- FFT vs matmul 백엔드 측정
- 반복/초, 타이밍 분석 보고

---

## 모델 생성 스크립트

### 26. scripts/make_fixed_yamnet_onnx.py
**목적**: 동적 waveform ONNX를 고정 형태로 변환

**입력**: model.onnx (가변 길이 waveform)
**출력**: model_fixed_15360.onnx (고정 입력 형태)
**용도**: 정적 형태가 필요한 NPU 툴체인

**CLI 인수**:
- `--input`: 입력 ONNX 경로
- `--output`: 출력 ONNX 경로
- `--num-samples`: 샘플 수 (예: 15360)
- `--batch`: 명시적 배치 차원 추가
- `--batch-outputs`: 출력도 배치 차원 포함
- `--freeze-outputs`: 출력 형태 고정

---

### 27. scripts/make_logmel_input_yamnet_onnx.py
**목적**: DSP와 추론 분리; log-mel 입력 CNN 추출

**입력**: model_fixed_15360.onnx
**출력**: model_logmel_in_96x64.onnx
**동작**:
- log-mel DSP 연산 제거 (프레임, FFT, mel, log)
- CNN 분류기만 유지
- 입력: (96, 64) log-mel 특징
**용도**: NPU 드라이버가 복잡한 DSP 연산을 지원하지 않을 때

**CLI 인수**:
- `--input`: 입력 ONNX 경로
- `--output`: 출력 ONNX 경로
- `--batch`: (1, 96, 64) 형태
- `--freeze-outputs`: 출력 형태 고정

---

### 28. scripts/make_fixed_yamnet_rknn_int8.py
**목적**: INT8 양자화된 RKNN 모델 생성

**입력**: model_fixed_15360.onnx, 캘리브레이션 데이터셋
**출력**: model_fixed_15360_rk3588_int8.rknn
**요구사항**:
- `rknn-toolkit2` (x86_64 Linux 전용)
- INT8 양자화 수행
- 특정 아키텍처 타겟팅 (rk3588 등)
- 캘리브레이션용 데이터셋 사용

**CLI 인수**:
- `--onnx`: 입력 ONNX 경로
- `--dataset`: 데이터셋 텍스트 파일 (각 줄에 .npy 경로)
- `--target`: 타겟 플랫폼 (rk3588, rk3576 등)
- `--output`: 출력 RKNN 경로
- `--input-name`: 입력 텐서 이름 (옵션)
- `--input-shape`: 입력 형태 (옵션)

---

### 29. scripts/check_rknn_input_pipeline.py
**목적**: RKNN 입력 파이프라인 정확성 검증

**동작**:
- RKNN 추론 출력을 ONNX 베이스라인과 비교
- log-mel 스트리머 출력 정렬 테스트
- 양자화 문제 디버깅에 유용

**CLI 인수**:
- `--verify-onnx-frontend`: ONNX 프론트엔드 검증
- `--compare-to-onnx`: ONNX와 비교
- `--iters`: 반복 횟수
- `--dump-dir`: 텐서 덤프 디렉토리
- `--rknn-input-mode`: "float" 또는 "quant_auto"
- `--rknn-dequant-output`: 출력 역양자화

---

### 30. scripts/compare_profile_logs.py
**목적**: 두 백엔드의 프로파일링 출력 분석

**동작**:
- `[ACU profile]` 로그 라인 파싱
- ONNX vs RKNN 성능 메트릭 비교
- 평균, 중앙값, p90, 속도 향상 출력

**CLI 인수**:
- `--onnx-log`: ONNX 프로파일 로그 파일
- `--rknn-log`: RKNN 프로파일 로그 파일

---

### 31. scripts/smoke_phase2_live_audio_input.py
**목적**: 오디오 입력 스레드 단독 테스트

**동작**:
- 지정된 시간 동안 라이브 마이크 캡처
- 링 버퍼 채워짐 검증
- 추론 없음

---

### 32. scripts/rknn_test.py
**목적**: 간단한 RKNN 모델 테스트

**동작**:
- .rknn 파일 로드
- 합성 log-mel 입력으로 추론 실행
- 출력 형태 확인

---

## 유틸리티 스크립트

### 33. make_feature_label.py - 데이터셋 처리
**목적**: RKNN 양자화를 위한 레이블된 오디오 데이터셋 생성

**주요 함수**:

**`_resample_to_16k(x: ndarray, src_sr: int) -> ndarray`**
- PCM을 16kHz로 리샘플링
- scipy polyphase 또는 선형 보간 폴백

**`_quantize_to_int16_and_back(x: ndarray) -> ndarray`**
- 16비트 PCM 의미론 강제 적용

**기타 기능**:
- 오디오 파일 I/O
- 레이블링
- RKNN 캘리브레이션용 데이터셋 생성

---

## 주요 디자인 패턴

### 1. 프로토콜 기반 추상화
- `AudioSource`: 유연한 입력 (마이크, 파일, 테스트 생성기)
- `SedModel`: 플러그 가능한 백엔드 (ONNX, RKNN, Dummy)

### 2. 스트리밍 최적화
- `YamnetLogMelStreamer`: 중첩 STFT 프레임 재사용
- 표준 0.48초 홉에서 빠른 경로 ~5배 빠름
- 미스매치 시 전체 계산으로 폴백

### 3. 바운드 백프레셔
- `BoundedDropQueue`: 실시간 스레드에서 블로킹 없음
- DROP_OLD (최신 유지) - 스코어용
- DROP_NEW (오래된 것 유지) - 명령용
- 메트릭이 드롭 추적

### 4. 프로파일링 및 텔레메트리
- 타이밍: wave 준비, log-mel, ONNX/RKNN, 후처리
- 런타임 설정을 위한 환경 변수
- 호출별 통계를 stderr에 로깅

### 5. 우아한 성능 저하
- 오디오 입력: 지수 백오프, N번 재시도 후 치명적
- SED 추론: 예외 → SystemEvent, 계속 진행
- 재동기화: 버퍼 오버라이트 시 사용 가능한 가장 오래된 것으로 점프

### 6. 스레드 안전성
- 링 버퍼: 최소 락 범위 (메타데이터만)
- 큐: 비블로킹 put_nowait
- 메트릭: 스냅샷용 락
- 모든 공유 상태는 원자적으로 액세스

---

## 환경 변수

| 변수 | 목적 | 예시 |
|------|------|------|
| `ACU_BLAS_THREADS` | BLAS/OpenMP 스레드 수 | 1 (기본), "auto" |
| `ACU_LOGMEL_BACKEND` | Log-mel 계산 방법 | "fft" (기본), "matmul" |
| `ACU_PROFILE_EVERY` | 프로파일링 간격 | 10, 100 (미설정 시 비활성화) |
| `ACU_LOGMEL_STATS_EVERY` | LogMel 스트리머 통계 간격 | 10 (미설정 시 비활성화) |
| `CONDA_PREFIX` | libstdc++ 프리로딩용 | 자동 감지 |
| `LD_LIBRARY_PATH` | 라이브러리 검색 경로 | logmel_frontend에서 보강 |

---

## 기본 설정 (Settings)

| 파라미터 | 값 | 목적 |
|---------|-----|------|
| `audio_sample_rate_hz` | 16000 | YAMNet 표준 |
| `audio_channels` | 1 | 모노 |
| `audio_dtype` | "float32" | 부동소수점 PCM |
| `ring_buffer_seconds` | 10.0 | 160k 샘플 용량 |
| `sed_window_seconds` | 0.96 | YAMNet 0.96초 패치 |
| `sed_hop_seconds` | 0.48 | 50% 중첩 |
| `sed_score_timestamp` | "window_end" | 타임스탬프 의미론 |
| `sed_score_queue_maxsize` | 64 | 최신 스코어만 |
| `segment_cmd_queue_maxsize` | 512 | 명령 우선순위 |
| `system_event_queue_maxsize` | 256 | 에러 이벤트 |

---

## 파일 구조

```
acu_sed/
├── __init__.py                    # 공개 API 내보내기
├── config.py                      # Settings dataclass
├── types.py                       # JSON 유틸리티
├── events.py                      # SystemEventKind, SystemEvent
├── messages.py                    # 메시지 스키마, normalize_message()
├── ring_buffer.py                 # RingBuffer, AudioFormat
├── queues.py                      # BoundedDropQueue, DropPolicy
├── metrics.py                     # MetricsRegistry, DropMetrics
├── system_bus.py                  # SystemEventBus
├── runtime_wiring.py              # RuntimeWiring, build_runtime()
├── threading_runtime.py           # ThreadContext, ManagedThread
├── audio_source.py                # AudioSource 프로토콜, SoundDeviceSource
├── audio_levels.py                # AudioLevels, compute_audio_levels()
├── sed_model.py                   # SedModel 프로토콜, DummySedModel
├── sed_model_onnx.py              # OnnxYamnetSedModel, OnnxYamnetLogMelSedModel
├── sed_model_rknn.py              # RknnYamnetLogMelSedModel
├── logmel_frontend.py             # YamnetLogMelStreamer, frontend utils
└── threads/
    ├── __init__.py
    ├── audio_input_thread.py      # run_audio_input_thread()
    └── sed_thread.py              # run_sed_thread(), SedWindowParams

scripts/
├── smoke_phase2_live_audio_input.py      # 오디오 입력만 테스트
├── smoke_phase3_sed_thread.py            # 결정론적 SED 테스트
├── smoke_phase3_sed_thread_onnx.py       # ONNX SED 통합 테스트
├── smoke_phase3_live_sed_onnx.py         # 라이브 마이크 + ONNX/RKNN
├── smoke_phase3_file_sed_onnx.py         # WAV 파일 + ONNX/RKNN
├── smoke_logmel_input_onnx.py            # Log-mel 입력 테스트
├── smoke_logmel_preprocess_matches_onnx.py # Python vs ONNX 검증
├── bench_logmel_frontend.py              # Log-mel 벤치마크
├── check_rknn_input_pipeline.py          # RKNN 정확성 검증
├── compare_profile_logs.py               # 프로파일 비교
├── make_fixed_yamnet_onnx.py             # 고정 형태 ONNX 생성
├── make_logmel_input_yamnet_onnx.py      # Log-mel 입력 ONNX 생성
├── make_fixed_yamnet_rknn_int8.py        # RKNN INT8 양자화
└── rknn_test.py                          # 간단한 RKNN 테스트

models/
├── model.onnx                             # 기본 YAMNet (동적 waveform)
├── model_fixed_15360.onnx                 # 고정 15360 샘플
├── model_fixed_b1_15360.onnx              # 배치 차원 포함
├── model_fixed_b1_15360_outb1.onnx        # 출력도 배치 포함
├── model_logmel_in_96x64.onnx             # Log-mel 입력 (96, 64)
├── model_logmel_in_b1_96x64.onnx          # Log-mel 입력 (1, 96, 64)
├── model_logmel_in_96x64.rknn             # INT8 RKNN (RK3588)
├── model_logmel_in_96x64_fp16.rknn        # FP16 RKNN
├── model_logmel_in_96x64_op19.rknn        # RKNN (opset 19)
├── yamnet_class_map.csv                   # 521개 클래스 매핑
└── yamnet_frontend_constants_16k_15600_96x64.npz  # 프론트엔드 상수
```

---

## 실행 흐름 (예: 라이브 마이크 → ONNX)

1. **설정**:
   - `Settings` 생성
   - `build_runtime(settings)` 호출 → 모든 큐/버퍼/버스가 있는 `RuntimeWiring`

2. **오디오 스레드 시작**:
   - `SoundDeviceSource` 생성 (마이크 설정)
   - `run_audio_input_thread`로 `ManagedThread` 시작
   - 콜백이 `ring_buffer`에 PCM 블록 작성

3. **SED 스레드 시작**:
   - `OnnxYamnetSedModel` 생성 (모델 경로, 클래스 맵)
   - `run_sed_thread`로 `ManagedThread` 시작
   - 링 버퍼 폴링, 슬라이딩 윈도우 읽기
   - `model.predict()` 호출 → 스코어
   - `sed_score` 메시지를 큐에 발행

4. **소비**:
   - 메인 루프가 `sed_score_queue`, `event_output_queue`, `system_bus`에서 읽기
   - 실시간 스코어 및 에러 출력

5. **종료**:
   - `stop_event` 설정
   - 두 스레드 모두 확인하고 우아하게 종료
   - 타임아웃으로 조인

---

## 요약

**acu_sed** 코드베이스는 다음과 같은 정교한 프로덕션 준비 실시간 오디오 이벤트 감지 시스템입니다:

- **깨끗한 추상화**: 프로토콜 기반 모델, 소스, 큐
- **스트리밍 최적화**: STFT 프레임 재사용, log-mel 스트리머
- **견고성**: 우아한 에러 처리, 시스템 이벤트 버스, 메트릭
- **성능**: 비블로킹 I/O, 바운드 메모리, 설정 가능한 백엔드 (ONNX/RKNN)
- **유연성**: 플러그 가능한 오디오 소스, 모델, 스레드 함수
- **테스트 가능성**: 결정론적 스모크 테스트, 프로파일링, 합성 데이터 지원

모든 타임스탬프는 DEC-001 규약(stream_ts)을 따르고, 메시지는 DEC-003 정규화를 따르며, 큐는 CLAUDE.md에 문서화된 DEC-002 백프레셔 정책을 따릅니다.
