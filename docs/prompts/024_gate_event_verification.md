# 024 — 레벨 게이트 이벤트 층위 검증 (`evaluate`로 근사 확인)

아래 코드블록 하나를 VS Code Claude Code에 그대로 붙여넣으면 된다. (콜드 스타트 전제 자기완결형)

> **동기 (2026-08-20)**: 023이 "레벨 게이트(-55dB)가 헤드의 침묵-오탐을 사실상 100% 막는다"를 실측했지만,
> 그건 **compare의 프레임 근사**였다(`onsetAllowed`만 흉내). 실제 detect는 **3중 메커니즘**으로 동작한다:
> ① ONSET 차단(`onsetAllowed`, IDLE→ONSET만) ② **score weight 감쇠**(`scoreWeight(rms)`, 모든 클래스 점수에 곱)
> ③ decay hold 단축(`silence` 시). 게다가 **이미 ACTIVE면 게이트와 무관하게 유지**된다.
>
> 따라서 **"프레임이 게이팅된다" ≠ "이벤트가 안 난다"**. 이 슬라이스는 detect FSM 전체를 태워
> **이벤트 층위에서 침묵-오탐이 실제로 사라지는지** 확인한다. **023 결론의 최종 확인**이다.
>
> **좋은 소식**: 배선이 이미 다 있다 — `evaluate --scream-head`(019/GD-076), 헤드-on 기준선
> `seed_clips_scream_head.yaml`, 게이트는 `configs/event_detection.yaml`에 **이미 -55dB로 켜져 있다**.
> **config 변경 없이 관측만** 하면 된다. 이 슬라이스는 구현보다 **실행·해석**이 주다.

````text
# 작업: evaluate로 레벨 게이트의 이벤트 층위 효과 검증 — compare 프레임 근사가 맞았는가

너는 PyToGo 리포에서 콜드 스타트로 시작한다. 대화 기억에 의존하지 말고, SSoT는 리포 안의 문서·코드다.

## 오리엔테이션 (무엇을·왜)

021~023의 흐름:
- **021**: `compare`로 프레임 레벨 미탐/오탐 측정. 헤드는 미탐 확실히 감소(YAMNet 놓친 32프레임 회복·손실 0),
  오탐은 결합 방식 의존(augment fa 26.9%).
- **022**: 타임라인으로 **오탐의 진짜 원인이 침묵**임을 발견(FA 프레임 전부 YAMNet top=`Silence 1.000`).
  021의 "격앙 말소리 혼동" 진단은 클립-max 아티팩트였다.
- **023**: 레벨 게이트(-55dB)를 compare에 넣어 측정 → augment fa 26.9%→**4.5%**, 제거된 22.4pt 전부 깊은 침묵.
  결론: "침묵 오탐은 결합 방식이 아니라 이미 있는 레벨 게이트로 해결" + augment 유지가 recall 유리(88.6 vs weighted 72.7).

**024가 답할 질문**: 023의 프레임 근사가 **실제 detect FSM에서도 성립하는가?**
- compare는 "게이트 미통과 = 발화 안 함"으로 단순화했다.
- 실제 detect는 ONSET만 막고 ACTIVE는 유지하며, 대신 `scoreWeight`가 점수를 깎는다.
- 두 경로가 같은 결론에 도달하는지 **이벤트 시퀀스로** 확인해야 한다.

## 먼저 읽을 파일

- CLAUDE.md · docs/handoff.md · docs/decisions.md(다음 GD 번호 확인 — 현재 최댓값 GD-080)
- **docs/history/023_level_gate_effect.md** ← 이 슬라이스가 검증할 대상(프레임 근사 결과·한계 절)
- docs/history/022_compare_observability.md ← 침묵 오탐 발견
- **go_port/internal/detect/detector.go** ← 게이트 3중 적용 지점을 **직접 확인할 것**:
  `onsetAllowed = rms >= MinRmsDbForOnset` / `weight = gate.scoreWeight(rms)` / `silence → decayHoldScale`.
  그리고 `case StateIdle: if onsetAllowed && ...`(ONSET만 차단), `case StateActive:`(게이트 무관).
- go_port/internal/detect/config.go ← `LevelGateConfig`(기본 -55/-60/-55/-18/0.5)
- go_port/cmd/acu-sed-eval/main.go ← `evaluate` 서브커맨드·`commonFlags`(`--scream-head` 이미 있음)
- go_port/testdata/eval/seed_clips_scream_head.yaml ← 헤드-on 기준선(매니페스트 형식 참고)
- go_port/configs/event_detection.yaml ← `level_gate` 절 + `human_scream_shout`의 `__scream_head__`

## 착수 전 계약 확인 (어긋나면 멈추고 사용자에게 확인)

- **detect 코어·`event_detection.yaml`·기존 기준선 전부 불변.** 이 슬라이스는 **관측·검증**이다.
- **레벨 게이트 값을 튜닝하지 않는다.** 기본 -55dB로 관측만. 튜닝은 결과를 보고 별도 결정.
- Python/src 불변. 기존 골든·기준선 green 유지.
- 새 매니페스트 추가는 OK(네거 전용). **기존 `seed_clips*.yaml`은 건드리지 않는다.**

## 구현 (가볍다 — 대부분 실행·관측)

### 1) 네거 매니페스트 추가 — `testdata/eval/negative_clips.yaml`

- 목적: **오탐 회귀 감시용**. 비명이 아닌데 `human_scream_shout`가 점화되면 안 되는 클립들.
- 현재 확보된 것: `sample_4`(싸우는 목소리, 022/023이 분석한 그 클립). **추후 네거 클립이 오면 여기에 추가**.
- 기대치는 `must_not_trigger: [human_scream_shout]`로 선언.
  ※ 다른 카테고리(human_speech 등)는 점화될 수 있으니 **must_include로 과하게 고정하지 말 것**
    — 이 매니페스트의 목적은 "비명 오탐 없음" 하나다.
- 클립은 gitignore 자산이라 **없으면 SKIP**(CI red 아님, 기존 관례와 동일).
- 헤더 주석에 목적·출처·"헤드 on/off 둘 다 돌려 비교" 사용법을 남길 것.

### 2) 실행 — 헤드 off/on 각각 (config 변경 없음)

```
cd go_port
# (a) 헤드 OFF — 기준
ORT_DYLIB_PATH=<lib> CGO_ENABLED=1 go run -tags onnx ./cmd/acu-sed-eval evaluate \
  --manifest testdata/eval/negative_clips.yaml \
  --model ../Python/src/models/model_fixed_b1_15360.onnx \
  --class-map ../Python/src/models/yamnet_class_map.csv

# (b) 헤드 ON — 검증 대상
ORT_DYLIB_PATH=<lib> CGO_ENABLED=1 go run -tags onnx ./cmd/acu-sed-eval evaluate \
  --manifest testdata/eval/negative_clips.yaml \
  --model ../Python/src/models/model_fixed_b1_15360.onnx \
  --class-map ../Python/src/models/yamnet_class_map.csv \
  --scream-head ../tl_model/deploy/models/multilabel_head_v1.onnx
```

- 이벤트 상세가 필요하면 `cmd/acu-sed --log-events`(GD-066) 또는 `--out` JSONL로 시퀀스를 받아
  **`__scream_head__`의 class_event가 발생하는지**, 발생한다면 **어느 stream_ts인지** 본다.
- 기존 기준선도 함께 돌려 **회귀 없음**을 확인: `seed_clips.yaml`(head-off) 12/12,
  `seed_clips_scream_head.yaml`(head-on, `--scream-head`는 **binary** `scream_head_v1.onnx`로) 12/12.
  ※ 019 기준선은 binary 헤드로 만들어졌다. **멀티라벨로 돌리면 값이 달라 FAIL할 수 있다** — 헷갈리지 말 것.

### 3) compare 예측 vs evaluate 실측 대조 (★ 이 슬라이스의 핵심 산출물)

023이 sample_4에 대해 예측한 것:
- 침묵 FA 프레임(rms -72~-84dB)은 GATED → 이벤트 없어야 함
- 잔존 FA 1프레임: ts 10.56, rms **-13.6dB**(큰 소리), YAMNet `Sigh 0.508/Groan 0.359`, head 0.704
  → **이건 게이트를 통과한다**. 다만 head 0.704 < onset 0.824(019 파라미터)라 **ONSET에 못 미칠 수 있다**.

**확인할 것**:
- (a) 침묵 구간에서 `__scream_head__` class_event가 **없는가**? (있으면 근사가 낙관적이었다는 뜻)
- (b) ts 10.56 부근에서 이벤트가 나는가? 안 난다면 **왜**인가 — 게이트? `scoreWeight` 감쇠? onset 임계 미달?
      (`scoreWeight(-13.6dB)`는 -18dB 상한이라 **1.0**에 가깝다 → 감쇠 없음. 즉 onset 임계가 막는 쪽일 것)
- (c) 결론적으로 **detect가 이 네거 클립에서 비명 이벤트를 0건 내는가**?

### 4) 근사의 정확도 기록

- compare 프레임 예측과 evaluate 이벤트 실측이 **일치/불일치**한 지점을 표로.
- 불일치가 있으면 **어느 방향인지**(근사가 낙관적/비관적) 명시 — 이후 compare 결과를 읽을 때의 보정치가 된다.

## 하지 말 것 (범위 밖)

- 레벨 게이트·onset 임계·결합 방식 변경, event_detection.yaml 수정.
- 기존 기준선 재생성(`--write-baseline`) — 이 슬라이스는 변경이 없으므로 재생성할 일이 없다.
- v3 재학습 관련 작업, 020 연속오디오.

## 검증 게이트

```
cd go_port
go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...
CGO_ENABLED=1 go build -tags onnx ./...
```

- 기존 골든·기준선 **전부 green**(이 슬라이스는 변경이 거의 없으므로 당연히 green이어야 한다).
- 새 매니페스트는 클립 없으면 SKIP되어 CI를 깨지 않아야 한다.

## 기록 (3종 필수)

1. `docs/history/024_gate_event_verification.md` 신규 — 한 일 / 변경 파일 / **실행 결과(이벤트 시퀀스)** /
   **compare 예측 vs evaluate 실측 대조표** / 3문항(a)(b)(c) 답 / 결정(GD) / 한계 / 다음.
   - ★ **023 결론이 이벤트 층위에서도 유지되는지**를 명시적으로 적을 것.
   - ★ 근사의 정확도(어느 방향으로 얼마나 어긋나는지)를 남길 것 — 이후 compare 해석의 보정치.
2. `docs/impl_history.md` — 인덱스 한 줄.
3. `docs/handoff.md` "현재 상태" 갱신.
4. 새 GD: 네거 매니페스트 도입 + 게이트 이벤트 검증 결과(프레임 근사의 유효성 판정).

## 커밋 (슬라이스)

- 슬라이스 1: `testdata/eval/negative_clips.yaml` 추가.
- 슬라이스 2: 문서(history/impl_history/handoff/decisions).
  ※ 코드 변경이 없을 수 있다 — 그러면 슬라이스 2만 커밋한다(그게 정상이다).

무관한 미추적 파일은 스테이징하지 않는다. 커밋 후 해시 보고.

## 결과 보고 형식

1. `evaluate` 헤드 off/on 결과(PASS/FAIL, 점화 카테고리)
2. `__scream_head__` class_event 발생 여부·시각(있으면)
3. **compare 예측 vs evaluate 실측 대조표**
4. **3문항 답 + 023 결론이 이벤트 층위에서 유지되는가**
5. 근사 보정치: 앞으로 compare 결과를 얼마나 신뢰할 수 있는가
````
