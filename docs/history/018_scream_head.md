# 018 — Scream 헤드(YAMNet 임베딩 전이학습) 통합 — 배선 + parity (슬라이스 1/2)

> 실행: 2026-08-12. 계획·결정: [prompts/018_scream_head.md](../prompts/018_scream_head.md) · [GD-076](../decisions.md#gd-076--scream-헤드yamnet-임베딩-전이학습-통합).
> **범위: 스코어 생성까지.** detect config 연결·FSM·임계 튜닝은 019, 연속오디오 FA/hour(배포 관문)는 020.

## 한 일

남자 비명/고함 인지를 강조하려 외부 팀이 **YAMNet 1024-d 임베딩(`output_1`) 위에 얕은 MLP**를 전이학습한 `scream_head_v1`(`tl_model/deploy/`)을 Go 파이프라인에 배선했다.

**통합 전략(사용자 결정)**: YAMNet 521-class 분류기(`output_0`)는 **건드리지 않는다**. `output_1`(1024 임베딩)만 헤드에 통과시켜 `sigmoid(logit)`을 `class_scores["__scream_head__"]`로 **가산** 주입 — 이미 있는 `__loud_unknown__`과 **동일한 합성 라벨 메커니즘**이다. 결과: YAMNet 재export 없음 → 골든 YAMNet(sha256 134b1567…462c) 불변 → **sed_onnx 골든 불변**.

## 변경 파일

| 파일 | 내용 |
|---|---|
| `go_port/internal/sed/onnx/scream_head_pure.go` | **신규**(tag 무관) `__scream_head__` 라벨·`sigmoid`·`fileSha256`·골든 sha256 상수 |
| `go_port/internal/sed/onnx/scream_head.go` | **신규**(tag onnx) 임베딩[1,1024]→logit[1,1] 헤드 세션 |
| `go_port/internal/sed/onnx/scream_head_golden_test.go` | **신규** parity 골든(run_parity.py 포팅, logit_abs<1e-4) |
| `go_port/testdata/scream_head/parity_vectors.json` | **신규** 골든 입출력 10쌍(임베딩 10×1024) |
| `go_port/internal/sed/onnx/config.go` | `ScreamHeadPath`·`ExpectedModelSha256`·`EmbeddingDim` 필드 |
| `go_port/internal/sed/onnx/model_onnx.go` | 헤드 세션 구성(+sha256 가드)·`findEmbedding`·Predict 주입·Close |
| `go_port/internal/app/backend.go`·`backend_onnx.go` | `ModelSpec.ScreamHeadPath` 배선 + sha256 가드 활성 |
| `go_port/cmd/acu-sed{,-smoke}/main.go` | `--scream-head` 플래그 |
| `.gitignore` | `tl_model/**/*.onnx`(+rknn) 미추적 |
| `tl_model/deploy/**`(텍스트) | 계약 커밋(meta·INTEGRATION·README·parity_vectors·run_parity) |
| `docs/decisions.md` | GD-076 |

## 검증

```
cd go_port && go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...   # 기본(head off 경로 = 오늘과 동일)
CGO_ENABLED=1 go build -tags onnx ./...
SCREAM_HEAD_PATH=<...scream_head_v1.onnx> CGO_ENABLED=1 go test -tags onnx ./internal/sed/onnx/
```

- **기본 게이트 green** — 헤드 미선언 경로가 오늘과 바이트 동일임의 증명. 기존 sed_onnx 골든 불변.
- **헤드 parity green**: 골든 10쌍, **max|Δlogit| = 6.6e-7** ≪ 허용 1e-3. prob·임계 판정도 대조.
- 헤드 모델은 gitignore 자산이라 없으면 **skip**(`SCREAM_HEAD_PATH`로 지정).

### 실증 (-tags onnx, 우리 YAMNet output_1 → 헤드, 실제 Go 파이프라인)

| 클립 | `__scream_head__` (프레임별) |
|---|---|
| scream_1 | 0.993, 0.997, 0.990, 0.997, 0.982 (**매 프레임 top 스코어**) |
| Explosion_1 | 대부분 top-8 미진입, 진입 시 **0.061** |

독립 Python end-to-end(scream 0.98~0.99, explosion 0.065)와 일치 — Go 파이프라인이 재현.

### sha256 feature-parity 가드 실증

다른 YAMNet(`model_fixed_15360.onnx`, sha e1acbc7d…)에 헤드를 붙이면:
```
onnx: scream head requires YAMNet sha256 134b1567…462c, but …/model_fixed_15360.onnx has e1acbc7d… (모델이 교체되면 헤드 임베딩 분포가 어긋난다 …)
```
→ 조용한 정확도 누수 대신 **명시적 에러**로 차단.

## 결정 / 근거

**[GD-076](../decisions.md#gd-076--scream-헤드yamnet-임베딩-전이학습-통합)**. 핵심:

- **2단 parity 방어**: ①parity 벡터 = "헤드가 스스로를 재현하는가"만 잠근다. ②그것만으로는 "런타임 YAMNet이 학습과 같은 임베딩을 내는가"가 안 잠겨 YAMNet 교체 시 **조용히 정확도가 샌다** → sha256 가드가 그 공백을 메운다(에러로).
- **임베딩을 크기(1024)로 식별**: 텐서에 이름이 없고 521/1024/6144가 서로 달라 유일 지목(출력 순서 변화에 견고).
- **자산 정책**: onnx 본체 미추적(`*.onnx` 정책 일관), 텍스트 계약만 커밋.

## 알려진 한계

- **임계값 0.915는 클립 5%FA 프록시**지 FA/hour가 아니다 — 배포 가부는 **020 연속오디오 FA/hour** 전엔 판정 불가(INTEGRATION.md §5, DATA_GAPS G2).
- **Explosion_1이 순간 0.807**까지 오른 프레임 존재(평균 0.065). 폭발음이 순간적으로 비명 임베딩에 근접 — 019 하네스에서 **neg 오탐 주시 대상**(§5-2 "발성 고혼동 네거"와 같은 계열).
- 헤드는 **통합 활성화용**이지 최종 production 아님(발성 고혼동 네거 미포함, 라벨 귀 검증 미완).
- **RKNN 경로 미확인**: `.rknn`(CNN-only) 변환본이 `output_1`을 유지하는지 SDK로 확인 필요(ONNX 조상은 노출). 헤드 RKNN INT16 변환도 후속.
- 헤드는 waveform 백엔드(`onnx`)에만 배선. `logmel-onnx`도 output_1을 노출하지만 이번엔 안 붙임.

## 다음 할 일

- **[019] detect 연결 + 하네스 실측** — `event_detection.yaml`의 `human_scream_shout`에 `__scream_head__` 반영(INTEGRATION.md §3 시작 파라미터: onset 0.824/active 0.915/decay 0.732/idle 0.503/ema 0.55/latch 20 — **시작점이지 확정 아님**). 013 하네스로 scream 5 + neg 클립 전후 비교(그룹 MAX human_distress와의 상호작용 확인). 기준선 재생성 + diff 리뷰.
- **[020] 연속오디오 FA/hour** — 배포 관문. 연속 녹음 데이터 도착 후 착수.
- **RKNN**(후속): `.rknn` output_1 확인 + 헤드 INT16 변환.
