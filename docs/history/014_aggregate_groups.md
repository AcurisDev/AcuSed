# 014 — 상관 카테고리 그룹 (SUM 인플레이션 완화, Review P5)

> 실행: 2026-07-20. [Review_Improve.md](../Review_Improve.md) §2 **P5** 구현.
> 결정: [GD-070](../decisions.md#gd-070--상관-카테고리-그룹-aggregate_groups).
> 번호: Review 로드맵은 016으로 적었으나 실행 순서가 앞당겨져 **014**(프롬프트 번호 = history 번호 불변식).
> **detect 코어를 건드리는 첫 슬라이스**다 — parity 보존이 최우선 제약이었다.

## 한 일

한 사건이 상관 카테고리 여러 개를 동시 점화해 aggregate가 과도 상승하는 것을 제어했다.

**문제는 "레벨이 틀렸다"가 아니다** — 비명은 실제 응급이라 EMERGENCY가 맞다. 문제는 **마진 소실**이었다: EMERGENCY 임계 3.0 대비 실측 6.1~9.4면 어떤 임계값 조정도 무의미해지고, Review §1.2가 기록한 설계 의도("단독 2.8 < 3.0이라 **반복/동반 증거를 요구**")가 SUM으로 우회된다.

`aggregate_groups` 스키마(Go 확장)와 두 mode를 추가하고, 운영 YAML에 4개 그룹을 선언했다.

## ★ 선행 결정: `loud_unknown`은 latch 아티팩트가 아니라 **대수적 항등식**이었다

013이 "`loud_unknown`이 거의 전 클립에서 점화된다 — 그룹에 넣을지부터 정해야 한다"를 열어둔 채 끝냈다. 프롬프트는 두 가설(① latch 아티팩트 ② 진짜 동시 증거)을 제시했는데, **하네스로 재보니 셋 중 어느 쪽도 아닌 제3의 답**이었다.

`cmd/acu-sed-smoke --out`으로 class_event의 raw/smoothed를 덤프한 실측:

| 클립 | ts | 알려진 클래스 | raw | `__loud_unknown__` raw | 합 |
|---|---|---|---|---|---|
| scream_1 | 0.96 | Screaming | 0.6079 | 0.3921 | **1.0000** |
| scream_1 | 1.92 | Buzzer | 0.4966 | 0.5034 | **1.0000** |

**정확히 1.0000이다.** 코드가 그렇게 만들기 때문이다:

```go
weighted[__loud_unknown__] = levelFactor * (1.0 - maxKnown)
```

즉 잔차는 **알려진 클래스의 여집합**이다. 알려진 탐지와의 "동시 점화"는 독립 증거가 아니라 **항등식**이고, 그대로 SUM하면 **하나의 증거를 둘로 쪼개 이중 계상**한다. 시간적 아티팩트(latch)가 아니라 구조적 중복이므로 latch 조정으로는 고칠 수 없다.

→ 처방은 프롬프트가 열어둔 **"residual 전용 처리"**: `mode: residual_max` — 그룹 밖 최대 기여를 **넘을 때만** 반영한다. "이미 설명된 소리면 잔차는 기여하지 않는다"가 의미이고, **설명되지 않은 큰 소리는 그대로 살아남는다**(과교정 방지, 전용 테스트로 고정).

`weight 2.3` 자체는 **건드리지 않았다**. 이중 계상이 해소되면 2.3은 "정말 정체불명의 큰 소리" 상황에서만 온전히 실리므로 과하지 않다(Explosion_1에서 실제로 살아남아 4.488을 유지한다). 값 조정은 근거가 더 필요해 임계값 튜닝 슬라이스로 미뤘다.

## ★ 순수 MAX는 과교정이었다 → `secondary_weight` 도입

Review 스케치대로 순수 MAX(비-최대 구성원 = 0)를 먼저 구현해 측정했더니 **scream_3이 8.115 → 2.715로 EMERGENCY→WARNING까지 떨어졌다**. 프롬프트의 판정 기준("레벨이 내려가 버리면 과교정이다 — 그룹 구성이나 mode를 재검토")에 정확히 걸린다.

원인은 명확하다: **순수 MAX는 동반 증거에 0점을 준다.** 그런데 §1.2의 설계 의도는 동반 증거를 **요구**하는 것이지 **무시**하는 게 아니다. 0점은 의도를 반대 방향으로 어긴다.

→ `mode: max`에 `secondary_weight`(비-최대 구성원에 곱할 계수, 기본 0)를 추가하고 하네스로 스윕:

| secondary_weight | scream_1 | scream_3 | scream_4 | scream_5 | 판정 |
|---|---|---|---|---|---|
| 0.00 | 3.208 | **2.715 (WARNING)** | 3.887 | 4.893 | ✗ 과교정 |
| 0.15 | 3.360 | 3.398 | 4.050 | 5.291 | 임계 3.0 대비 13%로 빠듯 |
| **0.25** | **3.462** | **3.852** | **4.158** | **5.556** | ✅ 채택 |
| 0.50 | 3.717 | 4.989 | 4.428 | 6.219 | 마진이 다시 벌어짐 |

**0.25 = "동반 증거는 1/4만 인정"** — 코로보레이션은 살리되 선형 합산은 하지 않는다.

## 변경 파일

| 파일 | 내용 |
|---|---|
| `go_port/internal/detect/config.go` | `AggregateGroupSpec`(+`SecondaryWeight`)·mode 상수·`EventDetectionConfig.AggregateGroups` |
| `go_port/internal/detect/yaml.go` | `aggregate_groups` 파싱 + **로드 시점 검증** |
| `go_port/internal/detect/detector.go` | `aggregateGroup` 해석·`applyGroupSuppression`·`computeAggregateScore` 재구성 |
| `go_port/internal/detect/aggregate_groups_test.go` | **신규** 단위 테스트 11종(on/off·soft_policy·순서·양 경로) |
| `go_port/configs/event_detection.yaml` | 그룹 4개 선언 + 근거 주석 |
| `go_port/testdata/eval/seed_clips.yaml` | 기준선 재생성(의도적으로 깨진 뒤) |
| `docs/decisions.md` | GD-070 |

## 검증

```
cd go_port && go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...
```

**전부 green** + 태그 3종(`onnx`/`live`/`zmq`) 빌드 OK.

- **detect 골든 12종 green** — 그룹 미선언 시 기존 경로 불변의 증명(1차 게이트).
- 신규 단위 11종: 그룹 on/off · soft_policy 상호작용 · 적용 순서 · Step/Snapshot 양 경로 · 로더 검증.

### parity 보존 방식 (함정 1)

`computeAggregateScore`는 기여 계산과 **누산 순서**(카테고리 정의 순서 = 부동소수 순서 = Python)를 그대로 두고, 억제 단계만 `len(d.groups) > 0`일 때 끼워넣는다. 기여를 슬라이스에 담았다가 같은 순서로 더하는 것은 float64 연산 시퀀스가 동일하므로 비트 동일이다. 골든 12종이 이를 증명한다.

### soft_policy 상호작용 (함정 2 — 가장 놓치기 쉬운 지점)

그룹 MAX가 **비-soft 카테고리를 억제하면 `anyNonsoft`가 false로 뒤집혀 의도치 않은 WARNING 캡**이 걸릴 수 있다. → soft/nonsoft 판정은 **억제 이전** 기여로 한다고 결정했다. 그룹은 "점수 인플레이션"을 다루는 장치이지 "점화 여부"를 바꾸는 장치가 아니기 때문이다. `TestAggregateGroupDoesNotFlipSoftPolicyCap`으로 고정(억제 케이스 + soft 단독 캡 케이스 대조).

기타: max 기준은 **최종 contrib**(함정 3), 억제는 `computeAggregateScore` 한 곳에만 넣어 `step`·`Snapshot` **양 경로**가 자동으로 동일하다(함정 4, 전용 테스트).

## 12클립 전후 비교 (함정 5 — 기준선은 의도적으로 깨진다)

| 클립 | final off→on | max off→on | max_agg |
|---|---|---|---|
| Explosion_1 | EMERGENCY→EMERGENCY | EMERGENCY→EMERGENCY | 4.488 → 4.488 |
| Explosion_2 | WARNING→EMERGENCY | EMERGENCY→EMERGENCY | 6.301 → **4.337** |
| Explosion_3 | NORMAL→NORMAL | EMERGENCY→EMERGENCY | 4.584 → 4.229 |
| glass_1 | WARNING→WARNING | WARNING→WARNING | 2.254 → 2.254 |
| glass_2 | ATTENTION→ATTENTION | WARNING→WARNING | 2.451 → 2.451 |
| glass_3 | EMERGENCY→**WARNING** | EMERGENCY→**WARNING** | 3.719 → **2.802** |
| glass_4 | WARNING→WARNING | WARNING→WARNING | 3.922 → 3.023 |
| scream_1 | EMERGENCY→EMERGENCY | EMERGENCY→EMERGENCY | 6.144 → **3.462** |
| scream_2 | WARNING→**ATTENTION** | WARNING→**ATTENTION** | 2.034 → **1.151** |
| scream_3 | EMERGENCY→EMERGENCY | EMERGENCY→EMERGENCY | 8.115 → **3.852** |
| scream_4 | EMERGENCY→EMERGENCY | EMERGENCY→EMERGENCY | 7.349 → **4.158** |
| scream_5 | EMERGENCY→EMERGENCY | EMERGENCY→EMERGENCY | 9.366 → **5.556** |

**판정 기준 충족**: 비명 클립은 여전히 EMERGENCY에 도달하면서 max_agg가 **6.1~9.4 → 3.5~5.6**으로 정상화됐다.

레벨이 바뀐 2건:
- **glass_3 EMERGENCY→WARNING = 개선.** 013에서 "유리 1건 대비 EMERGENCY는 과함"으로 `TODO(tuning)` 표시했던 항목이 잔차 이중 계상 해소로 자연히 풀렸다.
- **scream_2 WARNING→ATTENTION = 민감도 손실.** 아래 한계 참조.

기준선은 `--write-baseline`으로 재생성했고 재실행 **PASS 12 · FAIL 0 · exit 0**.

### scream_3 궤적 전후 (핵심 사례)

| ts | off level | off agg | on level | on agg |
|---|---|---|---|---|
| 0.96 | ATTENTION | 1.236 | ATTENTION | 1.236 |
| 1.44 | WARNING | 3.478 | ATTENTION | 1.802 |
| 1.92 | **EMERGENCY** | 5.956 | WARNING | 3.355 |
| 2.40 | EMERGENCY | 7.163 | **EMERGENCY** | 3.616 |
| 4.80 | EMERGENCY | 8.115 | EMERGENCY | 3.852 |

EMERGENCY 도달이 **1.92s → 2.40s로 한 홉 늦춰졌다** — "동반 증거를 요구한다"는 설계 의도가 실제로 작동하기 시작했다는 뜻이다. 정체 구간 점수도 ~7.5 → ~3.5로 내려와 임계 3.0이 다시 의미를 갖는다.

## 결정

**[GD-070](../decisions.md#gd-070--상관-카테고리-그룹-aggregate_groups)** — 스키마 · 그룹 미선언 시 비트 동일 보장 방식 · soft_policy 처리 · max 기준 · `secondary_weight` 근거 · **`loud_unknown` 판단**.

## 알려진 한계

- **★ scream_2 민감도 손실(WARNING→ATTENTION)** — 가장 약한 클립이라 잔차 억제 후 `human_pain_groan` 단독만 남는다. 다만 **이전의 WARNING은 잔차 이중 계상 덕이었으므로 정당한 탐지가 아니었다.** 구조적 교정을 되돌리는 대신 임계값 튜닝 슬라이스에서 다루는 것이 맞다고 판단했다(하네스가 이제 그 검증을 해준다).
- **그룹 구성은 시드 12클립 실측에만 근거한다.** `human_crowd`·`human_respiratory`(distress 후보), `glass_break_hard`↔`explosion`(glass_4에서 동시 점화)은 **의도적으로 넣지 않았다** — 전자는 "여러 명"이라는 독립 정보일 수 있고, 후자는 상관이 아니라 **오분류**라 그룹이 아닌 튜닝 대상이다. 클립이 늘면 재검토 대상.
- **`secondary_weight` 0.25는 이 12클립에 최적화된 값**이다. 일상음/무음 클립이 없어 **오탐 쪽 영향은 측정되지 않았다**(그룹은 점수를 낮추기만 하므로 오탐이 늘 수는 없지만, 미탐은 늘 수 있다).
- **`loud_unknown` weight 2.3은 그대로 뒀다.** 이중 계상 해소로 과한지 여부가 달라졌으므로 재평가가 필요하다.
- `residual_max`는 **이진**(억제 또는 유지)이다. `max` 그룹처럼 감쇠 계수를 주는 선택지도 있으나, 항등식 기반이라 이진이 원리적으로 맞다고 판단했다.
- Python 원본엔 이 스키마가 없다 → **Go 정본 YAML 전용**. Python과의 detect parity는 그룹 미선언 경로에서만 성립한다(골든이 그 경로를 검증).

## 다음 할 일

- **[015] P2+P3** — speech/asr 설정 YAML 외부화 + 임계값 단일 소스화.
- **[016] P4** — class_defaults 스키마 + 로더 전개.
- **튜닝 슬라이스(우선순위 상승)** — scream_2 민감도 회복, `loud_unknown` weight 2.3 재평가, 폭발/유리 오분류. 이제 하네스 + 그룹 기반 위에서 근거 있게 할 수 있다.
- **일상음/무음 클립 추가** — 오탐 감시 실효화 + `secondary_weight`의 미탐/오탐 균형 검증.
- 무관하지만 미해결: `asr.StageParams.TriggerActive` nil로 연속 발화 재트리거 안 됨(GD-051).
