# Decision Log (결정 기록) — Real-time Audio SED + FSM 기반 Segment Pipeline

기준(SSoT): 요구/정의는 [docs/prd.md](prd.md)  
구현 순서/전략은 [docs/plan.md](plan.md)  
본 문서 목적: PRD/Plan에 흩어지기 쉬운 “정책/규약/스키마” 결정을 단일 위치에서 관리한다.

---

## 운영 규칙

- PRD/Plan에서 “정책·규약·스키마”가 필요하면, 본 문서의 `DEC-xxx`로 결정하고 PRD/Plan은 해당 ID를 참조한다.
- 상태 정의
  - Proposed: 제안 상태(미확정)
  - Accepted: 확정(Phase 진행 시 준수 의무)
  - Rejected: 채택하지 않음
  - Superseded: 다른 결정으로 대체됨(대체 ID를 명시)
- 변경 규칙
  - Accepted 결정을 바꾸려면 새 결정을 추가하고 이전 결정을 Superseded로 만든다(기존 내용을 “조용히 수정” 금지).
- 표기 규칙
  - 시간값은 `stream_ts`(단일 timebase) 기준으로 표현한다.
  - 메시지 키는 snake_case를 기본으로 한다.

---

## 결정 목록

- DEC-001 Timebase 표준화 (Accepted)
- DEC-002 Queue 드롭/우선순위 정책 (Accepted)
- DEC-003 내부 메시지 스키마 표준 (Accepted)
- DEC-004 문서 루트/링크 Canonicalization (Accepted)
- DEC-005 이벤트/세그먼트 네이밍 규약 (Proposed)

---

## Phase 0 Decisions

### DEC-001 — Timebase 표준화

- ID: DEC-001
- Date: 2025-12-22
- Status: Accepted
- Decision
  - 모든 스레드/메시지의 시간 기준은 `stream_ts`로 통일한다.
  - `stream_ts`는 “오디오 스트림 시작 시점 = 0”을 기준으로 하는 monotonic seconds(초 단위)이다.
  - 로직 판단(FSM 경계, 이벤트 발생/종료, 윈도우 정렬)은 wall-clock이 아니라 `stream_ts`만 사용한다.
- Rationale
  - wall-clock은 NTP/시간 보정으로 점프 가능해 실시간 FSM 경계 판단에 취약하다.
  - monotonic 기반은 thread 간 정렬/비교가 안정적이며 디버깅이 단순하다.
- Alternatives (검토했으나 채택하지 않음)
  - wall-clock epoch seconds만 사용
  - `monotonic_ns` 정수 나노초로 통일
  - 오디오 sample index만 사용
- Consequences
  - 모든 메시지의 `timestamp/start_ts/end_ts` 성격의 필드는 `stream_ts` 기준으로 해석된다.
  - 사람이 읽기 쉬운 시간(로깅/UI)은 필요 시 `stream_ts`를 별도 변환해 표시한다(표준은 `stream_ts` 유지).

---

### DEC-002 — Queue 드롭/우선순위 정책 (실시간 보호)

- ID: DEC-002
- Date: 2025-12-22
- Status: Accepted
- Decision
  - 모든 Queue는 bounded이다.
  - 실시간 입력 보호를 위해 Queue full 시 블로킹을 금지하며, 큐별 드롭 정책을 명시한다.
  - `segment_cmd_queue`는 “드롭 최소화”가 목표이며, full은 정상 상태로 간주하지 않는다.
- Queue 정책 표(확정)
  - `sed_score_queue`
    - full 시 동작: oldest-drop(=최신 유지)
    - put 방식: non-blocking 우선(실패 시 드롭)
    - 목적: 후속 소비자가 밀려도 최신 score로 계속 동작
  - `event_output_queue`
    - full 시 동작: oldest-drop(=최신 유지)
    - put 방식: non-blocking 우선(실패 시 드롭)
    - 목적: UI/관측 지연이 엔진에 영향 주지 않음
  - `system_event_queue`
    - full 시 동작: oldest-drop 또는 별도 크기 상향(치명 이벤트 보존 우선)
    - put 방식: non-blocking 우선
    - 목적: 종료/장애 정책이 이벤트 적체로 멈추지 않음
  - `segment_cmd_queue` (선택 3번 채택: “크게 잡고, full은 비정상 + 신규 드롭”)
    - 기본: 큐 크기를 다른 제어 큐보다 크게 잡는다(경계 명령 유실 최소화 목적).
    - full은 비정상 상태로 판단하고 `SystemEvent`를 발생시켜 관측 가능하게 만든다.
    - full 시 동작: 신규 명령 드롭(=oldest 보존) 원칙을 따른다.
- Rationale
  - SED/Event는 “최신 정보 가치가 높음” → latest-wins가 합리적.
  - Segment 경계 명령은 유실 시 결과 파일이 영구적으로 사라질 수 있음 → 보존 우선.
- Consequences
  - 큐 드롭 카운터(또는 로그)를 통해 드롭이 실제로 발생했는지 관측 가능해야 한다.
  - `segment_cmd_queue` full이 반복되면 시스템 설계/부하가 맞지 않는 신호로 간주하고 Phase 8 시나리오에서 재현/완화해야 한다.

---

### DEC-003 — 내부 메시지 스키마 표준 (공통 필드 + 버전)

- ID: DEC-003
- Date: 2025-12-22
- Status: Accepted
- Decision
  - 스레드 간 메시지는 “JSON 직렬화 가능한 dict” 형태를 표준으로 한다(언어/IPC 확장 대비).
  - 모든 메시지는 공통 필드를 포함한다.
    - `type`: 메시지 타입 식별자
    - `schema_version`: 정수 버전(초기 1)
    - `stream_ts`: DEC-001의 timebase
  - 키 네이밍은 snake_case를 사용한다.
- 메시지별 필수 필드(최소)
  - SedScoreMessage (`type=sed_score`)
    - `schema_version`, `stream_ts`, `window_start_ts`, `window_end_ts`, `class_scores`
  - SegmentCmd (`type=segment_cmd`)
    - `schema_version`, `stream_ts`, `segment_type`, `start_ts`, `end_ts`, `reason`
  - EventMessage (`type=event`)
    - `schema_version`, `stream_ts`, `event_name`, `state`, `score`
  - SystemEvent (`type=system_event`)
    - `schema_version`, `stream_ts`, `kind`, `detail`
- Meta 정책
  - `meta`는 선택 필드로 허용하되, 로직의 필수 입력으로 의존하지 않는다(있으면 진단/관측용).
- Rationale
  - 스레드 경계/ZeroMQ 확장 시 동일 계약을 재사용 가능.
  - `schema_version`으로 점진적 변경과 호환성 관리가 쉬움.
- Consequences
  - PRD/Plan의 메시지 예시는 필요 시 이 규약에 맞춰 업데이트하거나, “예시는 단순화됨”을 명시해야 한다.
  - 스키마 변경(필수 필드 변경 등)은 `schema_version` 증가 및 호환성 규칙을 동반해야 한다.

---

### DEC-004 — 문서 루트/링크 Canonicalization

- ID: DEC-004
- Date: 2025-12-22
- Status: Accepted
- Decision
  - 문서 루트는 `docs/`로 canonicalize한다(대소문자 혼용 금지).
  - 문서 간 링크는 `docs/` 내부 기준의 상대경로만 사용한다.
- Rationale
  - macOS에서는 대소문자 비구분으로 “우연히 동작”할 수 있어 CI/배포 환경에서 깨질 수 있다.
  - 상대경로 표준화가 이동/복제에 강하다.
- Consequences
  - 문서에 `Docs/` 경로가 남아있다면 모두 `docs/`로 정리해야 한다.

---

### DEC-005 — 이벤트/세그먼트 네이밍 규약

- ID: DEC-005
- Date: 2025-12-22
- Status: Proposed
- Decision (제안)
  - Event Analyzer가 발행하는 `event_name`은 고정 문자열 집합으로 관리한다.
  - 초기 이벤트 이름 제안(PascalCase): `Scream`, `GlassBreak`, `Impact`, `Alarm`
  - Segment Extractor의 `segment_type`은 초기에는 `speech` 단일 값으로 시작한다.
- Rationale
  - UI/로그/후단 시스템 계약이 단순해진다.
  - 이벤트 분류 체계가 흔들리면 룰 기반 분석/집계가 어렵다.
- Open question
  - Event 이름을 PascalCase로 고정할지, snake_case로 고정할지 최종 확정 필요.
- Consequences
  - YAMNet 클래스 → event_name 매핑 테이블이 필요하다(Phase 5 산출물).

---

## Phase 0 완료 기준(문서 관점)

- DEC-001/002/003/004는 Accepted로 잠금 완료(현재 반영됨).
- DEC-005는 Phase 5 설계 중 확정(또는 대체 결정으로 Superseded)한다.
- PRD/Plan에서 시간/큐/스키마 관련 문장은 가능하면 `DEC-xxx` 참조로 바꾸고, 중복 서술을 줄인다.
