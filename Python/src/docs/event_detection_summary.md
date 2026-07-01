# Event Detection Summary (EMA + FSM)

이 문서는 `acu_sed`의 Event Detection(이벤트 디텍션) 모듈이 **SED 모델의 class score 스트림**을 입력으로 받아,
**EMA(지수이동평균) 스무딩 → 클래스별 FSM → 카테고리별 집계 → 종합 Severity FSM → 이벤트 메시지 발행**으로 이어지는
전체 구조를 요약한다.

---

## 관련 파일

- 설정/스펙 로딩
  - `configs/event_detection.yaml`: 운영/실험용 YAML 설정 예시
  - `acu_sed/event_detection_config.py`: dataclass 스펙 정의 + YAML load/save
- 순수 로직(스레드/큐 의존 없음)
  - `acu_sed/event_detection.py`: EMA, 클래스별 FSM, 집계 점수, Severity FSM, 오케스트레이터
- 런타임(스레드) 연결
  - `acu_sed/threads/sed_thread.py`: 오디오 윈도우 → SED 추론 → `sed_score` 메시지 생성
  - `acu_sed/threads/event_detection_thread.py`: `sed_score` 소비 → detector 수행 → `class_event`/`severity_change` 발행
- 메시지 스키마
  - `acu_sed/messages.py`: `sed_score`, `class_event`, `severity_change` 타입 정의

---

## 입력/출력 메시지

### 입력: `sed_score`

- 생산자: `run_sed_thread()` (`acu_sed/threads/sed_thread.py`)
- 핵심 필드
  - `class_scores: Dict[str, float]`
    - 키: 클래스 label 문자열 (보통 YAMNet `display_name`)
    - 값: [0, 1] 범위 score (관례)

### 출력: `class_event` (옵션)

- 생산자: `run_event_detection_thread()`가 detector의 클래스별 FSM 전이를 메시지로 변환
- 발생 조건: `emit_class_events: true`
- 핵심 필드
  - `label`, `category`, `prev_state`, `new_state`, `smoothed_score`, `raw_score`

### 출력: `severity_change` (옵션)

- 발생 조건: `emit_severity_events: true` AND 종합 Severity 레벨 전이가 발생했을 때
- 핵심 필드
  - `prev_level`, `new_level`, `aggregate_score`, `active_categories`

---

## 설정 구조 (YAML → dataclass)

설정은 크게 3부분:

1) `aggregate`: 종합 Severity FSM 임계값/hold
2) 메시지 발행 스위치: `emit_class_events`, `emit_severity_events`
3) `categories`: 카테고리별 클래스 매핑 + 클래스별 EMA/FSM 파라미터

YAML은 `load_config_from_yaml()`에서 `EventDetectionConfig`로 로드된다.

### 클래스 단위 파라미터 (`ClassSpec`)

`ClassSpec`는 YAMNet 클래스 1개(label 1개)에 대한 파라미터 묶음이다.

- `label` (필수)
- EMA
  - `ema_alpha`
- FSM 임계값(히스테리시스)
  - `onset_threshold`, `active_threshold`, `decay_threshold`, `idle_threshold`
- 디바운싱(최소 유지 스텝)
  - `onset_hold_steps`, `decay_hold_steps`
- 래치(최소 유지)
  - `recent_latch_steps`

주의:
- 주석에는 “CSV(display_name)와 정확히 일치”라고 되어 있지만, 코드상 강제 검증은 없다.
- 첫 프레임 처리 시 `class_scores`에 없는 `label`들이 있으면 warning만 남긴다.

### 카테고리 단위 파라미터 (`CategorySpec`)

- `name`
- `severity_weight`: 종합 집계 점수에 곱해지는 가중치
- `classes`: 관련 `ClassSpec` 목록

### 종합 Severity FSM 파라미터 (`AggregateFsmConfig`)

- 상승 임계값(즉시 전이)
  - `attention_threshold`, `warning_threshold`, `emergency_threshold`
- 하강 임계값(hold 이후 전이)
  - `normal_threshold`, `attention_down_threshold`, `warning_down_threshold`
- 하강 전 최소 유지 스텝
  - `hold_steps`

### 런타임 폴링 파라미터 (`poll_timeout_s`)

- `poll_timeout_s`: `event_detection_thread`가 입력 큐가 비었을 때 `stop_event`를 확인하는 타임아웃(seconds)
  - 값이 작을수록 종료 반응은 빠르지만 idle 상태 wake-up이 잦아질 수 있음

---

## 내부 자료구조

### 1) EMA: `EmaTracker`

- 위치: `acu_sed/event_detection.py`
- 역할: raw score 스트림을 EMA로 스무딩

EMA 업데이트(개념):

    초기값: 첫 raw를 그대로 사용
    이후: ema(t) = alpha * raw(t) + (1 - alpha) * ema(t-1)

- `alpha`는 `ClassSpec.ema_alpha`를 사용

### 2) 클래스별 FSM: `ClassFsm`

- 상태: `IDLE → ONSET → ACTIVE → DECAY`
- 입력: `(raw_score, stream_ts)`
- 출력: 상태 전이가 있을 때만 `ClassFsmTransition` 레코드 1개

상태 전이 개요:

- `IDLE → ONSET`
  - 조건: `smoothed >= onset_threshold`
  - ONSET 진입 시 래치 카운터를 `recent_latch_steps`로 설정

- `ONSET → ACTIVE`
  - 조건:
    - `smoothed >= active_threshold`
    - AND `steps_in_state >= onset_hold_steps`

- `ONSET → IDLE` (false trigger 복귀)
  - 조건:
    - `smoothed < idle_threshold`
    - AND `latch_remaining <= 0`

- `ACTIVE → DECAY`
  - 조건: `smoothed < decay_threshold`

- `DECAY → ACTIVE` (재트리거)
  - 조건: `smoothed >= active_threshold`

- `DECAY → IDLE`
  - 조건:
    - `smoothed < idle_threshold`
    - AND `steps_in_state >= decay_hold_steps`
    - AND `latch_remaining <= 0`

래치(`recent_latch_steps`)는 impulsive 이벤트가 너무 빨리 IDLE로 떨어지는 것을 방지하기 위한 장치로,
ONSET 진입 직후 일정 스텝 동안은 IDLE 복귀를 막는다.

### 3) 집계 점수: `compute_aggregate_score()`

종합 severity를 만들기 위한 단일 스칼라 점수 `aggregate_score`를 계산한다.

- 카테고리 내: MAX (유사 클래스 중복 방지)
- 카테고리 간: SUM (독립 이벤트 합산)

중요: 현재 구현은 `smoothed_score` 크기 자체를 합산하지 않고,
FSM 상태에 따른 multiplier로 기여도를 계산한다.

    contribution = severity_weight(category) * state_multiplier(fsm.state)

state multiplier는 고정 상수:

- IDLE: 0.0
- ONSET: 0.5
- ACTIVE: 1.0
- DECAY: 0.25

### 4) 종합 Severity FSM: `AggregateFsm`

- 레벨: `NORMAL → ATTENTION → WARNING → EMERGENCY`
- 입력: `aggregate_score`
- 규칙
  - 상승(escalation): 즉시 전이
  - 하강(de-escalation): `hold_steps` 이상 유지 후 down-threshold 만족 시에만 전이

출력은 레벨 전이가 있을 때만 `SeverityTransition` 1개.

### 5) 오케스트레이터: `EventDetector`

- 역할: config에 정의된 모든 `ClassFsm`을 생성하고, 프레임 단위 처리 흐름 제공
- 주요 메서드
  - `process_scores(class_scores, stream_ts) -> (class_transitions, severity_transition)`
  - `get_snapshot()`: 디버깅/모니터링용 상태 요약

`process_scores()` 수행 순서:

1) 각 configured label에 대해 raw score를 `class_scores.get(label, 0.0)`로 읽음
2) `ClassFsm.step()` 호출 → 클래스 전이 목록 수집
3) `compute_aggregate_score()` → 종합 점수 계산
4) 카테고리별 best state를 계산해 `active_categories` 구성(IDLE 제외)
5) `AggregateFsm.step()` → severity 전이 여부 계산

---

## 전체 처리 프로세스(런타임)

1) 오디오 입력/버퍼링
2) `run_sed_thread`가 슬라이딩 윈도우 단위로 모델 추론
3) `sed_score` 메시지 발행 (`class_scores` 포함)
4) `run_event_detection_thread`가 `sed_score` 소비
5) `EventDetector.process_scores()` 수행
6) 설정에 따라 메시지 발행
   - 클래스 FSM 전이 → `class_event`
   - severity 레벨 전이 → `severity_change`

---

## 튜닝 시 참고 포인트

- `ema_alpha`
  - 작을수록(예: 0.25) 완만하고 sustained에 유리
  - 클수록(예: 0.5) 반응이 빠르고 impulsive에 유리
- `onset_threshold` vs `idle_threshold`
  - 히스테리시스를 만들려면 보통 `onset_threshold > idle_threshold`가 자연스럽다.
- `onset_hold_steps`, `decay_hold_steps`
  - 너무 작으면 깜빡임/진동 가능
  - 너무 크면 반응이 둔해짐
- `recent_latch_steps`
  - impulsive 이벤트가 너무 빨리 꺼지는 경우 증가
  - 과하면 false trigger가 길게 유지될 수 있음
- `severity_weight`
  - 종합 점수는 상태 기반이므로, weight는 “이 카테고리가 severity에 기여하는 크기”를 직접 스케일한다.

---

## 빠른 실행 예(스모크 스크립트)

- `scripts/smoke_phase3_live_sed_onnx.py --enable-events --event-config configs/event_detection.yaml`
- `scripts/smoke_phase3_file_sed_onnx.py --enable-events --event-config configs/event_detection.yaml`

위 스크립트들은 `args.event_config`가 있으면 `load_config_from_yaml()`을 통해 YAML을 로드하고,
`run_event_detection_thread()`에 그대로 주입한다.
