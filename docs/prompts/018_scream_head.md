# 018 — Scream 헤드(YAMNet 임베딩 전이학습) 통합

아래 코드블록 하나를 VS Code Claude Code에 그대로 붙여넣으면 된다. (콜드 스타트 전제 자기완결형)

> **계획 확정 사항 (2026-08-12, 사용자 결정)**: 통합 전략은 **"YAMNet 분류기를 건드리지 않는 2차 합성 클래스"**로 확정.
> YAMNet 521-class 출력(`output_0`)은 불변. `output_1`(1024 임베딩)만 별도 헤드에 통과시켜 그 prob를
> **`__scream_head__` 합성 클래스**로 detect에 주입한다. `__loud_unknown__`이 이미 쓰는 바로 그 패턴이다.
> 이 문서는 **계획 문서**다 — 착수 시점은 사용자 확인 후.

````text
# 작업: Scream 헤드(전이학습) 통합 — YAMNet output_1 임베딩 → 헤드 → __scream_head__ 합성 클래스

너는 PyToGo 리포에서 콜드 스타트로 시작한다. 대화 기억에 의존하지 말고, SSoT는 리포 안의 문서·코드다.

## 오리엔테이션 (무엇을·왜)

남자 비명/고함 인지를 강조하기 위해 **YAMNet 1024-d 임베딩(output_1) 위에 얕은 MLP 헤드**를
전이학습한 모델이 `tl_model/deploy/`에 도착했다(외부 팀 산출물, `scream_head_v1`). YAMNet 자체는
바꾸지 않고, 그 임베딩을 입력으로 받아 P(scream)을 내는 별도 ONNX다.

**확정된 통합 전략(사용자 결정)**: YAMNet 521-class 분류기는 **손대지 않는다**. `output_1`을 헤드에
통과시켜 나온 prob를 **`__scream_head__`라는 2차 합성 클래스**로 detect의 class_scores 맵에 주입한다.
- 이건 이미 있는 `__loud_unknown__`(level_residual 합성 라벨)과 **동일 메커니즘**이다.
- YAMNet 재export 없음 → `model_fixed_b1_15360.onnx`(sha256 134b1567…4777462c) 불변 → sed_onnx 골든 불변.
- opt-in: 헤드 경로를 안 주면 **오늘과 바이트 동일**(GD-070 aggregate_groups, GD-071 speech_fsm과 같은 규율).

## 이미 검증된 것 (2026-08-12, 재확인 불필요하지만 근거로 참조)

- 헤드 자체 parity: `tl_model/deploy/test_vectors/parity_vectors.json` 10쌍을 onnxruntime로 재현 →
  max|Δ| **6.6e-7** ≪ 허용 1e-3. (재현 로직: `tl_model/deploy/test_vectors/run_parity.py`)
- end-to-end: 우리 `model_fixed_b1_15360.onnx`의 output_1 → 헤드 →
  scream_1/3 전 프레임 P 0.98~0.99 점화, Explosion_1(mean 0.065)·glass_1(0.024) 정확히 거부.
- 임베딩 분포 일치: 헤드는 바로 이 골든 YAMNet의 임베딩으로 학습됨(`meta.json.trained_on`).
- 배포 경로: `output_1`(1,1024)은 waveform·logmel-onnx 모델 **둘 다** 노출. Go onnx Model은
  이미 모든 출력을 fetch한다(`model_onnx.go` `for o := range outputs`) — output_1은 지금도 세션이
  가져오는데 버려질 뿐이라 배선 비용이 낮다.

## 먼저 읽을 파일

- CLAUDE.md · docs/handoff.md · docs/decisions.md(다음 GD 번호 확인) ← 절대 규칙·게이트·기록 규칙
- **tl_model/deploy/INTEGRATION.md** ← 헤드 팀이 준 통합 계약(I/O·임계값·FSM 시작 파라미터·한계). 정본.
- tl_model/deploy/models/scream_head_v1.meta.json ← arch·norm folding·threshold·게이트
- tl_model/deploy/test_vectors/{parity_vectors.json, run_parity.py} ← Go 포팅할 parity 기준
- go_port/internal/sed/onnx/model_onnx.go ← waveform 모델 래퍼. output_1 접근 지점(이미 fetch 중)
- go_port/internal/sed/model.go ← `Model.Predict(pcm, sr) map[string]float64` 인터페이스
- go_port/internal/eval/distribution.go ← `RecordingModel` 데코레이터 선례(모델 래핑 패턴)
- go_port/configs/event_detection.yaml ← `__loud_unknown__` 선례(합성 라벨) + human_scream_shout 카테고리
- go_port/internal/detect/detector.go ← 합성 라벨이 class_scores로 들어와 FSM을 구동하는 경로

## 착수 전 계약 확인 (어긋나면 멈추고 사용자에게 확인)

- **YAMNet(output_0 521-class)·detect 코어·기존 골든 전부 불변.** 헤드는 순수 가산이다.
- **헤드 미선언 시 바이트 동일**: 헤드 경로 플래그/설정이 없으면 오늘과 완전히 같은 동작. 기존 골든이 증명.
- Python/src 불변. 기본 빌드 CGO-free(헤드 배선은 `-tags onnx`, 순수 로직은 tag 밖).
- 헤드는 **raw 임베딩을 그대로** 받는다 — 정규화가 헤드 첫 Linear에 folding 돼 있어 **런타임 전처리 금지**
  (INTEGRATION.md §0·meta.json.norm).

## 슬라이스 분할 (이 프롬프트 = 018 = 첫 슬라이스만. 019·020은 후속)

### 018 (이 슬라이스): 헤드 배선 + parity 골든 (CPU, opt-in, detect 미연결)

목표: 헤드를 파이프라인에 물려 `__scream_head__` 스코어를 **생성**하되, detect config에는 아직 안 넣는다
(생성과 연결을 분리해 각 단계를 독립 검증). 실기 튜닝·FSM 연결은 019.

- `internal/sed/onnx`에 헤드 세션 옵션 추가. waveform 모델이 이미 뽑는 output_1을 헤드에 통과 →
  `class_scores["__scream_head__"] = sigmoid(logit)` 주입. logit→prob는 순수 Go(tag 밖) 함수로.
  - 헤드 경로 미지정이면 주입하지 않음(바이트 동일).
  - 헤드 입력 검증: output_1 shape [1,1024] 확인. 다르면 명확한 에러(모델 불일치 조기 발견).
- **parity 골든**: `run_parity.py` 로직을 Go 테스트로 포팅. `parity_vectors.json`을 testdata로 커밋
  (임베딩 10×1024, ~40KB — 텍스트 fixture라 커밋 OK). 허용 `logit_abs < 1e-4`.
  → 헤드 회귀를 Go 쪽에서 잠근다(모델 파일이 바뀌면 이 테스트가 잡는다).
- `app.NewModel`/백엔드 팩토리에 헤드 경로 플래그 배선(`--scream-head <path>` 등). 미지정 = off.
- 새 GD: 헤드 계약(I/O·threshold 출처)·__scream_head__ 주입 방식·opt-in·parity 기준.

**하지 말 것(018 범위 밖)**: detect config 수정, FSM 연결, 임계값 튜닝. 그건 019다.

### 019 (후속): detect 연결 + 하네스 실측

- event_detection.yaml의 `human_scream_shout` 카테고리에 `__scream_head__` 클래스 추가
  (INTEGRATION.md §3 시작 파라미터: onset 0.824 / active 0.915 / decay 0.732 / idle 0.503 / ema 0.55 /
  latch 20 등). ⚠️ **시작점이지 확정 아님**(§3 경고: 짧은 event-crop에선 FSM 이득 미검증).
- 013 하네스로 scream 5클립 + neg 클립 전후 비교(그룹 MAX가 이미 human_distress에 있으니 상호작용 확인).
  detect 골든은 헤드 미선언 경로라 불변.
- 기준선(seed_clips.yaml) 재생성 + diff 리뷰(GD-070 절차와 동일 — 조용히 덮어쓰지 말 것).

### 020 (후속, 데이터 대기): 연속 오디오 FA/hour

- INTEGRATION.md §5·"DATA_GAPS G2"가 못박은 **진짜 배포 관문**. 클립 5%FA(threshold 0.915)는 프록시일 뿐
  시간당 오탐이 아니다. 연속 녹음으로 FA/hour를 재기 전엔 배포 가부 판정 불가.
- 연속 녹음 데이터가 있어야 착수 가능 → 현재 없으니 후행. 발성 고혼동 네거(아이 고함·환호·TV 비명·아기
  울음)가 남은 오탐 주원인(§5-2).

### RKNN (맨 후속): 
- `.rknn`(CNN-only) 변환본이 output_1을 유지하는지 SDK로 확인 + 헤드를 RKNN INT16 변환
  (INTEGRATION.md는 이미 이걸 상정: opset17, Gemm/BatchNorm/Relu 전부 INT16 지원, parity 허용 1e-2).

## 자산 정책 결정 필요 (018에서)

- `scream_head_v1.onnx`(~작음)를 커밋할지 gitignore할지: 기존 정책은 `*.onnx` gitignore(대용량 회피)지만
  헤드는 작고 계약의 일부다. **meta.json·INTEGRATION.md·parity_vectors.json(텍스트)은 커밋**, onnx 본체는
  정책에 맞춰 gitignore + 경로 로딩(GD-021 방식) 권장. 착수 시 확정하고 GD에 남길 것.

## 검증 게이트

```
cd go_port
go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...
CGO_ENABLED=1 go build -tags onnx ./...
```

- 기존 골든 **전부 green**(헤드 미선언 경로 불변의 증명).
- 신규 헤드 parity 테스트 green(벡터 10쌍, logit_abs<1e-4).
- 실증: `-tags onnx`로 scream 클립에서 `__scream_head__` 스코어가 실제로 생성되는지 확인
  (헤드 미연결이라 detect 이벤트는 아직 안 바뀜 — 스코어 생성만 확인).

## 기록 (3종 필수)

1. docs/history/018_scream_head.md 신규 — 한 일 / 변경 파일 / 검증 / 헤드 계약 요약 / 결정(GD) / 한계 / 다음(019).
2. docs/impl_history.md — 인덱스 한 줄.
3. docs/handoff.md "현재 상태" 갱신 — 헤드 배선 추가, 다음 할 일에 019.
4. 새 GD: 위 설계 결정.

## 커밋 (슬라이스)

- 슬라이스 1: 헤드 parity 골든(fixture + Go 테스트) — 실패하는 테스트 먼저면 더 좋다.
- 슬라이스 2: 헤드 세션 배선 + __scream_head__ 주입 + 플래그.
- 슬라이스 3: 문서(history/impl_history/handoff/decisions).

무관한 미추적 파일은 스테이징하지 않는다. 커밋 후 해시 보고.
````
