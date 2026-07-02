# Phase 1 실환경 검증 (waveform ONNX end-to-end)

CGO/ORT 없이 골든으로만 확인하던 ONNX 경로를 **실제 ORT 1.22 + 실제 wav**로 end-to-end 구동하고,
Python 레퍼런스와 이벤트 시퀀스를 대조(GD-009 ±1e-4, 상태전이 프레임 일치)하며 성능·엣지·누수를 확정한 기록.
새 기능이 아니라 **확정/측정**이 목적. 모델/wav는 리포 미포함(GD-021) — 경로/env로 주입.

날짜: 2026-07-02 / 머신: Apple M1 Pro (10 core, CPUExecutionProvider).

---

## 1. 실행 환경 셋업

- **ORT C 라이브러리(1.22.x)**: pip `onnxruntime==1.22.2`에 동봉된 것을 사용.
  - 예: `/Users/<u>/miniconda3/envs/py310/lib/python3.10/site-packages/onnxruntime/capi/libonnxruntime.1.22.2.dylib`
  - env로 주입: `export ORT_DYLIB_PATH=<위 경로>`
  - **버전 핀(GD-012)**: `onnxruntime_go` 버전의 `ORT_API_VERSION`이 ORT와 일치해야 함. ORT 1.22 ↔ `onnxruntime_go v1.22.0`.
- **빌드**: `cd go_port && CGO_ENABLED=1 go build -tags onnx ./...` (cc/clang 필요).
- **16kHz mono wav fixture**: FileSource는 16k mono 요구(GD-019). 다른 포맷은 **엔진 밖에서 오프라인 변환**:
  ```bash
  ffmpeg -y -i <src.wav> -ac 1 -ar 16000 -sample_fmt s16 <out_16k.wav>
  ```
  검증엔 `Python/src/sample_sound/Explosion_2.wav`(48k stereo, 12.07s) → 16k mono 변환(24 windows) 사용.
- **conda py310**: 레퍼런스 생성용(`onnxruntime`, `soundfile`). `conda activate py310`.

## 2. end-to-end 구동 (Go 러너)

```bash
ORT_DYLIB_PATH=<lib> ./acu-sed-smoke \
  --wav <out_16k.wav> --backend onnx \
  --model Python/src/models/model_fixed_b1_15360.onnx \
  --class-map Python/src/models/yamnet_class_map.csv \
  --config Python/src/configs/event_detection.yaml \
  --ring-buffer-seconds 13 --max-windows 24 --out go_events.jsonl
```

파이프라인: FileSource → input → RingBuffer → sed.Run(**waveform ONNX**) → sed_score → detect 스테이지 → event_output(JSONL).
결과 요약(explosion2, 24 windows): `sed_score=24 class_event=19 severity_change=3 severity_status=21 yamnet_scores=24 final=WARNING`.

> **waveform 경로 강제(GD-011)**: 모델은 `model_fixed_b1_15360.onnx`(그래프 내부 FFT), `expected_num_samples=15360`,
> `force_batch_dim=true`, `aggregation=max`. Python smoke의 기본 log-mel 경로가 아니다.

## 3. Python 레퍼런스 대조 (apples-to-apples)

레퍼런스는 **동일 wav·동일 모델·동일 config**로, 실제 SSoT 컴포넌트(`OnnxYamnetSedModel`, `compute_audio_levels`,
`run_event_detection_thread`, `normalize_message`, `load_config_from_yaml`)를 import만 하여 생성. Go `sed.Run`과 동일한
슬라이딩 윈도우(W=15360, H=7680, window k = x[kH:kH+W])만 재현.

```bash
conda activate py310 && python3 tools/validate/gen_sed_onnx_reference.py \
  --wav <out_16k.wav> --model Python/src/models/model_fixed_b1_15360.onnx \
  --class-map Python/src/models/yamnet_class_map.csv \
  --config Python/src/configs/event_detection.yaml --out-dir ref/
python3 tools/validate/compare_events.py go_events.jsonl ref/events.jsonl
```

**결과: `PARITY OK` — 43개 non-yamnet 이벤트(class_event/severity_change/severity_status) + 24 yamnet 프레임 모두 ±1e-4 내 일치. 최대 수치차 3.77e-6.**

- class_event/severity_change/severity_status의 **상태전이 프레임·라벨·카테고리·레벨 정확 일치**.
- sed_score class_scores는 ONNX 비트 일치(M6에서 max diff 0 확인). yamnet_scores top-8도 값 일치.
- 최대 수치차 ~3.77e-6은 `severity_status.aggregate`·`__loud_unknown__`(level_residual)에서 발생 → **§5 원인 규명** 참조. GD-009(±1e-4) 이내라 parity 유지, 완화 아님.

## 4. 성능 측정 (M1 Pro CPU)

| 항목 | 값 |
|---|---|
| per-window ONNX 추론 지연 | **2.49 ms** (`TestOnnxInferenceLatency`, warm 3 / iter 30) |
| hop(0.48s) 대비 RTF | **0.0052** (≈192× 실시간 여유) |
| end-to-end 벽시계(24 windows=12.07s audio, 모델 로드 포함) | **0.11–0.12 s** |
| 큐 드롭(sed_score/event_output) | 0 (ring≥길이, cap 충분) |

RTF ≪ 1 → M1 Pro CPU에서 실시간 대비 큰 여유. 타깃(예: arm64 SBC)에서는 재측정 필요(후속).
`lag_s`는 unpaced 파일 리플레이에선 realtime 지표가 아님(전체 데이터가 즉시 존재) — 실기/realtime 페이싱에서 측정 대상(후속).

## 5. 발견 & 하드닝

### F1 (운영): 파일 리플레이 시 `ring-buffer-seconds ≥ 파일 길이` 필요 — **수정됨**
- FileSource는 realtime 페이싱이 없어 전체 오디오를 즉시 링에 쏟는다. `ring(기본 10s) < 파일(12s)`이면
  링이 overwrite → SED가 뒤처져 resync·초반 윈도우 스킵(24→19 windows, 첫 이벤트 stream_ts 비정렬).
- **이식 로직 버그 아님**(ONNX/detect는 정상). 파일 리플레이의 타이밍 특성.
- 하드닝: `FileSource.DurationSeconds()` 추가 + 러너가 `ring < 파일길이`면 **경고 로그**. `--ring-buffer-seconds 13`으로 해결 → 24 windows·parity 일치. (realtime 페이싱은 범위 밖/후속.)

### F2 (수치): `ComputeLevels` rms가 numpy와 ~1e-6 차이 — **허용오차 내, 문서화**
- Go `ComputeLevels`는 float32 **순차 합산**, numpy `np.mean(dtype=float32)`은 **pairwise 합산** → 15360 샘플에서 rms가 ~1e-6 다르다.
- 이 rms_dbfs가 level_gate weight·level_residual(`__loud_unknown__`)에 들어가 aggregate에 ~3.77e-6 전파.
- **모든 상태전이(프레임/상태/레벨)는 동일**, GD-009(±1e-4) 이내 → parity 유지. 완화가 아니라 원인 규명 완료.
- 필요 시 pairwise 합산으로 하드닝 가능(현재 불필요; 후속 후보).

### 엣지/안정성 (확인)
- **sr 불일치**(44.1k wav): `NewFileSourceFromWAV`가 명확한 에러(GD-019), crash 없음.
- **무음 구간**: explosion 클립의 `Silence 1.0` 프레임에서 spurious 이벤트 없음(level gate 정상).
- **ctx 취소 중간 종료**: 전 스테이지 `Runner.Wait` 합류(`TestPipelineCancelTerminates`).
- **goroutine 누수**: 20회 반복 구동 후 goroutine 수 기준선 복귀(`TestPipelineNoGoroutineLeak`).
- **predict 에러/THREAD_DIED**: crash 대신 SystemEvent 승격(`TestRunPredictError…`, stage recover).
- **backend 격리**: tag 없이 `--backend onnx` → 명확한 에러. dummy 경로는 CGO-free로 구동.

## 6. 재현 산출물 (모두 미커밋)

- 스크립트(커밋): `tools/validate/gen_sed_onnx_reference.py`, `tools/validate/compare_events.py`.
- 로컬 아티팩트(미커밋): 변환 wav, `go_events.jsonl`, `ref/events.jsonl`, 바이너리.

## 7. 검증 게이트

- 기본(CGO-free): `go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...` — green.
- onnx tag: `CGO_ENABLED=1 go build -tags onnx ./...`; `ORT_DYLIB_PATH=<lib> go test -tags onnx ./internal/sed/onnx/`(parity/latency), 레퍼런스 대조 `PARITY OK`.

## 8. 후속(범위 밖)

- GD-013 LiveSource(실기 캡처)·realtime 페이싱 파일 리플레이(lag_s 측정).
- 크로스컴파일(타깃 CC + libonnxruntime), 타깃 CPU RTF 재측정.
- ComputeLevels pairwise 합산 하드닝(선택).
- log-mel exact·RKNN·ASR(유예).
