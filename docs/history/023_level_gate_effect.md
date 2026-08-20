# 023 — 레벨 게이트로 헤드 침묵-오탐 차단 (compare에서 측정)

> 실행: 2026-08-20. [GD-080](../decisions.md#gd-080--compare-레벨-게이트-관측). 022([history/022](022_compare_observability.md))가 밝힌 "헤드 오탐의 원인은 침묵"을 detect 레벨 게이트가 막는지 실측.

## 한 일

022 타임라인이 **헤드 오탐의 실제 원인은 침묵 프레임**(YAMNet Silence 1.000)임을 밝혔다. 우리 detect에는 **이미 레벨 게이트**(`min_rms_db_for_onset` -55dB)가 있으므로, 결합 방식 변경(weighted)이나 v3 재학습보다 **훨씬 저렴하게** 이 오탐을 막을 수 있을 것이라는 가설을 세우고, `compare`에 레벨 게이트 관측을 추가해 **실측으로 확인**했다.

**detect 값·산식 불변** — compare에서 프레임 근사로 측정만.

## 변경 파일

| 파일 | 내용 |
|---|---|
| `go_port/internal/eval/compare.go` | `FrameObs.RmsDbfs`·`LevelGate.Passes`·`EvaluateGated` |
| `go_port/internal/eval/compare_report.go` | `FormatGateComparison`(off/on)·`FormatGateSweep`·타임라인 rms 열+⊘GATED |
| `go_port/internal/eval/frame_recorder.go` | `audio.ComputeLevels`로 RmsDbfs 채움(SED 루프와 동일) |
| `go_port/internal/eval/compare_gate_test.go` | **신규** 단위 5종 |
| `go_port/cmd/acu-sed-eval/compare_onnx.go` | `--level-gate`·`--gate-sweep` 플래그(기본 off) |
| `docs/decisions.md` | GD-080 |

## 검증

```
cd go_port && go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...   # green
CGO_ENABLED=1 go build -tags onnx ./...   # green
```

- **기존 compare/timeline 단위 테스트 전부 green**(산식 불변 — `Evaluate`는 게이트 미적용 래퍼).
- 신규 5종: 경계값(-55 정확)·침묵FA 차단·큰소리 비명 보존·게이트 과상향 시 recall 손실·GATED 표시.

## ★ 실측 (멀티라벨 헤드, seed 4 positive + sample_4 네거)

### 게이트 off vs on(-55dB)

| 방식 | off recall/fa | **on(-55) recall/fa** |
|---|---|---|
| **augment** | 93.2% / 26.9% | **88.6% / 4.5%** |
| replace | 93.2% / 26.9% | 88.6% / 4.5% |
| gate(min) | 20.5% / 0% | 20.5% / 0% |
| weighted | 72.7% / 0% | 72.7% / 0% |

### 게이트 dB 스윕 (augment)

| gate_db | recall | fa |
|---|---|---|
| off | 93.2% | 26.9% |
| -70 | 90.9% | **4.5%** |
| -55 | 88.6% | 4.5% |
| -40 | 88.6% | 4.5% |

fa가 -70dB에서 이미 4.5%로 떨어져 -40dB까지 **평탄** → 제거된 오탐(22.4pt)은 **전부 -70dB 이하 깊은 침묵**이다.

### sample_4 게이트 타임라인 (핵심)

```
  ts   rms_db  yamnet  head   flag              yamnet top
 0.00  -84.1   0.000   0.648  ⊘GATED(was FA)    Silence 1.000
 1.92  -84.1   0.000   0.682  ⊘GATED(was FA)    Silence 1.000
 6.72  -72.9   0.000   0.688  ⊘GATED(was FA)    Silence 1.000
10.56  -13.6   0.000   0.704  ⚠FA(augment)      Sigh 0.508 / Groan 0.359  ← 유일 잔존, 큰 소리
```

**침묵 FA(rms -72~-84dB)는 전부 GATED. 유일하게 남는 FA는 ts 10.56의 큰 소리(rms -13.6dB) 한숨/신음.**

## 4문항 답

1. **게이트가 침묵 오탐을 몇 % 차단?** → **사실상 100%.** augment fa 26.9%→4.5%, 제거된 22.4pt 전부 YAMNet=Silence(-72~-84dB). 가설 확정.
2. **진짜 비명을 깎는가?** → **소폭.** recall 93.2%→88.6%(~2프레임). 비명 클립의 **조용한 부분**(<-55dB)만 걸리고 비명 피크는 통과(큰 소리라). 허용 범위.
3. **게이트 후 남는 오탐의 정체?** → **큰 소리 한숨/신음**(rms -13.6dB, YAMNet Sigh 0.508/Groan). 침묵이 아니라 **진짜 음향 혼동** — 게이트로는 못 막는다(큰 소리라). 헤드가 구분해야(v3 pain/gasp).
4. **★021의 "weighted 필요" 결론이 바뀌는가? → 그렇다.** 게이트가 침묵 FA(오탐의 대부분)를 **더 싸게** 없애므로:
   - **augment + 게이트(-55): recall 88.6% / fa 4.5%**
   - weighted(게이트 없이): recall 72.7% / fa 0%
   → **augment+게이트가 recall이 훨씬 높다**(88.6 vs 72.7). 남는 4.5%는 한숨/신음이라 결합 방식으로도 완전히는 못 지운다(weighted는 veto하나 recall 대폭 손실). **결론: 침묵 오탐은 결합 방식이 아니라 이미 있는 레벨 게이트로 해결이 맞다.**

## 결정 / 근거

**[GD-080](../decisions.md#gd-080--compare-레벨-게이트-관측)** — compare 레벨 게이트 관측(프레임 근사·기본 off·측정 전용).

**우선순위 재조정**:
- 021의 "오탐 완화엔 weighted 결합" → **"침묵 오탐은 레벨 게이트(이미 구현·무료)로, augment 유지"** 로 바뀐다. 결합 방식은 augment가 더 단순하고 recall이 높다.
- 022의 "v3 하드 네거 최우선=침묵" → **"침묵은 런타임 게이트가 해결하므로 v3 우선순위 내려감"**. v3는 **큰 소리 한숨/신음**(게이트로 못 막는 잔존 오탐)에 집중.

## 알려진 한계

- **프레임 근사**: `LevelGate`는 detect ONSET 게이트의 프레임 단위 근사다(detect는 ONSET만 막고 ACTIVE는 유지). **정확한 확인은 evaluate(013 하네스)** — detect FSM 전체를 태워서 봐야 한다. 이 슬라이스는 "게이트가 침묵 프레임을 막는다"는 방향 확정까지.
- **데이터 얇음**: sample_4 단일 네거. recall 손실(4.6pt)이 다른 비명 클립·마이크에서 더 클 수 있다(조용한 비명).
- **잔존 한숨/신음 오탐**은 별도 문제(게이트 무관).

## 다음 할 일

- **evaluate(013)로 정확 확인**: event_detection.yaml에 헤드 연결한 채(019 방식) `min_rms_db_for_onset`가 실제로 침묵 오탐 이벤트를 막는지 detect FSM 전체로 검증. 게이트는 **이미 -55dB로 켜져 있으므로** 별도 config 변경 없이 확인 가능.
- **네거티브 확충** → 침묵 게이팅·recall 손실을 여러 클립으로 재확인.
- **v3 재학습**(코워커): **큰 소리 한숨/신음**을 하드 네거로(침묵은 게이트가 해결). RUNTIME_FINDINGS 갱신.
- **[020] 연속오디오 FA/hour** — 배포 관문(변함없음).
