# scream_head_v1 — 배포 패키지

기존 ONNX SED 앱의 YAMNet 뒤에 삽입하는 **비명 탐지 헤드**. YAMNet 1024-d 임베딩 →
scream 확률. Mac에서 Go 런타임에 통합해 검증하기 위한 자립형 패키지.

## 구성

```
deploy/
├─ README.md                        이 파일
├─ INTEGRATION.md                   🔴 통합 가이드 (먼저 읽을 것) — 파이프라인·I/O·FSM·한계
├─ models/
│  ├─ scream_head_v1.onnx           헤드 (1.2MB, 정규화 folding됨, static [1,1024])
│  └─ scream_head_v1.meta.json      입출력 계약·임계값(0.915)·게이트 결과
└─ test_vectors/
   ├─ parity_vectors.json           골든 I/O 10쌍 (scream/neg) — 통합 정합 검증용
   └─ run_parity.py                 레퍼런스 검증기 (Python/onnxruntime)
```

## 빠른 시작

1. **`INTEGRATION.md` 읽기** — 특히 §1 Feature Parity 전제(런타임 YAMNet이 골든과
   같은 임베딩을 내야 함)와 §2 I/O 계약.
2. **헤드 삽입**: YAMNet `output_1`(raw 1024) → `scream_head_v1.onnx` → `logit`.
   `prob = sigmoid(logit)`, `prob ≥ 0.915` 면 scream 프레임. **정규화 직접 하지 말 것**(folding됨).
3. **정합 검증**: `parity_vectors.json`의 embedding을 넣어 `expected_logit`과 tolerance
   내인지 확인. `run_parity.py`가 레퍼런스(Go 포팅해 대조).
4. **FSM 연결**: 프레임 prob를 `human_scream_shout` Screaming FSM에 투입(§3 파라미터).
5. **다음 관문**: 연속 오디오로 **FA/hour 측정**(§5). 이 헤드를 앱에 꽂는 첫 목적이 그 측정이다.

## 이 버전의 성격

- ✅ 실측 통과: test recall 0.901, torch↔onnxruntime parity 9.5e-6, RKNN 지원 연산만.
- ✅ 생활소음(가전·룸톤·도심) 오탐 대폭 감소(neg_batch1 반영).
- ⚠️ **통합 활성화용 v1**: 임계값은 프록시(클립 FA), 발성 고혼동 네거는 미반영.
  최종 배포 판정은 FA/hour(연속 오디오) 확보 후. 상세 `INTEGRATION.md §5`.
