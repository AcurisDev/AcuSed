# Ambarella 자산 목록

- 상태: active
- 갱신: 2026-11-27
- 범위: platforms/ambarella/assets/ (git 제외, GD-096)

`assets/`는 git에 없다. 아래 파일을 아래 출처에서 복사해 두고 해시로 확인한다. `make_bundle.sh`가 이 폴더를 묶음에 넣는다.

| 파일 | 크기 | md5 |
|---|---|---|
| `lib/libonnxruntime.so.1.25.1` | 18M | `97a06a56c4a8ade052e18f849ac9a84e` |
| `models/iitp_model.labels.json` | 12K | `bcb05a3b5e380bf46f57eca54fa77fef` |
| `models/iitp_model.onnx` | 704K | `a569a61fcc18547424bb84d8043263e8` |
| `models/model_fixed_b1_15360.onnx` | 15M | `15a75b28ae433ad920cbfec30b3f5d8e` |
| `models/scream_head_v1.onnx` | 1.1M | `01f5e4f32583f89354cf4c084a7c186b` |
| `models/yamnet_class_map.csv` | 16K | `3c6098fe90575edb5915864da2fbf1d9` |

| 파일 | 출처 |
|---|---|
| `models/*` | 맥과 같은 파일(해시 동일) — `platforms/mac/ASSETS.md` |
| `lib/libonnxruntime.so.1.25.1` | 개발보드 Python 가상환경의 onnxruntime 1.25.1 휠에서 꺼낸 linux/aarch64 라이브러리(history 033). 의존: libc·libm·libdl·librt·libpthread·libstdc++·libgcc_s, 요구 GLIBC_2.27·GLIBCXX_3.4.21. C API 22 하위호환 |

나중에 플랫폼 전용 백엔드(CVflow 등)를 붙이면 그 모델·라이브러리도 여기에 둔다(GD-095).
