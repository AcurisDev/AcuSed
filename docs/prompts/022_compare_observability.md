# 022 — `compare` 관측성: 프레임 타임라인 + YAMNet top 클래스

아래 코드블록 하나를 VS Code Claude Code에 그대로 붙여넣으면 된다. (콜드 스타트 전제 자기완결형)

> **동기 (2026-08-20, 사용자 요청)**: 021 `compare`는 집계 숫자(혼동표·recall/fa)만 낸다. 그래서 **"왜 그런 결과가
> 나왔는지"**를 볼 수 없다. 예: `sample_4 head_max 0.952`는 알겠는데 *클립 안 어느 순간에 튀었는지*,
> *그때 YAMNet은 뭐라고 봤는지*는 안 보인다. 새 네거티브 클립이 도착했을 때(진행 중) 바로 진단이 되도록
> **출력 가시성**을 먼저 올린다.
>
> **범위**: 계산 로직 변경 없음. **이미 있는 데이터를 더 보여주는 것** + YAMNet top-K 필드 추가.

````text
# 작업: acu-sed-eval compare 관측성 — 프레임 타임라인(--timeline) + YAMNet top 클래스(--show-top)

너는 PyToGo 리포에서 콜드 스타트로 시작한다. 대화 기억에 의존하지 말고, SSoT는 리포 안의 문서·코드다.

## 오리엔테이션 (무엇을·왜)

021에서 `acu-sed-eval compare`를 만들어 "전이학습 헤드가 미탐/오탐을 줄이는가"를 프레임 레벨로 측정했다.
결론: **미탐은 확실히 감소**(YAMNet 놓친 32프레임 회복·손실 0), **오탐은 결합 방식에 달림**
(augment는 fa 27%, weighted α0.5는 fa 1%). 핵심 근거는 "싸우는 목소리에서 헤드는 0.952로 오탐하지만
**YAMNet은 0.011로 침묵**하므로 weighted가 veto한다"는 것.

그런데 이 결론이 **클립 단위 max값**에 기대고 있다. 실제로 확인해야 할 것:
- YAMNet이 **전 구간** 침묵하는가, 아니면 일부 프레임만 낮은가? (veto 논리의 전제)
- 헤드는 **지속적으로** 오탐하는가, 순간적으로 튀는가? (FSM latch/hold로 완화 가능한지 판단 근거)
- 그 순간 YAMNet은 그 소리를 **무엇으로** 봤는가? (019에서 "비명을 Dog로 오인"이 이렇게 발견됐다)

이 슬라이스는 그걸 볼 수 있게 **출력만** 늘린다. 판정 로직·지표 산식은 그대로다.

## 먼저 읽을 파일

- CLAUDE.md · docs/handoff.md · docs/decisions.md(다음 GD 번호 확인 — 현재 최댓값 GD-078)
- **docs/history/021_head_effect_harness.md** ← 021 실측 결과·한계(이 슬라이스의 출발점)
- go_port/internal/eval/compare.go ← `FrameObs`·`CombineMode`·`Confusion`·`Evaluate`·`Sweep`
- go_port/internal/eval/compare_report.go ← `FormatConfusion`/`FormatCombineTable`/`FormatSweep`/`FormatClipMax`
- go_port/internal/eval/frame_recorder.go ← `sed.Model` 데코레이터(여기서 FrameObs 생성)
- go_port/cmd/acu-sed-eval/compare_onnx.go ← 플래그·실행 흐름
- go_port/internal/eval/distribution.go ← 전체 class_scores 관측 선례(top-K 뽑는 자리 참고)

## 착수 전 계약 확인 (어긋나면 멈추고 사용자에게 확인)

- **detect 코어·파이프라인·기존 골든 전부 불변.** `compare`는 오프라인 소비자다.
- **021의 지표 산식·판정 로직을 바꾸지 않는다.** 같은 입력이면 기존 혼동표·recall/fa가 **동일하게** 나와야 한다
  (기존 compare 단위 테스트가 그대로 green이어야 한다).
- Python/src 불변. 순수 로직은 tag 밖, ORT 호출은 `-tags onnx` 뒤.
- 새 플래그는 **기본 off** — 미지정 시 021과 출력 동일.

## 구현

### 1) `FrameObs`에 YAMNet top-K 추가 (`internal/eval/compare.go`)

```go
type ScoredLabel struct {
    Label string  `json:"label"`
    Score float64 `json:"score"`
}
```
- `FrameObs`에 `YamnetTop []ScoredLabel \`json:"yamnet_top,omitempty"\`` 필드 추가.
- **주의**: `omitempty` + 수집은 옵션(플래그 on일 때만) → 기존 JSON 덤프·테스트에 영향 없게.
- `frame_recorder.go`에서 전체 `class_scores`를 정렬해 상위 K개(기본 5)를 담는다. K는 `FrameRecorder` 필드로.
  - **합성 라벨(`__`로 시작)은 제외** — YAMNet 원본 판단만 보려는 것이다.

### 2) 타임라인 포맷터 (`internal/eval/compare_report.go`, 순수 로직)

`func FormatTimeline(obs []FrameObs, mode CombineMode, alpha, yThr, hThr, thr float64, opts TimelineOpts) string`

- 클립별로 그룹핑 → 프레임을 `StreamTs` 순 정렬 → 한 줄씩:
  ```
  === sample_4.wav (negative) — 24 frames ===
    ts     yamnet   head    aug    wgt   flag
    0.48    0.008   0.112   0.11   0.06   ·
    0.96    0.011   0.883   0.88   0.45   ⚠FA(aug)
    1.44    0.009   0.952   0.95   0.48   ⚠FA(aug)
  ```
- `flag` 규칙(클립 GT 기준, 021 지표와 **동일 판정**을 재사용할 것 — 중복 구현 금지):
  - negative 클립 & 결합점수 ≥ thr → `⚠FA(<mode>)`
  - positive 클립 & 결합점수 < thr → `✗MISS(<mode>)`
  - positive & 헤드만 발화(YAMNet < yThr ≤ head) → `+RECOVER` (021의 headOnly와 동일 의미)
  - 그 외 `·`
- `TimelineOpts`: `MaxRows`(클립당 최대 행, 0=전부), `OnlyFlagged`(플래그 있는 행만), `ShowTop`(YamnetTop 표시).
- `ShowTop`이면 해당 행 아래 들여쓰기로:
  ```
       └ yamnet top: Speech 0.712 / Shout 0.089 / Music 0.041
  ```

### 3) 플래그 배선 (`cmd/acu-sed-eval/compare_onnx.go`)

- `--timeline` (bool, 기본 false): 타임라인 출력.
- `--timeline-mode` (string, 기본 `augment`): flag 판정에 쓸 결합 방식.
- `--timeline-thr` (float, 기본 `--h-thr` 값): 결합점수 임계.
- `--timeline-only-flagged` (bool, 기본 false): 플래그 행만.
- `--timeline-max-rows` (int, 기본 40): 클립당 상한(긴 클립 콘솔 폭주 방지).
- `--show-top` (int, 기본 0=off): YAMNet 상위 K 클래스 동반 출력. >0이면 recorder가 수집.

### 4) 요약 한 줄 추가 (선택, 저비용)

타임라인 끝에 클립별 한 줄 요약: `sample_4: FA 18/24 frames (75%), 최장 연속 FA 6프레임(2.88~5.28s)`.
**연속 구간 길이**는 FSM latch/hold로 완화 가능한지 판단하는 데 직접 쓰인다.

## 하지 말 것 (범위 밖)

- 지표 산식·결합 방식 변경, detect 연결, 임계값 확정.
- 새 결합 방식 추가(A~D 4종 유지).
- 그래프/차트 렌더링(텍스트 표까지만).

## 검증 게이트

```
cd go_port
go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...
CGO_ENABLED=1 go build -tags onnx ./...
```

- **기존 compare 단위 테스트 전부 green**(산식 불변의 증명).
- 신규 단위 테스트: `FormatTimeline` 플래그 판정(FA/MISS/RECOVER 각 케이스), `OnlyFlagged` 필터,
  `MaxRows` 절단, top-K 정렬·합성 라벨 제외, 연속 FA 구간 계산.
- 실증(클립·ORT 있는 환경): 021과 동일 명령에 `--timeline --show-top 5`를 붙여
  **sample_4의 프레임별 궤적**과 그때의 YAMNet top을 확인.

## 기록 (3종 필수)

1. `docs/history/022_compare_observability.md` 신규 — 한 일 / 변경 파일 / 검증 / **관측 결과 해석** / 결정(GD) / 한계 / 다음.
   - ★ 실행 가능하면 **sample_4 타임라인을 실제로 붙일 것**. 특히: YAMNet이 전 구간 침묵하는지(veto 전제),
     헤드 오탐이 지속인지 순간인지, 그때 YAMNet top이 무엇인지 — 021 결론의 근거를 **눈으로 확인**한 기록.
2. `docs/impl_history.md` — 인덱스 한 줄.
3. `docs/handoff.md` "현재 상태" 갱신.
4. 새 GD: 타임라인/top-K 관측 설계(기본 off·산식 불변·클립 GT 플래그 규칙).

## 커밋 (슬라이스)

- 슬라이스 1: `FrameObs.YamnetTop` + recorder 수집 + `FormatTimeline` 순수 로직 + 단위 테스트.
- 슬라이스 2: 플래그 배선(`-tags onnx`).
- 슬라이스 3: 문서(history/impl_history/handoff/decisions).

무관한 미추적 파일은 스테이징하지 않는다. 커밋 후 해시 보고.

## 결과 보고 형식

1. 신규 플래그 사용 예시 명령 한 줄
2. `sample_4` 타임라인 실제 출력(가능하면) — 없으면 단위 테스트의 합성 예시
3. **021 결론이 타임라인으로 뒷받침되는가**: YAMNet 전 구간 침묵? 헤드 오탐 지속/순간? YAMNet top은?
4. 새 네거티브 클립이 오면 어떤 명령으로 진단하면 되는지 한 줄
````
