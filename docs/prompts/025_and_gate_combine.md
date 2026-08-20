# 025 — AND 게이트 결합 방식 + 네거 확충 (loud-speech 오탐 해결)

아래 코드블록 하나를 VS Code Claude Code에 그대로 붙여넣으면 된다. (콜드 스타트 전제 자기완결형)

> **배경 (2026-08-20)**: 024가 "헤드가 loud speech(YAMNet=Speech 고득점)를 scream으로 오인해 오탐 이벤트를 낸다"를
> 밝혔고, 새 네거 클립 3개(유튜브 말싸움 30초×3)로 **재현이 확증**됐다. 그런데 021이 제안한 weighted 결합을
> positive까지 포함해 재보니 **진짜 비명을 대량 미탐**하는 것으로 드러났다. 대신 **AND 게이트**가 완전 분리를 달성했다.
>
> **이 세션에서 이미 측정한 값(재확인 불필요, 근거로만 사용)** — Python/ORT 직접 실행:
>
> | 방식 (hold=1, head_thr=0.824) | 검출(5 scream) | 오탐(3 neg_fight) |
> |---|---|---|
> | augment(현행 019) | 5/5 | **3/3** |
> | replace | 5/5 | **3/3** |
> | weighted α=0.5 | **1/5** | 0/3 |
> | weighted α=0.3 | **4/5** | 0/3 |
> | gate(min, 동일임계) | **1/5** | 0/3 |
> | **AND 게이트(head≥0.824 AND yamnet_scream≥0.15)** | **5/5** | **0/3** |
>
> **안전 마진(head 발화 프레임에서의 yamnet_scream 최대)**:
> - POS: scream_1 0.607 / scream_2 **0.384** / scream_3 0.657 / scream_4 0.520 / scream_5 0.843
> - NEG: neg_fight_1 **0.048** / neg_fight_2 0.004 / neg_fight_3 0.031
> - → 최저 POS(0.384)가 최고 NEG(0.048)의 **8배**. 임계 0.05~0.30 전 구간에서 5/5·0/3(hold=1).
>
> **왜 weighted는 실패하고 AND는 되는가**: 두 모델의 **스케일이 다르다**. YAMNet은 진짜 비명에도 0.38~0.84(절대값이 낮음),
> 헤드는 0.98+. 평균을 내면 YAMNet의 낮은 절대값에 끌려 진짜 비명이 임계 아래로 떨어진다. AND는 "YAMNet도 **어느 정도**
> 반응했는가"만 물으므로 스케일 차이에 영향받지 않는다.

````text
# 작업: compare에 AND 게이트 결합 추가 + 네거 매니페스트 확충 — loud-speech 오탐 해결안 측정

너는 PyToGo 리포에서 콜드 스타트로 시작한다. 대화 기억에 의존하지 말고, SSoT는 리포 안의 문서·코드다.

## 오리엔테이션 (무엇을·왜)

021~024의 흐름:
- **021** `compare` 하네스: 헤드는 미탐 확실히 감소, 오탐은 결합 방식 의존. weighted를 제안.
- **022** 타임라인: 오탐 원인이 "격앙 말소리"가 아니라 **침묵**임을 발견(클립-max 아티팩트 교정).
- **023** 레벨 게이트: 침묵 오탐은 기존 게이트(-55dB)가 사실상 100% 차단. "augment 유지" 결론.
- **024** evaluate 검증: 침묵 결론은 이벤트 층위에서 확정. **그러나** 게이트를 통과하는
  **큰 소리 격앙 말소리**(rms>-55dB, head≥onset)가 실제 오탐 이벤트를 냄. 023 리포트의 잔존 오탐 지목은
  타임라인 절단(`--timeline-max-rows 40` 기본) 때문에 틀렸다.

**025가 하는 것**: ①새 네거 클립을 매니페스트에 정식 편입 ②`compare`에 **AND 게이트** 결합 방식 추가
③positive/negative 양쪽으로 결합 방식 전체를 재측정해 **최종 권고**를 데이터로 확정.

**핵심 통찰(위 표 참조)**: 오탐 0을 만드는 기존 방식(weighted/gate)은 전부 **진짜 비명도 함께 죽인다**.
AND 게이트만 5/5·0/3을 달성한다. 이는 두 모델의 **스케일 불일치**를 평균이 아니라 조건 결합으로 다루기 때문이다.

## 먼저 읽을 파일

- CLAUDE.md · docs/handoff.md · docs/decisions.md(다음 GD 번호 확인 — 현재 최댓값 GD-081)
- **docs/history/024_gate_event_verification.md** ← 오탐 조건(게이트 통과 + head≥onset), 근사 보정치
- docs/history/{021,022,023}_*.md ← 결합 방식 정의·타임라인·레벨 게이트
- go_port/internal/eval/compare.go ← `CombineMode`·`FrameObs`·`Combined()`·`Evaluate`·`Sweep`·`LevelGate`
- go_port/internal/eval/compare_report.go ← 포맷터들
- go_port/cmd/acu-sed-eval/compare_onnx.go ← 플래그
- go_port/testdata/eval/negative_clips.yaml ← 네거 매니페스트(현재 sample_4만)

## 착수 전 계약 확인 (어긋나면 멈추고 사용자에게 확인)

- **detect 코어·event_detection.yaml·기존 골든/기준선 전부 불변.** `compare`는 오프라인 소비자다.
- **021~024의 기존 결합 방식·지표 산식을 바꾸지 않는다.** AND 게이트는 **추가**다. 기존 단위 테스트 green 유지.
- **detect에 연결하지 않는다**(§하지 말 것). 이 슬라이스는 **측정과 권고**까지.
- Python/src 불변. 순수 로직 tag 밖, ORT 호출은 `-tags onnx` 뒤.

## 데이터 자산 (이미 준비됨)

- **negative(신규)**: `sample_data/neg_fight_{1,2,3}.wav` — 유튜브 한국어 말싸움/예능, 16kHz mono **30초**,
  서로 다른 구간(sha256 상이 확인됨). 각 61프레임, **게이트 차단 0**(전 구간 큰 소리)이라 loud-speech 오탐 검증에 순도 높음.
- **negative(기존)**: `sample_data/sample_4.wav`(침묵+격앙 혼합, 49프레임 중 20개 게이트 차단).
- **positive**: `Python/src/sample_sound/scream_{1..5}.wav` — 48kHz 스테레오, **1.6~8.1초**(짧은 event-crop).
- ⚠️ **표본 한계(문서에 반드시 명시)**: POS 5개(짧은 크롭, 효과음 도메인) vs NEG 4개(30초, 유튜브 한국어).
  개수·길이·도메인이 비대칭이다. POS는 비명 구간만 있어 recall이 낙관적으로 나오고 FSM 검증에 부적합
  (INTEGRATION.md §3 "짧은 event-crop에선 FSM 이득 미검증"과 같은 한계).

## 구현

### 1) 네거 매니페스트 확충 — `testdata/eval/negative_clips.yaml`

`neg_fight_1/2/3.wav` 3개를 추가(`must_not_trigger: [human_scream_shout]`).
note에 출처·특성 기록: "유튜브 말싸움 30초, 게이트 차단 0(전 구간 큰 소리), head_max 0.891~0.988 / yamnet_scream_max ≤0.048".

### 2) AND 게이트 결합 추가 — `internal/eval/compare.go`

```go
CombineAndGate CombineMode = "and_gate"   // head>=headThr AND yamnetScream>=yamnetThr
```
- 기존 `Combined(mode, alpha) float64`는 **단일 점수**를 반환하는 시그니처라 AND에 안 맞는다.
  → **판정 함수를 분리**한다: `Fires(o FrameObs, mode CombineMode, p CombineParams) bool`
  (`CombineParams{Alpha, HeadThr, YamnetThr float64}`). 기존 4종은 `Combined(...) >= HeadThr`로 위임해
  **동작·기존 테스트 불변**을 유지할 것.
- `and_gate`: `o.headScream() >= p.HeadThr && o.YamnetScream >= p.YamnetThr`.
- `Evaluate`/`Sweep`/`BuildConfusion`이 이 판정 함수를 쓰도록 정리(기존 모드 결과는 그대로여야 함).

### 3) YAMNet 임계 스윕 + 안전 마진 리포트

- `--yamnet-thr <v>`(기본 0.15), `--yamnet-sweep`(0.02~0.40 스윕 → (ythr, 검출, 오탐) 표).
- **안전 마진 표**: 클립별로 "head≥headThr인 프레임에서의 yamnet_scream 최대"를 POS/NEG로 나눠 출력.
  → 위 배경의 8배 격차가 재현되는지 확인. **분리 마진이 이 방식의 신뢰 근거**다.
- 결합 방식 전체 비교표에 `and_gate` 행 추가(검출/오탐 + hold 1~3).

### 4) 클립 단위 판정 유틸

지금 `Evaluate`는 프레임 비율(recall_proxy/fa_proxy)을 낸다. 결합 방식 선택에는 **"클립이 발화하는가"**가 더 직관적이다.
`ClipFires(rows []FrameObs, mode, p, holdSteps int) bool`(연속 hold 프레임 충족 시 true)를 추가하고
클립 단위 검출/오탐 표를 함께 낸다. **기존 proxy 지표는 유지**(제거하지 말 것).

## 하지 말 것 (범위 밖)

- **detect 연결·event_detection.yaml 수정·기준선 재생성.** AND 게이트를 실제 파이프라인에 넣는 건 026 이후,
  도메인 통제된 positive 확보 후 결정한다.
- 레벨 게이트 값 변경, onset_threshold 튜닝.
- v3 재학습 관련 작업, 020 연속오디오.

## 검증 게이트

```
cd go_port
go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...
CGO_ENABLED=1 go build -tags onnx ./...
```

- **기존 compare/timeline/gate 단위 테스트 전부 green**(산식 불변의 증명).
- 신규 단위: `and_gate` 판정(경계값), 기존 4종이 `Fires` 경유해도 결과 동일, `ClipFires` hold 동작.
- 실증(클립·ORT 있는 환경): 결합 방식 × hold 표 + yamnet 임계 스윕 + 안전 마진 표.
  **위 배경 표(5/5·0/3)가 재현되는지 확인**하고, 다르면 그 차이를 기록할 것.

## ★ 답해야 할 질문

1. AND 게이트가 **검출 5/5 · 오탐 0/4**(sample_4 포함)를 달성하는가?
2. **안전 마진**은 얼마인가(최저 POS yamnet vs 최고 NEG yamnet)? 권장 임계는?
3. 임계 스윕에서 **평탄 구간**(결과가 안 바뀌는 범위)은 어디인가? → 튜닝 민감도가 낮을수록 안전.
4. AND 게이트의 **약점**은 무엇인가? (→ YAMNet이 완전히 침묵하는 비명에선 미탐. 019 scream_2·022 sample_3처럼
   YAMNet이 비명을 "Dog"로 오인한 사례가 실제로 있었다. 이 리스크를 반드시 문서화할 것.)

## 기록 (3종 필수)

1. `docs/history/025_and_gate_combine.md` 신규 — 한 일 / 변경 파일 / 검증 / **실측 표 3종**(결합×hold, yamnet 스윕,
   안전 마진) / 4문항 답 / 결정(GD) / **한계** / 다음.
   - ★ **021의 weighted 권고를 명시적으로 정정**할 것: "오탐 0을 만드는 기존 방식은 진짜 비명도 죽인다(weighted α0.5는 1/5)".
   - ★ **한계 절에 표본 비대칭**(POS 5개 짧은 크롭·효과음 vs NEG 4개 30초·유튜브)과 **AND의 미탐 리스크**를 명시.
2. `docs/impl_history.md` — 인덱스 한 줄.
3. `docs/handoff.md` "현재 상태" 갱신.
4. 새 GD: AND 게이트 결합 방식 도입(측정 전용·detect 미연결) + 네거 매니페스트 확충 + 021 weighted 권고 정정.
5. `tl_model/deploy/RUNTIME_FINDINGS.md` 갱신: v3 하드 네거 최우선 = **격앙/고성 말소리**(침묵은 런타임 게이트가 해결).
   단, **AND 게이트로 런타임에서도 완화 가능**하다는 점을 함께 적어 TL 팀이 우선순위를 오판하지 않게 할 것.

## 커밋 (슬라이스)

- 슬라이스 1: `Fires`/`CombineParams`/`and_gate`/`ClipFires` 순수 로직 + 단위 테스트.
- 슬라이스 2: 플래그·리포트(`--yamnet-thr`/`--yamnet-sweep`/안전마진표) + 네거 매니페스트 확충.
- 슬라이스 3: 문서(history/impl_history/handoff/decisions/RUNTIME_FINDINGS).

무관한 미추적 파일은 스테이징하지 않는다. 커밋 후 해시 보고.

## 결과 보고 형식

1. 결합 방식 × hold 표(검출/오탐, 클립 단위)
2. yamnet 임계 스윕 표 + 평탄 구간
3. 안전 마진 표(POS/NEG)
4. **4문항 답 + 최종 권고**(어떤 결합을 detect에 넣을지, 그 전에 필요한 추가 검증은 무엇인지)
````
