# 017 — 실기 발화 onset 미탐 진단 (측정 결과: 임계값 변경 없음)

> 실행: 2026-07-22. 프롬프트: [docs/prompts/017_speech_onset_calibration.md](../prompts/017_speech_onset_calibration.md).
> 결정: [GD-073](../decisions.md#gd-073--실기-발화-onset-미탐-진단측정-결과-임계값-변경-없음).
> **임계값을 하나도 바꾸지 않았다** — 규율대로 측정이 먼저였고, 측정이 세 가설을 전부 반증했다.
> **후속(②)**: 라이브 캡처까지 재고 원인을 규명했다 — 미탐이 아니라 **이벤트 입자 크기**(latch)였다. 부수로 [GD-074](../decisions.md)(캡처 덤프·ORT abort)·[GD-075](../decisions.md)(ASR 재진입 전진 가드) 두 결함을 고쳤다.

## 한 일

사용자 보고("실제 발화인데 detect human_speech가 ONSET조차 못 하는 미탐이 꽤 난다")를 실측으로 가렸다. 사용자는 YAMNet 성능을 의심했고, 프롬프트는 두 대안 가설을 세웠다. **셋 다 반증됐다.**

## ① 착수 즉시 막혔다 — 실기 녹음을 아예 읽지 못함

사용자가 넣은 클립 10개가 전부 이렇게 거부됐다:

```
audio: unsupported WAV format=65534 bits=32 (want PCM16 or float32)
```

`65534 = WAVE_FORMAT_EXTENSIBLE`. 실제 포맷은 fmt 청크 확장부의 **SubFormat GUID** 첫 2바이트에 있다. 파일을 뜯어보니:

```
wFormatTag=65534  ch=2  sr=48000  bits=32
cbSize=22  validBits=32  SubFormat=1  guid=0100000000001000800000aa00389b71
```

**SubFormat=1(PCM) + 32bit = int32 정수 PCM**이었다(IEEE float가 아니다).

**놓치기 쉬운 함정**: `bitsPerSample`만 보고 "32bit니까 float32"로 처리하면 int32를 **조용히 오독**한다 — 에러는 안 나고 값만 쓰레기가 된다. SubFormat을 읽어 환원하고 int32 디코딩을 별도 케이스로 넣었으며, 오독하면 값이 범위를 벗어나는 것으로 검출하는 테스트를 함께 고정했다.

macOS/Windows 녹음 도구가 흔히 쓰는 형식이라 앞으로도 반복될 갭이었다.

## ② 측정 — 세 가설 전부 반증

4 missed / 3 control / 3 ambient, 각 6초 48kHz 스테레오.

| 클립군 | Speech raw p50 | p90 | max | >0.3 비율 | rms_dbfs p50 (p05) |
|---|---|---|---|---|---|
| **missed** | **0.9952** | 0.9998 | 1.0000 | 81.8% | **-38.4** (-56.7) |
| control | 0.9774 | 0.9997 | 0.9999 | 60.6% | -36.6 (-59.2) |
| ambient | 0.0120 | 0.2161 | 0.8656 | 9.1% | -46.7 (-50.4) |

| 가설 | 판정 | 근거 |
|---|---|---|
| (a) 임계값 과상향 | **반증** | onset 0.60인데 missed Speech가 **p50 0.9952** — 여유 0.39 이상 |
| (b) 레벨 게이트 | **반증** | `min_rms_db_for_onset` -55인데 missed rms **p50 -38.4dB** |
| (c) 모델 한계 | **반증** | YAMNet이 거의 **1.0**을 낸다. 모델은 이 발화를 아주 잘 잡는다 |

### ★ 미탐 자체가 재현되지 않았다

`evaluate` 결과 missed 4종이 **전부 정상 점화**한다:

| 클립 | final | class_events | 점화 카테고리 |
|---|---|---|---|
| missed_01~04 | ATTENTION | 2 | human_speech |
| control_01~03 | ATTENTION | 2 | human_speech |
| ambient_01, 03 | NORMAL | 0 | — |
| ambient_02 | ATTENTION | 6 | acoustic_environment, door_indoor |

missed와 control이 **구분되지 않는다**. `>0.3 비율`은 오히려 missed가 더 높다(81.8% vs 60.6%).

## ③ 임계값을 낮추면 역효과 — 실측

혹시 여유가 얇은가 싶어 하향 영향을 쟀다:

| onset | ambient 오탐 |
|---|---|
| **0.60(현행)** | 없음 |
| 0.45 | **ambient_03이 human_speech 점화** |
| 0.35 | **ambient_03이 human_speech 점화** |

사용자 환경의 배경음은 Speech raw **p95 0.63 / max 0.87**로 0.60 바로 아래까지 올라온다. → **GD-067의 0.60은 이 환경에서 정당하다.** Supersede하지 않았다.

## 변경 파일

| 파일 | 내용 |
|---|---|
| `go_port/internal/audio/source.go` | `WAVE_FORMAT_EXTENSIBLE` SubFormat 환원 + **int32 PCM** 디코딩 |
| `go_port/internal/audio/source_test.go` | **신규** 테스트 3종(정상 파싱·float 오독 방지·SubFormat 없을 때 에러) |
| `go_port/internal/eval/distribution.go` | `LevelCollector` — rms_dbfs 백분위(모델 데코레이터에서 관측) |
| `go_port/cmd/acu-sed-eval/main.go` | distribution 출력에 레벨 요약 + level_gate 대조값 |
| `docs/decisions.md` | GD-073 |

**임계값·설정은 하나도 바꾸지 않았다.**

## 검증

```
cd go_port && go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...
```

**전부 green** + 태그 빌드 OK. 기준선 **불변**: seed 12/12, speech 6/6.

## 알려진 한계

- **미탐의 원인을 아직 모른다.** 이번 측정이 밝힌 것은 "파일/detect 경로에는 결함이 없다"까지다.
- **이번 녹음이 미탐 조건을 담지 못했을 가능성**이 크다 — 녹음 도구(QuickTime 등)가 AGC를 걸었다면 실제 마이크 입력보다 훨씬 또렷해진다. missed와 control이 구분되지 않는 것이 그 방증이다.
- **레벨 p05가 -56.7dB**로 게이트(-55) 아래인 윈도우가 일부 있다. 발화 사이 무음 구간으로 보이지만, 발화 시작이 그 구간에 걸리면 ONSET이 차단될 수 있다 — 라이브에서 전체 레벨이 더 낮으면 현실적 위험이 된다.
- `ambient_02`가 `acoustic_environment`·`door_indoor`를 6이벤트 점화한다(human_speech는 아님). 이번 주제 밖이지만 오탐 후보로 기록해 둔다.

---

# ② 라이브 경로 진단 (2026-07-22 후속, 같은 슬라이스)

파일 경로가 깨끗해 남은 가설은 라이브 캡처였다. 이를 재려면 "엔진이 실제로 받은 소리"가 필요해 **`--capture-dump`**(GD-074)를 만들고, 사용자가 33.7초를 실기 녹음했다.

## 결론: 라이브 캡처도 정상 — 미탐이 아니라 **이벤트 입자 크기** 문제였다

### 1. YAMNet은 완벽하다

69개 윈도우 중 말하는 구간은 전부 Speech ≈ 0.99, 침묵은 Silence 0.9+로 정확히 갈린다. onset 0.60 대비 여유 0.39 이상.

### 2. 캡처 경로도 정상이다

덤프를 파일 경로로 되돌려 재보니:

| 소스 | Speech raw p50 | rms_dbfs p50 |
|---|---|---|
| **라이브 캡처(엔진이 받은 것)** | **0.9794** | **-40.9** |
| QuickTime 녹음(missed) | 0.9952 | -38.4 |
| QuickTime 녹음(control) | 0.9774 | -36.6 |

차이가 없다 — 게인·AGC 차이 가설도 반증됐다.

### 3. 진짜 원인: 33초 동안 Speech 이벤트가 2개뿐

```
 0.96  0.994  ← ONSET      (첫 윈도우에서 바로 잡았다)
 1.44  0.998  ← ACTIVE
 ...            이후 32초간 전이 없음
 3.84  0.013  Silence(0.75)   ← 말 끊김
 4.32  0.977                  ← 다시 말함 … 이벤트 없음
22.56~25.44   Silence(0.93~)  ← 3.4초 침묵
25.92  0.995                  ← 다시 말함 … 이벤트 없음
```

침묵 구간이 **11번** 있는데 그때마다 다시 말해도 새 이벤트가 없다. detect FSM이 계속 ACTIVE에 머물러 상태가 안 바뀌기 때문이다(class_event는 **전이에만** 발행).

| 층 | 새 이벤트/세그먼트에 필요한 침묵 | 사용자의 실제 쉼 |
|---|---|---|
| detect `human_speech` | `recent_latch_steps: 10` → **약 4.8초** | 1.5~3.4초 |
| Speech FSM(컷팅) | EMA 감쇠 ~2초 + `hangover 6`(2.88초) → **약 4.9초** | 1.5~3.4초 |

**말 사이 쉼이 5초보다 짧으면 시스템은 "계속 말하는 중"으로 본다.** 실제로 이 33초 녹음은 speech FSM 기준으로도 하나의 세션이라 세그먼트가 0개였다.

설계 의도이긴 하다(latch = 조기 IDLE 복귀 방지, Review §1.2). severity도 ATTENTION으로 정확히 유지됐다. 다만 "발화마다 인식"을 기대하면 현 설정은 그걸 주지 않는다.

## ★ ASR로 재확인 — 016 수정이 실기에서 검증됐고, 새 결함이 드러났다

이 녹음은 **016(GD-072)이 겨냥한 조건**(ACTIVE 지속)이라 ASR을 켜고 돌렸다.

**016 수정 검증 ✅**: 재트리거가 **1건 → 17건**. 그중 실제 인식 `seg=[24.61,27.11] → '출혈이야'(0.482)` — 25.92초부터의 발화로, 예전이라면 인식조차 안 됐을 구간이다.

**새 결함 ⚠️**: 17건 중 **16건이 동일 구간 `[32.21,33.71]` 중복**. 재진입이 링 전진량을 보지 않아 같은 오디오를 반복 인식한다 → **[GD-075](../decisions.md) 전진 가드**로 수정, 같은 녹음에서 **17건 → 2건**(실제 발화만 남음).

## 추가 변경 파일 (②)

| 파일 | 내용 |
|---|---|
| `go_port/internal/audio/dump.go` · `dump_test.go` | **신규** 스트리밍 WAV writer + `NewDumpSource`(**ErrSource 보존**) |
| `go_port/cmd/acu-sed/main.go` | `--capture-dump` + 모델 Close + `ShutdownBackend`(ORT abort 수정) |
| `go_port/internal/app/backend_onnx.go` · `backend_noonnx.go` | `ShutdownBackend` tag 격리 |
| `go_port/internal/sed/onnx/model_onnx.go` | `DestroyEnv` |
| `go_port/internal/asr/machine.go` · `stage.go` | 재진입 전진 가드 |
| `go_port/internal/asr/stage_test.go` · `internal/app/asr_test.go` | 가드 테스트 2종 + `pacedSource` |

## 남은 판단 (사용자)

발화마다 이벤트를 원하면 `recent_latch_steps`(10→4~5)·`decay_hold_steps` 하향이 후보다. 다만 이벤트가 잦아지고 말 끊김마다 severity가 출렁일 수 있어, **ASR 재진입으로 충분한지 먼저 보는 것**이 현재 방향이다(이번에 그 경로가 작동함을 확인했다).


---

## (이하 ① 시점의 다음 할 일 — ②에서 실행됨)

## 다음 할 일 — 라이브 경로 진단 (사용자 확인 필요)

파일 경로가 깨끗하므로 다음 진단은 **라이브 캡처 경로**여야 한다. 코드 변경 없이 가능하다:

```bash
ORT_DYLIB_PATH=<lib> ./bin/acu-sed-ol --source live --backend onnx \
  --model Python/src/models/model_fixed_b1_15360.onnx \
  --class-map Python/src/models/yamnet_class_map.csv \
  --config go_port/configs/event_detection.yaml \
  --log-events --log-verbose --out /tmp/live.jsonl
```

`--log-verbose`(GD-067)가 per-frame `yamnet_scores`를 출력하므로, **미탐이 나는 순간** Speech raw 점수를 직접 볼 수 있다. 판정:

| 관측 | 진단 |
|---|---|
| Speech raw가 0.6 미만으로 낮게 나옴 | 캡처 경로 문제(게인/디바이스/포맷) — 파일에선 1.0인데 라이브에서 낮다면 캡처가 원인 |
| Speech raw는 높은데 class_event가 없음 | level gate 또는 hold/latch — `rms_dbfs`를 함께 확인 |
| Speech raw도 높고 class_event도 남 | 미탐이 detect가 아니라 **하류**(Speech FSM 컷팅·ASR 트리거)에 있다 |

세 번째 경우라면 015·016이 다룬 층이 대상이고, 첫 번째면 캡처 설정(`--capture-rate/-channels/-dtype`, 디바이스 선택)을 먼저 맞춰야 한다.

- 후속 옵션(필요 시): 라이브 캡처를 WAV로 덤프하는 플래그 추가 — 지금은 `audio.WriteWAVMono`가 있지만 캡처 경로에 배선돼 있지 않다. 이게 있으면 "라이브에서 실제로 들어온 소리"를 파일 경로와 **직접 대조**할 수 있다(제안만, 미구현).
