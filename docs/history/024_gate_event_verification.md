# 024 — 레벨 게이트 이벤트 층위 검증 (`evaluate`로 023 프레임 근사 확인)

> 실행: 2026-08-20. [GD-081](../decisions.md#gd-081--네거티브-매니페스트--레벨-게이트-이벤트-층위-검증). 023([history/023](023_level_gate_effect.md))이 `compare` 프레임 근사로 낸 "게이트가 헤드 침묵-오탐을 사실상 100% 막는다"를 **detect FSM 전체**(evaluate)로 검증. **detect 코어·config·기존 기준선 전부 불변** — 관측·검증 슬라이스.

## 한 일

023은 `compare`의 **프레임 근사**(`onsetAllowed`만 흉내)로 게이트 효과를 측정했다. 실제 detect는 3중(ONSET 차단 + `scoreWeight` 감쇠 + silence decay 단축) + "이미 ACTIVE면 게이트 무관"으로 동작하므로 **"프레임 게이팅 ≠ 이벤트 없음"**. 이 슬라이스는 네거 매니페스트를 추가하고 **evaluate로 이벤트 층위**에서 침묵-오탐이 실제 사라지는지 확인, compare 예측과 대조했다.

**결과: 023의 "침묵" 결론은 맞았지만, 023 리포트가 잔존 오탐을 오지목했다** — 게이트가 못 막는 진짜 오탐은 ts10.56 한숨이 아니라 **ts19.68의 큰 소리 격앙 말소리(head 0.952)**이고, 이게 detect에서 `human_scream_shout` 오탐 이벤트를 낸다.

## 변경 파일

| 파일 | 내용 |
|---|---|
| `go_port/testdata/eval/negative_clips.yaml` | **신규** 네거 매니페스트(오탐 회귀 감시, `must_not_trigger: [human_scream_shout]`). 클립 gitignore → 없으면 SKIP |
| `docs/decisions.md` | GD-081 |

**코드 변경 없음**(구현이 아니라 실행·관측 슬라이스). detect·event_detection.yaml·기존 기준선 전부 불변.

## 검증

```
cd go_port && go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...   # green
CGO_ENABLED=1 go build -tags onnx ./...   # green
```

- 기존 baseline 회귀: `seed_clips.yaml`(head-off) **12/12 PASS**, `seed_clips_scream_head.yaml`(head-on BINARY v1) **12/12 PASS** — 회귀 없음.
- `negative_clips.yaml`은 어떤 `_test.go`도 참조 안 함 + 클립 gitignore → CI 무영향(SKIP).

## 실행 결과 (evaluate, sample_4 = 싸우는 목소리 네거)

| 실행 | 결과 | final/max | human_scream_shout | 비고 |
|---|---|---|---|---|
| **head OFF** | **PASS** | ATTENTION / EMERGENCY | **미점화** | door/pain_groan/speech/loud_unknown만 |
| **head ON (멀티라벨 v2)** | **FAIL** | WARNING / WARNING | **점화(오탐)** ts≈20.6 ONSET | pain_groan+scream_shout+speech |

→ 멀티라벨 헤드를 켜면 이 네거 클립에서 `human_scream_shout` **오탐 이벤트가 실제로 발생**한다. 게이트가 이걸 못 막는다.

## compare 프레임 데이터 (max-rows 0, 전 49프레임) — 원인 규명

게이트(-55dB) 기준 sample_4의 head≥0.5 발화 프레임:

| 종류 | 수 | 상세 |
|---|---|---|
| 침묵 FA (rms<-55, **게이트 차단**) | 15 (30.6%) | 전부 YAMNet `Silence 1.000`, rms -72~-84dB → ⊘GATED |
| **LOUD FA (게이트 통과 = 이벤트 위험)** | **3 (6.1%)** | 아래 |

```
 ts=10.56 rms=-13.6 head=0.704  yamnet_top=Sigh 0.508     (< onset 0.824 → 단독 점화 못함)
 ts=19.68 rms=-18.1 head=0.952  yamnet_top=Speech 0.777   ★ onset 0.824 초과 → 이벤트 유발
 ts=21.12 rms=-18.6 head=0.725  yamnet_top=Speech 0.904
```

**진짜 트리거는 ts19.68**: rms -18dB(게이트 여유 통과, `scoreWeight`도 -18=Lmax라 ≈1.0 감쇠 없음), head **0.952 ≫ onset 0.824** → 단일 프레임이 ONSET 임계 초과 → detect가 `human_scream_shout` ONSET 발화(evaluate ts≈20.6, EMA/peak-hold 지연). YAMNet은 이 프레임을 `Speech 0.777`로 보는데 헤드가 격앙 말소리를 scream으로 오인.

## compare 예측 vs evaluate 실측 대조

| 항목 | compare(프레임) | evaluate(이벤트) | 일치? |
|---|---|---|---|
| 침묵 프레임(rms<-55) 발화 | 15프레임 전부 ⊘GATED | 침묵 구간 scream 이벤트 0 | **✅ 일치** (023 침묵 결론 유지) |
| 게이트 통과 LOUD FA 존재 | 3프레임(0.704/0.952/0.725) | — | — |
| head≥onset(0.824) 단일 프레임 | ts19.68 head 0.952 존재 | ts≈20.6 scream ONSET 이벤트 | **✅ 일치** (프레임이 이벤트 예측) |
| "잔존 FA = ts10.56 한숨뿐" (023 리포트) | ✗ 오지목 | 실제 트리거는 ts19.68 격앙 말소리 | **❌ 023 리포트 오류** |

**❌의 정체 = 근사 결함이 아니라 023의 관측 절단(truncation)**: 023 타임라인이 `--timeline-max-rows 40`(기본)이라 프레임 40(ts19.2)에서 잘렸고, **바로 다음 프레임 ts19.68(head 0.952)를 못 봤다**. 그래서 "유일 잔존 FA=ts10.56"이라 적었다. 프레임 데이터 자체(fa_proxy가 이미 3프레임 카운트)는 정확했다.

## 3문항 답

**(a) 침묵 구간에서 `__scream_head__` 이벤트가 없는가?** → **YES, 없다.** 15개 침묵 FA 프레임 전부 게이트 차단, evaluate에서 침묵발 scream 이벤트 0. **023의 침묵 결론은 이벤트 층위에서 확정.**

**(b) ts10.56 부근에서 이벤트가 나는가? 안 나면 왜?** → ts10.56(head 0.704) **단독으로는 안 난다**(< onset 0.824, `scoreWeight`도 무관). 하지만 클립은 **다른 프레임 ts19.68(head 0.952)** 때문에 이벤트가 난다. 즉 023이 지목한 프레임이 아니라 **더 뒤의 격앙 말소리**가 진짜 원인.

**(c) detect가 이 네거 클립에서 비명 이벤트를 0건 내는가?** → **NO. 1건 이상 낸다(FAIL).** head-on 멀티라벨에서 `human_scream_shout` ONSET 발생. 게이트는 침묵만 막고 **큰 소리 오탐은 못 막는다.**

## ★ 023 결론이 이벤트 층위에서 유지되는가

**절반만.**
- ✅ **유지**: "침묵-오탐은 레벨 게이트(이미 -55dB)가 해결한다" — 이벤트 층위 확정.
- ❌ **수정 필요**: 023의 "augment+게이트면 남는 오탐은 미미(ts10.56 한숨 1프레임)" → **틀림.** 멀티라벨 헤드는 **큰 소리 격앙 말소리**(YAMNet=Speech)를 scream으로 오인해 head 0.952를 내고, 게이트를 통과해 **실제 오탐 이벤트를 낸다**. 싸우는 목소리 네거가 head-on에서 FAIL한다.
- **우선순위 재-재조정**: 022→023이 "v3에서 침묵 우선순위 하향, 큰소리 한숨/신음에 집중"이라 했는데, 024는 여기에 **"격앙/고성 말소리(loud speech, YAMNet Speech 고득점인데 비명 아님)를 하드 네거로"**를 **최우선**으로 올린다. 이게 실제로 오탐 이벤트를 내는 유일한 부류다. RUNTIME_FINDINGS 갱신.

## 근사 보정치 (이후 compare 해석용)

- **compare 프레임 근사는 이벤트 예측기로 유효하다** — 단, **전 프레임을 봐야 한다**(`--timeline-max-rows 0`). "게이트 통과(rms≥min) 프레임 중 head가 클래스 onset_threshold를 넘는 게 하나라도 있으면 → 이벤트"가 성립(peak-hold가 단일 스파이크를 잡음).
- **fa_proxy%를 그대로 믿지 말 것**: fa_proxy는 head≥0.5(혼동표 임계) 기준이라 onset 0.824보다 관대 → 이벤트보다 낙관/비관 양쪽으로 어긋날 수 있다. **이벤트 예측은 `head ≥ 해당 클래스 onset_threshold` 기준**으로 재판정해야 한다.
- **방향**: 023 리포트의 낙관은 근사의 결함이 아니라 **타임라인 절단**이었다. 앞으로 compare 타임라인은 네거 판정 시 `--timeline-max-rows 0`으로 돌린다.

## 알려진 한계

- **데이터 얇음**: 네거 1클립(sample_4). 다른 격앙 말소리·마이크에서 head 스파이크 분포가 다를 수 있다.
- **멀티라벨 v2 특정**: 이 오탐은 v2(얇은 학습 데이터, loud-speech 네거 없음) 특성. v3에서 loud-speech 하드 네거로 완화 기대.
- **onset 지연**: evaluate의 정확한 ONSET stream_ts는 EMA(α)+peak-hold(γ) 지연 때문에 스파이크 프레임(19.68)보다 1~2프레임 뒤(≈20.6). 원인 프레임은 19.68로 특정.

## 다음 할 일

- **v3 재학습(코워커)**: **loud/격앙 말소리(YAMNet Speech 고득점, 비명 아님)를 하드 네거 최우선.** 그다음 큰소리 한숨/신음. 침묵은 게이트가 해결(하드네거 불필요).
- **네거 확충**: sample_2/3, 유튜브 mp3 등을 negative_clips.yaml에 추가해 loud-speech 오탐 재현율 측정.
- **(선택) onset_threshold 재검토**: 0.824는 binary v1 기준(019). 멀티라벨 v2는 스코어 분포가 달라 loud-speech에서 0.952를 낸다 — v3 확정 후 헤드별 onset 재튜닝 필요할 수 있음(이 슬라이스에서는 **튜닝 안 함**).
- **[020] 연속오디오 FA/hour** — 배포 관문(변함없음).
