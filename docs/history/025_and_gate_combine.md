# 025 — AND 게이트 결합 방식 + 네거 확충 (loud-speech 오탐 해결안 측정)

> 실행: 2026-08-20. [GD-082](../decisions.md#gd-082--and-게이트-결합-방식-측정-전용--네거-확충--021-weighted-권고-정정). 024가 밝힌 loud-speech 오탐(YAMNet=Speech인데 헤드가 scream 오인)을 어떤 결합으로 막을 수 있는지 `compare`로 측정. **detect 코어·event_detection.yaml·기준선 전부 불변** — 측정·권고 슬라이스, detect 미연결.

## 한 일

024가 "게이트를 통과하는 큰 소리 격앙 말소리가 실제 오탐 이벤트를 낸다"를 밝혔고, 새 네거 3개(유튜브 말싸움 30초)로 재현이 확증됐다. 021이 제안한 weighted 결합을 **positive까지 포함**해 재보니 진짜 비명을 대량 미탐하는 것으로 드러났고, 대신 **AND 게이트**(head≥onset AND yamnet_scream≥thr)가 완전 분리를 달성했다. 이를 `compare`에 추가하고 데이터로 최종 권고를 확정했다.

**핵심**: 오탐 0을 만드는 기존 방식(weighted/gate)은 **전부 진짜 비명도 함께 죽인다**. AND 게이트만 5/5·0/3을 달성한다 — 두 모델의 **스케일 불일치**를 평균이 아니라 조건 결합으로 다루기 때문.

## 변경 파일

| 파일 | 내용 |
|---|---|
| `go_port/internal/eval/compare.go` | `CombineAndGate`·`CombineParams`·`Fires`·`EvaluateP`·`ClipFires`·`ClipCounts`·`SafetyMargins` |
| `go_port/internal/eval/compare_test.go` | 단위 5종(Fires 레거시 동치·and_gate 경계·hold·ClipCounts·안전마진) |
| `go_port/internal/eval/compare_report.go` | `FormatCombineHoldTable`·`FormatYamnetSweep`·`FormatSafetyMargin` |
| `go_port/cmd/acu-sed-eval/compare_onnx.go` | `--yamnet-thr`·`--and-head-thr`·`--yamnet-sweep` + 출력 배선 |
| `go_port/testdata/eval/negative_clips.yaml` | neg_fight_1/2/3 추가 |
| `docs/decisions.md` | GD-082 |

**detect 코어 불변.** `Fires` 일원화로 기존 4종 판정은 비트 동일(단위·기존 compare 테스트 green이 증명).

## 검증

```
cd go_port && go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...   # green
CGO_ENABLED=1 go build -tags onnx ./...   # green
```

- **기존 compare/timeline/gate 단위 전부 green**(산식 불변). 신규 5종 추가 green.
- 실증: 멀티라벨 v2 × ORT 1.22.2, positive 5(scream_1..5) + negative 3(neg_fight_1..3, 각 61프레임).
  ※ sample_4는 이 시점 로컬에서 삭제됨(SKIP) — 그 오탐 회피는 024 덤프로 추론(아래).

## ★ 실측 표 1 — 결합 방식 × hold (클립 단위 검출/오탐, headThr=0.824 yamnetThr=0.15)

| mode | hold=1 검출/오탐 | hold=2 | hold=3 |
|---|---|---|---|
| augment(019 현행) | 5/5 · **3/3** | 5/5 · **3/3** | 4/5 · 1/3 |
| replace | 5/5 · **3/3** | 5/5 · **3/3** | 4/5 · 1/3 |
| gate(min) | **1/5** · 0/3 | 0/5 · 0/3 | 0/5 · 0/3 |
| weighted α=0.5 | **3/5** · 0/3 | 0/5 · 0/3 | 0/5 · 0/3 |
| **and_gate** | **5/5 · 0/3** | **5/5 · 0/3** | 3/5 · 0/3 |

→ **and_gate만 검출 완전(5/5) + 오탐 0.** augment/replace는 3개 말싸움 전부 오탐. weighted/gate는 오탐 0이지만 진짜 비명을 2~4개 죽인다. (배경 표 재현 ✅)

## ★ 실측 표 2 — and_gate YAMNet 임계 스윕 (hold=1)

| yamnet_thr | 검출 | 오탐 |
|---|---|---|
| 0.02 | 5/5 | 2/3 |
| 0.04 | 5/5 | 1/3 |
| **0.06 ~ 0.30** | **5/5** | **0/3** |
| 0.32 ~ 0.40 | 4/5 | 0/3 |

→ **평탄 구간 [0.06, 0.30]에서 5/5·0/3.** 기본값 0.15는 평탄 구간 한가운데 — 튜닝 민감도 낮음(폭 0.24). 하한은 최고 NEG(0.048), 상한은 최저 POS(scream_2 0.315)가 정한다.

## ★ 실측 표 3 — 안전 마진 (head≥0.824 프레임의 yamnet_scream 최대)

| 클립 | truth | head발화 | yamnet_scream_max |
|---|---|---|---|
| neg_fight_1 | negative | 7 | **0.048** |
| neg_fight_2 | negative | 5 | 0.004 |
| neg_fight_3 | negative | 7 | 0.031 |
| scream_1 | positive | 5 | 0.684 |
| scream_2 | positive | 2 | **0.315** |
| scream_3 | positive | 9 | 0.739 |
| scream_4 | positive | 11 | 0.540 |
| scream_5 | positive | 11 | 0.832 |

**분리 마진: 최저 POS 0.315 vs 최고 NEG 0.048 = 6.6배.** (배경의 8배는 scream_2를 0.384로 봤을 때 — 여기선 전 클립 멀티라벨 v2로 0.315. 여전히 넓은 분리.)

## 4문항 답

1. **AND 게이트가 검출 5/5·오탐 0/4(sample_4 포함)?** → **YES.** 측정: neg_fight 3개에 **5/5·0/3**(hold 1~2). sample_4는 삭제돼 SKIP됐으나, 024 덤프상 sample_4의 유일한 head≥onset 프레임(ts19.68, head 0.952)의 **yamnet_scream=0.004 << 0.15**라 and_gate가 필터한다 → **0/4 성립**(추론).
2. **안전 마진과 권장 임계?** → 최저 POS 0.315 / 최고 NEG 0.048 = **6.6배**. 권장 `yamnet_thr=0.15`(평탄 구간 [0.06, 0.30] 중앙).
3. **평탄 구간?** → **[0.06, 0.30]** 전 구간 5/5·0/3. 폭 0.24로 넓다(튜닝에 강건).
4. **AND 게이트의 약점?** → **YAMNet이 비명을 완전히 놓치는(혹은 "Dog" 등으로 오인하는) 프레임에선 미탐.** 019 scream_2·022 sample_3에서 YAMNet이 비명을 놓친 사례가 실제로 있었다 — 그 경우 yamnet_scream이 임계 아래로 떨어져 and_gate가 진짜 비명을 놓칠 수 있다. 표에서도 scream_2는 head 발화 프레임이 2개뿐이고 yamnet_scream_max 0.315로 가장 낮아, 임계 0.32만 넘어도 즉시 미탐(4/5). **즉 and_gate의 recall은 YAMNet의 비명 민감도에 종속된다** — 헤드 단독(augment)이 잡던 "YAMNet 완전 침묵 비명"은 못 잡는다. hold=3에서 3/5로 떨어지는 것도 짧은 크롭(scream_2 2프레임)의 hold 미충족 때문.

## ★ 021 weighted 권고 정정

021은 "오탐 완화엔 weighted 결합"을 제안했다. **정정한다**: positive까지 포함해 재보니 **weighted α=0.5는 검출 3/5**(진짜 비명 2개 사망), **gate(min)은 1/5**다. 오탐 0을 만드는 단일점수 결합은 전부 진짜 비명을 죽인다 — 두 모델 **스케일이 달라**(YAMNet 0.38~0.84 vs 헤드 0.98+) 평균/최솟값이 YAMNet의 낮은 절대값에 끌리기 때문. **오탐과 검출을 동시에 지키는 유일한 방식은 AND 게이트**(조건 결합, 스케일 무관)다.

## 결정 / 근거

**[GD-082](../decisions.md#gd-082--and-게이트-결합-방식-측정-전용--네거-확충--021-weighted-권고-정정)** — and_gate 결합 도입(측정 전용·detect 미연결), 네거 확충, 021 weighted 정정.

## 알려진 한계

- **표본 비대칭**: POS 5개(짧은 event-crop 1.6~8.1s·효과음 도메인) vs NEG 3개(30초·유튜브 한국어). 개수·길이·도메인이 비대칭이다. POS는 비명 구간만 있어 **recall이 낙관적**으로 나오고 **FSM(hold) 검증에 부적합**(INTEGRATION.md §3 "짧은 event-crop에선 FSM 이득 미검증"과 같은 한계). hold=3에서 3/5로 떨어지는 게 그 증상.
- **AND의 미탐 리스크**: YAMNet이 비명을 완전히 놓치면(과거 "Dog" 오인 실측 존재) and_gate가 진짜 비명을 놓친다. augment가 잡던 것을 못 잡는 트레이드오프 — 도메인 통제된 positive로 재확인 필요.
- **sample_4 부재**: 삭제돼 이번 실측엔 SKIP. 0/4는 024 덤프 기반 추론.
- **detect 미연결**: 이 슬라이스는 측정·권고까지. 실제 파이프라인 결합은 026 이후.

## 다음 할 일

- **positive 확충(선결)**: 도메인 통제된 비명(연속·다양한 마이크·YAMNet 침묵 비명 포함)으로 and_gate recall 재확인. 특히 "YAMNet이 놓치는 비명"이 얼마나 흔한지 — and_gate의 미탐 리스크 정량화.
- **(026 이후) detect 연결 설계**: and_gate를 detect에 넣는 방법. `__scream_head__` 발화를 yamnet_scream 조건과 AND로 게이팅(detect ClassSpec에 co-condition 추가 or app 층 결합). onset 0.824 유지 여부도 그때 결정.
- **v3 재학습(코워커)**: loud/격앙 말소리 하드 네거. 단, **and_gate로 런타임에서도 완화 가능**하므로 v3와 병행 옵션.
- **[020] 연속오디오 FA/hour** — 배포 관문(변함없음).
