# multilabel_head_v1 — 배포 패키지 (SED 통합용)

기존 ONNX SED 앱의 **YAMNet 뒤에 삽입하는 다중라벨 헤드**. YAMNet 1024-d 임베딩 →
**사람 위험/고통 사운드 6종의 확률**. 이 폴더를 **통째로 복사**해 SED(Go)에서 쓴다.

> **다중라벨(6클래스) 버전.** 이전 binary scream은 저장소 `backup/scream_binary_v1/`에 보존.

## 클래스 (출력 순서 고정, 0~5)

`scream` · `pain` · `crying` · `gasp` · `cough_sneeze` · `laughter`

- **위험**(FSM severity 에스컬레이션): scream, pain, crying, gasp
- **혼동/정보**(위험 아님): cough_sneeze, laughter — 위험 클래스 오탐 억제용 명시 모델링
- ⚠️ **pain/crying/gasp는 데이터가 얇아 recall 낮음(참고용)**. scream/laughter/cough만 신뢰 가능.

## 폴더 구성

```
deploy/
├─ README.md                          이 파일
├─ INTEGRATION.md                     🔴 통합 가이드 (자립형) — 먼저·끝까지 읽을 것
├─ models/
│  ├─ multilabel_head_v1.onnx         헤드 (정규화 folding됨, static [1,1024]→[1,6])
│  └─ multilabel_head_v1.meta.json    클래스·클래스별 임계값·recall·게이트
└─ test_vectors/
   ├─ parity_vectors.json             골든 입출력 15개 (전 클래스+네거) — 통합 검증용
   └─ run_parity.py                   레퍼런스 검증기 (Python/onnxruntime)
```

## 30초 요약

```
YAMNet output_1 (raw 1024) ──▶ multilabel_head_v1.onnx ──▶ logits[6]
                                                              │
       prob[c]=sigmoid(logits[c]),  prob[c] ≥ thresholds[c] → 클래스 c ──▶ 카테고리별 FSM
```

- **입력**: YAMNet `output_1`(1024) **그대로**. ⚠️ **정규화 직접 하지 말 것**(folding됨).
- **출력**: `logits[6]` → 클래스별 `prob=sigmoid`. 클래스별 임계값은 meta에.
- **전제**: SED YAMNet이 학습과 **동일 모델**이면 파리티 자동 충족 → **output_1만 tap**.

## 빠른 시작 (자세히는 INTEGRATION.md)

1. **YAMNet output_1 tap** — 521-class만 읽고 있으면 shape `[…,1024]` 출력을 하나 더 읽게 배선.
2. **헤드 로드** — `models/multilabel_head_v1.onnx` (입력 `embedding`[1,1024] → 출력 `logits`[1,6]).
3. **프레임 실행** — raw 임베딩 → 헤드 → 클래스별 `prob=sigmoid(logits)`.
4. **parity 검증** — `test_vectors/parity_vectors.json` 15개로 대조 (onnxruntime <1e-4 / RKNN ~1e-2).
5. **FSM 연결** — 각 클래스 prob를 대응 카테고리 FSM에 (scream→human_scream_shout 등, INTEGRATION.md §4).
   cough/laughter는 severity 제외.
6. **FA/hour 측정** — 연속 오디오로 클래스별 시간당 오탐 (배포 가부의 실제 관문).

## 클래스별 임계값 (meta.json)

```
scream 0.896 · pain 0.934 · crying 0.887 · gasp 0.930 · cough_sneeze 0.905 · laughter 0.925
```

## 이 버전의 성격

- ✅ 게이트 통과: torch↔onnxruntime parity 5.7e-6, RKNN 지원 연산만(Gemm/BN/Relu).
- ✅ scream 0.93 / laughter 0.86 / cough 0.73 신뢰 가능.
- ⚠️ **pain/crying/gasp 낮음(0.26~0.67)** — 실데이터 수집 후 v2 개선. 임계값은 프록시.
  최종 배포 판정은 **FA/hour(연속 오디오)** 확보 후. 상세 `INTEGRATION.md §5`.
