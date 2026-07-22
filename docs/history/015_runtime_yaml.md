# 015 — Speech/ASR 설정 YAML 외부화 + 발화 기준선 (P2+P3)

> 실행: 2026-07-22. [Review_Improve.md](../Review_Improve.md) §2 **P2+P3** 구현.
> 결정: [GD-071](../decisions.md#gd-071--speechasr-설정-yaml-외부화--발화-기준선).
> 프롬프트: [docs/prompts/015_runtime_yaml.md](../prompts/015_runtime_yaml.md).

## 한 일

재빌드 없이 speech·asr를 튜닝할 수 있게 설정을 YAML로 빼고, 그 층을 지키는 **발화 회귀 기준선**을 만들었다. 기존 12클립 기준선(013)은 폭발·유리·비명뿐이라 **음성 경로가 회귀 스위트에 하나도 걸려 있지 않았다** — speech/ASR 설정을 옮기면서 실수로 값이 바뀌어도 아무 테스트도 깨지지 않는 상태였다.

**임계값은 튜닝하지 않았다**(범위 밖). 설정 이동 + 기준선까지다.

## ★ 착수 전 드러난 것: 프롬프트의 소재 전제가 실제와 달랐다

프롬프트는 `Python/src/temp_record/NNNN_processed.wav`를 "실측 녹음 334개"로 기술했지만, 실제로는 **ASR 디버그 출력 디렉터리**다(`acu_sed/threads/asr_thread.py:67`의 `_wav_dir = Path("temp_record")`). 167쌍 중 **166개가 정확히 2.5초** = `AsrConfig.max_audio_seconds` 상한이고, **이전 실행의 트리거 경계에서 잘려나온 조각**이다.

그대로 쓰면 기준선이 공허해진다(실측):

| 입력 | segment_cmd | asr_result |
|---|---|---|
| 원본 2.5s 그대로 | **0** | **0** |
| 2.5s 무음 갭으로 이어붙임(11s) | **0** | 0 |
| 4.5s 갭(15s) | 1 ✅ | 0 |
| 원본 + `--timeout 8s` | 0 | 1 ✅ |

원인이 각각 다르다:
- **segment_cmd**: `SilenceHangoverSteps=6` × hop 0.48s = **2.88초**의 뒤꼬리 무음이 있어야 세그먼트가 닫힌다. 2.5초 조각엔 그만한 뒤꼬리가 없다.
- **asr_result**: ASR의 `collect_timeout`/`cooldown`은 **wall clock**(`time.Since`, Python `time.monotonic()` parity)인데 하네스는 `PlanWindows`로 마지막 윈도우에서 즉시 종료하므로 실시간 여유가 0이다.

→ 사용자 승인 후 **층 1(detect 이벤트) + 층 2(speech FSM 세그먼트)**로 범위를 정하고, 클립을 **합성**하기로 했다. ASR은 재현성이 없어 기준선에서 제외.

## (A) 발화 클립 — `tools/eval/gen_speech_clips.py`

무음 갭을 넣어 시작·끝 경계가 생기는 클립을 결정적으로 합성한다(소재 파일명·갭·순서 고정, 랜덤 없음). 실측으로 **두 번 교정**했다:

1. **갭 5.0s는 부족했다**(segment_cmd=0). 닫힘까지 필요한 무음을 분해하면 SED 윈도우 지연 ~1.0s + speech FSM EMA가 exit 0.20까지 감쇠 ~1.5s + hangover 2.88s = **~5.4s**. → **7.0s**로 잡았다.
2. **무음↔발화 직접 접합은 계단 불연속 = 광대역 클릭**이라, YAMNet이 `Hammer`/`Knock`/`Thunk`/`Chop`으로 잡았다. → 20ms 코사인 페이드로 제거(발화 내용은 안 건드릴 만큼 짧다).

**소재 선별도 필요했다**: temp_record는 ASR을 트리거한 *모든* 구간의 덤프라 발화가 아닌 것이 섞여 있다. 개별 검사 결과 `0003`은 `loud_unknown`(→`Fireworks` 오분류)을, `0008`은 아무 이벤트도 내지 않았다. human_speech만 깨끗이 점화하는 소재만 쓴다.

## ★ 실측 발견: detect는 잡는데 컷팅이 안 되는 케이스가 실재한다

소재 10개를 **개별 검사**한 결과:

| 소재 | detect class_event | speech FSM segment_cmd |
|---|---|---|
| 0001·0004·0005·0006·0007·0009·0010·0011·0012 | 4 | **1** |
| **0002** | **4** | **0** ← |

동일한 클립 구조·패딩인데 **0002만 세그먼트를 못 만든다**. 원인은 두 층이 보는 신호가 다르기 때문이다:

- detect: `signal = max(smoothed, peakHold)` vs onset **0.60** → peak-hold 덕에 트랜지언트에 즉시 반응
- speech FSM: **EMA만** vs enter **0.35**, 그리고 `candidate_hold_steps=2` 충족 필요

0002는 EMA가 0.35를 넘은 뒤 **2스텝을 채우기 전에** exit 0.20 아래로 떨어져 `CANDIDATE→IDLE`로 되돌아간다(ACTIVE 미도달 → 세그먼트 없음). detect는 정상 점화한다.

**이것이 P2가 말한 비대칭의 실체다.** Review는 "같은 evidence를 다른 값으로"라고 적었지만 정확히는 **다른 신호를 다른 값과** 비교한다 — 그래서 0.35가 0.60보다 관대해 보여도 실제로는 **컷팅이 이벤트보다 늦게 시작하고, 약한 발화는 아예 놓친다**(10건 중 1건).

기준선 클립 `speech_weak_cut`에 **segment_cmds=0으로 고정**해, 임계값을 고치면 이 테스트가 깨지도록 남겼다. **값은 조정하지 않았다** — 튜닝은 별도 슬라이스이고, 이제 하네스가 그 검증을 해준다.

## (B) 로더 — 공용 패키지는 구조적으로 불가능했다

프롬프트가 제안한 공용 `internal/config/runtime_yaml.go`는 **import 순환이라 불가능**하다: `go list -deps`로 확인한 결과 **`speech`와 `asr`가 이미 `internal/config`를 import**하고 있다. → 로더를 **소비자 패키지**에 뒀다(`speech.LoadFromYAML`, `asr.LoadFromYAML`). `internal/detect/yaml.go`(parity 경로)는 손대지 않고 같은 파일의 **다른 섹션만** 읽는다.

**부분 지정 zero-value**: 포인터가 아니라 **키 존재 검사**로 한다(`detect/yaml.go`의 `getFloat(m,key,def)` 관용구와 동일) — "0을 명시"와 "미지정"이 구분된다. 조용히 망가지는 값은 **로드 시점에 거른다**: `enter<=exit`(히스테리시스 붕괴 → 채터링), `trim_frame_length=0`(나눗셈 위험 + 트리밍 무효화), `min_segment>max_audio`(전 구간 스킵). 전부 실행 전엔 안 드러나는 종류다.

## 변경 파일

| 파일 | 내용 |
|---|---|
| `tools/eval/gen_speech_clips.py` | **신규** 합성 발화 클립 생성기(결정적, 원본 읽기 전용) |
| `go_port/internal/speech/yaml.go` | **신규** `speech_fsm:` 로더 + `Config.Validate` |
| `go_port/internal/asr/yaml.go` | **신규** `asr:` 로더(+`preprocess:`) + 검증 |
| `go_port/internal/speech/yaml_test.go` · `asr/yaml_test.go` | **신규** 동등성·부분지정·zero-value·검증 테스트 |
| `go_port/internal/eval/manifest.go` | `Expect.Min/MaxSegmentCmds`, `Clip.EnableSpeechFsm` |
| `go_port/internal/eval/observe.go` | `Observed.SegmentCmds`, `Finish(windows, segmentCmds)`, Judge 확장 |
| `go_port/internal/eval/eval_test.go` | 세그먼트 판정·opt-in 파싱 테스트 |
| `go_port/cmd/{acu-sed,acu-sed-smoke,acu-sed-eval}/main.go` | `--config` 하나로 detect+speech+asr 로드 |
| `go_port/configs/event_detection.yaml` | Go 확장 섹션 + **P2 관계 문서화** |
| `go_port/testdata/eval/speech_clips.yaml` | **신규** 발화 기준선 5클립 |
| `.gitignore` | 합성 클립 디렉터리(소재가 미추적이라 파생물도 미커밋) |
| `docs/decisions.md` | GD-071 |

## 검증

```
cd go_port && go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...
```

**전부 green** + 태그 3종(`onnx`/`live`/`zmq`) 빌드 OK.

### 동작 불변 증명 (이 슬라이스의 주 게이트)

1. **동등성 단위 테스트**: `ParseFromYAML(섹션 없음) == DefaultConfig()` DeepEqual(speech·asr 양쪽). 부분 지정 시 **지정하지 않은 필드가 변하지 않음**도 고정.
2. **기존 12클립 기준선 전후 동일**: PASS 12 · FAIL 0 · SKIP 0, `max_agg`가 **소수점까지 동일**(4.488 / 4.337 / … / 5.556). 설정을 옮겼을 뿐 동작이 변하지 않았다는 실증.
3. **운영 YAML 실측**: `speech.LoadFromYAML(configs/event_detection.yaml) == speech.DefaultConfig()`, asr도 Config·PreprocessConfig 둘 다 동일.

### 발화 기준선 (실측 후 고정, GD-069 규율)

| 클립 | segs | detect events | 의미 |
|---|---|---|---|
| speech_single | 1 | 4 | 발화 1회 → 세그먼트 1개(정상 경로) |
| speech_double | 2 | 8 | 긴 갭 → 각각 닫힘 |
| speech_merged | 1 | 4 | 짧은 갭(1.5s) → hangover 미만이라 병합 |
| **speech_weak_cut** | **0** | **4** | **detect는 잡는데 FSM은 못 자름(P2 비대칭)** |
| silence_only | 0 | 0 | 무반응 — **오탐 감시**(013이 한계로 적은 "무음 클립 없음" 해소) |

기준선 재실행 **PASS 5 · FAIL 0 · exit 0**.

## 결정

**[GD-071](../decisions.md#gd-071--speechasr-설정-yaml-외부화--발화-기준선)** — 스키마·로더 배치(순환 회피)·하위호환 증명·zero-value 정책·**P2 재정의**·**detect↔FSM 미탐 실측**·기준선 자산 정책.

## 알려진 한계

- **`speech_weak_cut`은 결함을 고정한 것이지 고친 게 아니다.** 10건 중 1건 미탐이 실제로 허용 가능한지는 도메인 판단이고, 값 조정은 튜닝 슬라이스 몫이다. 후보: `candidate_hold_steps` 2→1, `enter_threshold` 하향, 또는 speech FSM에도 peak-hold 도입(가장 근본적이나 계약 변경).
- **합성 클립은 자연 발화 흐름이 아니다.** 무음↔발화 전환이 인위적이고, 갭 길이가 고정이다. 실제 대화(겹침·간투사·배경음)에서는 다르게 동작할 수 있다.
- **클립이 미커밋**이라 CI에서는 SKIP된다. 소재(`temp_record`)가 개인 녹음이라 파생물도 커밋하지 않았다 — 커밋 여부는 사용자 판단.
- **소재 선별이 수동**이다(0003·0008 제외). 소재를 바꾸면 재검사가 필요하고, 그 절차는 생성기 주석에만 있다.
- **ASR은 기준선 밖**(wall clock 의존). ASR 설정을 YAML로 뺐지만 그 층의 회귀는 여전히 잡히지 않는다.
- **013의 오기 발견**: "클립이 gitignore 자산이라 CI에서 전부 SKIP된다"는 사실과 다르다 — `Python/src/sample_sound/` 12개는 **초기 커밋부터 추적되고 있다**(14MB). 즉 시드 기준선은 CI에서 실제로 돌 수 있다.

## 다음 할 일

- **[016] P4 class_defaults** — 단, Review_Improve의 전제 재검토가 선행이다: 전역 `defaults:` 메커니즘이 **이미 존재하고 운영 YAML이 쓰고 있다**(`yaml.go`의 `categoryFromDictWithDefaults`). 없는 건 **카테고리 단위** defaults뿐이라, 실제 중복량을 먼저 재고 미미하면 착수하지 않는다.
- **튜닝 슬라이스(우선순위 상승)** — `speech_weak_cut` 미탐 해소, `loud_unknown` weight 2.3 재평가(014), 폭발/유리 오분류. 이제 하네스 + 두 기준선 위에서 근거 있게 할 수 있다.
- **일상음/배경음 클립 추가** — `silence_only`로 무음은 덮었지만 TV·음악·주방 소음 같은 **일상 오탐원**은 여전히 없다.
- 무관하지만 미해결: `asr.StageParams.TriggerActive` nil로 연속 발화 재트리거 안 됨(GD-051).
