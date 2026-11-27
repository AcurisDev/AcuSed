# 맥 자산 목록

- 상태: active
- 갱신: 2026-11-27
- 범위: platforms/mac/assets/ (git 제외, GD-096)

`assets/`는 git에 없다. 아래 파일을 아래 출처에서 복사해 두고 해시로 확인한다(`md5 -q 파일`).

| 파일 | 크기 | md5 |
|---|---|---|
| `lib/libonnxruntime.dylib` | 21M | `c30c97fdbe002217f90635fb28bad54f` |
| `models/iitp_model.labels.json` | 12K | `bcb05a3b5e380bf46f57eca54fa77fef` |
| `models/iitp_model.onnx` | 704K | `a569a61fcc18547424bb84d8043263e8` |
| `models/model_fixed_b1_15360.onnx` | 15M | `15a75b28ae433ad920cbfec30b3f5d8e` |
| `models/scream_head_v1.onnx` | 1.1M | `01f5e4f32583f89354cf4c084a7c186b` |
| `models/yamnet_class_map.csv` | 16K | `3c6098fe90575edb5915864da2fbf1d9` |

| 파일 | 출처 |
|---|---|
| `models/model_fixed_b1_15360.onnx` · `yamnet_class_map.csv` | Python 참조 원본 `Python/src/models/` (YAMNet 파형 입력, 고정 길이 15360, 배치 1) |
| `models/iitp_model.onnx` · `iitp_model.labels.json` | `Python/src/models/` (음성 키워드 인식) |
| `models/scream_head_v1.onnx` | `tl_model/deploy/models/` (비명 전용 헤드, GD-076) |
| `lib/libonnxruntime.dylib` | onnxruntime 1.22.2 Python 휠의 `onnxruntime/capi/libonnxruntime.1.22.2.dylib` (이름만 바꿔 복사). 엔진(onnxruntime_go v1.22)은 C API 22를 요청한다 |
