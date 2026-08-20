# 023 — 레벨 게이트로 헤드 침묵-오탐 차단 (compare에서 측정)

아래 코드블록 하나를 VS Code Claude Code에 그대로 붙여넣으면 된다. (콜드 스타트 전제 자기완결형)

> **동기 (2026-08-20)**: 022 타임라인이 **헤드 오탐의 진짜 원인은 "격앙된 말소리"가 아니라 "침묵"**임을 밝혔다
> (sample_4의 FA 18프레임 전부 YAMNet top = `Silence 1.000`, 정작 실제 발화 `Speech 0.98` 구간에서는 헤드 0.006).
>
> **사전 실측(합성 신호, onnxruntime 직접 확인)** — 이 슬라이스의 출발 근거:
>
> | 입력 | rms_dbfs | head scream | detect 레벨게이트(-55dB) |
> |---|---|---|---|
> | 완전 무음 | -120.0 | **0.874** | 차단 |
> | 초저잡음 1e-5 | -100.1 | **0.802** | 차단 |
> | 저잡음 1e-4 | -80.0 | **0.600** | 차단 |
> | 저잡음 1e-3 | -60.0 | 0.021 | 차단 |
> | 보통 잡음 0.01 | -40.0 | 0.004 | 통과(정상) |
> | 큰 잡음 0.1 | -20.1 | 0.000 | 통과(정상) |
>
> **헤드가 오탐하는 구간이 전부 게이트 아래에 있다.** 즉 결합 방식을 바꾸거나 재학습하기 전에,
> **이미 구현된 레벨 게이트**(`LevelGateConfig.min_rms_db_for_onset`, detect)만으로 이 오탐이 사라질 가능성이 높다.
> 이 슬라이스는 그것을 **compare 하네스에서 실측으로 확인**한다.

````text
# 작업: compare에 레벨 게이트 관측 추가 — 헤드 침묵-오탐이 게이트로 차단되는지 실측

너는 PyToGo 리포에서 콜드 스타트로 시작한다. 대화 기억에 의존하지 말고, SSoT는 리포 안의 문서·코드다.

## 오리엔테이션 (무엇을·왜)

021이 "전이학습 헤드가 미탐/오탐을 줄이는가"를 프레임 레벨로 측정했고(미탐 ✅ 감소, 오탐은 결합 방식 의존),
022가 타임라인으로 **오탐의 실제 원인이 침묵 프레임**임을 밝혔다. 021/RUNTIME_FINDINGS가 "격앙 말소리 혼동"으로
본 것은 **클립-max 아티팩트**였다.

그런데 우리 detect에는 **이미 레벨 게이트가 있다**(`internal/detect`, Python `LevelGateConfig` 이식):
- `min_rms_db_for_onset`(기본 -55dB): rms가 이보다 낮으면 **ONSET 진입 금지**
- `score_weight(rms_dbfs)`: rms에 따라 class score를 선형 감쇠
- `silence_rms_db`(기본 -60dB): 이하면 silence로 보고 decay hold 단축

**가설**: 헤드의 침묵 오탐은 레벨 게이트에 자동으로 걸려 detect까지 도달하지 않는다.
사전 실측(위 표)이 이를 강하게 시사한다 — 헤드가 0.6~0.87을 내는 구간이 전부 -80dB 이하다.

**이 슬라이스의 목표**: 가설을 **실측 데이터로 확인**하고, 맞다면 "레벨 게이트가 이미 해결한다"를 기록으로 못박는다.
결합 방식 변경(weighted 등)이나 v3 재학습보다 **훨씬 저렴한 해법**이므로 우선순위가 바뀐다.

## 먼저 읽을 파일

- CLAUDE.md · docs/handoff.md · docs/decisions.md(다음 GD 번호 확인 — 현재 최댓값 GD-079)
- **docs/history/022_compare_observability.md** ← 침묵 오탐 발견(이 슬라이스의 출발점)
- docs/history/021_head_effect_harness.md ← 결합 방식·지표 정의
- go_port/internal/eval/{compare.go, compare_report.go, frame_recorder.go} ← FrameObs·타임라인·데코레이터
- go_port/cmd/acu-sed-eval/compare_onnx.go ← 플래그·실행 흐름
- **go_port/internal/detect/**(레벨 게이트 구현 위치) ← `min_rms_db_for_onset`·`score_weight`·`silence_rms_db`.
  ※ 정확한 파일/타입명은 리포에서 확인할 것. Python 원본은 `Python/src/acu_sed/event_detection_config.py` `LevelGateConfig`.
- go_port/internal/audio/(levels) ← peak/rms/dBFS 계산(`compute_audio_levels` 이식). **재구현 금지, 재사용할 것.**

## 착수 전 계약 확인 (어긋나면 멈추고 사용자에게 확인)

- **detect 코어·파이프라인·기존 골든 전부 불변.** compare는 오프라인 소비자다.
- **021/022의 지표 산식·판정 로직 불변** — 기존 compare/timeline 단위 테스트가 그대로 green이어야 한다.
- 새 플래그는 **기본 off**(미지정 시 022와 출력 동일).
- Python/src 불변. 순수 로직은 tag 밖, ORT 호출은 `-tags onnx` 뒤.
- **레벨 게이트 값을 여기서 바꾸지 않는다.** 이 슬라이스는 **측정만**. 튜닝은 결과를 보고 별도 결정.

## 구현

### 1) `FrameObs`에 rms_dbfs 추가 (`internal/eval/compare.go`)

- `FrameObs`에 `RmsDbfs float64 \`json:"rms_dbfs"\`` 추가.
- `frame_recorder.go`에서 **`internal/audio`의 기존 레벨 계산을 호출**해 채운다(자체 구현 금지 — SED 루프가 쓰는 것과 동일해야 의미가 있다).
- 주의: 기존 JSON 덤프 호환. 기존 테스트가 `FrameObs`를 리터럴로 만들면 zero value(0.0)가 되는데,
  0.0은 "매우 큰 소리"로 해석될 수 있으니 **게이트 관련 계산은 명시적으로 opt-in일 때만** 수행한다.

### 2) 게이트 적용 로직 (순수 로직, tag 밖)

```go
type LevelGate struct {
    MinRmsDbForOnset float64 // 기본 -55.0
    Enabled          bool
}
// Passes는 이 프레임이 게이트를 통과하는지(= ONSET 진입 허용).
func (g LevelGate) Passes(rmsDbfs float64) bool
```
- `Evaluate`/`Sweep`/`BuildConfusion`에 **게이트 옵션을 주입**할 수 있게 한다(기본 = 게이트 미적용 = 기존 동작 그대로).
- 게이트 적용 시: `Passes(rms)==false`인 프레임은 **발화하지 않은 것으로 간주**(결합 점수와 무관).
  - 이건 detect의 `onset_allowed=false` 의미를 근사한 것 — **정확한 FSM 재현이 아님을 주석에 명시**할 것.
    (detect는 ONSET 진입만 막고 이미 ACTIVE인 상태는 유지한다. compare는 프레임 단위 근사다.)

### 3) 출력: 게이트 전/후 비교

- **핵심 산출물**: 같은 데이터에 대해 **게이트 off/on** 두 결과를 나란히:
  ```
  결합방식   게이트 off              게이트 on(-55dB)
             recall / fa             recall / fa
  augment    93% / 27%               ??% / ??%
  weighted   73% /  0%               ??% / ??%
  ```
- 타임라인에 `rms` 열 + 게이트 차단 프레임 표시(예: `⊘GATED`) 추가.
- **게이트 임계 스윕**: `--gate-sweep`으로 -70~-40dB를 훑어 (gate_db, recall, fa) 표 산출 →
  **어느 dB에서 침묵 오탐이 사라지고, 언제부터 진짜 비명을 깎기 시작하는지** 확인.

### 4) 플래그 (`cmd/acu-sed-eval/compare_onnx.go`)

- `--level-gate <dB>` (float, 기본 0=off): 지정 시 해당 dB로 게이트 적용한 결과를 **추가로** 출력.
- `--gate-sweep` (bool, 기본 false): 게이트 dB 스윕 표.
- `--timeline`에 rms 열은 항상 표시(정보량 증가, 비용 없음).

## 하지 말 것 (범위 밖)

- detect의 레벨 게이트 값 변경, event_detection.yaml 수정, 결합 방식 확정.
- FSM 정확 재현(ONSET/ACTIVE 상태 추적) — 프레임 근사로 충분하다. 정확한 확인은 `evaluate`(013 하네스)가 한다.
- v3 재학습 관련 작업.

## 검증 게이트

```
cd go_port
go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...
CGO_ENABLED=1 go build -tags onnx ./...
```

- **기존 compare/timeline 단위 테스트 전부 green**(산식 불변).
- 신규 단위: `LevelGate.Passes` 경계값(-55 정확히, ±0.1), 게이트 on/off 시 Metrics 차이,
  게이트 적용이 **positive 클립의 큰 소리 프레임을 안 깎는지**.
- 실증(클립·ORT 있는 환경): `--level-gate -55 --timeline --show-top 4`로
  **sample_4의 FA 18프레임이 게이트로 몇 개나 차단되는지** 확인.

## ★ 이 슬라이스가 답해야 할 질문

1. **레벨 게이트(-55dB)가 헤드의 침묵 오탐을 몇 % 차단하는가?** (사전 실측대로면 거의 100%)
2. 게이트가 **진짜 비명(positive)을 깎지는 않는가?** (recall 손실 확인 — 비명은 큰 소리라 안 걸려야 정상)
3. 게이트 적용 후에도 남는 오탐이 있다면 **그건 어떤 소리인가?**(YAMNet top으로 진단)
4. 이게 사실이면 **021의 "weighted 결합이 필요하다"는 결론이 바뀌는가?**
   (게이트만으로 augment의 fa 27%가 사라지면, 결합 방식은 augment 유지가 더 단순)

## 기록 (3종 필수)

1. `docs/history/023_level_gate_effect.md` 신규 — 한 일 / 변경 파일 / 검증 / **실측 결과 + 위 4문항 답** / 결정(GD) / 한계 / 다음.
   - ★ 게이트 off/on 비교표와 게이트 dB 스윕 표를 **반드시** 포함.
   - ★ 021/022의 결론이 **바뀌는지**를 명시적으로 적을 것(특히 결합 방식 우선순위).
2. `docs/impl_history.md` — 인덱스 한 줄.
3. `docs/handoff.md` "현재 상태" 갱신.
4. 새 GD: compare 레벨 게이트 관측 설계(프레임 근사임을 명시·기본 off·측정 전용).
5. 결과가 가설을 지지하면 **`tl_model/deploy/RUNTIME_FINDINGS.md`의 v3 재학습 권고도 갱신**:
   "침묵 네거티브가 최우선"이었는데, **런타임 레벨 게이트가 이미 막는다면 우선순위가 내려간다**(모델이 아니라 시스템이 해결).

## 커밋 (슬라이스)

- 슬라이스 1: `FrameObs.RmsDbfs` + `LevelGate` + 게이트 옵션 주입 + 단위 테스트.
- 슬라이스 2: 플래그·출력(게이트 비교표·스윕·타임라인 rms 열).
- 슬라이스 3: 문서(history/impl_history/handoff/decisions/RUNTIME_FINDINGS).

무관한 미추적 파일은 스테이징하지 않는다. 커밋 후 해시 보고.

## 결과 보고 형식

1. 게이트 off/on 비교표(결합 4종 × recall/fa)
2. 게이트 dB 스윕 표(-70~-40)
3. sample_4 타임라인에서 GATED 프레임 수 / 남은 FA 수와 그 정체
4. **4문항 답 + 021·022 결론이 바뀌는지**
````
