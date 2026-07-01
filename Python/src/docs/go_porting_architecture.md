# Go Porting Architecture Scope

이 문서는 `acu_sed`를 Go로 포팅할 때의 **대상 범위 / 비대상 범위 / 단계별 경계**를 고정하기 위한 기준 문서다.

- 요구사항 원문: [docs/prd.md](prd.md)
- 현재 구현/정책: [docs/module_summary.md](module_summary.md), [docs/decision.md](decision.md)
- 본 문서 목적: “무엇을 Go로 옮길지”와 “무엇은 초기 포팅에서 제외할지”를 명확히 정의

---

## 1. 요약 결론

- **포팅 가능**: 현재 저장소의 코어 엔진은 Go로 포팅 가능하다.
- **1차 포팅 기준**: “현재 실제로 동작하는 실시간 엔진 코어”를 우선 Go로 이전한다.
- **초기 비대상 포함 이유**: 특정 런타임/RKNN/Python DSP 의존 구간은 기술 리스크가 높아, 초기에는 분리 또는 유예가 더 안전하다.

초기 Go 포팅의 목표 범위는 다음과 같다.

1. 실시간 오디오 파이프라인 계약 보존
2. 메시지/큐/드롭 정책 보존
3. Event Detection 순수 로직 보존
4. ONNX CPU 경로 우선 이식

---

## 2. 포팅 대상 (In Scope)

### 2.1 런타임 코어

다음은 1차 Go 포팅의 **필수 대상**이다.

- `Settings`에 해당하는 런타임 설정 구조
- `RuntimeWiring`에 해당하는 공유 리소스 구성
- stop signal / graceful shutdown 구조
- drop metrics / system event bus
- bounded queue + drop policy 구현

대상 근거:

- 현재 시스템의 런타임 정책은 이미 명확하다.
- Python 문법보다 구조적 계약이 더 중요하므로 Go 이식 적합성이 높다.

관련 코드:

- [acu_sed/config.py](../acu_sed/config.py)
- [acu_sed/runtime_wiring.py](../acu_sed/runtime_wiring.py)
- [acu_sed/queues.py](../acu_sed/queues.py)
- [acu_sed/system_bus.py](../acu_sed/system_bus.py)
- [acu_sed/metrics.py](../acu_sed/metrics.py)

### 2.2 RingBuffer 및 시간축 계약

다음은 Go 포팅 시 반드시 동일 동작을 유지해야 한다.

- single-writer / multi-reader PCM ring buffer
- overwrite 허용 정책
- timestamp 기반 range read
- `stream_ts` 단일 timebase
- “오디오는 queue로 전달하지 않는다”는 구조적 제약

대상 근거:

- 이 프로젝트의 핵심은 모델보다도 실시간 오디오 전달 정책에 있다.
- 이 계약이 달라지면 동일 기능 포팅이 아니라 재설계가 된다.

관련 코드:

- [acu_sed/ring_buffer.py](../acu_sed/ring_buffer.py)
- [docs/decision.md](decision.md)

### 2.3 SED 스레드/루프 구조

다음은 Go에서 goroutine 기반으로 직접 이식할 대상이다.

- sliding window read loop
- window resync 정책
- score timestamp 정책
- queue full 시 non-blocking 처리
- 예외/실패를 system event로 승격하는 구조

대상 근거:

- 현재 구현은 I/O와 추론을 분리한 명확한 파이프라인 구조다.
- Go의 goroutine/channel/select로 자연스럽게 이식 가능하다.

관련 코드:

- [acu_sed/threads/sed_thread.py](../acu_sed/threads/sed_thread.py)
- [acu_sed/threading_runtime.py](../acu_sed/threading_runtime.py)

### 2.4 Event Detection 순수 로직

다음은 1차 Go 포팅의 **가장 우선적인 로직 대상**이다.

- EMA tracker
- per-class FSM
- aggregate severity FSM
- category/class config 구조
- snapshot/status 계산

대상 근거:

- 외부 런타임 의존성이 거의 없다.
- Python 특유 라이브러리 의존보다 상태기계/수치 로직이 중심이다.
- 단위 테스트 기반 동등성 검증이 가장 쉽다.

관련 코드:

- [acu_sed/event_detection.py](../acu_sed/event_detection.py)
- [acu_sed/event_detection_config.py](../acu_sed/event_detection_config.py)
- [acu_sed/threads/event_detection_thread.py](../acu_sed/threads/event_detection_thread.py)

### 2.5 메시지 스키마 계약

다음 메시지 규약은 Go 포팅 시 그대로 유지한다.

- 공통 필드: `type`, `schema_version`, `stream_ts`
- snake_case 키 규약
- JSON-serializable dict 중심의 메시지 구조
- queue 경계에서의 schema normalization

대상 근거:

- IPC/멀티프로세스 확장 여지를 그대로 유지할 수 있다.
- 후속에 Segment/ZeroMQ를 붙일 때도 동일 계약을 재사용할 수 있다.

관련 코드:

- [acu_sed/messages.py](../acu_sed/messages.py)
- [acu_sed/types.py](../acu_sed/types.py)
- [docs/decision.md](decision.md)

### 2.6 ONNX CPU 백엔드

다음은 1차 Go 포팅의 모델 실행 기준선이다.

- ONNX Runtime 기반 CPU inference
- waveform-input 또는 log-mel-input ONNX 모델 실행
- class map loading / output aggregation

대상 근거:

- 일반적인 운영 환경에서 가장 재현성이 높다.
- RKNN보다 이식 리스크가 낮고 parity 측정 기준으로 쓰기 좋다.

관련 코드:

- [acu_sed/sed_model_onnx.py](../acu_sed/sed_model_onnx.py)

---

## 3. 초기 비대상 (Out of Scope for Phase 1)

### 3.1 RKNN 런타임 직접 이식

초기 Go 포팅의 비대상:

- RKNNLite 직접 연동
- Rockchip NPU 초기화/코어 마스크/드라이버 연동
- RKNN-specific profiling 출력

제외 이유:

- Python 쪽도 전용 런타임과 하드웨어 환경에 강하게 의존한다.
- Go에서 직접 붙이려면 cgo 또는 별도 래퍼가 필요할 가능성이 높다.
- CPU ONNX parity 확보 전에 같이 옮기면 원인 분리가 어려워진다.

관련 코드:

- [acu_sed/sed_model_rknn.py](../acu_sed/sed_model_rknn.py)

### 3.2 Python 기반 log-mel 프런트엔드의 “그대로” 이식

초기 Go 포팅의 비대상:

- ONNX initializer parsing 기반 가중치 추출 구현의 완전 이식
- Python/Numpy 중심 최적화 경로의 즉시 재현
- Conda/C++ ABI 우회 로직의 동일 복제

제외 이유:

- 이 영역은 수치 동등성이 중요하지만 구현 리스크도 크다.
- 초기에는 다음 둘 중 하나가 더 현실적이다.
  - waveform-input ONNX를 우선 사용
  - log-mel 계산부를 별도 검증 단계로 분리

관련 코드:

- [acu_sed/logmel_frontend.py](../acu_sed/logmel_frontend.py)

### 3.3 ASR 전 구간의 순수 Go 이식

초기 Go 포팅의 비대상:

- torchaudio/librosa fallback 구조의 즉시 재현
- NeMo KWS 전처리의 완전 동등 이식
- ASR 스레드까지 포함한 full end-to-end parity

제외 이유:

- ASR는 추론보다도 전처리 의존성이 크다.
- 1차 포팅의 핵심 목표는 SED + Event Detection 엔진 안정화다.
- ASR는 후속 단계에서 독립 워크스트림으로 다루는 것이 안전하다.

관련 코드:

- [acu_sed/asr_model.py](../acu_sed/asr_model.py)
- [acu_sed/asr_preprocess.py](../acu_sed/asr_preprocess.py)
- [acu_sed/threads/asr_thread.py](../acu_sed/threads/asr_thread.py)

### 3.4 Segment Extractor / ZeroMQ

초기 Go 포팅의 비대상:

- speech segment `.wav` 생성
- `.tmp` → `rename()` 원자화 파일 출력
- ZeroMQ PUSH 통합

제외 이유:

- 현재 문서상 목표에는 포함되지만, 저장소 기준으로는 아직 구현 완료 상태가 아니다.
- 미완 Phase를 언어 포팅과 동시에 처리하면 “포팅”과 “신규 구현”이 섞인다.

관련 문서:

- [docs/prd.md](prd.md)
- [docs/plan.md](plan.md)
- [docs/todo.md](todo.md)

---

## 4. 조건부 대상 (Phase 2+)

다음 항목은 1차 Go 포팅 안정화 후 포함 여부를 결정한다.

- 라이브 오디오 입력 백엔드
- file playback runner
- ASR trigger queue / output queue
- RKNN backend
- log-mel exact parity 구현
- segment extractor / ZeroMQ

판단 기준:

- ONNX CPU 기준 end-to-end parity 확보 여부
- 실시간 드롭/지연 정책 검증 완료 여부
- 대상 하드웨어와 배포 환경 확정 여부

---

## 5. 포팅 완료 기준 (Phase 1 Definition of Done)

다음을 충족하면 1차 Go 포팅 완료로 본다.

1. Go 런타임이 `stream_ts`, bounded queue, drop policy를 동일하게 보존한다.
2. RingBuffer의 append/read_range/overwrite 동작이 Python 구현과 논리적으로 동등하다.
3. SED loop가 sliding window, resync, lag 계산을 동일 정책으로 수행한다.
4. Event Detection 결과가 동일 입력 시 Python과 실질적으로 같은 상태 전이를 낸다.
5. ONNX CPU backend 기준으로 class score 출력 구조가 동일하다.
6. smoke-test 수준의 deterministic replay 경로가 준비되어 있다.

주의:

- “완전한 기능 parity”를 의미하지 않는다.
- RKNN, ASR, ZeroMQ, Segment 출력은 Phase 1 완료 조건에 포함하지 않는다.

---

## 6. 권장 포팅 순서

1. 설정/메시지/이벤트/메트릭/queue policy
2. RingBuffer + 시간축 검증
3. Event Detection 순수 로직
4. SED loop + ONNX CPU backend
5. 라이브/파일 입력 러너
6. ASR 또는 RKNN 중 우선순위 높은 쪽
7. Segment Extractor + ZeroMQ

이 순서를 권장하는 이유:

- 테스트 가능한 순수 로직부터 옮겨 리스크를 줄일 수 있다.
- 하드웨어 의존 영역을 뒤로 미뤄 원인 분리가 쉬워진다.
- “포팅 가능한 코어”와 “후속 신규 구현”을 분리할 수 있다.

---

## 7. 구현 전략 권고

초기 Go 포팅은 다음 전략을 권장한다.

- **엔진 우선**: 실시간 엔진 코어를 Go로 먼저 고정
- **CPU ONNX 우선**: RKNN보다 재현성이 높은 백엔드부터 확보
- **수치 parity 우선**: 기능 추가보다 동일 입력/동일 상태 전이 검증을 우선
- **미완 Phase 분리**: Segment/ZeroMQ는 포팅 과업이 아니라 후속 구현 과업으로 분리

권장하지 않는 접근:

- RKNN, ASR, Segment, ZeroMQ를 한 번에 동시 포팅
- Python 구현과 수치 검증 없이 “동등해 보이는 새 구현”으로 대체
- 실시간 정책을 channel/blocking 기반으로 단순화

---

## 8. 최종 정리

현재 기준에서 Go로 옮겨야 할 것은 “Python 코드 전체”가 아니다.

우선순위가 높은 대상은 다음이다.

- 실시간 런타임 계약
- RingBuffer
- SED loop
- Event Detection FSM
- ONNX CPU backend

초기에는 제외하는 것이 맞는 대상은 다음이다.

- RKNN 직접 연동
- Python log-mel exact path의 즉시 재현
- ASR full parity
- Segment Extractor / ZeroMQ

즉, **1차 Go 포팅은 실시간 SED/Event 엔진의 안정적 이전**으로 정의하고, 나머지는 후속 단계로 분리한다.
