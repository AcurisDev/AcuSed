# Temporal Event Context — Situation-Aware Severity Escalation

> **작성**: 2026-07-23, Cowork 세션 (설계 검토·제안 문서, `docs/thought/`)
> **주제**: 과거 이벤트 히스토리를 severity 판단에 반영하는 계층("간헐적 유리 깨짐 → 큰 비명"에서 비명을 더 중요하게)의 설계 공간 정리와, **현 시스템에 맞는 구체 제안**.
> **성격**: 아이디어/설계 문서. 구현 착수 시에는 CLAUDE.md 신규설계 절차(계약 (A)(B)(C) 사용자 승인 → `docs/prompts/NNN` → 기록 3종 → GD-xxx)를 따른다.
> **관련**: [2026-07-23_sed_class_weight_review.md](2026-07-23_sed_class_weight_review.md) · [decisions.md](../decisions.md) GD-070(그룹 도입 패턴)/GD-071(YAML 확장 패턴)/GD-073(실측 규율) · `internal/detect/detector.go`

---

## 1. 문제 정의

### 1.1 시나리오

```
t=0s    유리 깨지는 소리 (glass_break_hard ACTIVE, 단독 2.5 → WARNING 도달 후 하강)
t=30s   또 유리 소리 (같은 패턴, 이미 aggregate는 내려간 상태)
t=120s  큰 비명 (human_scream_shout ACTIVE, 단독 2.8)
```

현 시스템의 판정: 비명 시점의 aggregate는 **2.8 < EMERGENCY 3.0**. 유리 소리는 이미 DECAY→IDLE로 내려가 흔적이 없으므로, 이 비명은 "평온한 방에서 난 첫 비명"과 **완전히 동일하게** 취급된다. 지속(12초, sustained ×1.5)하거나 다른 카테고리가 동반 점화해야 EMERGENCY가 된다.

사람 관제사라면 다르게 판단한다 — 직전 2분간 유리가 두 번 깨진 집에서 나는 비명은 **선행 맥락 때문에** 더 위중하다. 이 문서는 그 "선행 맥락"을 엔진에 넣는 방법을 다룬다.

### 1.2 현 시스템에 이미 있는 "과거 반영" 장치와 그 한계

| 메커니즘 | 시간 지평 | 범위 | 하는 일 |
|---|---|---|---|
| EMA + peak-hold | ~수 초 | 클래스 내 | 점수 평활, 순간치/지속치 균형 |
| recent latch | 2~14초 | 클래스 내 | 조기 IDLE 복귀 방지 |
| cooccur_latch | 3~5초 | 카테고리 내 | 복수 라벨 동시 강점화 시 latch 연장 |
| subpattern_bonus | ~3초(post-onset window) | 클래스 간(앵커+동반) | 총성 직후 폭발 증거 가산 |
| repeat tracker | ~19초(window 40스텝) | 카테고리 내 | 사이렌/경보 주기 패턴 승격 |
| sustained_escalation | ~5–14초 | 카테고리 내 | 지속 시 weight 배수 |
| severity FSM hold | 2.88초(hold 6) | aggregate | 하강 지연(히스테리시스) |

공통점: 전부 **카테고리 안(또는 좁은 클래스 조합), 수 초~십수 초** 장치다. 빠진 것은 정확히 한 층 — **카테고리를 가로지르는, 분 단위의 상황 맥락**. 유리(사물 파괴)와 비명(인간 조난)은 다른 카테고리 축이고, 30~120초는 어떤 latch보다 길다.

---

## 2. 설계 공간 — 업계의 4가지 접근

| # | 접근 | 원리 | 장점 | 단점 | 본 프로젝트 적합성 |
|---|---|---|---|---|---|
| A | **감쇠 누적기** (leaky integrator, "긴장도" 스칼라) | 이벤트마다 컨텍스트 점수에 기여 가산, 반감기로 지수 감쇠. 새 이벤트의 실효 기여를 컨텍스트로 증폭 | 결정적 · 파라미터 적음(반감기·게인·캡) · 리플레이 검증 가능 · 구현 작음 | 시나리오 구분 없음(무엇이든 긴장도로 환원) | **★ 최적.** 순수 로직 + 골든 규율과 정합 |
| B | **선행 이벤트 규칙** (precursor rules, CEP) | "A가 T초 내 선행하면 B 부스트"를 선언적으로 나열 | 도메인 지식 정밀 반영 · 설명가능성 최고 | 규칙 조합 관리 부담 · 커버리지 구멍 | **○ 보조.** 핵심 시나리오 3~5개 한정으로 A 위에 얹기 좋음 |
| C | **상황 FSM** (NORMAL→SUSPICIOUS→INCIDENT) | 이벤트 종류가 상위 상태 전이를 유발, 상태별 민감도 변경 | 개념적 명료함 · 관제 UI와 자연스러운 매핑 | 상태/전이표 설계 무거움 · A의 이산화 버전에 불과한 경우 많음 | △ 소규모 시스템엔 과설계. A가 연속값으로 같은 효과 |
| D | **확률 모델** (HMM/베이지안 필터, Hawkes) | 은닉 상황 상태를 이벤트 관측으로 갱신 | 이론적으로 가장 우아 · 불확실성 정량화 | 라벨된 사건 데이터 필요 · 튜닝/설명/골든 검증 곤란 | ✗ "결정적 + parity" 규율과 상충. 후순위 |

**판단 기준**은 이 프로젝트의 불변 규율에서 나온다: ①결정적이어야 하고(같은 입력 → 같은 출력, eval 하네스로 회귀 검증) ②미사용 시 비트 동일이어야 하고(골든 12종 게이트) ③설명 가능해야 하며(안전 도메인 — "왜 EMERGENCY가 빨리 떴나"에 답할 수 있어야) ④라벨 데이터 없이 시작할 수 있어야 한다. 이 네 기준을 모두 통과하는 것은 **A(+선택적 B)** 뿐이다.

**선례와의 정합**: aggregate_groups(GD-070)와 speech/asr YAML 외부화(GD-071)가 이미 같은 도입 패턴을 확립했다 — *Go 확장 YAML 섹션, 미선언 시 기존 경로와 비트 동일, 하네스로 전후 비교*. 본 제안도 같은 패턴을 쓴다.

---

## 3. 제안: Situation Context Layer (감쇠 누적기 + 선택적 precursor 게인)

### 3.1 원리 (한 문단)

Detector 안에 **컨텍스트 스칼라 `ctx`** 를 하나 둔다. 지정된 소스 카테고리가 **ACTIVE로 올라서는 순간(rising edge)** 에만 게인만큼 가산하고, 매 스텝 반감기에 따라 지수 감쇠시킨다. 새로 점화하는 카테고리의 위중도 판단 시 `ctx`가 높으면 ①EMERGENCY confirm을 단축하고(v1) ②aggregate를 상한 있는 배수로 증폭한다(v2). 자기 자신이 쌓은 컨텍스트로 자기를 증폭하지 못하게 **자기 제외(self-exclusion)** 를 건다.

### 3.2 산식

스텝 기반(hop 0.48s = detect 스텝과 동일 시간축, `stream_ts` 파생):

```
λ = 2^(-1 / half_life_steps)          # half_life_steps = half_life_seconds / 0.48
ctx[t] = λ · ctx[t-1] + Σ gain(c)     # c = 이번 스텝에 ACTIVE로 진입한 소스 카테고리
ctx ← min(ctx, ctx_cap)               # 폭주 방지 상한

# 효과 산정 시(대상 카테고리 X가 점화하는 시점):
ctx_eff(X) = ctx − ctx_self(X)        # X 자신이 기여한 잔존분 제외(자기 증폭 차단)
boost(X)   = 1 + min(k · ctx_eff(X), max_boost)
```

`ctx_self`는 카테고리별 기여 잔존분을 따로 감쇠(같은 λ)시키면 O(소스 수)로 유지된다. rising edge 기준이므로 **지속 점화는 1회만 기여**한다(스텝마다 가산하면 sustained_escalation과 이중 계상).

### 3.3 효과 적용 — 2단계 도입

**v1 — confirm 단축만 (권고 시작점, 행동 표면 최소)**

레벨 도달값 자체는 건드리지 않고 **도달 속도만** 바꾼다. `aggregateFsm.step`([detector.go:235](../../go_port/internal/detect/detector.go#L235))의 `confirm := a.cfg.EmergencyConfirmSteps`를 Detector가 계산한 실효값으로 대체:

```
ctx_eff ≥ confirm_relief.min_context 이면 confirm = confirm_relief.steps (예: 2→1)
```

효과: 유리 선행 후의 비명+동반증거는 EMERGENCY를 0.48초 빨리 확정. **오탐이 만들 수 있는 최악 피해가 "한 홉 빠른 확정"으로 구조적으로 캡**된다 — 존재하지 않던 EMERGENCY를 만들어내지 않는다.

**v2 — aggregate 부스트 (v1 실측 후 필요 시)**

`computeAggregateScore` 반환값에 `boost`를 곱한다. 적용 순서가 중요하다:

```
카테고리 기여 계산 → 그룹 억제(GD-070) → Σ SUM → soft 캡 → [여기서 × boost] → severity FSM
                                              ↑
                        soft 캡 이후에 곱하면 soft-only 상황이 캡을 뚫는다 — 금지.
                        boost는 soft 캡 "이전" aggregate에 곱하고 캡을 다시 적용한다.
```

효과 예시(§1.1 시나리오, half_life 90s · gain 1.0 · k 0.3 · max_boost 0.5):

```
t=120s 시점 ctx = 1.0·2^(-120/90) + 1.0·2^(-90/90) = 0.397 + 0.500 = 0.897
boost = 1 + min(0.3 × 0.897, 0.5) = 1.269
비명 단독 aggregate = 2.8 × 1.269 = 3.55 ≥ 3.0 → EMERGENCY 도달
(컨텍스트 없으면 2.8 < 3.0 — 지속 12초 또는 동반 증거 필요)
```

정확히 요구 시나리오("선행 파괴음이 있으면 비명이 더 중요")가 산식으로 재현된다. 반대로 아침에 접시 하나 깨진 것(gain 1.0)은 2시간 뒤엔 2^(-80) ≈ 0으로 소멸 — 반감기가 "관련 있는 과거"의 정의다.

### 3.4 YAML 스키마 초안 (Go 확장 섹션, GD-071 패턴)

```yaml
# --- Go 확장(Python 원본에 없음). 섹션 없으면 기존 경로와 비트 동일 ---
situation_context:
  half_life_seconds: 90.0      # 감쇠 반감기 (침입/사고 시나리오 기준 60~180s 권장 대역)
  ctx_cap: 3.0                 # 누적 상한 (폭주 방지)
  sources:                     # 컨텍스트를 쌓는 카테고리 (hard 카테고리만 허용 — 로더에서 검증)
    - { category: glass_break_hard, gain: 1.0 }
    - { category: gunshot,          gain: 1.5 }
    - { category: explosion,        gain: 1.2 }
    - { category: physical_impact,  gain: 0.6 }
    - { category: alarm,            gain: 0.8 }
    - { category: human_scream_shout, gain: 1.0 }   # 소스이자 대상 — self-exclusion이 격리
  confirm_relief:              # v1 효과
    min_context: 0.5
    steps: 1                   # EmergencyConfirmSteps 2 → 1
  boost:                       # v2 효과 (섹션 없으면 v1만)
    k: 0.3
    max_boost: 0.5
    targets: [human_scream_shout, human_crying_wailing, children_emergency,
              human_pain_groan, human_respiratory]   # 인간 조난 축만 증폭 (미지정 시 전역 아님)
  # (선택 확장) precursor 게인 행렬 — 특정 소스→대상 조합만 강화하고 싶을 때:
  # pair_gains:
  #   - { source: glass_break_hard, target: human_scream_shout, extra_gain: 0.5, window_seconds: 180 }
```

### 3.5 폭주(양성 피드백) 방지 가드 — 5종

오탐이 컨텍스트를 채우고 그 컨텍스트가 다음 오탐을 증폭하는 자기 강화 루프가 이 설계의 고전적 함정이다. 다섯 겹으로 막는다:

1. **소스는 hard 카테고리만** — soft(음악·TV·문소리)는 컨텍스트를 쌓지 못한다. 로더가 검증(soft 카테고리 지정 시 로드 에러).
2. **rising edge 1회 기여** — 지속 점화가 스텝마다 쌓이지 않는다(§3.2).
3. **ctx_cap** — 아무리 쌓여도 boost는 `1 + min(k·cap, max_boost)`로 유계.
4. **self-exclusion** — 비명이 쌓은 컨텍스트는 비명 자신의 boost/confirm 판정에서 제외. "비명 → 비명 증폭 → EMERGENCY 상시화" 루프를 원천 차단(§3.2 `ctx_self`).
5. **max_boost** — v2에서도 증폭 상한 1.5배. weight 2.0 미만 카테고리는 boost로도 3.0에 못 미침(2.0×1.5=3.0 경계) — 인간 조난 축(2.5~2.8)만 실질 관통.

### 3.6 관측성 (설명 가능성 — 안전 도메인의 요구)

- `severity_status`/`Snapshot`에 `context: {value, top_contributors: [{category, remaining}]}` 추가(옵션 필드, 스키마 additive).
- severity_change payload에 `context_factor`(적용된 boost)와 confirm 단축 여부를 실어, 하류(관제)가 "왜 이번 EMERGENCY는 한 홉 빨랐나 — 최근 2분: glass_break ×2"를 감사할 수 있게 한다.
- `--log-events` 포매터에 ctx 요약 한 칸 추가(`--log-verbose`시 매 스텝).

---

## 4. 현 코드 통합 지점 (정독 기반 — 빌드는 Code 세션에서 검증)

배치는 **Detector 내부**가 맞다. 별도 스테이지(event_output 소비자)로 빼면 severity FSM에 피드백하는 역방향 경로가 생겨 "스테이지는 서로 직접 호출하지 않는다" 계약을 깨거나 한 스텝 지연이 생긴다. Detector는 이미 클래스 전이(rising edge)와 aggregate/severity를 한 스텝 안에서 다루므로 자연스러운 자리다.

```
ProcessScores (detector.go:431)
  level gate → cooccur → weighted → residual → class FSM step
  → computeBest → repeat → activeCats
  → computeAggregateScore (…→ 그룹 억제 → SUM → soft 캡)
  → ★ ctx 갱신: bestState의 IDLE→{ONSET,ACTIVE} rising edge 스캔, 소스면 gain 가산; 매 스텝 λ 감쇠
  → ★ v2: aggScore ← min-cap 재적용(boost 곱 후 soft 캡 재검)
  → agg.step(aggScore, …, ★effectiveConfirm)   # v1: confirm 파라미터화
```

| 변경 | 파일 | 성격 |
|---|---|---|
| `situationContext` 구조체(순수 로직: 감쇠·가산·self-exclusion·스냅샷) | `internal/detect/context.go` (신규) | tag-free, 단독 단위 테스트 |
| config 타입 + YAML 로더(`situation_context:` 섹션, 소스 hard 검증) | `internal/detect/config.go`, `yaml.go` | 섹션 부재 시 nil → 전 경로 무변경 |
| `ProcessScores`에 ctx 갱신 훅 + `aggregateFsm.step` confirm 파라미터화 | `internal/detect/detector.go` | **미설정 시 비트 동일**이 게이트(골든 12종) |
| payload/포매터 확장(옵션 필드) | `internal/msg`, `internal/app` | additive |

주의: `aggregateFsm.step`의 confirm 파라미터화는 parity 경로를 지나므로, "미설정 시 `cfg.EmergencyConfirmSteps` 그대로"가 코드상 자명해야 하고 골든이 이를 증명해야 한다(GD-070의 `len(d.groups) > 0` 가드와 같은 방식).

재시작 시 ctx 유실은 **수용**한다(RingBuffer도 휘발). 프로세스 생존 주기 대비 반감기(분)가 짧아 실익이 없고, 영속화는 결정성 검증을 복잡하게 만든다.

## 5. 검증 계획

1. **골든 불변(최우선 게이트)**: `situation_context` 미선언 → detect 골든 12종 + eval 기준선 18클립 전부 소수점까지 동일.
2. **단위(순수 로직, 클립 불필요)**: 감쇠 산식 결정성(반감기 경계) · rising edge 1회 기여(지속 점화 무가산) · self-exclusion · ctx_cap/max_boost 클램프 · soft 캡과 boost의 적용 순서(soft-only는 boost로도 캡 유지) · confirm 단축 경계(min_context 전후).
3. **시퀀스 클립 eval(신규 자산)**: `tools/eval/gen_sequence_clips.py`(gen_speech_clips.py 관례) — 기존 시드 클립을 무음 간격으로 이어붙여 합성: `glass×2 + 90s무음 + scream`(컨텍스트 ON: EMERGENCY, OFF: WARNING 기대), `scream 단독`(ON/OFF 동일 — self-exclusion 증명), `glass×2 + 10분무음 + scream`(ON/OFF 동일 — 감쇠 증명), `TV환호 + scream`(soft 무기여 증명). 매니페스트 `testdata/eval/sequence_clips.yaml`, **실측 후 고정**(GD-069).
4. **실기**: runbook에 V7(시나리오 재연 — 박수로 physical_impact 유발 후 비명) 추가 검토.

## 6. 도입 절차 제안

1. 이 문서로 방향 합의 → **계약 (A)산식·(B)YAML 스키마·(C)통합 지점/불변 보장**을 사용자 승인(신규설계 절차).
2. 프롬프트 1: **v1**(context.go + confirm relief + 골든 불변 + 단위) — 행동 표면 최소로 배관 완성.
3. 프롬프트 2: 시퀀스 클립 생성기 + 기준선 → v1 효과 실측.
4. (실측이 부족을 보일 때만) 프롬프트 3: **v2 boost** + pair_gains.
5. 각 단계 GD-xxx 기록. 우선순위는 CM3 보드 실측·018 크로스컴파일 **이후** 트랙(튜닝 트랙의 일부).

## 7. 열린 논점

- **반감기 값**: 60/90/180s 중 무엇이 도메인(가정/시설 안전)에 맞나 — 시퀀스 클립 스윕으로 결정하되, 초기값은 90s.
- **소스 셋과 게인**: §3.4는 초안. 특히 alarm(0.8)은 오경보가 잦은 환경에서 컨텍스트 오염원이 될 수 있어 실측 후 제외 가능성.
- **ASR 결과의 컨텍스트 편입(확장)**: `asr_result`("출혈이야" 등 응급 키워드)는 가장 강한 상황 증거다. 다만 ASR은 detect 밖(별도 스테이지·다른 지연)이라 Detector 내 ctx와 시간축 정합이 필요 — v1/v2 안정 후 별도 설계로. KWS(ZeroMQ 하류)까지 고려하면 컨텍스트를 상위 프로세스에서 합성하는 대안도 있다.
- **하강 방향**: 컨텍스트로 severity **하강을 늦추는**(EMERGENCY 유지 연장) 효과도 가능하나, v1/v2 범위 밖으로 명시(과설계 금지).
- **Python parity 부재**: 이 계층은 Python 원본에 없다 — 골든 대조 불가, 합성 시나리오 검증만 가능(Speech FSM·Supervisor와 동일한 신규설계 지위).

## 8. 요약

| 질문 | 답 |
|---|---|
| 어떤 방식? | **감쇠 누적기(leaky integrator)** 를 Detector 안에 — 소스 카테고리 rising edge 가산, 반감기 감쇠 |
| 효과는 어떻게? | v1: EMERGENCY confirm 단축(속도만) → v2: 인간 조난 축 aggregate 부스트(상한부) |
| 왜 이 방식? | 결정적·미설정 시 비트 동일·설명 가능·무라벨 시작 — 프로젝트 4대 규율 전부 충족. GD-070/071 도입 패턴 재사용 |
| 폭주는? | hard 소스 한정 + edge 1회 + cap + self-exclusion + max_boost 5중 가드 |
| 검증은? | 골든 12종 불변 + 순수 단위 + 합성 시퀀스 클립 기준선(ON/OFF 대조) |
