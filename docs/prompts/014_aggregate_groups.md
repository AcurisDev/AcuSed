# 014 — 상관 카테고리 그룹 (SUM 인플레이션 완화, Review P5)

아래 코드블록을 그대로 복사해 새 Claude Code 세션에 붙여넣는다.

> 번호 주의: Review_Improve 로드맵은 이 항목을 016으로 적었으나, 실행 순서가 앞당겨져
> **다음 history 번호가 014**다. CLAUDE.md의 "프롬프트 번호 = history 번호" 불변식을 지켜 **014**로 매긴다.
> 남은 항목은 015(P2+P3 runtime_yaml) · 016(P4 class_defaults, 조건부)로 밀린다.

````
# 작업: 상관 카테고리 그룹 MAX — aggregate SUM 인플레이션 완화 (Review_Improve P5)

## 오리엔테이션 (무엇을·왜)

PyToGo는 Python 실시간 SED 엔진 `acu_sed`(`Python/src/`, **수정 절대 금지 SSoT**)를
Go(`go_port/`, module `github.com/acuris/pytogo`)로 포팅하는 프로젝트다. Phase 1 CPU 기준선
완성, 골든 parity 전부 green.

이 슬라이스는 `docs/Review_Improve.md` §2 **P5**를 구현한다. Review는 이 항목을 **"실측 전
착수 금지"** 조건부로 뒀었고, **직전 슬라이스(013)의 실측이 우려를 확인해 착수 권고로 바뀌었다.**

`scream_3` 실측 궤적(EMERGENCY 임계 = **3.0**):

```
0.96  ATTENTION  1.236  human_pain_groan:ONSET
1.44  WARNING    3.478  human_crying_wailing:ONSET, human_pain_groan:ONSET, human_scream_shout:ONSET
1.92  EMERGENCY  5.956  human_crying_wailing:ONSET, human_pain_groan:ACTIVE, human_scream_shout:ACTIVE
2.40  EMERGENCY  7.163  human_crying_wailing:ACTIVE, human_pain_groan:ACTIVE, human_scream_shout:ACTIVE
4.80  EMERGENCY  8.115  (+loud_unknown:ONSET)
```

**비명 1건이 상관 카테고리 3개를 동시 점화**해 1.9초 만에 EMERGENCY를 관통한다. `scream_5`는
6개 동시 점화로 **9.37**까지 간다.

**문제는 "레벨이 틀렸다"가 아니다** — 비명은 실제 응급이라 EMERGENCY가 맞는 케이스다.
문제는 **마진 소실**이다: 임계 3.0 대비 실제 7~9면 어떤 임계값 조정도 무의미해지고,
Review §1.2가 기록한 설계 의도("단독 2.8 < EMERGENCY 3.0이라 **반복/동반 증거를 요구**")가
상관 카테고리 SUM으로 **우회**된다. 이걸 되살리는 게 목표다.

## 먼저 읽을 파일

- `CLAUDE.md` — 절대 규칙, 검증 게이트, 작업 기록·커밋 규칙
- `docs/handoff.md` — 현재 상태(진입점)
- `docs/Review_Improve.md` §1.2(설계 의도) · §1.3 P5 · §2 P5 — 정본
- `docs/history/013_eval_harness.md` — 실측 근거 + 하네스 사용법. **§P5 착수 권고** 단락
- `go_port/internal/detect/detector.go` — **`computeAggregateScore`(532~)** 가 수정 대상.
  level-residual 합성 점수 블록(445~475)도 반드시 읽어라(아래 선행 결정과 직결)
- `go_port/internal/detect/config.go` — `AggregateFsmConfig` / `CategorySpec` / `LevelResidualConfig`
- `go_port/internal/detect/yaml.go` — 스키마 확장 지점
- `go_port/configs/event_detection.yaml` — 운영 config(Go 정본, GD-067)
- `go_port/testdata/eval/seed_clips.yaml` — 행동 기준선(이 작업으로 **의도적으로 깨진다**)

## 착수 전 계약 확인 (어긋나면 멈추고 사용자에게 확인)

- **detect 골든 parity 절대 유지.** 이 작업은 코어를 건드리는 **첫 슬라이스**라 특히 위험하다.
- **그룹 미선언 시 코드 경로가 기존과 비트 동일**해야 한다 — 골든 green이 그 증명이다.
  하위호환(기존 YAML 그대로 유효)은 협상 대상이 아니다.
- `Python/src/` 불변. Go 정본 YAML에만 확장(Python 원본엔 이 스키마가 없다).
- 기본 빌드 CGO-free.

## ★ 선행 결정: `loud_unknown`을 어떻게 다룰 것인가 (설계 전에 결론 낼 것)

013이 "`loud_unknown`(level_residual)이 거의 전 클립에서 점화된다 — 그룹에 넣을지부터 정해야
한다"를 열어둔 채 끝냈다. **코드를 읽어보면 이 카테고리는 다른 카테고리와 종류가 다르다:**

- `detector.go`의 level-residual 블록은 합성 점수를 이렇게 만든다:
  **`weighted[__loud_unknown__] = levelFactor * (1.0 - maxKnown)`**
  (`maxKnown` = 비-residual 클래스 중 최대 weighted 점수)
- 즉 **"얼마나 시끄러운가 − 이미 설명된 정도"** = 알려진 클래스의 **여집합(complement)**이다.
  구조적으로 **알려진 탐지와 음의 상관**을 갖는다. scream이 0.83이면 residual은 0.17 언저리.
- 운영 config: weight **2.3**, `recent_latch_steps: 8`(= 8 × 0.48s ≈ **3.84초**).

**따라서 세워볼 가설**: `loud_unknown`이 비명과 "동시" 점화되는 건 같은 순간의 중복 증거가
아니라, **어택/감쇠 구간(아직 뭔지 모르는 큰 소리)에서 켜진 뒤 latch 3.84초가 알려진 이벤트
구간까지 끌고 오는 시간적 아티팩트**일 수 있다.

**반드시 하네스로 확인하고 결론을 내려라**(013 도구가 이미 있다): scream 클립에서
`__loud_unknown__`의 프레임별 raw/EMA와 `human_scream_shout`의 그것을 나란히 덤프해,
**정말 동시에 높은지 / latch가 끌고 온 것인지**를 본다. 결론에 따라 처방이 갈린다:

- **latch 아티팩트라면** → 그룹 MAX에 넣는 건 오답이다(의미가 다른 축). latch 조정이나
  residual 전용 처리가 맞다.
- **진짜 동시 증거라면** → 그룹 대상 후보다.

어느 쪽이든 **`weight 2.3` 자체가 검토 대상**임을 기억해라: ACTIVE 하나만으로 EMERGENCY
임계 3.0의 **77%**를 차지한다 — "무엇인지 모른다"는 카테고리 치고 매우 크다.
이 판단을 GD에 근거와 함께 남겨라.

## 설계 방향

Review §P5 스케치(그대로 따를 필요는 없다 — 위 선행 결정 결과에 맞춰라):

```yaml
aggregate_groups:            # Go 확장. 선언된 카테고리만 그룹 MAX, 나머지는 기존 SUM
  - name: human_distress
    mode: max
    categories: [human_scream_shout, human_crying_wailing, human_pain_groan, children_emergency]
```

- `computeAggregateScore`에서 그룹 소속 카테고리는 **그룹별 max 후 합산**, 나머지는 기존 SUM.
- 그룹 미선언 시 **기존과 비트 동일**(골든이 증명).

## ★ 착수 전 반드시 알아야 할 함정 (코드를 읽고 확인함)

1. **SUM 순서가 parity에 잠겨 있다.**
   [detector.go:532](../go_port/internal/detect/detector.go#L532) 주석이 명시한다:
   **"카테고리 순서로 기여를 SUM한다(부동소수 순서 = Python)"**. 그룹을 넣으면 누산 순서가
   바뀌어 부동소수 결과가 달라질 수 있다. → **그룹 미선언 경로에서는 오늘과 완전히 동일한
   연산 순서**를 타도록 짜라(그룹 처리를 분기 안에 가두고, 빈 그룹일 때 기존 루프가 그대로 돌게).
   "어차피 값이 같겠지"로 넘기지 말 것 — 골든은 ±1e-4지만 순서 변경은 그 이상 벌어질 수 있다.

2. **`soft_policy` 캡과 상호작용한다 — 가장 놓치기 쉬운 지점.**
   같은 함수 말미에 이 로직이 있다:
   ```go
   if contrib > 0.0 { if spec.SoftPolicy.NoConfirmAlone { anySoft = true } else { anyNonsoft = true } }
   ...
   if anySoft && !anyNonsoft { aggScore = min(aggScore, WarningThreshold-1e-6) }
   ```
   그룹 MAX가 **비-soft 카테고리의 기여를 0으로 눌러버리면 `anyNonsoft`가 false로 뒤집혀**
   전혀 의도치 않은 WARNING 캡이 걸릴 수 있다. → 그룹으로 억제된 카테고리를 soft/nonsoft
   판정에서 어떻게 셀지 **명시적으로 결정하고 테스트로 고정**해라(억제돼도 "점화됐다"로 셀지 여부).

3. **`contrib`는 이미 4개 인자의 곱이다.**
   `contrib = SeverityWeight × mult(state, repeat) × scoreFactor(score_influence) × escMult(sustained)`.
   그룹 max를 **최종 contrib 기준**으로 할지, state rank 기준으로 할지, weight 기준으로 할지에
   따라 결과가 달라진다. 최종 contrib 기준이 가장 단순하지만, sustained escalation이 걸린
   카테고리가 항상 이기는 부작용을 확인해라.

4. **호출 지점이 둘이다.** `computeAggregateScore`는 `step` 경로(509)와 **`Snapshot()`(590)**
   양쪽에서 호출된다. 한쪽만 고치면 스냅샷과 실제 상태가 어긋난다.

5. **행동 기준선이 깨지는 게 정상이다.** `testdata/eval/seed_clips.yaml`은 현 동작에 고정돼
   있어 이 변경으로 **의도적으로 깨진다**. 그게 이 하네스의 목적이다. → `--write-baseline`으로
   재생성하고 **diff를 history에 표로 실어** 무엇이 어떻게 달라졌는지 리뷰 가능하게 해라.
   깨진 걸 조용히 덮어쓰지 마라.

## 검증 게이트

```
cd go_port
go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...
```

- **detect 골든 12종 green**(= 그룹 미선언 시 기존 경로 불변의 증명). 이게 1차 게이트다.
- 신규 단위 테스트: 그룹 **on/off 각각**. 특히 함정 2(soft_policy 상호작용) 전용 케이스.
- **하네스 전후 비교(핵심 실증)**: 013 도구로 12클립을 그룹 off/on 각각 돌려
  `final_severity` · `max_agg` 변화를 표로 남긴다. `scream_3`은 궤적까지 전후 대조.
  ```
  ORT_DYLIB_PATH=<...> CGO_ENABLED=1 go run -tags onnx ./cmd/acu-sed-eval evaluate \
    --manifest testdata/eval/seed_clips.yaml \
    --model ../Python/src/models/model_fixed_b1_15360.onnx \
    --class-map ../Python/src/models/yamnet_class_map.csv --coactivity
  ```
  (ORT dylib은 py310 conda env 안에 있다: `.../onnxruntime/capi/libonnxruntime.1.22.2.dylib`)
- **판정 기준**: 비명 클립이 **여전히 EMERGENCY에 도달**하면서 **max_agg 마진이 합리적으로
  줄어드는가**(예: 8.1 → 3~4대). 레벨이 내려가 버리면 과교정이다 — 그룹 구성이나 mode를 재검토.

## 기록 (3종 필수)

1. `docs/history/014_aggregate_groups.md` 신규 — 자기완결형:
   한 일 / 변경 파일 / 검증 / **12클립 전후 비교표** / **scream_3 궤적 전후** /
   **`loud_unknown` 선행 결정과 근거** / 결정(GD) / 알려진 한계 / 다음 할 일.
   `ls docs/history/`로 번호 확인(013 다음 = 014).
2. `docs/impl_history.md` — 인덱스/현황표 한 줄 + 링크만
3. `docs/handoff.md` "현재 상태" 갱신
4. 새 GD를 `docs/decisions.md`에 추가(GD-069 다음): `aggregate_groups` 스키마 ·
   **그룹 미선언 시 비트 동일 보장 방식** · soft_policy 상호작용 처리 · max 기준(contrib vs state) ·
   **`loud_unknown` 판단**. Review_Improve §2 P5의 조건부 표시도 완료로 갱신.

## 커밋 (슬라이스)

- 슬라이스 1: `aggregate_groups` 스키마 + 로더 + 단위 테스트(그룹 off = 기존 동일)
- 슬라이스 2: `computeAggregateScore` 그룹 처리 + on/off 테스트
- 슬라이스 3: 운영 YAML 그룹 선언 + 기준선 재생성 + 문서

무관한 미추적 파일은 스테이징하지 않는다(`.claude/settings.json` 등). 커밋 후 해시 보고.

## 범위 밖 (하지 말 것)

- detect FSM(클래스/카테고리 층) 알고리즘 변경 — 이 슬라이스는 **aggregate 합산 층만** 건드린다
- 임계값 전면 튜닝(별도 슬라이스). 단, `loud_unknown` weight 조정이 선행 결정의 결론이라면
  **근거를 GD에 남기고** 함께 처리해도 된다
- P2+P3(015) · P4(016)
- 일상음/무음 클립 추가(별도) · `TriggerActive` 재트리거 결함(GD-051, 별도)
````
