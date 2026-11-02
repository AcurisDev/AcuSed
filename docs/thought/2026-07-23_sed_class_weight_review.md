# SED 이벤트 사운드 분류·가중치 점검 리포트 (2026-07-23)

> **작성**: Cowork 세션 (전수 자동 검사 + 코드 대조 기반)
> **대상**: `go_port/configs/event_detection.yaml` (운영 단일 소스, GD-067로 Python/src에서 분기된 Go 정본)
> **대조 자료**: `Python/src/models/yamnet_class_map.csv`(YAMNet 521클래스) · `internal/detect/detector.go`(soft 캡·aggregate·그룹 억제 실코드) · [decisions.md](../decisions.md) GD-070/071/073 · [Review_Improve.md](../Review_Improve.md)
> **검사 방법**: YAML 전체 파싱 후 ①클래스 매핑 전수 대조 ②defaults 병합 후 521클래스 임계값 순서 검사 ③subpattern 규칙 라벨 실존성 검사 ④카테고리 내 override 중복 계량 ⑤detector.go 로직과 설정 의미 대조. 수기 판단이 아니라 스크립트 전수 검사.
>
> 이 문서는 **권고안**이다. 여기서 제안한 변경을 실행할 때는 프로젝트 규칙(GD-xxx 결정 추가, 기록 3종, 골든/기준선 게이트)을 따른다.

---

## 1. 요약 (한눈에)

**분류 체계와 가중치 구조 자체는 건전하고, 기계적 오류는 0건이다.** 521클래스 완전 커버리지·이중 매핑 없음·임계값 순서 위반 없음·subpattern 라벨 오타 없음. 가중치 사다리(0.5~2.8)와 soft/hard 구분, aggregate_groups(GD-070)의 인플레이션 억제도 설계 의도대로 동작한다.

남은 것은 구조가 아니라 **데이터 문제**다:

| # | 발견 | 심각도 | 권고 |
|---|---|---|---|
| F1 | hard 카테고리 3곳에 일상음 클래스 혼재(`Sigh`·`Cough`·`Clapping` 등) — 단독 WARNING 도달 가능한 오탐 채널 | 중 | 일상음 `must_not_trigger` 클립 확충으로 실측 (§5.1) |
| F2 | 그룹 밖 교차 SUM 잔존 — `human_crowd`(2.0)·`animal_domestic`(1.5)이 비명과 동시 점화 시 그룹 억제를 안 받음 | 중하 | `human_crowd`의 human_distress 그룹 편입을 하네스로 전후 비교 (§5.2) |
| F3 | P4(class_defaults) 착수 조건이던 "중복 실측" 완료 — **중복 필드 836개**로 착수 정당화 | 정보 | P4 착수 권고 (§5.3) |
| F4 | 소소한 배치 이슈(`Cap gun` 2.5 동급 등) + 기존 열린 항목 재확인 | 하 | §5.4 |

---

## 2. 무결성 검사 결과 (전부 통과)

| 검사 | 결과 | 비고 |
|---|---|---|
| YAMNet 클래스 커버리지 | **521/521 매핑** | 미매핑은 `Silence` 1개뿐 — 의도적 제외로 타당 |
| 이중 매핑(한 라벨→복수 카테고리) | **0건** | `Whimper`(human_crying_wailing 2.8) vs `Whimper (dog)`(animal_domestic 1.5) 같은 근접 라벨도 정확히 분리 |
| 합성 라벨 | `__loud_unknown__` 1개 | level_residual 전용, YAMNet 외 라벨은 이것뿐 |
| 임계값 순서(defaults 병합 후 전수) | **위반 0건** | idle < onset < active, decay < active, idle ≤ decay — 521클래스 전부 성립 |
| subpattern_bonus `any_of` 라벨 실존성 | **오타 0건** | 총성/폭발/사이렌/천둥 등 전 규칙의 앵커 라벨이 YAMNet에 실존 |
| 총 매핑 수 | 521 (카테고리 35개) | 문서상 "522"는 `__loud_unknown__` 포함 수치 |

---

## 3. 현재 구조 상세

### 3.1 가중치 사다리 (35카테고리)

| w | 카테고리 (클래스 수) | soft/hard | 특수 메커니즘 |
|---|---|---|---|
| 2.8 | human_scream_shout(5) · human_crying_wailing(3) · children_emergency(2) | hard | sustained_escalation(×1.2→×1.5) |
| 2.5 | gunshot(5) · glass_break_hard(6) · human_pain_groan(3) · human_respiratory(5) · siren(6) | hard | gunshot/glass: cooccur+sustained · siren: repeat+cooccur |
| 2.3 | alarm(5) · loud_unknown(1) | hard | alarm: repeat+cooccur · loud_unknown: level_residual(-38dB 게이트) |
| 2.0 | explosion(4) · physical_impact(6) · human_crowd(5) · human_body_movement(8) | hard | explosion/impact: cooccur+sustained |
| 1.8 | wood_impact(3) | hard | cooccur |
| 1.8 | door_indoor(34) · mechanism_tools(24) | soft | |
| 1.5 | children_normal(4) · animal_livestock(22) · vehicle_transport(50) | soft | |
| 1.5 | animal_domestic(14) · telephone(7) | hard | |
| 1.3 | pyrotechnics(2) · thunder(2) | soft | pyrotechnics: cooccur+sustained |
| 1.2 | human_speech(5) · human_physiological(12) · general_physical(35) | soft | human_speech: onset 0.60/active 0.75(GD-073로 실측 정당화, 변경 금지) |
| 1.1 | human_laughter(5) · human_singing(10) · nature_weather(15) · liquid(13) | soft | |
| 1.0 | animal_wild(29) · music_instrument(79) | soft | |
| 0.5 | music_genre(66) · acoustic_environment(26) | soft | |

hard(=`no_confirm_alone: false`) 17개 / soft 18개. soft는 detector.go의 캡 로직에 의해 **soft 단독일 때 aggregate가 WARNING(2.0) 직전으로 캡**된다 — 문 쾅(1.8)·음악·차량 소리는 단독으로 ATTENTION까지만.

### 3.2 aggregate 사다리와 성립 중인 불변식

- 임계: ATTENTION 1.0 / WARNING 2.0 / EMERGENCY 3.0(confirm 2스텝) / 하강 hold 6스텝(2.88s) / score_influence 0.3.
- **단독 최대 2.8 < 3.0**: 어떤 단일 카테고리도 순간 점화만으로 EMERGENCY 불가. 도달 경로는 ①동반 증거(그룹 secondary 포함: 비명 2.8 + 0.25×통곡 2.8 = 3.5) ②sustained_escalation(비명 25스텝=12초 지속 시 2.8×1.5=4.2) ③repeat(사이렌/경보 주기 패턴). 안전 모니터링 도메인에 맞는 의도적 설계.
- **aggregate_groups(GD-070)**: human_distress(4개, max+secondary 0.25) · blast_impact(총성/폭발/폭죽) · alarm_siren · unexplained_loudness(residual_max). 코드 대조 결과 soft/nonsoft 판정은 억제 **이전** 기여로, residual 비교는 max 억제 **이후** 실효 기여로 — GD-070 문서와 구현이 일치.

### 3.3 defaults와 레벨 게이트

전역 defaults: ema_alpha 0.3 / onset 0.4 / active 0.55 / decay 0.3 / idle 0.2 / peak_gamma 0.85 / latch 4. 레벨 게이트: onset 최소 -55dB, silence -60dB, weight 램프 -65~-35dB. 롱테일 카테고리는 대부분 `ema_alpha`+`onset_threshold` 2필드만 카테고리 고유값으로 균일 override(→ §5.3 P4 근거).

---

## 4. 발견 사항 상세

### F1. hard 카테고리의 일상음 오탐 채널 (심각도: 중)

hard 카테고리는 soft 캡을 받지 않으므로 단독으로 WARNING 이상까지 도달할 수 있다. 기여식은 `weight × state_multiplier × (0.7 + 0.3×EMA)`이므로, ACTIVE 기준 단독 WARNING(≥2.0) 도달 조건은:

| 카테고리(w) | 문제 클래스 | 단독 WARNING 조건 | 리스크 시나리오 |
|---|---|---|---|
| human_pain_groan(2.5) | **`Sigh`** (그 외 `Groan`·`Grunt`) | EMA ≥ 0.44 | 평상 대화 중 한숨. YAMNet에서 Sigh는 일상 발화에 흔히 점화 |
| human_respiratory(2.5) | **`Cough`·`Breathing`·`Pant`** | EMA ≥ 0.44 | 기침·운동 후 헐떡임. 질식/천명(`Gasp`·`Wheeze`) 감지 의도는 정당하나 같은 2.5에 묶임 |
| human_body_movement(2.0) | **`Clapping`·`Finger snapping`·`Walk, footsteps`** | EMA ≈ 1.0 (경계) | 박수·발소리. `Heart sounds`류는 마이크 입력에선 사실상 무해 |
| human_crowd(2.0) | `Cheering`·`Applause` | EMA ≈ 1.0 (경계) | **TV 스포츠/예능 시청** — GD-073에서 ambient 녹음의 Speech p95가 0.63이었듯 TV는 실환경 상수다 |

**완화 장치는 이미 있다**: respiratory는 ema_alpha 0.22~0.3 + onset_hold 2~3(순간 점화 억제), pain_groan은 onset_hold 2. 그래서 "지금 당장 오탐 중"이라는 주장이 아니라 **실측 근거가 없는 채널**이라는 지적이다. 현 eval 기준선(seed 12클립 + speech 6클립)에는 이 클래스들을 겨냥한 `must_not_trigger` 클립이 없다.

**GD-073의 규율을 그대로 적용할 것**: 실측 전 임계값·가중치를 바꾸지 않는다. 먼저 클립으로 재현하고, 재현될 때만 조정한다.

### F2. 그룹 밖 교차 SUM 잔존 (심각도: 중하)

013 실측의 동시 점화 세트를 현 그룹 구성에 대입하면:

| 클립 | 그룹 억제 후에도 남는 그룹 밖 가산 | 정적 상한(전원 ACTIVE 가정) |
|---|---|---|
| scream_4 | human_crowd(2.0) + human_speech(1.2) | ≈6.7 |
| scream_5 | animal_domestic(1.5) | ≈8.0 |
| scream_3 / scream_1 | (없음 — 전부 그룹 내) | 4.1 / 5.7 |

실측(014 이후)은 상태 배수·score_factor 덕에 3.5~5.6으로 억제되어 있으나, **비명↔군중(Crowd/Hubbub)은 음향적 상관이 높아** 억제되지 않는 가산 채널로 남아 있다. 특히 human_crowd는 hard 2.0이라 기여가 온전히 실린다.

후보: `human_crowd`를 human_distress 그룹에 편입(secondary 0.25 적용). **단, GD-070의 교훈 그대로 — 순수 MAX는 과교정이었다(scream_3이 EMERGENCY→WARNING으로 떨어졌음).** 편입 시 정당한 EMERGENCY 도달이 늦어지거나 사라지는지 `acu-sed-eval`로 18클립 전후 비교 후 결정할 것. human_speech(1.2)·animal_domestic(1.5)은 의미 축이 달라(발화 해석·개 짖음) 편입 부적절 — 가산 잔존을 수용하는 쪽이 맞다.

### F3. P4(class_defaults) 착수 조건 충족 — 중복 실측 완료 (심각도: 정보)

[Review_Improve.md](../Review_Improve.md) §P4는 "전역 defaults가 이미 있으므로 **실제 중복량을 실측 후** 착수 여부를 결정"으로 보류했었다. 이번 전수 계량 결과:

- 카테고리 내 **전 클래스가 동일 override 값을 반복**하는 카테고리: **14개**
- 중복 필드 인스턴스(카테고리 단위 defaults가 있었으면 사라졌을 반복): **836개**
- 분포: music_instrument 79클래스×2필드, music_genre 66×2, vehicle_transport 50×2, general_physical 35×2, door_indoor 34×2, animal_wild 29×2, acoustic_environment 26×2, mechanism_tools 24×2, animal_livestock 22×2 등 — 롱테일 카테고리의 `ema_alpha`+`onset_threshold` 균일 반복이 대부분
- 이 값들은 전역 defaults(ema 0.3/onset 0.4)와 **다르기** 때문에(예: livestock ema 0.25/onset 0.35) 전역으로 흡수 불가 — 정확히 "빠져 있는 가운데 단"(카테고리 defaults)이 필요한 모양

**판단**: 착수 정당화됨. Review_Improve의 설계 방향(로더에서 normalize 전개 → `EventDetectionConfig`는 기존과 동일 → Detector·골든 무영향, "전개 후 == 풀명시" DeepEqual 검증) 그대로 진행하면 parity 리스크 없음.

### F4. 소소한 배치 이슈 + 기존 열린 항목 확인

- **`Cap gun`(장난감 총)이 gunshot 2.5에 동급 포함** — 아동 환경에서 오탐 후보. cooccur_latch(min_labels 2)가 완충이지만, P4 도입 시 클래스 override로 weight 분리(또는 onset 상향)를 검토할 가치. F1 클립 확충 시 장난감 총 클립도 포함 권장.
- **`Alarm clock`을 alarm(2.3)이 아닌 telephone(1.5)에 배치** — 알람시계는 무해하므로 **좋은 판단**. 유지.
- **`human_speech` `recent_latch_steps: 10`(=4.8s)** — GD-073의 "이벤트 입자" 논점 그대로 확인됨. 10→4~5 하향 후보는 문서대로 관찰 대기 상태 유지(ASR 재진입 GD-072/075로 충분한지 먼저).
- **`loud_unknown` weight 2.3 재평가·scream_2 민감도(WARNING→ATTENTION)** — 이미 [decisions.md](../decisions.md) 014가 남긴 열린 항목으로 등재되어 있음. 이 리포트에서 중복 제기하지 않되, F1 클립 확충과 같은 슬라이스에서 함께 다루면 효율적.
- **`human_speech` onset 0.60/active 0.75는 건드리지 말 것** — GD-073 실측으로 정당화됨(0.45로만 낮춰도 ambient 오탐).

---

## 5. 개선 권고 (우선순위·실행 단위)

> 공통 제약: `Python/src/` 불변 · detect 골든 12종 parity 절대 유지 · eval 기준선은 "실측 후 고정"(GD-069) · 의도 변경만 `--write-baseline`+diff 리뷰 · 새 결정은 GD-xxx.

### 5.1 (P-a, 최우선) 일상음 오탐 클립 확충 — F1 실측

기존 로드맵 "일상음/배경음 오탐 클립 확충"의 **구체 수집 목록**:

| 우선 | 클립 | 겨냥 클래스 | 기대(`must_not_trigger` 또는 severity 상한) |
|---|---|---|---|
| 1 | 한숨 섞인 평상 대화 1~2분 | Sigh (pain_groan 2.5) | WARNING 미도달 |
| 1 | 기침 여러 번(단발·연속) | Cough (respiratory 2.5) | WARNING 미도달 (연속 기침은 ATTENTION 허용 여부를 도메인 판단으로 명시) |
| 1 | TV 스포츠/예능(환호·박수 포함) | Cheering/Applause (crowd 2.0) + Speech | WARNING 미도달 |
| 2 | 박수·핑거스냅 | Clapping (body_movement 2.0) | 무반응~ATTENTION |
| 2 | 실내 발소리(걷기/뛰기) | Walk, footsteps / Run | 무반응~ATTENTION |
| 2 | 운동 후 헐떡임 | Pant/Breathing | WARNING 미도달 |
| 3 | 장난감 총(캡건/BB) | Cap gun (gunshot 2.5) | EMERGENCY 미도달(WARNING 허용 여부 도메인 판단) |
| 3 | 개 짖음+TV 동시 | animal_domestic+crowd 교차 | WARNING 미도달 |

실행: 클립 수집(로컬, gitignore) → `testdata/eval/` 신규 매니페스트(예: `ambient_clips.yaml`) → **실측 후 기대치 고정**(GD-069 규율) → FAIL 나는 항목만 임계값/weight 조정 슬라이스로 이관. 조정 수단은 F1 표의 클래스 단위 override(onset 상향·onset_hold 증가·weight 하향) 중 하네스 스윕으로 선택.

### 5.2 (P-b, 조건부) human_crowd의 human_distress 그룹 편입 검토 — F2

5.1 클립이 갖춰진 뒤: `aggregate_groups`의 human_distress에 human_crowd 추가한 config로 `acu-sed-eval` 18클립(+신규 ambient) 전후 비교. 판단 기준은 ①비명 클립의 EMERGENCY 도달 유지(지연 1홉 이내) ②scream_4류 max_agg 하락 ③기타 클립 무변화. 악화되면 편입 포기하고 가산 잔존 수용(문서화만).

### 5.3 (P-c) P4 class_defaults 착수 — F3

착수 조건(중복 실측) 충족: **836개 중복, 14개 균일 카테고리**. Review_Improve §P4 설계 그대로: 로더 normalize 전개 + "전개 후 == 풀명시" DeepEqual 동등성 테스트 + 골든 green. 5.1에서 클래스 override가 늘어나기 **전에** 하면 이후 튜닝의 diff가 깨끗해지는 부수 효과가 있으므로, 순서상 5.1과 병행 가능(서로 독립).

### 5.4 (P-d, 소형) Cap gun 처리

P4 이후 클래스 override 한 줄로 해결 가능(`Cap gun`: weight 분리 불가하므로 onset 상향 또는 gunshot에서 pyrotechnics로 이동 검토). 5.1의 장난감 총 클립 실측이 선행.

### 우선순위 요약

```
5.1 ambient 클립 확충(F1)  ── 최우선. GD-073 규율(실측 없이 무변경)의 데이터 확보
5.3 P4 class_defaults(F3)  ── 착수 정당화 완료. 5.1과 독립·병행 가능
5.2 crowd 그룹 편입(F2)    ── 5.1 이후. 하네스 전후 비교로만 결정
5.4 Cap gun(F4)            ── 5.1 실측 + P4 이후 한 줄
※ CM3 보드 실측·018 크로스컴파일이 진행 중 최우선 트랙임은 불변 — 위 항목은 튜닝 트랙.
```

---

## 6. 이 점검이 확인해준 것 (변경 불필요 목록)

- 카테고리 내 MAX 집계, 전층 히스테리시스, soft 캡, 그룹 억제 순서(max→residual) — 설계·구현 일치, 건드리지 않는다.
- `human_speech` 0.60/0.75(GD-073), `Alarm clock`→telephone 배치, `Whimper`/`Whimper (dog)` 분리 — 현행 유지.
- 단독 2.8 < EMERGENCY 3.0 불변식과 그 우회로(sustained/repeat/동반 증거) — 전부 의도대로 성립.
- 이중 매핑·미매핑·임계값 역전·subpattern 오타 — 0건이므로 "정리 작업" 명목의 리팩터링은 불필요.
