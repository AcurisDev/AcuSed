# Golden fixture 생성 (Python → Go parity)

Python 원본(`Python/src/acu_sed`)을 **import만** 하여 결정적 시나리오를 돌리고,
Go parity 테스트가 대조할 골든 출력을 만든다. **원본은 수정하지 않는다**(스크립트는 `Python/src` 밖).

## 실행

```bash
# 이 샌드박스/CI: Python 3.10 + numpy 면 그대로
python3 tools/golden/gen_detect_golden.py

# VS Code 등 로컬: conda py310 권장
conda activate py310 && python3 tools/golden/gen_detect_golden.py
```

detect 로직은 순수 float64 파이썬(수치에 numpy 미사용)이라 머신·환경 무관하게 동일 출력이 재현된다.
`acu_sed` import는 numpy를 필요로 하지만(패키지 `__init__` 경유), detect 계산 자체는 numpy를 쓰지 않는다.

## 출력 구조

```
go_port/testdata/detect/
  manifest.json                    시나리오 목록/프레임 수
  <scenario>/
    config.json                    EventDetectionConfig (frozen dataclass → dict). Go가 동일 파라미터로 재현
    input.jsonl                    프레임별 입력 {frame, stream_ts, class_scores, rms_dbfs}
    expected.jsonl                 프레임별 골든 결과 (아래 스키마)
```

### `expected.jsonl` 한 줄 = 한 프레임

```json
{
  "frame": 0,
  "stream_ts": 0.48,
  "class_transitions": [
    {"label":"Siren","category":"test_siren","prev_state":"IDLE","new_state":"ONSET",
     "smoothed_score":0.5,"raw_score":0.5,"stream_ts":0.48}
  ],
  "severity_transition": {
    "prev_level":"NORMAL","new_level":"ATTENTION","aggregate_score":1.0,
    "active_categories":{"test_siren":"ONSET"},"repeat_categories":{},"stream_ts":0.48
  },
  "snapshot": {
    "severity_level":"ATTENTION","aggregate_score":1.0,
    "repeat_categories":{},"class_states":{ ... }
  }
}
```

- `class_transitions`: 그 프레임에 발생한 per-class FSM 전이(없으면 `[]`).
- `severity_transition`: aggregate severity 전이(없으면 `null`).
- `snapshot`: 프레임 종료 시 상태(레벨, aggregate_score, repeat, 비-IDLE class_states). `EventDetector.get_snapshot()` 그대로.

## Go 대조 기준 (test_plan.md §2 L2)

- FSM 상태전이 시퀀스·프레임 **정확히 일치**.
- 수치(smoothed_score, aggregate_score 등) **허용오차 `±1e-4`**.
- `snapshot.aggregate_score`가 프레임별 대조의 주 신호. 갈리면 부동소수 연산 순서·상수부터 의심.

## 현재 시나리오

| scenario | 목적 |
|---|---|
| `siren_gunshot_ramp` | NORMAL→ATTENTION→WARNING→EMERGENCY 상승 + 디케이 하강, 카테고리 간 SUM |
| `emergency_confirm` | `emergency_confirm_steps=2` 지연 확정(pending) |
| `preset_siren_ramp` | 실제 프리셋(`default_emergency_categories`) 광범위 경로 |

## SED+ONNX 골든 (M6, waveform 경로)

`gen_sed_onnx_golden.py`가 Python `OnnxYamnetSedModel`(waveform-input)을 **import만** 하여
결정적 합성 16k mono 웨이브폼을 추론하고 프레임별 `{input pcm, expected class_scores}`를 덤프한다.

```bash
conda activate py310 && python3 tools/golden/gen_sed_onnx_golden.py
```

- **waveform 모델만**(GD-011): `models/model_fixed_b1_15360.onnx`(입력 (1,15360)) + `expected_num_samples=15360` + `force_batch_dim=True` + `aggregation=max` + `class_map=models/yamnet_class_map.csv`. log-mel/RKNN 아님.
- 입력은 **seed 고정 합성 신호**(리샘플/실오디오 비결정성 회피; scipy 불필요).
- 모델 가중치는 gitignore 로컬 아티팩트라, 사용한 **모델 파일명 + sha256**을 `config.json`에 기록한다(재현자가 동일 파일 사용).

출력: `go_port/testdata/sed_onnx/<scenario>/{config.json, input.jsonl, expected.jsonl}` + `manifest.json`.
`input.jsonl`=`{frame, sample_rate_hz, pcm[]}`, `expected.jsonl`=`{frame, class_scores{}}`(521 클래스).

### Go 대조

`go test -tags onnx`(CGO + onnxruntime_go)로 `internal/sed/onnx` parity 테스트가 대조한다.
ORT 공유 라이브러리는 env로 지정, 없으면 skip:

```bash
ORT_DYLIB_PATH=/path/to/libonnxruntime.dylib CGO_ENABLED=1 \
  go test -tags onnx ./internal/sed/onnx/
```

판정: class_scores **±1e-4**(GD-009). Python과 동일 ORT면 실측 **비트 일치**. 바인딩 버전은 ORT의
`ORT_API_VERSION`과 맞춰야 함(ORT 1.22 ↔ onnxruntime_go v1.22.0).

| scenario | 목적 |
|---|---|
| `exact_15360` | 정확히 window 길이(pad/trim 없음) 추론 parity |
| `pad_8000` | 짧은 입력 → 15360으로 pad 후 추론 parity |
