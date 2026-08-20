# scream_head_v1 — SED 런타임 통합 가이드

대상: Go 기반 SED 런타임 팀. 이 헤드는 기존 YAMNet 뒤에 붙어 **비명(scream) 탐지**
정밀도를 높이는 얕은 분류기다. YAMNet은 그대로 두고, 그 1024-d 임베딩을 입력으로 받는다.

---

## 0. 한눈에

```
 [오디오 16k mono]
      │  0.96s(15,360) 윈도우 · 0.48s(7,680) hop 슬라이딩   ← 기존 앱 로직 그대로
      ▼
 [YAMNet ONNX]  (골든 model_fixed_b1_15360, sha256 134b1567…4777462c)
      │  output_1 = raw 1024-d 임베딩  (프레임당 1개)
      ▼
 [scream_head_v1.onnx]   ← 이번에 추가하는 것
      │  logit (float, 프레임당 1개)
      ▼
   prob = sigmoid(logit)
      │  prob ≥ 0.915 → "scream 프레임"
      ▼
 [human_scream_shout FSM]  (EMA + latch, 기존 event_detection.yaml 구조)
      ▼
   이벤트 (onset/active/decay)
```

**핵심**: 헤드는 **raw 임베딩을 그대로** 받는다. 정규화(전역평균 제거)는 헤드 안에
이미 folding 되어 있으므로 **런타임에서 별도 전처리 금지**.

---

## 1. 전제조건 — Feature Parity (⚠️ 반드시)

헤드는 **골든 YAMNet `model_fixed_b1_15360.onnx`(sha256 `134b15677f76f231ab0a4e92476f4e6712a2ef29968a2396c06a51b04777462c`)**
가 만든 임베딩으로 학습됐다. 런타임 YAMNet이 이와 **다른 임베딩을 내면 헤드는 학습하지 않은
분포를 보게 되어 정확도가 샌다.**

- 런타임이 쓰는 YAMNet(waveform 통짜 or `model_logmel_in_96x64`)이 **동일 프레이밍·전처리**로
  `output_1`(1024) 를 내는지 확인. 프레이밍: 0.96s 윈도우, 0.48s hop, 각 윈도우 15,360 실오디오
  투입(15,600 zero-pad는 그래프 내부). 동적 `model.onnx`(연속 STFT)는 **금지**(런타임과 ~15% 어긋남).
- 확신이 없으면 같은 오디오 한 클립을 (a) 런타임 경로 (b) 골든 경로에 넣어 임베딩
  `max|diff| < 1e-4` 를 먼저 확인할 것.

---

## 2. I/O 계약

| | |
|---|---|
| **입력** | `embedding` : float32 `[1, 1024]` — YAMNet `output_1` **그대로**(정규화 X) |
| **출력** | `logit` : float32 `[1, 1]` — sigmoid 전 값 |
| **확률** | `prob = 1 / (1 + exp(-logit))` = P(scream) |
| **판정** | `prob ≥ threshold(0.915)` → scream 프레임 |
| **배치** | static shape `[1,1024]` (RKNN 정적 요구). 프레임마다 1회 호출 |
| opset | 17. 연산자 = `Gemm, BatchNormalization, Relu` (전부 RKNN INT16 지원) |

임계값 `0.915`, norm folding 여부 등은 `models/scream_head_v1.meta.json`에 있다.

---

## 3. FSM 연결 (이벤트 층위)

헤드의 프레임 `prob`를 기존 `human_scream_shout`의 **Screaming FSM 입력 신호로** 넣는다
(지금까지 YAMNet 521-class 점수로 구동하던 자리를 헤드 `prob`로 교체).

시작 파라미터 (헤드 스케일로 재보정한 Screaming 구조, base T=0.915):

```yaml
human_scream_shout / Screaming:
  ema_alpha:          0.55
  peak_hold_gamma:    0.85
  onset_threshold:    0.824   # 0.90 * T
  active_threshold:   0.915   # T
  decay_threshold:    0.732   # 0.80 * T
  idle_threshold:     0.503   # 0.55 * T
  onset_hold_steps:   1
  decay_hold_steps:   4
  recent_latch_steps: 20
```

⚠️ **이 값은 시작점이지 확정이 아니다.** 짧은 event-crop 데이터에서 이벤트 FSM은 오탐을
줄이지 못했다(측정치, `BASELINE_FINDINGS §4-2`). FSM의 실제 이득(연속 배경에서 순간 튐 억제)은
**연속 오디오(§5)** 에서만 재보정 가능하다.

---

## 4. 통합 검증 (parity 자체검증)

`test_vectors/parity_vectors.json` 에 골든 입출력 10쌍(scream/neg 스펙트럼)이 있다.
Go/RKNN 통합 후 **같은 embedding을 넣어 같은 logit이 나오는지** 대조하라.

- 허용오차: ONNX/onnxruntime `< 1e-4`. **RKNN INT16은 양자화로 커지니 `logit_abs ≈ 1e-2` 권장**
  (양자화 후 prob·임계 판정이 뒤집히지 않는지가 진짜 기준).
- 레퍼런스: `test_vectors/run_parity.py` (Python/onnxruntime). 이 로직을 Go로 포팅해 대조.
- 기대 스펙트럼: scream 정점 프레임 prob 0.93~0.98, 약한 scream 0.3~0.7, neg(sigh/laughter/snort 등) < 0.1.

---

## 5. 운용상 한계 (배포 판정 전 반드시 인지)

1. **임계값 0.915는 프록시다.** 짧은 클립의 네거 5% FA 지점일 뿐, **시간당 오탐(FA/hour)이 아니다.**
   실배포 가부는 연속 오디오로 FA/hour를 재기 전엔 판정 불가(`DATA_GAPS.md` G2).
   → 통합 후 **연속 녹음으로 FA/hour 측정**이 다음 관문. 그게 이 헤드를 앱에 꽂는 첫 목적이다.
2. **scream_head_v1은 통합 활성화용**이지 최종 production이 아니다. 아직 안 들어간 데이터:
   발성 고혼동 네거(아이 고함·환호·TV 비명·아기 울음). 이게 남은 낯선-도메인 오탐의 주원인.
3. 라벨이 귀로 검증된 적 없음(`review_status=pending`) — 소폭 라벨 노이즈 가능.

---

## 6. 버전 / 재현

- 학습: `split_v3` train + `neg_batch1`(commercial_ok=true) · B1 MLP[256,128] · test recall 0.901.
- 게이트: fold Δlogit 7.6e-6 / torch↔ort 9.5e-6 / 미지원 연산 0.
- 재현 코드(런타임 저장소 `sed/post_model`): `src/export_head.py`(export), `src/build_deploy.py`(패키지).
- 개선판(v2) 조건: 발성 네거(G1) 도착 → `measure_batch.py`로 발성 지층 기울기 측정 → 재학습·재export.
