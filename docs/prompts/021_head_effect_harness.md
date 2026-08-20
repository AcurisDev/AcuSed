# 021 — 전이학습 헤드 효과 측정 하네스 (`acu-sed-eval compare`)

아래 코드블록 하나를 VS Code Claude Code에 그대로 붙여넣으면 된다. (콜드 스타트 전제 자기완결형)

> **목적 확정 (2026-08-20, 사용자 결정)**: 이 슬라이스는 **특정 모델을 배포하려는 게 아니다.**
> **"전이학습 헤드를 추가하면 우리 시스템의 미탐/오탐이 실제로 줄어드는가"**라는 접근법 자체를 검증한다.
> 현재 헤드는 학습 데이터가 얇아(pain/crying/gasp recall 0.26~0.67) 절대 성능 측정은 의미가 적다.
> 대신 **방향성과 메커니즘**을 본다 — 이건 데이터량이 얇아도 드러난다.

````text
# 작업: 전이학습 헤드 효과 측정 하네스 — `acu-sed-eval compare` (프레임 레벨 미탐/오탐 + 결합방식 A~D)

너는 PyToGo 리포에서 콜드 스타트로 시작한다. 대화 기억에 의존하지 말고, SSoT는 리포 안의 문서·코드다.

## 오리엔테이션 (무엇을·왜)

018/019에서 scream 헤드를 배선하고(`__scream_head__` 합성 클래스) detect에 연결했다. 그런데 019가
측정한 것은 **severity 델타**(클립의 최종/최대 심각도 변화)로, 이건 미탐/오탐의 **대리지표**일 뿐이다.
지금 답해야 할 질문은 그보다 근본적이다:

> **YAMNet 단독 대비, 헤드를 결합하면 프레임 단위 미탐·오탐이 줄어드는가? 어떤 결합 방식이 최선인가?**

특히 019에서 이미 드러난 **구조적 사실**이 있다: 현재 augment(카테고리 내부 MAX) 방식은
**미탐만 줄이고 오탐은 원리적으로 줄이지 못한다**(MAX는 더 높은 상태를 취하므로). 따라서 결합 방식을
바꿔가며 트레이드오프를 재야 진짜 답이 나온다.

**이 슬라이스가 만드는 것**: `acu-sed-eval`에 새 서브커맨드 `compare`. detect FSM을 거치지 않고
**프레임 레벨에서 YAMNet vs 헤드를 직접 비교**한다(해석이 깔끔하다). 파이프라인·detect 코어는 불변.

## 먼저 읽을 파일

- CLAUDE.md · docs/handoff.md · docs/decisions.md(다음 GD 번호 확인 — 현재 최댓값 GD-077) ← 절대 규칙·게이트·기록 규칙
- **go_port/internal/eval/distribution.go** ← ★ 핵심 선례. `ScoreCollector`가 **`sed.Model` 데코레이터**로
  전체 class_scores를 손실 없이 관측한다(파이프라인·app.Options·detect 무수정). `compare`도 **정확히 이 패턴**을 쓴다.
- go_port/internal/eval/{manifest.go, report.go, sweep.go} ← 매니페스트 스키마·리포트·스윕 선례
- go_port/cmd/acu-sed-eval/main.go ← 서브커맨드 등록(`evaluate`/`sweep`/`distribution`) + `commonFlags`
- go_port/internal/sed/onnx/{scream_head.go, scream_head_pure.go, config.go, model_onnx.go} ← 헤드 배선(018)
- go_port/internal/sed/model.go ← `Model.Predict(pcm, sr) map[string]float64`
- go_port/configs/event_detection.yaml ← `human_scream_shout` 카테고리 소속 라벨(YAMNet 기준선 계산에 필요)
- tl_model/deploy/INTEGRATION.md · models/multilabel_head_v1.meta.json ← **멀티라벨 헤드(6클래스)** 계약
- tl_model/deploy/RUNTIME_FINDINGS.md ← 실기 관찰(약한 비명 0.708 < 격앙 말소리 0.751 겹침)

## 착수 전 계약 확인 (어긋나면 멈추고 사용자에게 확인)

- **detect 코어·파이프라인·기존 골든 전부 불변.** `compare`는 **오프라인 소비자**다(013 하네스와 동일 원칙).
- Python/src 불변. 기본 빌드 CGO-free — 순수 로직은 tag 밖, ORT 호출은 `-tags onnx` 뒤.
- 헤드 미지정 시 기존 커맨드 동작 완전 불변.
- 헤드 활성 시 **sha256 feature-parity 가드**(GD-076, `ExpectedYamnetSha256`)가 그대로 적용돼야 한다.

## 헤드 자산 (현재 상태)

`tl_model/deploy/models/`에 **두 개**가 있다. 둘 다 입력 `embedding[1,1024]`, norm folding(전처리 금지):

| 모델 | 출력 | 비고 |
|---|---|---|
| `scream_head_v1.onnx` | `logit[1,1]` (binary) | 018/019가 쓰는 것 |
| `multilabel_head_v1.onnx` | `logits[1,6]` | **신규**. classes=[scream,pain,crying,gasp,cough_sneeze,laughter] |

- 멀티라벨 임계(meta.json): scream 0.8959 / pain 0.934 / crying 0.887 / gasp 0.9304 / cough_sneeze 0.9055 / laughter 0.9253
- **얇은 클래스 주의**: pain/crying/gasp는 recall 0.26~0.67(test n=27~32)로 **참고용**. 이 슬라이스에서
  **detect에 연결하지 않는다**. `scream`만 1급 비교 대상, 나머지는 관측/기록만.
- parity 검증됨(재확인 불필요): 멀티라벨 15벡터 max|Δlogit| **2.24e-06**, 골든 YAMNet sha256 동일.
- **주의**: 멀티라벨 패키지가 기존 scream 계약 문서(INTEGRATION/parity_vectors/run_parity)를 **덮어썼다**.
  이전 binary 계약은 git `88650c5`에 있다. 이 슬라이스에서 **`tl_model/deploy/backup/scream_binary_v1/`로
  복원**해 둘 것(018/019 히스토리가 그 문서를 근거로 참조하므로).

## 구현 (슬라이스 = 이 프롬프트 하나)

### 1) 순수 로직 — `internal/eval/compare.go` (tag 밖, 단위 테스트 대상)

프레임 레코드와 집계를 **ORT 없이** 계산 가능하게 분리한다.

- `type FrameObs struct { Clip string; Frame int; StreamTs float64; YamnetScream float64; HeadScores map[string]float64; Truth string }`
  - `YamnetScream` = **`human_scream_shout` 카테고리 소속 YAMNet 라벨들의 MAX**(config에서 라벨 목록을 읽어 계산).
    detect의 카테고리 내부 MAX와 같은 의미라 비교가 공정하다.
  - `Truth` = 클립 라벨(`positive`|`negative`). **프레임 GT가 아니라 클립 GT**임을 이름·주석에 명시.
- **2×2 혼동표**: 임계(yThr, hThr) 주면 프레임을 `both / headOnly / yamnetOnly / neither`로 분류.
  - `headOnly` = **미탐 회복 후보**(positive 클립에서), **신규 오탐**(negative 클립에서).
  - `yamnetOnly` = **헤드 미탐**(positive), **헤드가 억제한 오탐**(negative).
- **결합 방식** `type CombineMode`: 
  - `augment` = max(y,h) — 현행 019
  - `replace` = h
  - `gate` = min(y,h) — 논리곱 근사
  - `weighted` = α·y + (1-α)·h (α 파라미터)
  각 방식에 대해 positive/negative 클립별 **발화 프레임 수**를 세어 미탐/오탐 지표를 낸다.
- **지표**(클립 GT 한계를 반영한 정직한 정의):
  - `recall_proxy` = positive 클립에서 발화한 프레임 비율
  - `fa_proxy` = negative 클립에서 발화한 프레임 비율
  - ⚠️ 이름에 `_proxy`를 붙여 **FA/hour가 아님**을 코드 레벨에서 못박는다(020 관문 혼동 방지).
- **임계 스윕**: 각 방식에 대해 hThr를 훑어 `(fa_proxy, recall_proxy)` 곡선 점들을 산출.

### 2) 배선 — `cmd/acu-sed-eval compare` (`-tags onnx`)

- `distribution` 서브커맨드를 **템플릿으로** 삼는다(모델 데코레이터 + 매니페스트 순회 + 리포트).
- 모델 데코레이터가 프레임마다 `class_scores`(YAMNet)와 헤드 출력을 **같이** 기록 → `[]FrameObs`.
  - 헤드 종류는 플래그로: `--head <path>` + `--head-kind binary|multilabel`(기본 multilabel).
  - 멀티라벨이면 `logits[6]`→sigmoid→클래스별 prob 전부 기록(관측), 비교 1급 대상은 `scream`.
- 매니페스트는 기존 `Clip` 스키마를 재사용하되, GT 라벨은 **새 필드 없이** 다음 규칙으로:
  - `--positive-categories human_scream_shout`(기본)가 `expect.must_include_categories`에 있으면 positive,
    `must_not_trigger`에 있으면 negative, 둘 다 아니면 skip(집계 제외, 사유 리포트).
  - 이러면 **기존 `seed_clips.yaml`을 그대로 입력으로 쓸 수 있다**(신규 라벨링 없이 즉시 실행).
- 출력: 사람이 읽는 표 + `--out <json>`로 기계 판독용 덤프(FrameObs 원본 포함, 후속 분석용).

### 3) 네거티브 자동 수집 — `--collect-negatives <dir>`

오탐 측정의 병목은 **네거티브 부재**다. 새 녹음 없이 만든다:

- 주어진 디렉터리(예: `../Python/src/sample_sound`, `../Python/src/temp_record`)의 wav를 순회하며
  **YAMNet `human_scream_shout`가 오점화하는 프레임**(y ≥ yThr)을 찾아 목록화.
- 이 프레임들이 곧 **우리 시스템의 실제 오탐**이다. `--out`에 클립·프레임·ts·점수와 함께 기록.
- 이 목록으로 헤드가 그 프레임들을 **억제하는지**(h < hThr) 측정 → **오탐 감소 효과의 직접 증거**.
- 클립은 gitignore 자산이라 **없으면 SKIP**(CI red 아님, 기존 매니페스트 관례와 동일).

## 하지 말 것 (이 슬라이스 범위 밖)

- detect config 수정, FSM 연결, 임계값 확정, 얇은 클래스(pain/crying/gasp) 연결.
- 멀티라벨 헤드를 런타임(`app`/`cmd/acu-sed`)에 배선하는 것 — 여긴 **eval 전용**이다.
- FA/hour 판정(020, 연속 오디오 필요).

## 검증 게이트

```
cd go_port
go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...
CGO_ENABLED=1 go build -tags onnx ./...
```

- 기존 골든·기준선 **전부 green**(오프라인 소비자라 불변의 증명).
- `compare` 순수 로직 단위 테스트: 혼동표 분류, 4개 결합 방식 산식, 스윕 단조성, 클립 GT 판정 규칙.
- 실증(클립·ORT 있는 환경): `seed_clips.yaml`로 `compare` 실행 → 혼동표·방식별 지표·스윕 출력 확인.

## 기록 (3종 필수)

1. `docs/history/021_head_effect_harness.md` 신규 — 한 일 / 변경 파일 / 검증 / **실측 결과 해석** / 결정(GD) / 한계 / 다음.
   - ★ 실측이 나오면 **"헤드가 미탐/오탐에 실제로 효과가 있는가"에 대한 잠정 답**을 반드시 적을 것.
     방식별 트레이드오프 표(augment/replace/gate/weighted × recall_proxy/fa_proxy)를 남긴다.
2. `docs/impl_history.md` — 인덱스 한 줄.
3. `docs/handoff.md` "현재 상태" 갱신 + 다음 할 일.
4. 새 GD: `compare` 하네스 설계(프레임 레벨 비교·클립 GT proxy·결합 방식 4종·네거티브 자동수집), 그리고
   **멀티라벨 헤드 계약 도입 + 이전 binary 계약 backup 복원**.

## 커밋 (슬라이스)

- 슬라이스 1: `internal/eval/compare.go` 순수 로직 + 단위 테스트.
- 슬라이스 2: `cmd/acu-sed-eval compare` 배선(`-tags onnx`) + 네거티브 수집.
- 슬라이스 3: binary 계약 backup 복원 + 문서(history/impl_history/handoff/decisions).

무관한 미추적 파일은 스테이징하지 않는다. 커밋 후 해시 보고.

## 결과 보고 형식 (사용자가 다음 방향을 정할 근거)

실행 후 다음을 요약해 보고할 것 — **이게 이 슬라이스의 진짜 산출물**이다:

1. 2×2 혼동표(positive/negative 각각): both / headOnly / yamnetOnly / neither
2. 결합 방식 4종 비교표: recall_proxy · fa_proxy
3. **결론 한 줄**: 헤드가 (a) 미탐을 줄이는가 (b) 오탐을 줄이는가 (c) 어느 방식이 유리한가
4. 데이터 한계 명시: 클립 수, GT가 클립 단위라는 점, FA/hour가 아니라는 점
````
