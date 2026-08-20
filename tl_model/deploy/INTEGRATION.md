# multilabel_head_v1 — SED 런타임 통합 가이드 (자립형)

대상: Go 기반 SED 런타임 팀. 이 헤드는 기존 YAMNet **뒤에** 붙어 **사람 위험/고통 사운드
6종을 동시 탐지**하는 얕은 다중라벨 분류기다. YAMNet은 건드리지 않고, 그 **1024-d 임베딩**만
입력으로 받아 **6개 클래스의 확률**을 낸다.

> **이 문서 하나로 통합이 끝나도록** 작성했다. 상세 수치는 `models/multilabel_head_v1.meta.json`.
> **다중라벨(6클래스) 버전**이다. (이전 binary scream 버전은 저장소 `backup/scream_binary_v1/`.)

## 클래스 (출력 순서 고정)

| idx | 클래스 | 성격 | 신뢰도 |
|---|---|---|---|
| 0 | `scream` (비명·고함) | 위험 | ✅ 높음 (recall 0.93) |
| 1 | `pain` (통증·신음) | 위험 | ⚠️ 낮음 (0.53, 데이터 얇음) |
| 2 | `crying` (울음) | 위험 | ⚠️ 낮음 (0.67) |
| 3 | `gasp` (헐떡임·질식) | 위험 | 🔴 낮음 (0.26) |
| 4 | `cough_sneeze` (기침·재채기) | 혼동/건강 | ✅ 무난 (0.73) |
| 5 | `laughter` (웃음) | 혼동(위험 아님) | ✅ 높음 (0.86) |

⚠️ **pain/crying/gasp는 학습 클립이 얇아(각 ~130개) recall이 낮다 → 현재는 참고용.**
`scream/laughter/cough_sneeze`만 신뢰 가능. cough/laughter는 위험이 아니라 **혼동원을 명시
모델링**한 것(위험 클래스 오탐을 줄이려는 목적). 데이터 보강 후 v2에서 얇은 클래스 개선 예정.

---

## 0. 한눈에 — 파이프라인

```
 [오디오 16k mono]
      │  0.96s(15,360 sample) 윈도우 · 0.48s(7,680) hop 슬라이딩   ← 기존 SED 로직 그대로
      ▼
 [YAMNet ONNX]   (SED가 이미 돌리는 그 YAMNet — 아래 §1)
      │  ★ output_1 = raw 1024-d 임베딩  (프레임당 1개)   ← 이걸 tap
      ▼
 [multilabel_head_v1.onnx]   ← 추가하는 것 (입력 [1,1024] → 출력 logits [1,6])
      │  logits[6] (float32)
      ▼
   prob[c] = sigmoid(logits[c]),  c = 0..5
      │  prob[c] ≥ thresholds[c] → 클래스 c 프레임
      ▼
 [카테고리별 FSM]   (scream→human_scream_shout, pain→human_pain_groan, …, §4)
      ▼
   클래스별 이벤트 (onset / active / decay)
```

**절대 규칙 2개:**
1. 헤드에는 **raw 임베딩을 그대로** 넣는다. 정규화는 **헤드 첫 레이어에 folding**되어 있으므로
   런타임에서 **어떤 전처리도 하지 마라**.
2. YAMNet은 **동적 `model.onnx`가 아니라** 고정 15,360 입력 골든을 써야 한다(§1).

---

## 1. 전제조건 — Feature Parity (가장 중요)

헤드는 **골든 YAMNet**이 만든 임베딩으로 학습됐다:
```
golden: model_fixed_b1_15360.onnx
sha256: 134b15677f76f231ab0a4e92476f4e6712a2ef29968a2396c06a51b04777462c
```
런타임 YAMNet이 다른 임베딩을 내면 헤드는 학습한 적 없는 분포를 보게 되어 정확도가 샌다.

### 1.1 SED YAMNet이 학습과 동일하면 (확인된 경우)
임베딩 파리티가 **구조적으로 보장**된다. 남은 건 **output_1을 tap 하는 것**뿐(두 경로 비교 생략 가능).

### 1.2 ★ output_1(1024 임베딩)을 tap 하라
YAMNet ONNX는 보통 출력을 2개 낸다: **`output_1`=1024 임베딩**(헤드가 필요) / 521-class 점수.
SED가 521만 읽고 있으면, YAMNet 추론에서 **shape `[…,1024]`인 출력을 하나 더 읽도록 배선 추가**.
모델 변경이 아니라 이미 있는 출력 노드 하나를 더 꺼내는 것.

### 1.3 프레이밍 (같은 YAMNet이면 자동)
0.96s(15,360) 윈도우 · 0.48s(7,680) hop. 각 윈도우 15,360 실오디오(15,600 pad는 그래프 내부).

---

## 2. 헤드 로드 & 실행

### 2.1 I/O 계약
| | |
|---|---|
| 모델 | `models/multilabel_head_v1.onnx` (opset 17) |
| **입력** | 이름 `embedding`, float32, shape **`[1, 1024]`** — YAMNet output_1 **그대로** |
| **출력** | 이름 `logits`, float32, shape **`[1, 6]`** — sigmoid 전, 클래스 순서=위 표 |
| 확률 | `prob[c] = 1/(1+exp(-logits[c]))`, c=0..5 |
| 판정 | `prob[c] ≥ thresholds[c]` → 클래스 c 프레임 (임계 아래) |
| 연산자 | `Gemm, BatchNormalization, Relu` (RKNN INT16 지원, 미지원 0) |
| shape | static `[1,1024]→[1,6]`. 프레임마다 1회 호출 |

**클래스별 임계값** (`meta.json`의 `thresholds_val5pctFA`):
```
scream 0.896 · pain 0.934 · crying 0.887 · gasp 0.930 · cough_sneeze 0.905 · laughter 0.925
```

### 2.2 Go 의사코드 (onnxruntime-go 기준)
```go
classes    := []string{"scream","pain","crying","gasp","cough_sneeze","laughter"}
thresholds := []float32{0.896, 0.934, 0.887, 0.930, 0.905, 0.925}
head := ort.NewSession("models/multilabel_head_v1.onnx")   // in "embedding", out "logits"

func scoreFrame(emb []float32) []float32 {          // emb = YAMNet output_1, 길이 1024
    // ⚠️ 정규화 금지 — folding됨. emb 그대로.
    in := ort.NewTensor([]int64{1, 1024}, emb)
    out := head.Run(map[string]ort.Value{"embedding": in})
    logits := out["logits"].Data().([]float32)       // 길이 6
    probs := make([]float32, 6)
    for i := range logits { probs[i] = 1.0/(1.0+float32(math.Exp(float64(-logits[i])))) }
    return probs
}

probs := scoreFrame(emb)
for i, p := range probs {
    if p >= thresholds[i] { /* classes[i] 프레임 → 해당 FSM 입력(§4) */ }
}
```
> 계약만 지키면 바인딩 무관: `[1,1024] float32 in → [1,6] float32 out`, 그 뒤 클래스별 sigmoid.

### 2.3 CM3 NPU(RKNN)
헤드가 작아 CPU onnxruntime으로 먼저 검증 후 NPU로. onnx→RKNN INT16 변환(입력 `[1,1024]` 고정),
캘리브레이션 = `test_vectors/parity_vectors.json`의 embedding, 변환 후 §3 재검증. BN은 Gemm에 자동 fuse.

---

## 3. 통합 검증 — parity 자체검증 (반드시)

`test_vectors/parity_vectors.json` = 골든 입출력 15개(전 클래스 + 네거). 각 `embedding`을 넣어
`logits[6]`이 `expected_logits`와 tol 내인지 확인:
- onnxruntime(fp32): **< 1e-4**
- **RKNN INT16: ~1e-2** — prob이 클래스별 임계 기준으로 뒤집히지 않는지가 진짜 기준.

레퍼런스: `test_vectors/run_parity.py` (Python/onnxruntime). Go로 포팅해 대조하면 배선 검증 완료.
(Python 있으면 `python run_parity.py`로 바로 실행.)

---

## 4. FSM 연결 (클래스 → 런타임 카테고리)

각 클래스 `prob`를 대응하는 **런타임 카테고리 FSM 입력**으로 넣는다(521-class 점수 대신 헤드 prob):

| 클래스 | 런타임 카테고리 | 위험(severity 에스컬레이션) |
|---|---|---|
| scream | `human_scream_shout` | ✅ |
| pain | `human_pain_groan` | ✅ |
| crying | `human_crying_wailing` | ✅ |
| gasp | `human_respiratory` (또는 별도 헐떡임) | ✅ |
| cough_sneeze | `human_respiratory` (정보성) | ❌ 위험 아님 |
| laughter | `human_laughter` (정보성) | ❌ 위험 아님 |

FSM 파라미터는 각 카테고리별로 **헤드 임계값(위 §2.1)을 base T**로 스케일:
`onset=0.9T · active=T · decay=0.8T · idle=0.55T`, `ema_alpha 0.55 · peak_hold 0.85 ·
decay_hold 4 · latch 20` (Screaming 구조 유지).

⚠️ **시작점이지 확정 아님.** 짧은 event-crop에선 이벤트 FSM이 오탐을 못 줄였다(측정치). 실제 이득은
연속 오디오에서만 재보정 가능. **cough/laughter는 severity에 안 태운다**(혼동 억제/정보용).

---

## 5. 운용상 한계 (반드시 인지)

1. **임계값은 프록시**(클립 5%FA)지 FA/hour가 아니다. 실배포 가부는 **연속 오디오 FA/hour** 전엔 판정 불가.
   통합 후 연속 녹음으로 클래스별 FA/hour 측정이 다음 관문.
2. **pain/crying/gasp는 학습 클립 부족으로 recall 낮음**(0.26~0.67, test 27~32개라 CI ±18%p).
   현재는 참고용. 이건 증강·튜닝으로 안 되고 **실데이터 수집**만이 해결(측정으로 확인됨).
3. `scream/laughter/cough_sneeze`가 신뢰 가능 구간. cough/laughter는 위험 아님(혼동 모델링).
4. 라벨 귀검증 안 됨(`review_status=pending`) — 소폭 라벨 노이즈 가능.

---

## 6. 통합 체크리스트

- [ ] SED YAMNet이 골든과 동일 모델/프레이밍인지 확인 (동일이면 파리티 OK)
- [ ] YAMNet 추론에서 **output_1(shape […,1024]) tap** 추가
- [ ] `multilabel_head_v1.onnx` 로드 (입력 `embedding`[1,1024] → 출력 `logits`[1,6])
- [ ] 프레임마다 raw 임베딩 → 헤드 → `prob[c]=sigmoid(logits[c])` (**정규화 금지**)
- [ ] `parity_vectors.json` 15개로 parity 검증 (onnxruntime <1e-4)
- [ ] (NPU) onnx→RKNN INT16 변환 후 parity 재검증 (~1e-2)
- [ ] 클래스별 `prob[c] ≥ thresholds[c]` 판정 → 각 런타임 카테고리 FSM 입력 (§4)
- [ ] cough/laughter는 severity 에스컬레이션에서 제외
- [ ] 연속 오디오로 **클래스별 FA/hour 측정**

---

## 7. 버전 / 재현

- 모델: `multilabel_head_v1` · B1 MLP[256,128] 6-out · 학습 `sed_multilabel_v1` split_ml train(peak±2, no aug).
- 게이트: fold Δ 3.8e-6 / torch↔ort 5.7e-6 / RKNN 미지원 연산 0.
- 재현(런타임 저장소 `sed/post_model`): `src/{build_multilabel,build_split_ml,train_multilabel,export_head_ml,build_deploy_ml}.py`.
- v2(개선): 위험 클래스(pain/crying/gasp) 실데이터 수집 → 재학습·재export.
