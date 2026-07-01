# Go Porting Migration Plan

이 문서는 [docs/go_porting_architecture.md](go_porting_architecture.md)에서 확정한 포팅 범위를 기준으로,
`acu_sed`의 1차 Go 포팅을 실제로 수행하기 위한 **실행 계획서**다.

- 범위 기준: [docs/go_porting_architecture.md](go_porting_architecture.md)
- 기존 엔진 계획: [docs/plan.md](plan.md)
- 정책/규약: [docs/decision.md](decision.md)

본 문서는 “Go에서 무엇을 구현할지”를 넘어서, 다음을 명확히 한다.

- 작업 단계
- 단계별 산출물
- 검증 기준
- 주요 리스크
- 중간 의사결정 포인트

---

## 1. 목표

1차 Go 포팅의 목표는 **실시간 SED/Event 엔진 코어를 Go로 안정적으로 이전**하는 것이다.

이번 단계의 목표:

1. Python 구현의 실시간 계약을 Go로 보존
2. deterministic 입력에 대해 Python과 실질적으로 동등한 상태 전이/메시지 흐름 확보
3. ONNX CPU 경로 기준으로 end-to-end 동작 가능한 Go 엔진 확보

이번 단계의 비목표:

- RKNN 완전 이식
- ASR full parity
- Segment Extractor / ZeroMQ 구현
- Python 구현 전체 치환

---

## 2. 최종 산출물

1차 포팅 완료 시 기대 산출물은 다음과 같다.

### 2.1 Go 코드베이스

- Go module 초기화
- 패키지 분리된 런타임 코어
- RingBuffer 구현
- 메시지/이벤트/큐/메트릭 구현
- SED loop 구현
- Event Detection 순수 로직 구현
- ONNX CPU backend 구현
- 최소 실행 엔트리포인트 또는 smoke runner

### 2.2 검증 자산

- deterministic replay 테스트
- Event Detection parity 테스트
- RingBuffer 동작 테스트
- queue drop policy 테스트
- basic ONNX inference smoke test

### 2.3 문서 자산

- Go 패키지 구조 설명
- Python ↔ Go parity 기준 문서
- 실행 방법 및 smoke test 방법

---

## 3. 권장 디렉터리 구조

초기 Go 프로젝트는 다음 정도의 구조를 권장한다.

```text
go_port/
  cmd/
    acu-sed-smoke/
  internal/
    config/
    messages/
    runtime/
    queue/
    metrics/
    events/
    ringbuffer/
    sed/
    eventdet/
    backend/
      onnxruntime/
  testdata/
```

원칙:

- 외부 API보다 내부 엔진 안정화가 먼저이므로 `internal/` 중심
- backend는 ONNX CPU를 기본 기준선으로 고정
- testdata는 parity 검증용 fixture를 담는 용도로 사용

---

## 4. 단계별 실행 계획

## Phase 0 — 기준선 고정

### 목표

Go 구현이 무엇과 같아야 하는지 먼저 고정한다.

### 작업

1. Python 쪽 기준 동작 목록 확정
2. replay 가능한 입력 시나리오 선정
3. parity 비교 포인트 선정
4. 임시로 사용할 reference output 포맷 정의

### 산출물

- Python 기준 출력 fixture
- 비교할 메시지 타입 목록
- 상태 전이 비교 규칙

### 검증 기준

- 동일 입력에 대해 Python 쪽 기준 출력이 재생산 가능
- 비교 기준이 “로그 문자열”이 아니라 구조화된 데이터로 고정

### 메모

이 단계 없이 바로 Go 구현에 들어가면 “비슷하게 동작한다” 수준에서 끝날 가능성이 크다.

---

## Phase 1 — Go 베이스라인 골격

### 목표

Go 코드베이스의 최소 골격을 만든다.

### 작업

1. Go module 생성
2. 패키지 구조 생성
3. 공통 타입/에러/시간축 유틸 정의
4. 메시지 구조체 및 schema normalization 규칙 정의
5. graceful shutdown / context 취소 정책 정의

### 산출물

- 빌드 가능한 Go 프로젝트
- 메시지 구조체 초안
- 공통 `stream_ts` 표현 방식

### 검증 기준

- `go test ./...` 기준 빈 골격이라도 컴파일 가능
- 메시지 타입과 공통 필드가 Python 정책과 일치

### 리스크

- 초기에 패키지를 과도하게 쪼개면 구현 속도가 느려짐
- 반대로 너무 단일 패키지로 가면 후속 backend 분리가 어려워짐

---

## Phase 2 — 메시지/큐/이벤트/메트릭 이식

### 목표

Python 런타임의 제어 경로를 Go로 먼저 재현한다.

### 작업

1. bounded queue 구현
2. drop policy 구현
3. queue full event 발생 구조 구현
4. metrics registry 구현
5. system event bus 구현

### 산출물

- `DROP_OLD`, `DROP_NEW` 동작을 가지는 queue 패키지
- queue drop 카운터
- system event 발행 경로

### 검증 기준

- queue full 시 block 없이 정책대로 드롭
- `segment_cmd` 계열과 `sed_score` 계열이 서로 다른 정책을 가질 수 있음
- drop metrics가 재현 가능

### parity 체크

- [docs/decision.md](decision.md)의 DEC-002 준수 여부
- [acu_sed/runtime_wiring.py](../acu_sed/runtime_wiring.py)와 같은 queue 정책 반영

---

## Phase 3 — RingBuffer 이식

### 목표

오디오 데이터 경로를 Go에서 안정적으로 재현한다.

### 작업

1. `AudioFormat` 정의
2. single-writer / multi-reader ring buffer 구현
3. append 구현
4. `available_window()` 구현
5. `read_range(start_ts, end_ts)` 구현
6. overwrite 및 wraparound 테스트 작성

### 산출물

- Go RingBuffer 구현
- range read 테스트
- timestamp/sample index 매핑 테스트

### 검증 기준

- append 후 읽기 결과가 기대와 동일
- capacity 초과 시 오래된 데이터가 유실
- partial 허용/비허용 정책이 Python과 논리적으로 동일

### parity 체크

- [acu_sed/ring_buffer.py](../acu_sed/ring_buffer.py)의 read/write 정책
- `stream_ts` 계산 오차가 누적되지 않는지 확인

### 리스크

- float timestamp를 바로 인덱싱에 쓰면 반올림 차이로 경계 오차가 생길 수 있음
- 가능하면 내부는 sample index 기준, 외부는 `stream_ts` 기준으로 유지하는 편이 안전

---

## Phase 4 — Event Detection 순수 로직 이식

### 목표

가장 테스트하기 쉬운 핵심 로직을 먼저 Go로 고정한다.

### 작업

1. config struct 정의
2. EMA tracker 구현
3. per-class FSM 구현
4. aggregate FSM 구현
5. detector snapshot/status 생성
6. deterministic test vector로 parity 비교

### 산출물

- `eventdet` 패키지
- 상태 전이 테스트
- severity transition 테스트

### 검증 기준

- 입력 score 시퀀스에 대해 Python과 같은 전이 순서 발생
- category 집계 방식과 hold/hysteresis 동작이 동일
- NORMAL/ATTENTION/WARNING/EMERGENCY 전이가 기대대로 발생

### parity 체크

- [acu_sed/event_detection.py](../acu_sed/event_detection.py)
- [acu_sed/event_detection_config.py](../acu_sed/event_detection_config.py)
- [scripts/smoke_phase4_event_detection.py](../scripts/smoke_phase4_event_detection.py)

### 리스크

- float 비교를 완전 일치로 두면 불필요한 실패가 많아질 수 있음
- 상태 전이와 aggregate level은 exact match, score 값은 tolerance 허용이 현실적

---

## Phase 5 — SED loop 이식

### 목표

RingBuffer와 backend를 연결하는 실시간 추론 루프를 Go로 구현한다.

### 작업

1. sliding window 파라미터 구현
2. resync 정책 구현
3. lag 계산 구현
4. audio levels 계산 구현
5. `sed_score` 메시지 발행 구현
6. stop/shutdown 정책 연결

### 산출물

- `sed` 패키지
- sed loop test harness
- fake model 기반 deterministic smoke

### 검증 기준

- fake model을 쓰면 Python smoke와 같은 메시지 개수/타이밍 생성
- window 미가용 시 대기, overwrite 시 resync, queue full 시 drop 완화
- 입력 스레드를 막지 않는 구조 유지

### parity 체크

- [acu_sed/threads/sed_thread.py](../acu_sed/threads/sed_thread.py)
- [scripts/smoke_phase3_sed_thread.py](../scripts/smoke_phase3_sed_thread.py)

---

## Phase 6 — ONNX CPU backend 이식

### 목표

실제로 모델을 실행할 수 있는 기준 backend를 붙인다.

### 작업

1. Go ONNX Runtime 연동 방식 결정
2. session 초기화 구현
3. input shape 처리 구현
4. class map loading 구현
5. output aggregation 구현
6. waveform-input 모델 smoke test 작성

### 산출물

- ONNX CPU backend wrapper
- 모델 로딩 smoke test
- class score 출력 검증 코드

### 검증 기준

- 모델 로딩/추론/출력 파싱이 안정적으로 수행
- dynamic vs fixed-shape 모델 처리 정책이 문서화됨
- Python 대비 top score 구조가 실질적으로 동일

### parity 체크

- [acu_sed/sed_model_onnx.py](../acu_sed/sed_model_onnx.py)
- `models/model.onnx`
- `models/model_logmel_in_96x64.onnx`

### 리스크

- Go ONNX runtime 바인딩 선택이 전체 난이도에 큰 영향을 준다
- cgo 사용 여부, 배포 대상 OS/arch, shared library 관리 전략을 초기에 결정해야 한다

---

## Phase 7 — End-to-End smoke runner

### 목표

Go 엔진이 최소한의 end-to-end 경로를 독립적으로 실행할 수 있게 한다.

### 작업

1. file-based 또는 fake-input runner 작성
2. runtime wiring 연결
3. sed loop + event detection 연결
4. 출력 drain/logging 구현
5. deterministic smoke command 추가

### 산출물

- `cmd/acu-sed-smoke`
- deterministic replay 실행 명령
- smoke 실행 문서

### 검증 기준

- 모델 없이 fake input으로도 전체 루프 확인 가능
- 모델 사용 시 ONNX CPU path까지 end-to-end 확인 가능
- 종료 시 goroutine leak 없이 정리됨

---

## 5. parity 전략

Go 포팅의 성공 여부는 “동일 입력 대비 동작 비교”로 판단한다.

### 5.1 비교 우선순위

1. 상태 전이 순서
2. 메시지 수와 타입
3. 주요 timestamp 정렬
4. aggregate level
5. score 수치 근사

### 5.2 허용 차이

다음은 허용 가능하다.

- float 소수점 미세 오차
- 로그 포맷 차이
- 내부 구현 방식 차이

다음은 허용하면 안 된다.

- 상태 전이 순서 변경
- queue drop 정책 변경
- timestamp 기준 변경
- overwrite/resync 정책 변경
- blocking 동작 유입

---

## 6. 리스크와 대응

### 6.1 ONNX runtime 바인딩 리스크

리스크:

- Go 생태계에서 ONNX Runtime 연동은 Python만큼 단순하지 않다.

대응:

- 1차 결정 과제로 runtime 바인딩 후보를 비교한다.
- 가장 중요한 기준은 “성능”보다 “배포 단순성 + 재현성”이다.

### 6.2 실시간성 회귀

리스크:

- Go로 옮기면서 channel/blocking 패턴이 과해질 수 있다.

대응:

- 오디오 데이터는 queue 대신 ring buffer 유지
- control queue만 bounded/non-blocking 유지
- smoke test에 backlog 시나리오 포함

### 6.3 수치 parity 실패

리스크:

- log-mel 또는 score aggregation이 달라지면 이벤트 결과가 달라질 수 있다.

대응:

- 1차는 waveform-input ONNX를 우선 기준선으로 사용
- Event Detection은 모델 출력이 아닌 fixture 기반으로 별도 검증

### 6.4 범위 팽창

리스크:

- RKNN, ASR, Segment, ZeroMQ까지 동시에 건드리면 일정이 무너진다.

대응:

- Phase 1 Definition of Done을 엄격히 유지
- 미완 영역은 포팅이 아니라 후속 구현으로 분리

---

## 7. 의사결정 체크포인트

다음 항목은 구현 초반에 결정해야 한다.

1. Go 코드 위치
   - 동일 repo 내부 서브디렉터리인지
   - 별도 repo인지

2. ONNX Runtime 연동 방식
   - cgo 기반 직접 연동
   - 외부 wrapper 사용
   - 사이드카 프로세스 전략 여부

3. 초기 입력 경로
   - fake input 우선
   - file replay 우선
   - live audio까지 포함할지

4. parity fixture 형식
   - JSON lines
   - YAML
   - binary fixture

권장:

- 동일 repo 내부 서브디렉터리로 시작
- fake input + file replay를 먼저 확보
- parity fixture는 JSON lines처럼 단순한 포맷 사용

---

## 8. 우선 실행 순서

실제 작업 착수 순서는 다음을 권장한다.

1. Phase 0: Python 기준 fixture 고정
2. Phase 1: Go 골격 생성
3. Phase 2: queue/events/metrics
4. Phase 3: ring buffer
5. Phase 4: event detection
6. Phase 5: sed loop
7. Phase 6: ONNX CPU backend
8. Phase 7: smoke runner

이 순서의 장점:

- 가장 위험한 영역인 backend를 뒤로 미뤄도 코어 로직을 계속 검증할 수 있다.
- Python과 구조가 같은 최소 엔진을 빨리 확보할 수 있다.
- 미완 기능이 끼어들 여지를 줄인다.

---

## 9. 완료 정의

다음 조건을 만족하면 1차 Go 포팅은 완료로 본다.

1. Go 엔진이 fake input 기준 deterministic smoke를 통과한다.
2. Event Detection parity 테스트가 통과한다.
3. RingBuffer/queue/drop policy 테스트가 통과한다.
4. ONNX CPU 기준으로 최소 1개 모델 추론이 안정적으로 수행된다.
5. end-to-end runner가 `sed_score`와 event 메시지를 생성한다.
6. 문서상 범위 밖 항목이 무단으로 끼어들지 않았다.

---

## 10. 다음 단계

1차 포팅 완료 후 후속 우선순위는 다음 중 하나로 선택한다.

1. live audio input Go 이식
2. log-mel exact parity 확보
3. RKNN 연동 전략 수립
4. ASR 분리 이식 또는 서비스화
5. Segment Extractor / ZeroMQ 신규 구현

권장 순서는 다음과 같다.

- live/file input 안정화
- log-mel parity
- RKNN 여부 판단
- Segment/ZeroMQ
- ASR

이유:

- 실시간 SED/Event 엔진 완성도가 먼저 올라가야 후속 기능 리스크를 줄일 수 있다.
