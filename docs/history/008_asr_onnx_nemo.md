# 008 — ASR (3b/4, 마지막) OnnxNemoAsrModel exact 포팅 (mel→ONNX→softmax→top-K 라벨)

## 한 일

Python `acu_sed/asr_model.OnnxNemoAsrModel`(+`_softmax`)을 Go로 **exact 포팅**하고 ASR end-to-end를
완성했다. mel(007)이 이미 검증한 `ComputeMel`을 입력으로, ONNX 세션 → softmax → top-K → 라벨/텍스트를
1:1 이식했다. CGO/ONNX는 `-tags onnx` 뒤로 격리(GD-012/021), 순수 로직(softmax/top-K/라벨/텍스트)은
tag-free로 분리해 -race 단위 검증. 착수 전 실측으로 계약 확정 후 사용자 승인(GD-061~065).

- **착수 전 실측(계약 확정)**: `onnx.load`로 모델 I/O 확인 — 입력 `processed_signal` float32 `[batch,64,time]`,
  `processed_signal_length` **int64** `[batch]`, 출력 `logits` float32 `[batch,501]`, 라벨 501개(=출력 클래스).
  로컬 자산(모델 gitignore·라벨 추적·ORT 1.22.2 dylib) 존재 확인 → 골든/tag onnx 테스트 실행 가능.
- **순수 로직**(`internal/asr/classify.go`, tag-free): `softmaxF32`(`x-=max; exp; /=sum`)·`topK`(확률 desc·동점 index asc)·
  `mapLabel`(unknown/labels/class_N)·`formatTopText`(`"{label} | top{k}: name(p:.3f), …"`)·진입점 `classify`.
- **ONNX 모델**(`internal/asr/nemo.go`, `//go:build onnx`): `OnnxNemoAsrModel`(AsrModel 구현) — `NewOnnxNemoAsrModel`
  (`GetInputOutputInfo`로 입력 발견, DataType로 feats/length 판별, `NewDynamicAdvancedSession`, sidecar 라벨 로드),
  `inferLogits`(mono→`ComputeMel`→dynamic-shape 텐서 2개→run→logits[C] 복사), `Transcribe`(=`inferLogits`→`classify`→`msg.AsrResult`).
  `ensureEnv`는 `IsInitialized` 가드(SED onnx 병용 대비).
- **설정·라벨**(`internal/asr/nemo_config.go`, tag-free): `OnnxNemoConfig`+`DefaultOnnxNemoConfig`, `sidecarLabelsPath`, `loadLabels`(`{"labels":[...]}`).
- **팩토리·배선**: `app.NewAsrModel`(`backend_asr.go` + `backend_asr_onnx.go`/`_noonnx.go`, tag 격리) + cmd 플래그
  (`--asr-backend`/`--asr-model`/`--asr-labels`), `--enable-asr` 경로에 `opts.AsrModel` 주입.
- **골든**: `tools/golden/gen_asr_onnx_golden.py`(Python `OnnxNemoAsrModel` 호출) → `testdata/asr_onnx/`(4 시나리오 +
  config.json에 model/labels sha256). Go tag onnx 테스트가 대조.

## 변경 파일

- **신규**
  - `go_port/internal/asr/classify.go`, `classify_test.go`
  - `go_port/internal/asr/nemo.go`(tag onnx), `nemo_config.go`, `nemo_config_test.go`, `nemo_onnx_test.go`(tag onnx)
  - `go_port/internal/app/backend_asr.go`, `backend_asr_onnx.go`(tag onnx), `backend_asr_noonnx.go`
  - `go_port/testdata/asr_onnx/{config.json, manifest.json, <4 scn>/{input,expected}.json}`
  - `tools/golden/gen_asr_onnx_golden.py`
  - `docs/history/008_asr_onnx_nemo.md`(이 파일), `docs/prompts/008_asr_onnx_nemo.md`
- **수정**: `go_port/cmd/acu-sed/main.go`·`cmd/acu-sed-smoke/main.go`(ASR 플래그+팩토리 배선), `docs/decisions.md`(GD-061~065), `docs/impl_history.md`, `docs/handoff.md`
- Python/src/ **불변**(골든은 import/호출만).

## 검증 (게이트·tolerance)

```
cd go_port
go build ./... && go vet ./... && gofmt -l . && go test -race ./...        # 기본 CGO-free 전부 green
CGO_ENABLED=1 go build -tags onnx ./...                                    # onnx 컴파일 green
go vet -tags live ./... / -tags zmq ./... / build -tags 'onnx live' ./...  # 불변 green
ORT_DYLIB_PATH=<lib> CGO_ENABLED=1 go test -tags onnx ./internal/asr/ ./internal/sed/onnx/  # 골든 green
conda activate py310 && python3 tools/golden/gen_asr_onnx_golden.py        # 4 시나리오 + config
```

- **순수 단위**(tag-free, -race): softmax(합=1·수치안정·음수 logits·empty), topK(k=min·정렬·tie-break index-asc·k경계),
  mapLabel(unknown/labels/class_N·thr 경계), formatTopText, classify(single/multi/threshold), loadLabels(sidecar/explicit/notfound).
- **end-to-end 골든**(tag onnx, 로컬 모델 sha256=`6c5d4f…`): 4 시나리오 전부 통과 —
  **top1 인덱스·라벨 정확일치**(전부 idx 58 "unknown") + **probs max diff 1.3e-6** + **confidence 1.3e-6** + logits 2.0e-4
  (tolerance probs/conf ±1e-3, logits gross-guard ±2.0 대비 큰 여유; 모델이 top1로 saturate).

## 결정 (GD 링크)

- [GD-061](../decisions.md#gd-061--asr-분류-순수-로직-tag-free-분리tie-break-asr-3b-a) — 순수 로직 tag-free 분리·tie-break(확률 desc·index asc).
- [GD-062](../decisions.md#gd-062--asr-onnx-io-계약-asr-3b-b) — I/O를 GetInputOutputInfo+DataType로 발견, dynamic shape.
- [GD-063](../decisions.md#gd-063--asr-라벨모델-경로-로딩-asr-3b-c) — OnnxNemoConfig·sidecar 라벨·미커밋 모델/env.
- [GD-064](../decisions.md#gd-064--asr-모델-tag-팩토리배선-asr-3b-d) — tag 팩토리·플래그·env 협조(IsInitialized).
- [GD-065](../decisions.md#gd-065--asr-onnx-end-to-end-골든검증-asr-3b-e) — end-to-end 골든·tolerance·saturation.

## 알려진 한계

- **모델 미커밋**: `iitp_model.onnx`(gitignore)·ORT dylib은 로컬/env. 골든은 기대 출력만 커밋 + sha256으로 재현자 검증.
  모델 sha256이 골든과 다르거나 모델/ORT 부재 시 tag onnx 테스트는 skip(기본 CGO-free 게이트는 무관).
- **top-K tie-break / 텍스트**: 모델이 top1로 saturate하면 top2·top3는 near-zero라 순서가 불안정 → **전체 텍스트
  완전일치는 강제하지 않음**(top1 인덱스·라벨·probs·confidence로 대조). 실 501-클래스 float는 정확 동점이 없어 top1은 안정.
- **ORT env 순서 의존**: asr `ensureEnv`는 `IsInitialized` 가드로 협조하지만 sed/onnx는 무조건 초기화 → 한 프로세스에서
  SED onnx + ASR onnx 병용 시 **SED를 먼저 구성**해야 안전(cmd는 그 순서). 역순이면 두 번째 InitializeEnvironment 에러.
- **합성 입력의 의미**: 골든 PCM은 톤/노이즈라 KWS 의미(키워드)와 무관 — 수치 parity 대조용(전부 "unknown"으로 분류).

## 다음 할 일

- **ASR end-to-end 완료**(골격 005 + 전처리 006 + mel 007 + ONNX 008). Phase 1·2 코어 + ASR 전부 CPU 기준선 완비.
- 이후는 **GD-032 순서**: mac/Linux CPU 기준선 안정화 → **크로스컴파일/배포**(Linux arm64 Rockchip: GOOS/GOARCH +
  타깃 CC + 타깃 libonnxruntime/miniaudio, `GOTOOLCHAIN=local`) → **RKNN fp16 NPU 백엔드**(logmel-onnx가 parity 앵커).
- 유예(잔여): stage 재시작(GD-039)·AUDIO_ERROR escalation(GD-040)·주기적 상태 출력(GD-047)·log-mel exact 이식.
