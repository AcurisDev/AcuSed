# 013 — 리플레이 기반 튜닝 하네스 `acu-sed-eval` (P1)

> 실행: 2026-07-20. [Review_Improve.md](../Review_Improve.md) §2 **P1**(+**P6** 흡수) 구현.
> 결정: [GD-069](../decisions.md#gd-069--리플레이-기반-튜닝회귀-하네스-acu-sed-eval).
> 선행(012/GD-068)이 시드 클립 리플레이를 열어준 덕에 착수 가능했다.

## 한 일

임계값 튜닝을 **"마이크 재실행 반복" → "녹음 클립 + 기대치 선언 + 자동 평가"**로 전환하는 도구를 만들고, **현 동작의 실측 기준선**을 고정했다. 부수적으로 이 도구는 **행동 회귀 스위트**가 된다 — 골든 parity는 "Python과 같은가"를 잠그지만 "감지 품질이 나빠지지 않았는가"는 아무도 잠그지 않고 있었다.

**임계값은 튜닝하지 않았다**(범위 밖). 도구 + 기준선까지다.

### 구조

- `internal/eval` — 매니페스트 파싱·판정·집계·분포·스윕의 **순수 로직**. tag·모델·클립 없이 전부 단위 테스트된다.
- `cmd/acu-sed-eval` — 배선만. `app.Run`(GD-043 조립부)을 그대로 재사용하는 **순수 오프라인 소비자**로, detect 코어·실시간 경로·`app.Options`를 **일절 수정하지 않았다**.

3개 모드: `evaluate`(매니페스트 평가, FAIL 시 exit 1) / `sweep`(그리드 반복) / `distribution`(클래스별 점수 분포).

## 변경 파일

| 파일 | 내용 |
|---|---|
| `go_port/internal/eval/manifest.go` | **신규** 매니페스트 스키마·파싱·검증 |
| `go_port/internal/eval/observe.go` | **신규** Recorder(이벤트→Observed)·Judge·PlanWindows/PlanRingSeconds |
| `go_port/internal/eval/distribution.go` | **신규** ScoreCollector·백분위·RecordingModel |
| `go_port/internal/eval/sweep.go` | **신규** 그리드 파싱·config 패치(깊은 복사) |
| `go_port/internal/eval/report.go` | **신규** PASS/FAIL 표·동시점화 표 |
| `go_port/internal/eval/eval_test.go` | **신규** 단위 테스트 20종(tag·모델·클립 불필요) |
| `go_port/cmd/acu-sed-eval/main.go` | **신규** 3개 모드 배선 |
| `go_port/testdata/eval/seed_clips.yaml` | **신규** 12클립 기준선 매니페스트(클립 자체는 미커밋) |
| `docs/decisions.md` | GD-069 |

## 검증

```
cd go_port && go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...
```

**전부 green** + 태그 3종(`onnx`/`live`/`zmq`) 빌드 OK. 신규 단위 테스트는 **tag·모델·클립 없이** 통과한다.

### 실증 — 12클립 실측 기준선 (ORT 1.22.2 / waveform ONNX / `configs/event_detection.yaml`)

| 클립 | final | max | events | max_agg | 점화 카테고리 |
|---|---|---|---|---|---|
| Explosion_1 | EMERGENCY | EMERGENCY | 16 | 4.49 | explosion, loud_unknown, music_instrument, nature_weather, vehicle_transport |
| Explosion_2 | WARNING | EMERGENCY | 19 | 6.30 | explosion, gunshot, loud_unknown |
| Explosion_3 | NORMAL | EMERGENCY | 38 | 4.58 | explosion, loud_unknown, nature_weather, pyrotechnics, vehicle_transport |
| glass_1 | WARNING | WARNING | 9 | 2.25 | glass_break_hard |
| glass_2 | ATTENTION | WARNING | 13 | 2.45 | glass_break_hard |
| glass_3 | EMERGENCY | EMERGENCY | 11 | 3.72 | door_indoor, glass_break_hard, loud_unknown |
| glass_4 | WARNING | WARNING | 7 | 3.92 | explosion, glass_break_hard, loud_unknown |
| scream_1 | EMERGENCY | EMERGENCY | 6 | 6.14 | alarm, human_pain_groan, human_scream_shout, loud_unknown |
| scream_2 | WARNING | WARNING | 2 | 2.03 | human_pain_groan, loud_unknown |
| scream_3 | EMERGENCY | EMERGENCY | 7 | 8.12 | human_crying_wailing, human_pain_groan, human_scream_shout, loud_unknown |
| scream_4 | EMERGENCY | EMERGENCY | 14 | 7.35 | children_emergency, human_crowd, human_scream_shout, human_speech, loud_unknown |
| scream_5 | EMERGENCY | EMERGENCY | 14 | 9.37 | alarm, animal_domestic, human_pain_groan, human_scream_shout, loud_unknown, siren |

기준선 커밋 후 재실행 → **PASS 12 · FAIL 0 · SKIP 0, exit 0**.

**도메인 기대와 어긋나 `TODO(tuning):`으로 남긴 것**(FAIL로 만들지 않았다 — 튜닝은 다음 슬라이스):
- `Explosion_1`: music_instrument·vehicle_transport·nature_weather 동반 → 폭발음 오분류로 보임
- `glass_3`(24k): door_indoor 동반 + EMERGENCY 도달 — 유리 1건 대비 과함
- `glass_4`: explosion 동반(유리 파손을 폭발로도 인식)
- `scream_1/3/4/5`: 상관 카테고리 다중 점화(아래 P5 참조). `scream_5`는 alarm·siren·animal_domestic까지
- 참고: `loud_unknown`(level_residual)은 **거의 전 클립**에서 점화된다 — 설계상 의도인지 확인 필요

### 결정성 (함정 #5)

동일 입력 **3회 반복 실행이 aggregate 궤적까지 바이트 동일**(JSON 덤프 diff). `app.Run`이 goroutine·폴링·drop 위에서 돌지만, 클립 길이에서 `MaxWindows`를 정확히 계산하고 `RingBufferSeconds`를 클립 이상으로 잡으면 결정적이다. → 기대치를 범위가 아니라 **정확값**으로 선언해도 안전하다.

### 분포 수집(P6) — top-8 함정 회피 확인

12클립 · 150 윈도우 · **521 클래스 전수**가 각 150 표본씩 수집됐다. 최댓값이 **2e-5**인 클래스(`Sanding`, `Electric toothbrush` 등 — top-8에 영원히 못 드는)까지 통계가 보존된 것이 `yamnet_scores`(상위 8개) 대신 모델 데코레이터를 쓴 설계의 실증이다.

상위 일부(p95/max):

| 클래스 | p50 | p95 | max | >0.3 비율 |
|---|---|---|---|---|
| Silence | 0.0008 | 1.0000 | 1.0000 | 23.3% |
| Groan | 0.0000 | 0.6275 | 0.9654 | 8.0% |
| Glass | 0.0000 | 0.7222 | 0.9613 | 8.7% |
| Explosion | 0.0005 | 0.4441 | 0.8496 | 9.3% |
| Screaming | 0.0000 | 0.4866 | 0.8319 | 10.7% |
| Speech | 0.0054 | 0.0711 | 0.8305 | 3.3% |

`Speech`의 **p95 0.071 vs max 0.83**은 011에서 관측한 "raw Speech 점수는 이봉분포"와 일치한다.

### 스윕 동작 확인

`human_scream_shout.onset_threshold`를 0.3~0.7로 스윕:

| 값 | PASS/전체 |
|---|---|
| 0.3 | 12/12 |
| 0.4~0.6 | 11/12 |
| 0.7 | 10/12 |

기준선이 현 임계값에 고정돼 있으므로 값을 올릴수록 감지가 줄어 깨지는 것이 정상이다 — 스윕이 **변경의 영향 범위를 드러낸다**는 증명.

## 결정

**[GD-069](../decisions.md#gd-069--리플레이-기반-튜닝회귀-하네스-acu-sed-eval)** — 하네스 위치·매니페스트 스키마·기준선 정의·top-8 함정·결정성·**P5 판단**.

### ★ 기준선을 "실측 후 고정"으로 정의한 이유

Review 문서는 "scream→EMERGENCY, glass→WARNING↑"라고 **예상**을 적어놨지만 검증된 값이 아니다. 추측으로 기대치를 박아넣고 FAIL이 나면 **엔진이 틀린 건지 기대치가 틀린 건지 구분할 수 없다.** 그래서 ①먼저 재고 → ②실측을 기준선으로 고정 → ③도메인 기대와 어긋나는 것은 `TODO(tuning):` 주석으로 분리했다. **"회귀 검출"과 "품질 개선"을 섞지 않기 위한** 순서다.

기준선은 **의도적으로 엄격**하다(점화 카테고리 전수 고정). 임계값을 바꾸면 깨지는 게 목적이고, 의도한 튜닝 후에는 `--write-baseline` 재생성 + **diff 리뷰**가 워크플로우다.

### ★ P5(aggregate_groups, 016) 착수 권고 — 실측 근거

Review §P5는 "실측 전 착수 금지"였다. **실측이 우려를 확인했다.** EMERGENCY 임계는 **3.0**인데:

`scream_3`의 aggregate 궤적(§P5가 예측한 시나리오 그대로):

```
0.96  ATTENTION  1.236  human_pain_groan:ONSET
1.44  WARNING    3.478  human_crying_wailing:ONSET, human_pain_groan:ONSET, human_scream_shout:ONSET
1.92  EMERGENCY  5.956  human_crying_wailing:ONSET, human_pain_groan:ACTIVE, human_scream_shout:ACTIVE
2.40  EMERGENCY  7.163  human_crying_wailing:ACTIVE, human_pain_groan:ACTIVE, human_scream_shout:ACTIVE
4.80  EMERGENCY  8.115  (+loud_unknown:ONSET)
```

**비명 1건이 상관 카테고리 3개를 동시 점화**해 1.9초 만에 EMERGENCY를 관통한다. Review §1.2가 기록한 설계 의도("단독 2.8 < EMERGENCY 3.0이라 반복/동반 증거를 요구")가 **상관 카테고리 SUM으로 우회되고 있다**. `scream_5`는 6개 동시(alarm·siren·animal_domestic 포함)로 **9.37**까지 간다.

**판단**: 레벨 자체는 EMERGENCY가 맞는 케이스라(비명은 실제 응급) 이 실측만으로 "오탐"이라 단정하지 않는다. 문제는 **마진 소실**이다 — 임계 3.0 대비 7~9면 어떤 임계값 조정도 무의미해진다. → **016 착수 권고**. 다만 그룹 MAX 설계 시 `loud_unknown`(level_residual, 거의 전 클립 점화)을 그룹에 넣을지부터 정해야 한다.

## 알려진 한계

- **기준선은 이 환경(ORT 1.22.2 + waveform ONNX + 이 클립 12개)에 묶여 있다.** 백엔드를 `logmel-onnx`로 바꾸면 점수가 달라져 재생성이 필요하다.
- **무음/일상음 클립이 없다**(Review §P1이 제안한 "무반응 기대" 케이스). 현 시드는 전부 이벤트 클립이라 **오탐 감시가 약하다** — `must_not_trigger`를 실질적으로 쓰려면 일상 배경음 클립을 추가해야 한다.
- **모델 인스턴스를 클립 간 재사용**한다. waveform ONNX는 무상태라 무해하고 결정성도 확인했지만, `logmel-onnx`는 내부 `Streamer` 상태가 있어 클립 경계에서 이월될 수 있다. 그 백엔드로 평가하려면 클립마다 모델을 새로 만들어야 한다(미확인).
- `distribution`은 **raw 점수만** 본다(EMA 후 값 아님). detect 내부 EMA/peak-hold 이후 분포를 보려면 detect에 훅이 필요한데, 오프라인 소비자 원칙에 걸려 하지 않았다.
- 클립이 gitignore 자산이라 **CI에서는 전부 SKIP**된다. 회귀 게이트로 실제 작동하려면 클립을 쓸 수 있는 환경이어야 한다.

## 다음 할 일

- **[014] P2+P3** — speech/asr 설정 YAML 외부화 + 임계값 단일 소스화(`docs/prompts/014_runtime_yaml.md`).
- **[015] P4** — class_defaults 스키마 + 로더 전개(014 뒤).
- **[016] P5 — 착수 권고**(위 실측 근거). 상관 카테고리 그룹 MAX.
- **튜닝 슬라이스(신규 후보)** — 이 하네스를 근거로 `TODO(tuning):` 항목 해소. 특히 폭발/유리 오분류와 `loud_unknown` 전역 점화.
- **일상음/무음 클립 추가** — 오탐 감시(`must_not_trigger`) 실효화.
- 무관하지만 미해결: `asr.StageParams.TriggerActive` nil로 **연속 발화 재트리거 안 됨**(GD-051).
