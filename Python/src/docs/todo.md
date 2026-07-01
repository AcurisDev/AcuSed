# TODO — Real-time Audio SED + FSM 기반 Segment Pipeline

기준(SSoT): [docs/prd.md](prd.md)  
구현 계획: [docs/plan.md](plan.md)  
결정 기록(정책/규약/스키마): [docs/decision.md](decision.md)

---

## 사용 방법

- 이 문서는 “체크박스 1개 = Copilot Agent가 한 번에 끝낼 수 있는 작업 크기”로 쪼갠 실행 체크리스트다.
- Phase는 위에서 아래 순서로 진행한다.
- 변경이 생기면 PRD가 SSoT이며, 정책/규약/스키마는 decision을 갱신한 뒤 plan/todo에 반영한다.
- 병렬 진행 규칙: **Phase 3 완료 후 Phase 4(Speech FSM)와 Phase 5(Non-speech Event Analyzer)는 병렬 착수 가능**.

---

## Definition of Done (최소)

- [ ] Audio Input Thread는 블로킹/대기/모델추론/파일IO/대용량 큐 통신을 하지 않는다.
- [ ] Thread 간 직접 호출 경로가 없다(Queue/Ring Buffer만 사용).
- [ ] 오디오 데이터는 Queue로 전달하지 않는다(Ring Buffer 전용).
- [ ] 모든 Queue는 bounded이며, full 시 정책이 명시되어 있고 drop이 시스템을 살린다.
- [ ] KWS는 독립 프로세스이며, 본 범위의 접점은 ZeroMQ로 “파일 경로 알림”뿐이다.
- [ ] 종료는 graceful shutdown(스레드별 stop 플래그 전파)로 처리된다.

---

## Phase 0 — 문서/결정 잠금(Phase 1 착수 게이트)

**Goal**
- 문서 루트(`docs/`)와 핵심 정책(Timebase/Queue Drop/Message Schema)을 잠금해, 이후 Phase 구현이 흔들리지 않게 한다.

**Deliverables**
- [docs/decision.md](decision.md) 내 Phase 0 결정(DEC-001~004) Accepted
- 문서 링크/경로(`docs/` 기준) 정리 완료

**Tasks**
- [ ] 문서 루트가 `docs/`로 고정되었음을 PRD/Plan/Decision에 명시(DEC-004 확인)
- [ ] Timebase가 `stream_ts`로 통일되었음을 확인(DEC-001)
- [ ] Queue 드롭/우선순위 정책을 확인(DEC-002)
- [ ] 내부 메시지 스키마 공통 필드(`type`, `schema_version`, `stream_ts`)를 확인(DEC-003)
- [ ] PRD/Plan에서 정책/규약/스키마 중복 서술을 줄이고, 필요한 곳에 `DEC-xxx` 참조를 추가

**Dependencies**
- 없음

**Success / Verification**
- [ ] 문서 내 `Docs/` 경로 참조가 0건
- [ ] DEC-001~004가 Accepted이며, PRD/Plan이 이를 참조한다

---

## Phase 1 — 베이스라인 아키텍처 골격/계약 정의

**Goal**
- Main Audio Process의 thread 구성/통신을 구현 가능한 계약(메시지/큐/종료)으로 고정한다.

**Deliverables**
- 메시지 계약(DEC-003 기반) + 큐 정책 표(DEC-002 기반)
- thread 라이프사이클(시작/종료/예외 전달) 규칙

**Tasks**
- [ ] 1.1 모듈 경계(폴더/레이어) 초안 확정: threads/buffers/messages/io/ui/supervisor 책임을 1~2문장으로 정의
- [ ] 1.2 “Thread 간 직접 호출 금지” 가드레일 정의: 허용되는 통신(Queue/Ring Buffer)만 명시
- [ ] 1.3 공통 timebase 적용 규칙 확인: 모든 timestamp는 DEC-001의 `stream_ts`로 해석됨을 Phase 1 산출물에 명시
- [ ] 1.4 메시지 계약 매핑표 작성(생산자→큐→소비자): sed_score / segment_cmd / event / system_event 흐름을 표로 고정(스키마는 DEC-003 참조)
- [ ] 1.5 Queue 인벤토리 표 작성: 큐 이름/목적/생산자/소비자/maxsize/full 시 동작(DEC-002 참조)
- [ ] 1.6 `system_event_queue` 표준화: 어떤 이벤트(kind)가 존재하는지 목록화(AUDIO_ERROR/AUDIO_FATAL/THREAD_DIED 등)
- [ ] 1.7 Thread 라이프사이클 표준 정의: start/stop_event/shutdown 순서(기본값)와 “누가 누구를 기다리는지”를 문서화
- [ ] 1.8 예외 처리 원칙 정의: thread 내부 예외는 직접 전파하지 않고 SystemEvent로 변환하여 Supervisor가 관측/종료 판단
- [ ] 1.9 드롭 관측 포인트 정의: 어떤 큐에서 드롭 카운트를 갖고, 어디에 노출(UI/로그/메트릭)할지 결정
- [ ] 1.10 Phase 1 완료 리뷰 체크: DEC-001~003 참조가 일관되고, 중복 스키마/정책 서술이 없는지 점검

**템플릿 (Phase 1에서 채우기)**

메시지 흐름 매핑표(1.4) — “생산자→큐→소비자”

| message type | producer thread | transport | queue/buffer name | consumer thread(s) | drop policy ref | schema ref | notes |
|---|---|---|---|---|---|---|---|
| sed_score | YAMNet SED Thread | Queue | sed_score_queue | Speech FSM Thread, Event Analyzer Thread | DEC-002 | DEC-003 | |
| segment_cmd | Speech FSM Thread | Queue | segment_cmd_queue | Segment Extractor Thread | DEC-002 | DEC-003 | |
| event | Event Analyzer Thread | Queue | event_output_queue | UI(Observer), (옵션)로깅/저장 | DEC-002 | DEC-003 | |
| system_event | Any Thread(특히 Audio Input/Supervisor) | Queue | system_event_queue | Supervisor Thread | DEC-002 | DEC-003 | |
| audio_pcm | Audio Input Thread | Ring Buffer | ring_buffer | YAMNet SED Thread, Segment Extractor Thread | (N/A) | (N/A) | 오디오는 Queue 금지 |

Queue 인벤토리 표(1.5)

| queue/buffer | type | purpose | producer | consumer | maxsize/seconds | full behavior | drop counter | decision ref |
|---|---|---|---|---|---|---|---|---|
| ring_buffer | Ring Buffer | 최근 N초 오디오 보관 | Audio Input Thread | SED, Extractor | N seconds | overwrite | n/a | (PRD + DEC-001) |
| sed_score_queue | Queue | SED score 스트림 전달 | SED Thread | FSM, Event Analyzer | (to decide) | per DEC-002 | (to decide) | DEC-002 |
| segment_cmd_queue | Queue | 세그먼트 추출 명령 전달 | FSM Thread | Extractor | (to decide) | per DEC-002 | (to decide) | DEC-002 |
| event_output_queue | Queue | 이벤트 관측 전달 | Event Analyzer | UI/Observer | (to decide) | per DEC-002 | (to decide) | DEC-002 |
| system_event_queue | Queue | 시스템 이벤트 전달 | Threads | Supervisor | (to decide) | per DEC-002 | (to decide) | DEC-002 |

**현재 기본값으로 채운 표 (Phase 1 결과물)**

메시지 흐름 매핑표(1.4) — “생산자→큐→소비자”

| message type | producer thread | transport | queue/buffer name | consumer thread(s) | drop policy ref | schema ref | notes |
|---|---|---|---|---|---|---|---|
| sed_score | YAMNet SED Thread | Queue | sed_score_queue | Speech FSM Thread, Event Analyzer Thread | DEC-002 | DEC-003 | full 시 oldest-drop(최신 유지) |
| segment_cmd | Speech FSM Thread | Queue | segment_cmd_queue | Segment Extractor Thread | DEC-002 | DEC-003 | full은 비정상(SystemEvent) + 신규 드롭(oldest 보존) |
| event | Event Analyzer Thread | Queue | event_output_queue | UI(Observer), (옵션)로깅/저장 | DEC-002 | DEC-003 | full 시 oldest-drop(최신 유지) |
| system_event | Any Thread(특히 Audio Input/Supervisor) | Queue | system_event_queue | Supervisor Thread | DEC-002 | DEC-003 | full 시 oldest-drop(최신 유지); 결정문에 “사이즈 상향 가능” 열어둠 |
| audio_pcm | Audio Input Thread | Ring Buffer | ring_buffer | YAMNet SED Thread, Segment Extractor Thread | (N/A) | (N/A) | 오디오는 Queue 금지 |

Queue 인벤토리 표(1.5)

| queue/buffer | type | purpose | producer | consumer | maxsize/seconds | full behavior | drop counter | decision ref |
|---|---|---|---|---|---|---|---|---|
| ring_buffer | Ring Buffer | 최근 N초 오디오 보관 | Audio Input Thread | SED, Extractor | N seconds (Phase 2에서 결정) | overwrite | n/a | (PRD + DEC-001) |
| sed_score_queue | Queue | SED score 스트림 전달 | SED Thread | FSM, Event Analyzer | 64 | oldest-drop(최신 유지) | drops["sed_score_queue"] | DEC-002 |
| segment_cmd_queue | Queue | 세그먼트 추출 명령 전달 | FSM Thread | Extractor | 512 | full은 비정상(SystemEvent) + 신규 드롭(oldest 보존) | drops["segment_cmd_queue"] | DEC-002 |
| event_output_queue | Queue | 이벤트 관측 전달 | Event Analyzer | UI/Observer | 256 | oldest-drop(최신 유지) | drops["event_output_queue"] | DEC-002 |
| system_event_queue | Queue | 시스템 이벤트 전달 | Threads | Supervisor | 256 | oldest-drop(최신 유지) | drops["system_event_queue"] | DEC-002 |

**Dependencies**
- Phase 0

**Success / Verification**
- [ ] 직접 호출 없는 구조로 설명/검증 가능
- [ ] 큐 full 상황에서도 입력 보호가 우선되는 정책이 명확
- [ ] 메시지/큐/종료 규칙이 표(또는 목록)로 고정되어 Phase 2+에서 “해석” 없이 구현 가능

---

## Phase 2 — Ring Buffer + Audio Input Thread (실시간 보호 최우선)

**Goal**
- 실시간 오디오 수집과 버퍼링을 완성한다(오버라이트 허용, 블로킹 금지).

**Deliverables**
- Ring Buffer 스펙(최근 N초, overwrite, timestamp 기반 read)
- Audio Input Thread 책임/제약/오류 처리(`AUDIO_FATAL` 포함)

**Tasks**
- [x] 오디오 입력 포맷(샘플레이트/채널/샘플 타입) 고정
- [x] Ring Buffer read 정책 정의(유실/부족 시: 스킵/None/리셋 중 선택)
- [x] overwrite 허용 및 reader 동작 규칙 명시
- [x] Audio Input Thread 제약 점검표 작성(블로킹/모델/IO/큐 금지)
- [x] 장치 오류 backoff retry + 최대 초과 시 `AUDIO_FATAL` 발행 규칙 확정

**Dependencies**
- Phase 1

**Success / Verification**
- [x] 실제 오디오(마이크) 입력으로 Ring Buffer가 채워짐을 스모크로 확인 가능
- [ ] 소비자 지연에도 입력 thread가 영향받지 않는다는 기준이 존재
- [ ] overwrite로 과거 데이터 유실이 발생해도 시스템이 지속 가능한 정책

**Verification command (Phase 2 smoke)**

```bash
cd /path/to/acu_sed
python scripts/smoke_phase2_live_audio_input.py --duration 3
```

---

## Phase 3 — YAMNet SED 스트리밍 + sed_score_queue

**Goal**
- Ring Buffer에서 sliding window로 오디오를 읽어 SED score 스트림을 생성/발행한다.

**Deliverables**
- window/hop/timestamp 정의
- `sed_score_queue` 발행/드롭 정책(DEC-002 정렬)

**Tasks**
- [x] window 길이/hop size/대표 timestamp(DEC-001 timebase 기반) 정의 (YAMNet defaults: 0.96s/0.48s)
- [x] 유실된 구간 read 시 처리 정책(스킵/리셋 등) 결정 (overwritten 구간은 oldest로 resync)
- [x] SED backlog 시 drop으로 완화하는 기준 정의(큐 full 처리) (sed_score_queue: oldest-drop)
- [x] SED thread가 느려져도 입력 thread에 영향이 없음을 확인할 관측 지표 정의 (`lag_s`, drop counters)

**Dependencies**
- Phase 2

**Success / Verification**
- [x] 일정 주기로 SED 메시지가 발행된다는 계약이 명확
- [x] 유실/큐 full에서 thread가 죽지 않는 정책이 존재

**Verification commands (Phase 3 smoke)**

1) ONNX 모델로 SED thread wiring 확인(합성 입력, 빠르게 종료)

```bash
cd /path/to/acu_sed
pip install onnxruntime
python scripts/smoke_phase3_sed_thread_onnx.py --model models/model.onnx --labels models/yamnet_class_map.csv
```

2) 실제 마이크 스트림에서 ONNX YAMNet이 동작하는지 확인(실시간 입력)

```bash
cd /path/to/acu_sed
pip install sounddevice onnxruntime
python scripts/smoke_phase3_live_sed_onnx.py --duration 6 --model models/model.onnx --labels models/yamnet_class_map.csv
```

이 스크립트는 window별 top-k(label, score)를 출력하고, 전체 top-1 label 요약도 출력한다.
조용한 환경이면 임계값을 완화할 수 있다(예: `--min-peak 1e-4 --min-rms 1e-5`).

---

## Phase 4 — Speech FSM Thread (경계 판단 전용) ✅ Phase 3 이후 병렬 가능

**Goal**
- SED score history로 speech 시작/종료를 판단하고 세그먼트 추출 명령만 생성한다(오디오 추출/파일 생성은 하지 않음).

**Deliverables**
- FSM 상태/전이 조건 정의(IDLE/SPEECH_CANDIDATE/SPEECH_ACTIVE/SILENCE_CANDIDATE)
- `segment_cmd_queue` 정책(DEC-002) 정렬 + 명령 필드(DEC-003) 정렬

**Tasks**
- [ ] speech evidence로 사용할 score 선택 기준 정의
- [ ] smoothing/히스테리시스(시작/종료 임계 분리) 규칙 정의
- [ ] 후보 유지시간/종료 후보 조건을 표로 정리
- [ ] `SegmentCmd` 경계 산출 규칙(start/end, lookback/lookahead) 정의
- [ ] `segment_cmd_queue` full을 비정상으로 관측하는 기준/이벤트 정의(DEC-002)
- [ ] score 시퀀스 기반 전이 검증 시나리오 목록 작성

**Dependencies**
- Phase 3

**Success / Verification**
- [ ] 합성 score 시나리오에서 FSM 전이가 기대와 일치한다는 기준
- [ ] segment 경계 명령 드롭을 최소화하도록 설계가 반영됨

---

## Phase 5 — Non-speech Event Analyzer Thread (사건 해석 전용) ✅ Phase 3 이후 병렬 가능

**Goal**
- speech 컷팅과 무관하게 SED score로 사건(event)을 해석해 이벤트 메시지를 발행한다.

**Deliverables**
- 이벤트 목록/클래스 매핑 + aggregation/smoothing 정책
- 이벤트 start/end(또는 단발) 판단 규칙

**Tasks**
- [ ] 이벤트 우선순위 정의(Scream/GlassBreak/Impact/Alarm 등)
- [ ] 이벤트별 score 매핑(어떤 클래스/조합을 볼지) 초안 작성
- [ ] aggregation 정책(N-hop max/mean 등) 및 파라미터 정의
- [ ] start/end 판단(임계값/유지시간/쿨다운) 규칙 정의
- [ ] 동시 이벤트 처리 정책(독립/우선순위) 결정
- [ ] event_output_queue 드롭 정책(DEC-002) 정렬
- [ ] 이벤트 검증 시나리오 목록 작성(오탐/누락/연속)

**Dependencies**
- Phase 3

**Success / Verification**
- [ ] 사건 단위로 의미 있게 합쳐져 발행된다는 기준
- [ ] Event Analyzer 지연/정지에도 Speech 경로가 영향받지 않는다는 기준

---

## Phase 6 — Segment Extractor Thread + ZeroMQ 연동(KWS 알림 지점)

**Goal**
- FSM 명령으로 Ring Buffer에서 구간을 추출해 `.wav`를 원자적으로 생성하고, 생성 완료 후 ZeroMQ로 파일 경로를 알린다(KWS 추론은 제외).

**Deliverables**
- `.tmp` → `rename()` 원자성 규칙
- ZeroMQ 메시지 포맷(DEC-003 정렬) + non-blocking 전송 정책

**Tasks**
- [ ] SegmentCmd 유효성 규칙(최소/최대 길이, start<end 등) 정의
- [ ] Ring Buffer 부족/유실 시 세그먼트 처리 정책(드롭/부분 생성 금지 여부) 확정
- [ ] 파일명/저장 경로 규칙 문서화
- [ ] 파일 생성 원자성 검증 포인트 정의(`.tmp` 노출 최소화)
- [ ] ZeroMQ 알림 메시지 최소 필드(path, timestamp, duration 등) 정의
- [ ] ZMQ 리시버 지연/중단 시 블로킹 금지 정책(타임아웃/실패 처리) 확정

**Dependencies**
- Phase 4
- Phase 2

**Success / Verification**
- [ ] `.wav` 생성이 원자적이며, 실패 시에도 입력/SED가 영향받지 않음
- [ ] KWS(리시버) 장애가 메인 파이프라인에 전파되지 않음

---

## Phase 7 — Supervisor / 오류 처리 / 종료 정책

**Goal**
- 장치 오류/스레드 예외/종료 시나리오를 통합 처리하고 graceful shutdown을 보장한다.

**Deliverables**
- `SystemEvent` 수집/정책(관측/종료 트리거)
- 종료 순서 및 타임아웃 정책

**Tasks**
- [ ] 수집할 시스템 이벤트(kind) 목록 확정(AUDIO_ERROR/AUDIO_FATAL/THREAD_DIED 등)
- [ ] `AUDIO_FATAL` 시 shutdown 트리거 및 종료 순서 정의
- [ ] 종료 타임아웃(무한 대기 금지) 및 큐 drop/완화 정책 명시
- [ ] 종료 시 `.tmp` 잔존 처리 방침 정리

**Dependencies**
- Phase 2~6

**Success / Verification**
- [ ] 임의 예외/장치 오류에서 정의된 정책대로 종료됨
- [ ] 강제 종료 없이도 합리적 시간 내 종료 가능

---

## Phase 8 — 실시간성/격리/회복력 테스트 하네스(NFR)

**Goal**
- 입력 보호/드롭 허용/격리/회복력을 반복 검증할 수 있게 한다.

**Deliverables**
- 입력 mock/replay 요구사항
- 장애/부하 주입 시나리오 + 기대 결과 체크리스트

**Tasks**
- [ ] 입력 mock/replay 모드 요구사항 정의(시간축 유지)
- [ ] 장애 시나리오 4종 정의(큐 full, SED 지연, ZMQ 실패, 디스크 IO 지연)
- [ ] 각 시나리오별 성공 기준(입력 thread 영향 없음 등) 작성
- [ ] 최소 관측 지표(드롭 카운트/지연/최신 ts/생존) 정의

**Dependencies**
- Phase 2~7

**Success / Verification**
- [ ] 장애/부하에서도 입력 thread가 멈추지 않는 기준이 충족
- [ ] drop으로 완화되고 시스템이 회복 가능

---

## Phase 9 — UI (모니터링/제어, Observer)

**Goal**
- Speech FSM 결과와 Non-speech 이벤트를 동시에 관측 가능하게 하되, 엔진 로직에 관여하지 않는다(읽기 전용).

**Deliverables**
- 관측 이벤트 스키마(FSM/Segment/Event) + 엔진→UI 전달 경로(비동기, drop 허용)

**Tasks**
- [ ] UI가 소비할 관측 이벤트 타입 3종 정의
- [ ] 엔진→UI direct call 금지 준수(큐/소켓 기반) 정책 확정
- [ ] UI 지연/중단 시 엔진 영향 없음 검증 시나리오 정의
- [ ] 표시 항목 최소 목록 확정(현재 FSM 상태, 최근 segment, 이벤트 label/score/time)

**Dependencies**
- Phase 4~6, Phase 5

**Success / Verification**
- [ ] UI가 느리거나 중단돼도 엔진이 정상 동작
- [ ] Speech FSM + Non-speech 이벤트가 동시에 관측 가능
