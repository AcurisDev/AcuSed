# 013 — 리플레이 기반 튜닝 하네스 `acu-sed-eval` (P1)

아래 코드블록을 그대로 복사해 새 Claude Code 세션에 붙여넣는다.

````
# 작업: 리플레이 기반 튜닝 하네스 `acu-sed-eval` (Review_Improve P1)

## 오리엔테이션 (무엇을·왜)

PyToGo는 Python 실시간 SED 엔진 `acu_sed`(`Python/src/`, **수정 절대 금지 SSoT**)를
Go(`go_port/`, module `github.com/acuris/pytogo`)로 포팅하는 프로젝트다. Phase 1 CPU 기준선은
완성됐고 골든 parity가 전부 green이다.

이 슬라이스는 `docs/Review_Improve.md` §2 **P1**을 구현한다. 문제는 이것이다:

> **임계값 튜닝에 워크플로우가 없다.** 지금은 마이크로 돌려보며 손으로 YAML을 고친다(GD-067).
> 522 클래스·35 카테고리 규모에서 스케일하지 않고, 재현도 회귀 검출도 안 된다.

목표는 튜닝을 **"마이크 재실행 반복" → "녹음 클립 + 기대치 선언 + 자동 평가"**로 바꾸는 것이다.
부수적으로 이 도구는 **행동 회귀 스위트**가 된다(골든 parity는 "Python과 같은가"를 잠그지만,
"감지 품질이 나빠지지 않았는가"는 아무도 안 잠그고 있다).

**선행 조건은 해소됐다.** 직전 슬라이스(012, GD-068)가 `NewFileSourceFromWAV`에 캡처 적응을
배선해 `Python/src/sample_sound/` 12개 클립(44.1k/48k/24k 스테레오)이 전부 리플레이된다.
리샘플러도 128탭으로 고쳐져(10kHz 앨리어싱 -119.9dB) **결함 없는 스펙트럼 위에서** 튜닝할 수 있다.

## 먼저 읽을 파일

- `CLAUDE.md` — 절대 규칙, 검증 게이트, 작업 기록·커밋 규칙
- `docs/handoff.md` — 현재 상태(진입점)
- `docs/Review_Improve.md` §2 P1 · §2 P6 — 이 슬라이스의 정본(P6는 P1에 흡수)
- `docs/history/012_resample_fidelity.md` — 직전 슬라이스. 선행 조건 해소 내역
- `go_port/internal/app/pipeline.go` — **`Run(ctx, Options) Result`**. 이 도구가 재사용할 조립부
- `go_port/cmd/acu-sed-smoke/main.go` — `app.Run`의 얇은 호출자. 플래그/배선 관례의 본보기
- `go_port/internal/detect/yaml.go` — `LoadConfigFromYAML` / `ParseConfigYAML`
- `go_port/internal/detect/config.go` — `EventDetectionConfig` 구조(스윕이 패치할 대상)
- `go_port/internal/msg/messages.go` — 이벤트 스키마

## 착수 전 계약 확인 (어긋나면 멈추고 사용자에게 확인)

- **detect 코어·실시간 경로를 수정하지 않는다.** 이 도구는 **순수 오프라인 소비자**다.
- `Python/src/` 불변. 기존 골든 전부 green이 게이트.
- 기본 빌드 **CGO-free 유지**. `go test ./...`가 **모델 파일·클립 없이도** green이어야 한다.
- 임계값을 이 슬라이스에서 **튜닝하지 않는다.** 도구를 만들고 **현 상태 기준선을 기록**할 뿐이다.

## 설계 방향

새 도구 `go_port/cmd/acu-sed-eval`, 3개 모드. 판정·집계 로직은 **cmd 밖 순수 패키지**
(예: `internal/eval`)에 두어 tag·파일 없이 단위 테스트한다(기존 `classify` 분리 관례와 동일).

### 모드 1 — `evaluate`: 매니페스트 평가 (주력)

- 입력: 클립 매니페스트 YAML(`gopkg.in/yaml.v3`는 **이미 직접 의존**이다).
  ```yaml
  clips:
    - wav: Python/src/sample_sound/scream_1.wav
      expect:
        final_severity: EMERGENCY
        must_include_categories: [human_scream_shout]
        must_not_trigger: [music]
        min_class_events: 1
  ```
- 각 클립을 FileSource 리플레이(`app.Run` 재사용) → `Result`/이벤트와 기대치 대조
  → **PASS/FAIL 표 + 요약(정탐/오탐/미탐)**. exit code로 CI 게이트 가능하게.

### 모드 2 — `sweep`: 임계값 스윕

- 지정 카테고리의 `onset_threshold`/`active_threshold`(또는 `severity_weight`)를 그리드로
  바꿔가며 모드 1을 반복 → 카테고리별 최적 구간 표.
- config는 **메모리에서 패치**한다(`LoadConfigFromYAML` 후 필드 수정). **YAML 파일을 쓰지 않는다.**

### 모드 3 — `distribution`: 클래스별 점수 분포 수집 (P6 흡수)

- 클립을 돌려 **클래스별 raw/EMA 점수 히스토그램·백분위**를 덤프.
  → "이 환경에서 Speech는 p95=0.42" 같은 **근거 있는** 임계값 산출용.

## ★ 착수 전 반드시 알아야 할 함정 (조사해서 확인함 — 모르고 시작하면 갈아엎는다)

1. **`yamnet_scores` 이벤트는 상위 8개뿐이다.**
   `msg.YamnetScores.TopScores`는 [messages.go:140](../go_port/internal/msg/messages.go#L140) 주석대로
   **"매 프레임 raw score 상위 8"**이다. 모드 3을 이 이벤트 위에 만들면, **top-8에 한 번도 못 드는
   저점수 클래스의 통계가 통째로 사라진다** — 그런데 P6가 문제 삼는 대상이 정확히 그 클래스들
   ("0.3을 못 넘는 클래스 존재")다. 전체 class_scores는 **`sed_score` 메시지**에만 있다.
   → 모드 3은 sed_score 전체 맵을 봐야 한다. `app.Options`에 **선택적 관측 훅**을 추가하거나
   (GD-066 `OnEvent`, GD-067 `OnAsrStatus`의 선례를 따르되 **nil이면 오늘과 동작 동일**),
   SED 루프를 직접 구동하는 별도 경로를 쓴다. 어느 쪽이든 **파이프라인 계약·parity 불변**이 조건.

2. **dummy 백엔드로는 튜닝이 무의미하다 — 그러나 기본 빌드는 CGO-free여야 한다.**
   실제 점수가 나오려면 `-tags onnx` + CGO + ORT + 모델 파일이 필요하다(`app.NewModel` 팩토리가
   이미 tag로 격리돼 있다). 따라서: 도구는 tag 없이 **빌드·테스트되어야** 하고, 모델/클립이 없으면
   **명확한 메시지와 함께 skip**해야 한다(CI에서 red가 되면 안 된다). 판정 로직 단위 테스트는
   합성 이벤트로 tag·파일 없이 돌린다.

3. **unbounded로 돌리면 끝나지 않는다.**
   `app.Run`은 `MaxWindows<=0`이면 시그널/치명 이벤트로만 종료한다([pipeline.go:86](../go_port/internal/app/pipeline.go#L86)).
   FileSource는 EOF에서 전달을 멈추지만 **sed 스테이지는 계속 다음 윈도우를 기다린다.**
   → 클립 길이에서 윈도우 수를 계산해 `MaxWindows`를 넘겨라(`FileSource.DurationSeconds()` 존재).
   여유분을 얼마나 둘지, 짧은 클립(1.5s)에서 몇 윈도우가 나오는지 실제로 확인할 것.

4. **RingBuffer가 클립보다 작으면 조용히 오염된다.**
   FileSource는 **realtime 페이싱이 없어 즉시 전량 전달**한다([source.go:54-56](../go_port/internal/audio/source.go#L54-L56)
   주석: "링이 overwrite되어 SED가 뒤처져 resync·윈도우 스킵이 생긴다 — 파일 리플레이는 ring>=길이 권장").
   → `ring-buffer-seconds`를 **클립 길이 이상**으로 자동 설정해라. 이걸 놓치면 평가 결과가
   클립 길이에 따라 달라지는데 **에러 없이 조용히** 그렇게 된다(가장 위험한 종류의 버그다).

5. **결과가 결정적인지 직접 확인해라.**
   `app.Run`은 goroutine + 폴링 + drop 정책 위에서 돈다. 같은 클립을 2회 돌려 동일 결과가 나오는지
   테스트로 잠가라. 흔들린다면 큐/링을 넉넉히 잡아 drop을 없애고, **그래도 흔들리면 그 사실을 기록**해라
   (기대치를 정확값이 아니라 범위로 선언해야 할 수도 있다).

6. **시드 클립은 리포에 없다.** `Python/src/sample_sound/`는 gitignore 자산이다.
   → **매니페스트만 커밋**하고 클립은 참조. 클립 부재 시 skip.
   실제 인벤토리: `Explosion_1~3.wav`(3) · `glass_1~4.wav`(4) · `scream_1~5.wav`(5) = **12개**.

## ★ 방법론: 기대치를 먼저 쓰지 말고, 먼저 재고 나서 써라

Review 문서는 "scream→EMERGENCY, glass→WARNING↑"라고 **예상**을 적어놨다. 이건 검증된 값이 아니다.
추측으로 기대치를 박아넣고 FAIL이 나오면 **엔진이 틀린 건지 기대치가 틀린 건지 구분할 수 없다.**

순서를 이렇게 잡아라:

1. 12개 클립을 현 운영 YAML(`go_port/configs/event_detection.yaml`)로 돌려 **실측 결과를 기록**한다
   (final_severity, 점화된 카테고리, class_event 수, aggregate 점수 궤적).
2. 그 실측을 **기준선(baseline) 매니페스트**로 커밋한다 — "지금 이렇게 동작한다"의 회귀 고정.
3. 실측이 **도메인 기대와 어긋나는 항목**은 FAIL로 만들지 말고 매니페스트에 `# TODO(tuning):`
   주석으로 남기고 **history에 표로 보고**한다. 튜닝은 다음 슬라이스의 일이다.

이렇게 해야 "회귀 검출"과 "품질 개선"이 섞이지 않는다.

**추가 관측(P5 판단 근거)**: Review §P5는 "비명 1건 → scream+crying+children 동시 ACTIVE = 8.4 →
EMERGENCY 관통"을 우려하지만 **실측 전엔 착수 금지**로 못박혀 있다. 이번에 scream 클립 5개의
**aggregate 점수 궤적과 동시 점화 카테고리 목록**을 덤프해 history에 남겨라. 그게 016 착수 여부의
판단 근거다(과설계 금지 — 과하지 않으면 016은 만들지 않는다).

## 검증 게이트

```
cd go_port
go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...
```

- 기존 골든 **전부 green**(코어 불변의 증명).
- 신규 단위 테스트: 매니페스트 파싱 · 판정 로직 · 결정성 — **tag·모델·클립 없이** 통과.
- 선택: `CGO_ENABLED=1 go build -tags onnx ./...`.
- **실증(핵심)**: `-tags onnx`로 12개 클립 실제 평가를 돌리고 결과 표를 history에 남긴다.
  이게 "도구가 실제로 동작한다"의 증명이다.

## 기록 (3종 필수)

1. `docs/history/013_eval_harness.md` 신규 — 자기완결형:
   한 일 / 변경 파일 / 검증 / **12클립 실측 기준선 표** / **scream aggregate 궤적(P5 판단 근거)** /
   결정(GD 링크) / 알려진 한계 / 다음 할 일. `ls docs/history/`로 번호 확인(012 다음 = 013).
2. `docs/impl_history.md` — 인덱스/현황표 한 줄 + 링크만
3. `docs/handoff.md` "현재 상태" 갱신 — 하네스 추가, "다음 할 일"에서 P1 항목을 014로 교체
4. 새 GD를 `docs/decisions.md`에 추가(GD-068 다음): 하네스 위치·매니페스트 스키마·
   **기준선을 "실측 후 고정"으로 정의한 이유**·모드 3이 sed_score를 보는 이유(top-8 함정).
   그리고 **P5 실측 결과에 따른 016 착수 여부 판단**을 기록.

## 커밋 (슬라이스)

- 슬라이스 1: `internal/eval` 순수 판정 로직 + 단위 테스트
- 슬라이스 2: `cmd/acu-sed-eval` 배선(3개 모드) + (필요시) `app.Options` 관측 훅
- 슬라이스 3: 기준선 매니페스트 + 문서(history/impl_history/handoff/decisions)

무관한 미추적 파일은 스테이징하지 않는다(`.claude/settings.json` 등). 커밋 후 해시 보고.

## 범위 밖 (하지 말 것)

- **임계값 실제 튜닝** — 도구와 기준선까지만. 튜닝은 이 하네스를 근거로 별도 슬라이스에서.
- detect 코어 FSM/집계 수정, 실시간 경로 변경
- P2+P3(speech/asr YAML 외부화, 014) · P4(class_defaults, 015) · P5(aggregate_groups, 016)
- `asr.StageParams.TriggerActive` 재트리거 결함(GD-051) — 별도 소슬라이스
````
