# 016 — speech 경로 품질 결함 2종 (weak_cut 튜닝 + ASR 재트리거)

> 실행: 2026-07-22. 프롬프트: [docs/prompts/016_speech_quality.md](../prompts/016_speech_quality.md).
> 결정: [GD-072](../decisions.md#gd-072--speech-경로-품질-결함-2종-해소weak_cut-튜닝--asr-재트리거-배선).
> 015까지로 도구가 완비된 뒤의 **첫 품질 슬라이스** — 재빌드 없이 튜닝하고(GD-071) 전후를 기준선으로 증명한다(GD-069).

## 한 일

실측으로 확인·잠금돼 있던 동작 결함 2건을 해소했다. detect 코어·parity·골든 불변이고, **speech FSM 코드도 불변**(설정만 바꿨다).

| # | 결함 | 전 | 후 |
|---|---|---|---|
| ① | `speech_weak_cut`: detect는 발화로 잡는데 Speech FSM이 못 자름 | segment_cmds **0** | **1** |
| ② | 연속 발화 시 ASR이 첫 결과 뒤 재트리거 안 됨 | asr_results **1** | **≥2** |

## ① `speech_weak_cut` — 원인은 임계값이 아니라 EMA 속도였다

015는 이 결함을 "EMA가 enter(0.35)를 넘은 뒤 `candidate_hold` 2스텝을 채우기 전에 떨어진다"로 진단하고 기준선에 **0으로 잠가만** 뒀다. 이번에 그 궤적을 근거로 탐색했다:

```
α=0.25에서 짧은 발화의 EMA:  0.40 → 0.30 → 0.225 → 0.169
  candidate_hold만 2→1  → step1의 0.30 < enter 0.35 라 실패
  enter만 0.35→0.30     → hold 2를 채우는 step2의 0.225 < 0.30 이라 실패
```

즉 **두 파라미터를 함께** 움직여야 하는 문제다. 그런데 `acu-sed-eval sweep`은 detect 카테고리 파라미터 전용 + 1차원이라 쓸 수 없었다 → **1회성 2차원 스크립트**(`tools/eval/sweep_speech.py`)로 탐색했다. speech 파라미터는 4개뿐이고 자주 건드리는 곳이 아니라 sweep 도구를 2차원으로 키우는 것은 과설계로 판단했다(사용자 승인).

### 스윕 결과 (18조합 × 발화 클립 5종, exit=0.20 고정)

| ema | enter | hold | weak_cut | single | double | merged | silence |
|---|---|---|---|---|---|---|---|
| **0.25** | **0.35** | **2** | **0** ← 현행 | 1 | 2 | 1 | 0 |
| 0.25 | 0.30 | 2 | 0 | 1 | 2 | 1 | 0 |
| 0.25 | 0.25 | 1·2 | 1 | 1 | 2 | 1 | 0 |
| 0.25 | 0.30·0.35 | 1 | 1 | 1 | 2 | 1 | 0 |
| **0.35** | **전부** | **전부** | **1** | 1 | 2 | 1 | 0 |
| 0.45 | 전부 | 전부 | 1 | 1 | 2 | 1 | 0 |

**나머지 클립은 전 조합에서 불변**(single 1 / double 2 / merged 1 / silence 0).

### 오탐 검사 (시드 12클립에 speech FSM을 켜고)

| 조합 | 폭발 3종 | 유리 4종 | 비명 5종 |
|---|---|---|---|
| 전 조합 | **0** | **0** | scream_4만 일부 조합에서 1 |

`candidate_hold=1` 계열이 scream_4에서 세그먼트를 만든다(비명은 발성이라 오탐이라 단정하긴 어렵다). 채택안(α=0.35, enter 0.35, hold 2)에서는 **12클립 전부 0**이다.

### 채택: `ema_alpha` 0.25 → 0.35

- α≥0.35면 enter/hold **어느 조합에서도** 해소된다 — 경계에 걸쳐 있지 않다.
- `candidate_hold` 2→1로도 해소되지만 **지속성 요구를 없애는** 변경이다(1프레임만 enter를 넘겨도 확정 → 순간 잡음에 취약). hold는 그걸 막으라고 있는 파라미터라 채택하지 않았다.
- 세그먼트 **경계도 개선**됐다(speech_double 실측):

| | 세그먼트 1 | 세그먼트 2 |
|---|---|---|
| α=0.25 | [1.420, 5.960] | [11.500, 16.040] |
| **α=0.35** | [1.420, **5.000**] | [**11.020**, **15.560**] |

발화는 1.0–3.5s와 10.5–13.0s다. 시작이 발화에 더 가까워지고(11.50→11.02) 꼬리 무음이 짧아졌다 — ASR 입력 품질에 유리하다.

## ② ASR 연속 발화 재트리거 — `TriggerActive` 배선

detect는 class_event를 **상태 전이에만** 발행한다. 연속 발화 중에는 시작의 ONSET/ACTIVE 이후 새 트리거가 오지 않으므로, 쿨다운이 끝나고 큐가 비면 ASR은 "음성이 끝났다"고 보고 IDLE로 남는다. 재진입 경로는 `asr/stage.go`에 **이미 있었지만** 훅이 nil이라 죽어 있었다(GD-051).

### 실측한 결함 (연속 3발화 클립, `--timeout 25s`)

```
asr[COLLECTING]    seg=[0.90, 2.40]
asr[PREPROCESSING] seg=[0.90, 13.44]   ← 12.5초 구간
asr[PROCESSING]    seg=[0.90, 13.44]
asr[IDLE]
done: class_event=4 asr_result=1
```

**결함이 예상보다 나쁘다**: 구간이 12.5초로 잡혔는데 `max_audio_seconds`는 2.5초다 → 앞 2.5초만 인식하고 **나머지 10초분 발화를 통째로 버린다**.

### 배선: app 레벨 관찰 (detect 코어 불변)

`event_output`이 이미 `collectEvent`로 흐르므로 **관찰만** 추가했다 — detect 코어·큐 계약·소비자 수 전부 불변. 대안(Detector 스냅샷 API)은 parity 경로의 표면을 넓힌다.

**★단일 bool이 아니라 라벨별 집합으로 추적한다.** 프롬프트는 `atomic.Bool`을 제안했지만, Python `is_category_active`는 "그 카테고리의 **어느 한 클래스라도** ONSET/ACTIVE"다(`event_detection.py:826`). human_speech에는 Speech·Conversation·Narration 등 5개 클래스가 있어, 단일 bool로 마지막 이벤트만 반영하면 `Speech:ACTIVE` 뒤에 오는 `Conversation:IDLE`이 활성을 **거짓으로 꺼버린다**. 전용 테스트로 고정했다.

### 검증 3층 (전부 결정적·tag-free)

| 층 | 내용 |
|---|---|
| 추적기 단위 | ONSET/ACTIVE→활성, DECAY/IDLE→비활성 · **라벨별**(다른 라벨의 IDLE이 끄지 않음) · 무관 카테고리/타입 무시 |
| `asr.RunStage` | Clock 주입: **nil→1건**(결함 재현), 훅→**2건 이상**, false→1건(과도 트리거 방지) |
| `app.Run` end-to-end | 카테고리를 ACTIVE로 유지 → `asr_results ≥ 2`. **배선을 빼면 1로 FAIL**하는 것을 확인 |

마지막 항목이 중요하다 — 회귀 검출력을 실제로 확인했다(주석 처리 후 FAIL → 복원).

### 왜 하네스 기준선에 못 넣는가

파일 리플레이를 빠르게 돌리면 오디오 소진 후 detect가 IDLE로 내려가 **재진입 조건 자체가 사라진다** — 수정 후에도 smoke 실측은 여전히 `asr_result=1`이다. ASR은 wall clock 의존이라 애초에 기준선에서 제외돼 있다(GD-071 (G)). 그래서 end-to-end 증명은 **점수를 유지하는 합성 모델**로 만들었다.

## 변경 파일

| 파일 | 내용 |
|---|---|
| `tools/eval/sweep_speech.py` | **신규** speech_fsm 2차원 그리드 탐색 |
| `tools/eval/gen_speech_clips.py` | `speech_continuous`(연속 3발화) 클립 추가 |
| `go_port/configs/event_detection.yaml` | `ema_alpha` 0.25→0.35 + 스윕 근거 주석 |
| `go_port/testdata/eval/speech_clips.yaml` | 기준선 재생성(weak_cut 0→1, continuous 추가) |
| `go_port/internal/app/trigger_active.go` | **신규** 라벨별 활성 추적기 |
| `go_port/internal/app/pipeline.go` | 추적기 생성·관찰·`TriggerActive` 주입(EnableAsr 시) |
| `go_port/internal/app/trigger_active_test.go` · `asr_test.go` | **신규** 단위 3종 + end-to-end 재진입 |
| `go_port/internal/asr/stage_test.go` | 재진입 스테이지 테스트(Clock 주입) |
| `docs/decisions.md` | GD-072 |

## 검증

```
cd go_port && go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...
```

**전부 green** + 태그 3종(`onnx`/`live`/`zmq`) 빌드 OK.

- **시드 기준선 12클립 불변**: PASS 12 · FAIL 0 (speech 설정 변경이 detect 경로에 영향 없음의 실증)
- **발화 기준선**: PASS 6 · FAIL 0 (weak_cut 0→1 의도 변경 + continuous 추가 반영)
- 기준선 재생성은 `--write-baseline` 후 **diff를 검토**하고 반영했다(변경 2건: weak_cut, continuous 신규).

## 알려진 한계

- **`ema_alpha` 0.35는 이 소재(temp_record 10개)와 합성 클립에 근거한다.** 실제 마이크·환경 소음에서 재검증이 필요하다. 특히 α 상향은 EMA를 빠르게 올리는 만큼 **빠르게 떨어뜨리기도** 한다 — 긴 발화의 중간 끊김에서 세그먼트가 조기 분할될 여지가 있다(현 클립에서는 merged=1로 병합 동작이 유지됐다).
- **ASR 재진입은 실시간에서만 관측된다.** 파일 리플레이로는 재현되지 않으므로, 자동 회귀는 Go 테스트가 전부다. 마이크 검증(runbook V5)에서 육안 확인이 남는다.
- **재진입 구간은 `[newest-lookback, newest]`**로 잡히므로 `lookback >= min_segment`가 아니면 조용히 스킵된다(운영값 1.5 ≥ 0.5로 만족). 설정을 바꿀 때 걸릴 수 있는 함정이라 테스트 주석에 남겼다.
- **연속 발화에서 첫 구간이 여전히 `max_audio`(2.5s)로 잘린다.** 재진입으로 이후 구간을 잡게 됐지만, 첫 구간이 12.5초로 확장된 뒤 앞 2.5초만 쓰는 동작 자체는 그대로다 — `collect_timeout`이 wall clock이라 빠른 리플레이에서 발동하지 않는 것도 여기에 얽혀 있다. 별도 검토 대상.
- **scream_4는 `candidate_hold=1` 계열에서 speech 세그먼트를 만든다.** 채택안에서는 0이지만, 비명을 발화로 자르는 게 맞는지는 도메인 판단이 필요하다.

## 다음 할 일

- **(조건부) P4 class_defaults** — 착수 전 전제 재검토: 전역 `defaults:`가 이미 있고 운영 YAML이 쓰고 있다. 없는 건 **카테고리 단위** defaults뿐이라 실제 중복량을 재고 미미하면 착수하지 않는다.
- **일상음/배경음 클립 확충** — TV·음악·주방 소음 등 오탐원. 지금 오탐 감시는 무음(`silence_only`)과 시드 12클립뿐이다.
- **실기 마이크 재검증** — 016의 두 수정 모두 실시간에서 확인이 남는다(특히 ②는 파일로 관측 불가). runbook V5.
- **크로스컴파일/배포 → RKNN**(GD-032 순서). 개선 로드맵(Review_Improve P0~P6)은 P4 조건부만 남았다.
