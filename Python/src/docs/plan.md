# 구현 계획 (Plan) — Real-time Audio SED + FSM 기반 Segment Pipeline

> 본 문서는 [docs/prd.md](prd.md)를 단일 진실 원천(SSoT)으로 하여, 실제 구현이 가능한 순서로 정리한 **구현 계획서**다. 요구사항을 재작성하지 않고, 구현 구조/순서/책임/검증 관점에 집중한다. 정책/규약/스키마 결정은 [docs/decision.md](decision.md)에서 관리한다.

---

## 0. 공통 구현 원칙 (전 Phase 적용)

- **실시간 오디오 입력 보호 최우선**: 어떤 상황에서도 Audio Input Thread가 블로킹/대기/모델추론/IO에 휘말리지 않도록 한다.
- **Thread 간 직접 호출 금지**: 모든 상호작용은 `Queue` 또는 `Ring Buffer`를 통한 비동기 메시지/데이터 공유로만 이뤄진다.
- **Drop 허용 구조**: 실시간 보호를 위해 제어/판단 메시지는 큐에서 드롭 가능하게 설계한다(DEC-002).
- **대용량/고빈도 오디오는 Queue 금지**: 오디오 샘플은 반드시 Ring Buffer로만 공유한다.
- **KWS는 독립 프로세스**: 본 계획은 **ZeroMQ로 “파일 경로 알림”** 지점까지만 다룬다(추론/결과 처리는 범위 밖).
- **시간 기준 단일화**: 모든 thread는 공통 timebase로 timestamp를 다룬다(DEC-001).

---

## 1. 전체 아키텍처/프로세스 경계 구현 계획

### Phase 1 — 베이스라인 아키텍처 골격/계약 정의

- **Phase 목적**
  - PRD의 “Main Audio Process 내부 thread 구성 + 비동기 통신”을 실제 코드로 옮길 수 있도록, 모듈 경계/메시지 계약/라이프사이클(시작·종료)을 먼저 확정한다.

- **구현 대상 컴포넌트**
  - 공용 타입/메시지 스키마(DEC-003)
  - 공용 시간/메트릭/로깅 유틸
  - Thread 런너(생성/종료 플래그/예외 래핑)
  - Queue 정책(크기, 드롭 전략; DEC-002)

- **구현 순서**
  1. 모듈 디렉터리 구조(threads/, buffers/, messages/, io/, ui/, supervisor/ 등)와 책임 분리 기준 확정
  2. 공통 메시지 타입 정의
      - 메시지 스키마(필수/선택 필드, 공통 필드, 버전)는 DEC-003을 단일 진실 원천으로 둔다.
      - 본 Phase에서는 “어떤 메시지가 오가는지”와 “누가 생산/소비하는지”를 고정한다.
  3. Queue 래퍼 설계
      - 큐별 maxsize/드롭 정책/우선순위는 DEC-002를 단일 진실 원천으로 둔다.
  4. Thread 실행 프레임(공통)
     - `stop_event` 기반 graceful shutdown
     - thread 예외를 Supervisor로 전달하는 표준 경로 정의

- **검증 포인트 (성공 기준)**
  - “thread 간 직접 호출 없음”이 구조적으로 강제(메시지/버퍼만 공유)
  - 각 thread가 동일한 종료 플래그로 안전하게 종료 가능
  - Queue full 상황에서 오디오 입력 thread가 영향받지 않음(DEC-002의 블로킹 금지/드롭 허용 원칙)

---

## 2. 오디오 데이터 경로 (Ring Buffer + 입력) 구현 계획

### Phase 2 — Ring Buffer + Audio Input Thread (실시간 보호 최우선)

- **Phase 목적**
  - 전체 파이프라인의 핵심 제약(블로킹 금지, overwrite 허용)을 만족하는 **오디오 수집/버퍼링**을 먼저 완성한다.

- **구현 대상 컴포넌트**
  - Ring Buffer
  - Audio Input Thread
  - (선행) 오디오 장치 abstraction + 입력 포맷(샘플레이트/채널/샘플타입) 고정

- **구현 순서**
  1. Ring Buffer 설계/구현
     - 단일 writer(입력 thread), 다중 reader(SED/Segment Extractor)
     - 최근 N초 유지, overwrite 허용
     - timestamp 기반 read API 제공
       - `read_range(start_ts, end_ts) -> PCM` (부족하면 partial/None 정책 명시)
       - 내부는 “프레임 인덱스 ↔ timestamp” 매핑 보유
     - lock 최소화(짧은 구간만 보호) 또는 lock-free에 준하는 구조(가능하면 단일 writer 특성 활용)
  2. Audio Input Thread 구현
     - 오디오 장치에서 callback/stream 기반으로 프레임 수신
     - 수신 즉시 Ring Buffer에 write-only
     - 모델/파일 IO/큐 put 금지
  3. 오디오 장치 오류 처리(입력 thread 내부)
     - 오류 감지 → backoff retry
     - 최대 retry 초과 시 `SystemEvent(AUDIO_FATAL)` 발행(제어 큐로)

- **검증 포인트 (성공 기준)**
  - 장시간 실행 시에도 입력 프레임 드롭/지연이 입력 thread 내부에서 누적되지 않음(블로킹 없음)
  - Ring Buffer가 overwrite 동작하며, reader가 읽지 못한 과거 데이터가 자연스럽게 유실됨
  - 장치 오류를 인위적으로 유발했을 때 retry 후 복구 또는 `AUDIO_FATAL` 발생

---

## 3. SED 스트리밍 구현 계획 (YAMNet)

### Phase 3 — YAMNet SED Thread + `sed_score_queue`

- **Phase 목적**
  - Ring Buffer에서 sliding window로 오디오를 읽어 SED score 시계열을 생성하고, 후속 분석(FSM/Event)이 소비할 수 있는 **스트리밍 계약**을 확립한다.

- **구현 대상 컴포넌트**
  - YAMNet SED Thread
  - `sed_score_queue` (큐 정책은 DEC-002)

- **구현 순서**
  1. sliding window 파라미터 확정
     - window 길이, hop size, score timestamp 정의(윈도우 종료 시각 등)
  2. Ring Buffer read 전략
     - 필요한 구간이 overwrite로 유실된 경우의 정책(스킵/부분 처리/리셋)을 명시
  3. YAMNet 추론 래핑
     - 입력 전처리/출력 후처리(클래스 스코어 배열)
     - 추론 지연이 커져도 입력 thread에는 영향이 없도록 SED thread 내부에서만 처리
  4. `SedScoreMessage` 발행
      - 드롭 정책은 DEC-002, 메시지 스키마는 DEC-003을 따른다.

- **검증 포인트 (성공 기준)**
  - 실시간 입력과 독립적으로 SED score가 일정 주기로 생성/발행됨
  - `sed_score_queue`가 밀려도 시스템이 멈추지 않고 드롭으로 완화됨
  - Ring Buffer 유실 상황에서 SED thread가 예외로 죽지 않고 정상 복구/스킵

---

## 4. Speech 파이프라인 구현 계획 (FSM → Segment)

> PRD 6에서 정의된 바와 같이, Speech 경계 판단(FSM)과 Non-speech 이벤트 해석(Event Analyzer)은 **목적/책임이 다르므로 분리**한다.

### Phase 4A — Speech FSM Thread (경계 판단 전용)

- **Phase 목적**
  - SED score history를 기반으로 speech 시작/종료를 판단하고, **세그먼트 추출 명령만** 생성한다(오디오 추출/파일 생성은 하지 않음).

- **구현 대상 컴포넌트**
  - Speech FSM Thread
  - 내부 상태 머신(IDLE / SPEECH_CANDIDATE / SPEECH_ACTIVE / SILENCE_CANDIDATE)
  - `segment_cmd_queue` (드롭/우선순위 정책은 DEC-002)

- **구현 순서**
  1. FSM 입력 정의
      - 입력 메시지 스키마는 DEC-003을 따르며, 어떤 클래스/스코어를 speech evidence로 쓸지 결정
     - score smoothing(짧은 이동평균 등)과 히스테리시스(시작/종료 임계값 분리) 적용 포인트 정의
  2. 상태 전이 조건 구현
     - candidate 지속시간, active 유지 조건, silence 후보 조건 등
  3. 세그먼트 명령 생성
     - start_ts/end_ts 계산 규칙(lookback/lookahead 포함 여부)
      - 명령 메시지 스키마(필수/선택 필드)는 DEC-003을 따른다.
  4. 드롭 정책
      - `segment_cmd_queue` full 시 전략은 DEC-002를 단일 진실 원천으로 둔다.

- **검증 포인트 (성공 기준)**
  - 입력 score 시나리오(테스트용 score 시퀀스)에서 FSM 상태 전이가 예상대로 동작
  - speech 구간 경계가 과도하게 흔들리지 않음(히스테리시스/후보 구간 작동)
  - FSM thread 장애가 입력 thread/SED thread를 멈추게 하지 않음


### Phase 4B — Segment Extractor Thread (Speech 세그먼트 파일 생성)

- **Phase 목적**
  - FSM 명령을 받아 Ring Buffer에서 해당 구간을 추출하고, 원자적으로 `.wav` 파일을 생성한다.

- **구현 대상 컴포넌트**
  - Segment Extractor Thread
  - 세그먼트 파일 writer(`.tmp` → `rename()`)
  - (후속 Phase에서) ZeroMQ 알림 훅

- **구현 순서**
  1. `segment_cmd_queue` 소비 및 명령 검증
     - start/end 유효성, 최소/최대 길이 제한(필요 시)
  2. Ring Buffer에서 오디오 추출
     - 유실/부족 시 처리 정책(세그먼트 드롭, 부분 생성 금지 여부 등)
  3. 파일 생성 규칙 구현
     - 파일명 규칙(타임스탬프 기반), 저장 디렉터리
     - `.tmp`로 write 후 `rename()`으로 최종 `.wav` 확정
  4. 생성 이벤트 발행
     - (Phase 6에서) ZeroMQ로 파일 경로 전달 예정

- **검증 포인트 (성공 기준)**
  - 세그먼트 파일이 깨지지 않고 원자적으로 생성됨(중간 파일만 남는 상황 최소화)
  - Ring Buffer overwrite로 데이터가 부족할 때도 thread가 안정적으로 드롭/복구
  - 장시간 동작 중 파일 생성이 누적돼도 입력 thread에 영향 없음(IO는 extractor thread에 격리)

---

## 5. Non-speech 이벤트 분석 구현 계획 (Speech와 분리)

### Phase 5 — Non-speech Event Analyzer Thread (사건 해석 전용)

- **Phase 목적**
  - Speech cut 목적이 아닌, SED score 시계열을 기반으로 비명/유리파손 등 **사건(event)** 을 해석하고 이벤트 메시지를 생성한다.

- **구현 대상 컴포넌트**
  - Non-speech Event Analyzer Thread
  - `event_output_queue` (드롭/우선순위 정책은 DEC-002)
  - 이벤트 rule/aggregation 모듈(스무딩/누적/시작·종료 판단)

- **구현 순서**
  1. 입력 스코어 선택 및 전처리
     - 이벤트별 대상 클래스 매핑
     - smoothing/aggregation(예: N-hop max/mean) 정책
  2. 이벤트 상태 모델링
     - 이벤트 발생/종료 판단(임계값, 유지 시간, 쿨다운)
     - 동시 이벤트 처리 정책(서로 독립 or 우선순위)
  3. `EventMessage` 발행
      - 메시지 스키마(필수/선택 필드)는 DEC-003을 따른다.
  4. 지연 허용 범위 내에서 안정성 우선
     - 수백 ms 수준의 지연은 허용하되, backlog 시 드롭으로 완화

- **검증 포인트 (성공 기준)**
  - 합성/녹음된 이벤트 샘플에서 이벤트가 start/end로 합리적으로 발생
  - 이벤트 분석 지연/정지 상황에서도 입력/SED/FSM/세그먼트 생성이 유지
  - `event_output_queue`가 밀릴 때도 시스템 전체가 멈추지 않음

---

## 6. ZeroMQ 연동 (KWS 알림) 구현 계획

### Phase 6 — ZeroMQ PUSH → (외부)KWS PULL 인터페이스

- **Phase 목적**
  - Segment Extractor가 만든 speech `.wav` 파일 경로를 KWS 프로세스에 **알림**으로 전달한다(데이터 전송/추론은 제외).

- **구현 대상 컴포넌트**
  - ZeroMQ 클라이언트(PUSH) 모듈
  - Segment Extractor Thread 내 “파일 생성 완료 후 알림” 훅

- **구현 순서**
  1. 메시지 포맷 확정
      - 파일 경로 + 메타데이터(timestamp, duration 등). 포맷/필드 스키마는 DEC-003을 따른다.
  2. 전송 정책
     - KWS가 느리거나 죽어도 메인 파이프라인이 막히지 않도록 non-blocking/send timeout 설정
      - 실패 시 재시도/드롭 정책은 DEC-002의 원칙(블로킹 금지, 드롭 허용)을 따른다.
  3. 로컬 테스트용 더미 PULL 리시버(개발 검증 목적)
     - 실제 KWS 구현은 하지 않되, 연동 지점 테스트는 가능해야 함

- **검증 포인트 (성공 기준)**
  - `.wav` 생성 직후 ZeroMQ로 경로 메시지가 전송됨
  - KWS(더미 리시버) 종료/지연 시에도 메인 프로세스가 정상 동작(블로킹 없음)

---

## 7. Supervisor / 오류 처리 / 종료 정책 구현 계획

### Phase 7 — Supervisor Thread + Graceful Shutdown

- **Phase 목적**
  - 오디오 장치 오류/스레드 예외/종료 시나리오를 통합적으로 다뤄, PRD의 재시도/종료 정책을 구현한다.

- **구현 대상 컴포넌트**
  - Supervisor Thread
  - `system_event_queue` (SystemEvent 수신; 큐 정책은 DEC-002, 메시지 스키마는 DEC-003)
  - 종료 플로우(각 thread stop_event 전파, 큐 drain/drop 정책)

- **구현 순서**
  1. 이벤트 수집 경로 확정
     - Audio Input Thread의 `AUDIO_ERROR/AUDIO_FATAL`
     - 각 thread 예외 발생 시 `THREAD_DIED`
  2. 정책 구현
     - `AUDIO_ERROR`: 입력 thread 내부 retry가 수행되므로 supervisor는 관측/로깅 중심
     - `AUDIO_FATAL`: 전체 시스템 graceful shutdown 트리거
  3. 종료 순서 정의
     - 입력 중단 → SED/FSM/Event 종료 → Segment Extractor가 파일 write 완료 후 종료
     - 큐 flush를 강제하지 않고 drop을 허용(종료 지연 방지)

- **검증 포인트 (성공 기준)**
  - 장치 오류/임의 예외 발생 시 시스템이 정의된 정책대로 종료
  - 강제 종료 없이도 모든 thread가 종료 플래그를 받고 합리적 시간 내 종료
  - 종료 시 `.tmp` 파일이 최소화되며, 남더라도 재시작에 치명적이지 않음

---

## 8. 비기능 요구사항(NFR) 충족을 위한 검증/테스트 계획

### Phase 8 — 실시간성/격리/회복력 테스트 하네스

- **Phase 목적**
  - 기능 구현 완료 후가 아니라, 개발 중간부터 “입력 보호/드롭 허용/격리” 특성이 유지되는지 반복 검증 가능하게 만든다.

- **구현 대상 컴포넌트**
  - 오디오 입력 mock/replay 모드(파일을 실시간처럼 밀어넣는 방식)
  - 부하/장애 주입(큐 full, SED 지연, ZMQ 실패, 디스크 IO 지연)
  - 기본 메트릭(입력 underrun 여부, SED 처리 지연, 큐 드롭 카운트)

- **구현 순서**
  1. 입력 mock/replay
     - 실제 장치 없이도 Ring Buffer에 시간축대로 write 가능
  2. 장애/부하 시나리오 정의 및 자동 실행
     - SED thread sleep으로 지연 유발
     - ZMQ 리시버 종료
     - 디스크 write 느리게(가능하면) 혹은 큰 파일 연속 생성
  3. 관측 지표 출력
     - 드롭 카운트/최신 timestamp 추적/스레드 생존 상태

- **검증 포인트 (성공 기준)**
  - 어떤 부하/장애에서도 Audio Input Thread가 멈추지 않음
  - 큐 드롭이 발생해도 전체 파이프라인이 회복 가능
  - KWS(ZMQ) 장애가 메인 파이프라인에 전파되지 않음

---

## 9. UI (모니터링/제어) 구현 계획

> PRD 상 UI는 observer이며 엔진 로직에 관여하지 않는다. 따라서 UI는 **읽기 전용 관측**으로 제한하고, 엔진 내부 thread와는 큐 기반으로만 연결한다.

### Phase 9 — 모니터링 UI (Observer)

- **Phase 목적**
  - Speech FSM 상태/세그먼트 생성, Non-speech 이벤트를 동시에 관측할 수 있는 최소 UI를 구축한다.

- **구현 대상 컴포넌트**
  - UI 프로세스/스레드(동일 프로세스 내부여도 엔진과 분리된 모듈로)
  - UI 입력 채널
    - FSM 상태 스트림(상태 변화 이벤트)
    - `event_output_queue` 소비
    - 세그먼트 생성 이벤트(파일 경로/타임스탬프)

- **구현 순서**
  1. UI로 내보낼 “관측 전용 이벤트” 정의
     - FSM 상태 변화 이벤트
     - Segment 생성 이벤트
     - Event Analyzer 이벤트
  2. 엔진→UI 연결
     - 엔진 내부에서 UI로 direct call 금지
      - UI가 소비하는 큐/소켓을 별도로 두고 드롭 허용(큐 정책은 DEC-002, 메시지 스키마는 DEC-003)
  3. 표시 항목 구현
     - 현재 FSM 상태, 최근 세그먼트 생성 여부
     - 이벤트 label/score/시간

- **검증 포인트 (성공 기준)**
  - UI가 멈추거나 느려도 엔진 동작에 영향 없음
  - Speech FSM과 Non-speech 이벤트가 동시에 관측 가능

---

## 10. Copilot Agent 실행 단위(Phase별 착수 가이드)

- Phase 1 완료 후에야 Phase 2~가 안정적으로 병렬 개발 가능(메시지/종료/드롭 정책이 기준점).
- Phase 3 완료 후, 다음은 **병렬 착수 가능**
  - Phase 4A (Speech FSM Thread)
  - Phase 5 (Non-speech Event Analyzer Thread)
- Phase 4B/Phase 6은 파일 생성/IPC 특성이 있으므로, 입력 보호 검증(Phase 8 시나리오 일부)을 곁들여 진행한다.

---

## 11. 최종 통합 성공 기준 체크리스트 (PRD Acceptance 정렬)

- 입력 스트림 장시간 유지: 입력 thread 블로킹/underrun 없음
- speech `.wav` 안정 생성: `.tmp` → `rename()` 원자성 유지
- Non-speech 이벤트 정상 탐지: start/end 또는 단발 이벤트가 규칙대로 발생
- KWS 프로세스(더미) 중단 시에도 메인 정상: ZMQ 실패가 입력/SED/FSM에 전파되지 않음
- 장치 오류 재시도/정상 종료: `AUDIO_FATAL`에서 graceful shutdown 완료
