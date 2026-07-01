# FSM 분석: YAML 설정 → EMA → Class FSM → Aggregate FSM

> **대상 파일:** `configs/event_detection.yaml`, `acu_sed/event_detection_config.py`, `acu_sed/event_detection.py`, `acu_sed/threads/event_detection_thread.py`, `acu_sed/messages.py`

---

## 1. 전체 파이프라인 개요

```
sed_score 메시지 (SED Thread 출력)
    │
    ▼
┌──────────────────────────────────────────────────────────┐
│  EventDetector.process_scores()                          │
│                                                          │
│  ① Level Gate      ─ rms_dbfs 기반 전역 게이트           │
│  ② Co-occur Latch  ─ 카테고리 내 동시 라벨 증거 연장     │
│  ③ Per-class FSM   ─ EMA + Peak-Hold → 4-state FSM      │
│  ④ Aggregate FSM   ─ 카테고리 MAX + SUM → 4-level FSM   │
│                                                          │
└──────────────────────────────────────────────────────────┘
    │                          │
    ▼                          ▼
class_event 메시지        severity_change 메시지
(종류별 상태 전이)        (전체 심각도 전이)
```

EventDetection Thread(`event_detection_thread.py`)는 `sed_score_queue`에서 메시지를 소비하여 `EventDetector.process_scores()`를 호출하고, 결과 전이를 `event_output_queue`로 발행하는 얇은 래퍼이다.

---

## 2. YAML 설정 구조 (`configs/event_detection.yaml`)

### 2.1 최상위 구조

```yaml
level_gate:        # 전역 레벨 게이트 (오탐 억제)
defaults:          # 클래스/카테고리 공통 기본값
aggregate:         # 종합 FSM 임계값
emit_class_events: true
emit_severity_events: true
enable_fsm_transition_logs: true
categories:        # 카테고리 배열 (각각 classes 배열 포함)
```

### 2.2 `defaults` → `ClassSpec` 기본값 전파

`defaults` 블록의 값은 모든 카테고리/클래스에 기본값으로 적용된다. 개별 클래스에서 같은 필드를 명시하면 오버라이드한다.

```yaml
defaults:
  ema_alpha: 0.30           # EMA 계수
  peak_hold_gamma: 0.85     # 피크 홀드 감쇠
  onset_threshold: 0.40     # IDLE → ONSET
  active_threshold: 0.55    # ONSET → ACTIVE
  decay_threshold: 0.30     # ACTIVE → DECAY
  idle_threshold: 0.20      # DECAY → IDLE
  onset_hold_steps: 1       # 최소 ONSET 유지 (0.48s)
  decay_hold_steps: 2       # 최소 DECAY 유지 (0.96s)
  recent_latch_steps: 10    # 래치 유지 (4.8s)
  repeat: { ... }           # 반복 패턴 탐지
  soft_policy: { ... }      # soft-only 정책
  cooccur_latch: { ... }    # 동시 라벨 증거
```

**로딩 과정** (`event_detection_config.py`):
```
load_config_from_yaml()
  → defaults 있으면: _category_spec_from_dict_with_defaults()
      → _deep_merge_dict(defaults, category_dict)   # 카테고리 레벨
      → _deep_merge_dict(class_defaults, class_dict) # 클래스 레벨
  → defaults 없으면: _category_spec_from_dict() (기본값 전파 없음)
```

### 2.3 `level_gate` → 전역 레벨 게이트

```yaml
level_gate:
  min_rms_db_for_onset: -55.0    # 이 미만이면 ONSET 금지
  silence_rms_db: -60.0          # 이 이하면 silence 판정
  weight_lmin_db: -55.0          # 가중치 0% 하한
  weight_lmax_db: -18.0          # 가중치 100% 상한
  silence_decay_hold_scale: 0.5  # silence 시 decay hold 단축 배수
```

**가중치 계산:**
```
weight = clamp((rms_dbfs - Lmin) / (Lmax - Lmin), 0, 1)
effective_score = raw_score × weight
```

| rms_dbfs | weight | 의미 |
|----------|--------|------|
| -60 dBFS | 0.00 | 무음 → 스코어 완전 억제 |
| -55 dBFS | 0.00 | onset 금지 경계 |
| -36 dBFS | 0.51 | 중간 레벨 |
| -18 dBFS | 1.00 | 충분한 레벨 → 스코어 그대로 |

### 2.4 `categories` → 카테고리 + 클래스 정의

```yaml
categories:
  - name: gunshot_explosion          # 카테고리 이름
    severity_weight: 3.0             # 종합 FSM 기여 가중치
    cooccur_latch:                   # 동시 라벨 증거 설정
      enabled: true
      min_labels: 2                  # 2개 이상 라벨 동시 출현 시
      latch_steps: 8                 # 래치 8스텝(3.84s) 연장
      score_threshold: 0.25
    classes:
      - label: "Gunshot, gunfire"    # YAMNet display_name (정확히 일치)
        ema_alpha: 0.50              # defaults(0.30) 오버라이드
        peak_hold_gamma: 0.70
        onset_threshold: 0.28
        active_threshold: 0.45
        decay_threshold: 0.25
        idle_threshold: 0.18
        onset_hold_steps: 1
        decay_hold_steps: 4
        recent_latch_steps: 16
        subpattern_bonus:            # 후속 패턴 보너스
          enabled: true
          mode: additive
          post_onset_window_steps: 6
          require_anchor_recent: true
          min_rms_db: -40.0
          bonus_cap: 0.12
          rules:
            - any_of: ["Explosion", "Burst, pop", "Artillery fire"]
              min_score: 0.15
              weight: 0.07
            - any_of: ["Whoosh, swoosh, swish", "Vehicle", "Wind"]
              min_score: 0.12
              weight: 0.04
```

### 2.5 `aggregate` → 종합 FSM 임계값

```yaml
aggregate:
  attention_threshold: 1.0       # → ATTENTION 상승
  warning_threshold: 2.0         # → WARNING 상승
  emergency_threshold: 3.0       # → EMERGENCY 상승
  normal_threshold: 0.5          # → NORMAL 하강 (hold 후)
  attention_down_threshold: 1.0  # → ATTENTION 하강 (hold 후)
  warning_down_threshold: 2.0    # → WARNING 하강 (hold 후)
  hold_steps: 6                  # 하강 전 최소 유지 (2.88s)
```

---

## 3. YAML → 데이터클래스 매핑

| YAML 섹션 | Config 클래스 | 핵심 필드 |
|-----------|--------------|----------|
| `level_gate` | `LevelGateConfig` | min_rms_db_for_onset, silence_rms_db, weight_lmin/lmax_db |
| `defaults` | (merge용 dict) | 모든 ClassSpec/CategorySpec 필드의 기본값 |
| `aggregate` | `AggregateFsmConfig` | attention/warning/emergency_threshold, hold_steps |
| `categories[].name/severity_weight` | `CategorySpec` | name, severity_weight, repeat, soft_policy, cooccur_latch |
| `categories[].classes[]` | `ClassSpec` | label, ema_alpha, thresholds, hold_steps, subpattern_bonus |
| (최상위) | `EventDetectionConfig` | categories, aggregate, level_gate, emit flags |

---

## 4. EMA (Exponential Moving Average)

### 4.1 역할

모델이 0.48s마다 출력하는 raw class score는 프레임 간 변동이 크다. EMA는 이를 평활화(smoothing)하여 FSM 입력 신호를 안정화한다.

### 4.2 수식

```
첫 프레임:  smoothed = raw_score
이후:       smoothed = α × raw_score + (1 - α) × smoothed_prev
```

`α`(ema_alpha)가 클수록 최신 값에 민감하고, 작을수록 과거 값을 오래 유지한다.

### 4.3 YAML에서의 튜닝 패턴

| 소리 유형 | ema_alpha | 이유 |
|----------|-----------|------|
| TYPE A 단발(Gunshot, Explosion) | 0.50 | 순간 피크를 빠르게 반영 |
| TYPE C 지속(Screaming, Crying) | 0.25~0.30 | 끊김 허용, 평균 유지 |
| TYPE C 호흡계(Breathing, Wheeze) | 0.22 | 느린 변화 추적 |

### 4.4 Peak-Hold 보조 신호

EMA만으로는 1-프레임 임펄스 피크를 놓칠 수 있다. Peak-Hold는 감쇠형 최대값 추적기이다.

```
peak_hold = max(raw_effective, peak_hold_prev × gamma)
signal = max(smoothed, peak_hold)   ← 이것이 FSM 입력
```

- `gamma` 0.70 (Gunshot): 빠른 감쇠 → 단발 피크 이후 빨리 떨어짐
- `gamma` 0.88 (Explosion): 느린 감쇠 → 잔향이 오래 남음

### 4.5 Subpattern Bonus

ONSET/ACTIVE 상태의 앵커 클래스가 있을 때, 함께 나타나는 동반 클래스 패턴을 감지하여 raw_score에 보너스를 가산한다.

```
# additive mode
raw_effective = clip(raw_score + bonus, 0, 1)

# multiplicative mode
raw_effective = clip(raw_score × (1 + bonus), 0, 1)
```

**예시 (Gunshot, gunfire):**
```yaml
rules:
  - any_of: ["Explosion", "Burst, pop", "Artillery fire"]
    min_score: 0.15    # 동반 클래스 최소 점수
    weight: 0.07       # 보너스 기여
  - any_of: ["Whoosh, swoosh, swish", "Vehicle", "Wind"]
    min_score: 0.12
    weight: 0.04
# bonus_cap: 0.12 → 최대 보너스 제한
```

총성 후 폭발음이나 탄환 휘파람 소리가 같이 들리면, 총성 raw_score에 최대 +0.12를 더해 onset/active 진입을 돕는다.

---

## 5. Per-class FSM (ClassFsm)

### 5.1 상태 다이어그램

```
                  signal ≥ onset_threshold
        ┌─────────────────────────────────────┐
        │                                     ▼
    ┌───────┐                            ┌─────────┐
    │ IDLE  │                            │  ONSET  │
    └───────┘                            └─────────┘
        ▲                                     │
        │  signal < idle_threshold             │ signal ≥ active_threshold
        │  AND decay_hold 충족                 │ AND onset_hold_steps 충족
        │  AND latch 만료                      ▼
    ┌─────────┐                          ┌─────────┐
    │  DECAY  │◄─────────────────────────│ ACTIVE  │
    └─────────┘  signal < decay_threshold└─────────┘
        │                                     ▲
        │      signal ≥ active_threshold      │
        └─────────────────────────────────────┘
                    (Re-trigger)
```

### 5.2 상태별 전이 조건 (코드 기준)

| 현재 상태 | 전이 조건 | 다음 상태 |
|----------|----------|----------|
| **IDLE** | `signal ≥ onset_threshold` AND `onset_allowed` | ONSET |
| **ONSET** | `signal < idle_threshold` AND `latch_remaining ≤ 0` | IDLE (false trigger) |
| **ONSET** | `signal ≥ active_threshold` AND `steps_in_state ≥ onset_hold_steps` | ACTIVE |
| **ACTIVE** | `signal < decay_threshold` | DECAY |
| **DECAY** | `signal ≥ active_threshold` | ACTIVE (re-trigger) |
| **DECAY** | `signal < idle_threshold` AND `steps ≥ decay_hold_steps × scale` AND `latch ≤ 0` | IDLE |

여기서 `signal = max(smoothed_ema, peak_hold)` 이다.

### 5.3 히스테리시스 임계값 구조

```
1.0 ─┬───────────────────────────────
     │
     │  active_threshold (0.45)  ──── ONSET→ACTIVE / DECAY→ACTIVE
     │
     │  onset_threshold  (0.28)  ──── IDLE→ONSET
     │
     │  decay_threshold  (0.25)  ──── ACTIVE→DECAY
     │
     │  idle_threshold   (0.18)  ──── ONSET→IDLE / DECAY→IDLE
     │
0.0 ─┴───────────────────────────────
```

onset과 idle, active와 decay 사이에 갭이 있어 경계값 부근에서의 진동(chattering)을 방지한다.

### 5.4 Hold Steps와 Latch

**Hold Steps** — 최소 상태 유지 시간:
- `onset_hold_steps = 1`: ONSET에 최소 1스텝(0.48s) 머문 후에야 ACTIVE로 갈 수 있음
- `decay_hold_steps = 4`: DECAY에 최소 4스텝(1.92s) 머문 후에야 IDLE로 돌아감

**Latch** — ONSET 진입 시 설정되는 카운트다운 타이머:
- `recent_latch_steps = 16`: ONSET 진입 시 16스텝(7.68s) 카운터 시작
- latch가 남아 있는 동안은 ONSET→IDLE, DECAY→IDLE 전이가 금지됨
- 짧은 끊김으로 인한 조기 IDLE 복귀를 방지하는 안전장치

**Co-occur Latch 연장:**
같은 카테고리에서 `score_threshold` 이상인 라벨이 `min_labels`개 이상 동시에 나타나면, 해당 카테고리 모든 클래스의 latch를 `latch_steps`만큼 연장한다.

### 5.5 YAML 예시별 파라미터 비교

| 클래스 | α | γ | onset | active | decay | idle | onset_hold | decay_hold | latch |
|--------|-----|-----|-------|--------|-------|------|-----------|-----------|-------|
| Gunshot, gunfire | 0.50 | 0.70 | 0.28 | 0.45 | 0.25 | 0.18 | 1 | 4 | 16 |
| Screaming | 0.30 | 0.85* | 0.34 | 0.45 | 0.24 | 0.16 | 1 | 4 | 20 |
| Breathing | 0.22 | 0.85* | 0.35 | 0.48 | 0.25 | 0.18 | 3 | 6 | 30 |
| Glass | 0.50 | 0.80 | 0.30 | 0.45 | 0.25 | 0.18 | 1 | 4 | 16 |

(*defaults에서 상속)

**설계 의도:**
- 단발음(Gunshot): 높은 α + 낮은 γ → 빠른 반응, 빠른 감쇠
- 지속음(Screaming): 낮은 α → 끊김 허용, 긴 latch → 오래 유지
- 느린 변화(Breathing): 매우 낮은 α, 높은 onset_hold → 확실할 때만 전이

---

## 6. Aggregate FSM (종합 심각도 FSM)

### 6.1 상태 다이어그램

```
               score ≥ 1.0          score ≥ 2.0          score ≥ 3.0
    ┌────────┐ (즉시) ┌────────────┐ (즉시) ┌─────────┐ (즉시) ┌───────────┐
    │ NORMAL │───────►│ ATTENTION  │───────►│ WARNING │───────►│ EMERGENCY │
    └────────┘        └────────────┘        └─────────┘        └───────────┘
        ▲   score < 0.5   ▲   score < 1.0      ▲   score < 2.0     │
        │   (hold 후)     │   (hold 후)         │   (hold 후)       │
        └─────────────────┘                     └───────────────────┘
```

### 6.2 집계 점수(aggregate_score) 계산

```python
# 상태별 기여 배수
STATE_MULTIPLIER = {
    IDLE:   0.0,    # 기여 없음
    ONSET:  0.5,    # 절반 기여
    ACTIVE: 1.0,    # 전체 기여
    DECAY:  0.25,   # 약간 기여
}
```

**계산 과정:**

```
1. 각 카테고리 내에서 가장 높은 상태의 클래스를 선택 (MAX)
   → 같은 카테고리의 상관된 클래스 중복 계산 방지

2. 카테고리 기여 = severity_weight × STATE_MULTIPLIER[best_state]

3. 모든 카테고리 기여를 합산 (SUM)
   → 독립 이벤트는 합산으로 심각도 증폭
```

### 6.3 실제 시나리오 시뮬레이션

**시나리오: 총성 + 비명**

```
gunshot_explosion 카테고리:
  - Gunshot, gunfire: ACTIVE
  - Explosion: ONSET
  - (나머지: IDLE)
  → best_state = ACTIVE (rank 3 > 1)
  → 기여 = 3.0 × 1.0 = 3.0

human_scream_crying_vocal 카테고리:
  - Screaming: ACTIVE
  - Shout: IDLE
  → best_state = ACTIVE
  → 기여 = 2.1 × 1.0 = 2.1

aggregate_score = 3.0 + 2.1 = 5.1
→ 5.1 ≥ 3.0(emergency_threshold) → EMERGENCY
```

**시나리오: 사이렌만 감지 (ONSET)**

```
siren 카테고리 (defaults 기반이라면):
  - Siren: ONSET
  → 기여 = 2.0 × 0.5 = 1.0

aggregate_score = 1.0
→ 1.0 ≥ 1.0(attention_threshold) → ATTENTION
→ 1.0 < 2.0(warning_threshold) → ATTENTION에서 멈춤
```

### 6.4 비대칭 전이: 즉시 상승 / 지연 하강

```
상승(Escalation):
  조건 충족 → 같은 step에서 즉시 전이
  연속 점프 가능: NORMAL → ATTENTION → WARNING → EMERGENCY (한 step에)

하강(De-escalation):
  hold_steps(6스텝, 2.88s) 이상 현재 레벨에 머문 후에만 가능
  한 번에 한 단계만 하강
```

이 비대칭 설계로:
- 위험 상황 발생 시 **즉각 대응** (지연 없음)
- 위험 해소 시 **확인 후 완화** (진동 방지)

---

## 7. 부가 메커니즘

### 7.1 Level Gate (전역 오탐 억제)

`process_scores()` 진입 시 rms_dbfs로 3가지를 결정:

| 판단 | 조건 | 효과 |
|------|------|------|
| onset 금지 | `rms_dbfs < -55` | ClassFsm의 IDLE→ONSET 전이 차단 |
| score 감쇠 | `weight = f(rms_dbfs)` | 모든 클래스 점수를 weight로 곱함 |
| silence decay 가속 | `rms_dbfs ≤ -60` | decay_hold_steps를 0.5배로 단축 |

### 7.2 Repeat Tracker (반복 패턴 탐지)

경보/사이렌처럼 주기적으로 ON/OFF를 반복하는 소리를 위한 보조 장치.

```yaml
repeat:
  enabled: false        # 기본 OFF (YAML에서 카테고리별 활성화)
  window_steps: 40      # 19.2s 윈도우
  min_active_hits: 2    # 윈도우 내 ACTIVE 2회 이상
  repeat_latch_steps: 40  # repeat 확정 시 래치 유지
```

repeat이 확정되면 해당 카테고리의 STATE_MULTIPLIER가 최소 1.0으로 보장되어, DECAY/IDLE 상태에서도 기여가 유지된다.

### 7.3 Soft Policy (soft-only 카테고리 제한)

```yaml
soft_policy:
  no_confirm_alone: true
```

soft-only 카테고리만 활성화되고 다른 "hard" 카테고리가 없으면, aggregate_score가 `warning_threshold - ε`로 캡된다. WARNING 이상으로 올라가려면 반드시 hard 카테고리가 동반되어야 한다.

---

## 8. 출력 메시지

### 8.1 `class_event` (종류별 FSM 전이)

```json
{
    "type": "class_event",
    "schema_version": 1,
    "stream_ts": 12.48,
    "label": "Gunshot, gunfire",
    "category": "gunshot_explosion",
    "prev_state": "ONSET",
    "new_state": "ACTIVE",
    "smoothed_score": 0.52,
    "raw_score": 0.61
}
```

ClassFsm 상태 전이가 발생할 때만 발행된다.

### 8.2 `severity_change` (종합 심각도 전이)

```json
{
    "type": "severity_change",
    "schema_version": 1,
    "stream_ts": 12.48,
    "prev_level": "ATTENTION",
    "new_level": "WARNING",
    "aggregate_score": 2.35,
    "active_categories": {
        "gunshot_explosion": "ACTIVE",
        "human_scream_crying_vocal": "ONSET"
    },
    "repeat_categories": {}
}
```

AggregateFsm 레벨 전이가 발생할 때만 발행된다.

### 8.3 `severity_status` (프레임별 상태 스냅샷)

severity가 NORMAL이 아닐 때 매 프레임 발행. 현재 상태를 지속적으로 모니터링할 수 있게 한다.

---

## 9. YAML 카테고리 구성 요약

현재 `configs/event_detection.yaml`에 정의된 카테고리:

| 카테고리 | severity_weight | 클래스 수 | 소리 유형 | 특이사항 |
|---------|----------------|----------|----------|---------|
| gunshot_explosion | 3.0 | 7 | 총성/폭발/불꽃놀이 | cooccur_latch + subpattern_bonus 활성 |
| glass_break_hard | 2.0 | 5 | 유리 파손 | cooccur_latch 활성 |
| human_scream_crying_vocal | 2.1 | 6 | 비명/울음 | subpattern_bonus 활성 |
| human_distress_pain | 2.1 | 7 | 고통/호흡 | subpattern_bonus 활성, Breathing onset_hold=3 |

### 9.1 소리 유형별 튜닝 전략

```
TYPE A (단발/충격음) ─ Gunshot, Glass, Explosion
  ema_alpha: 0.45~0.50  (빠른 반응)
  peak_hold_gamma: 0.70~0.82 (빠른~중간 감쇠)
  onset_hold_steps: 1 (빠른 확정)
  decay_hold_steps: 3~5 (적당한 유지)

TYPE C (지속/음성) ─ Screaming, Crying, Wail
  ema_alpha: 0.25~0.30 (느린 반응, 끊김 허용)
  peak_hold_gamma: 0.85 (기본값, 느린 감쇠)
  onset_hold_steps: 1~2 (약간의 확인 시간)
  decay_hold_steps: 4~5 (긴 유지)
  recent_latch_steps: 16~24 (오래 기억)

TYPE D (느린 변화) ─ Breathing, Wheeze
  ema_alpha: 0.22 (매우 느린 반응)
  onset_hold_steps: 3 (확실할 때만)
  decay_hold_steps: 6 (매우 긴 유지)
  recent_latch_steps: 30 (매우 오래 기억)
```

---

## 10. 데이터 흐름 추적 (End-to-End)

한 프레임의 처리를 시간순으로 추적한다:

```
[SED Thread] 0.96s 윈도우 추론 완료
  → class_scores: {"Gunshot, gunfire": 0.42, "Explosion": 0.18, ...}
  → peak: 0.35, rms: 0.28, peak_dbfs: -9.1, rms_dbfs: -11.0
  → sed_score 메시지 발행 → sed_score_queue

[EventDetection Thread] sed_score 메시지 수신

  ① Level Gate:
     rms_dbfs = -11.0 → weight = clamp((-11 - (-55)) / (-18 - (-55)), 0, 1) = 1.0
     onset_allowed = true (rms > -55)
     silence = false (rms > -60)

  ② Co-occur Latch:
     gunshot_explosion: Gunshot=0.42≥0.25, Explosion=0.18<0.25 → 1개 < min_labels(2) → 미적용

  ③ Per-class FSM (Gunshot, gunfire):
     weighted_score = 0.42 × 1.0 = 0.42
     subpattern_bonus: Explosion=0.18≥0.15 → +0.07 (rule 1 hit)
       raw_effective = clip(0.42 + 0.07, 0, 1) = 0.49
     EMA: smoothed = 0.50 × 0.49 + 0.50 × prev
     peak_hold = max(0.49, prev × 0.70)
     signal = max(smoothed, peak_hold)
     → signal ≥ 0.28(onset)? → IDLE→ONSET 전이!
     → ClassFsmTransition 발행

  ④ Aggregate FSM:
     gunshot_explosion best_state = ONSET → 기여 = 3.0 × 0.5 = 1.5
     aggregate_score = 1.5
     → 1.5 ≥ 1.0(attention) → NORMAL→ATTENTION
     → SeverityTransition 발행

[EventDetection Thread] 메시지 발행:
  → class_event: Gunshot IDLE→ONSET
  → severity_change: NORMAL→ATTENTION (score=1.5)
  → severity_status: ATTENTION (매 프레임)
```
