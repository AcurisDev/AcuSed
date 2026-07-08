아래 코드블록 하나를 VS Code Claude Code에 그대로 붙여넣으면 된다. (콜드 스타트 전제 자기완결형)

````text
# 작업: ASR (3b/4, 마지막) — OnnxNemoAsrModel (mel→ONNX→softmax→top-1 라벨, -tags onnx)

너는 PyToGo 리포에서 콜드 스타트로 시작한다. 대화 기억에 의존하지 말고,
SSoT는 리포 안의 문서·코드다. 아래를 순서대로 읽고 계약을 복원한 뒤 진행한다.

## 0) 먼저 읽어 오리엔트 (이 순서)
- docs/handoff.md            ← 진입점. ASR 골격(005)·전처리(006)·mel(007) 완료. 이번이 ASR end-to-end 마지막.
- CLAUDE.md                  ← 절대 규칙·핵심 계약 + "작업 기록·커밋·프롬프트 규칙"
- docs/decisions.md          ← 최신 GD 번호 확인(현재 GD-060까지 → 다음은 GD-061부터). ★GD-011(waveform ONNX CPU 기준선·골든)★, ★GD-012(onnxruntime_go CGO, build tag onnx 격리)★, ★GD-021(ONNX 모델 런타임 경로 로딩·go:embed 금지·CGO는 tag/인터페이스 뒤·골든에 sha256)★, GD-048(AsrModel 인터페이스), GD-056~060(mel)
- docs/history/007_asr_mel.md ← 직전 슬라이스. `asr.ComputeMel`이 이 모델의 feature 입력.
- ★Python 원본(참조 전용, 수정 금지 — exact 포팅 대상)★:
  - Python/src/acu_sed/asr_model.py  ← `OnnxNemoAsrModel`(`_ensure_session`/`_load_labels`/`transcribe`) + `_softmax`. transcribe: mono→`_compute_mel_features`→ONNX run(inputs=`processed_signal`[1,64,T] float32, `processed_signal_length`[1] int64)→logits[1,C]→`_softmax`→argsort(-probs)[:k]→top1→라벨 매핑(`unknown`/labels[i]/`class_{i}`)→text `"{label} | top{k}: name(p), …"`→`AsrResult(text, language, confidence=top1_prob, duration_s)`.
  - Python/src/acu_sed/asr_config.py ← `OnnxNemoAsrConfig`(model_path=`models/iitp_model.onnx`, labels_path=None→sidecar `<stem>.labels.json`, expected_sample_rate_hz=16000, providers=(CPUExecutionProvider,), language="ko", top_k=3, confidence_threshold=0.0)
  - Python/src/scripts/smoke_phase5_asr.py ← 골든/스모크 착안
- ★기존 Go 자산(정본 참조/의존)★:
  - go_port/internal/asr/model.go   ← `AsrModel` 인터페이스(`Transcribe(pcm []float32, sampleRateHz int)(msg.AsrResult,error)`) + `DummyAsrModel`. OnnxNemoAsrModel이 이 인터페이스 구현.
  - go_port/internal/asr/mel.go     ← `ComputeMel(wav, sr)(feats []float32, nMels, T int, err error)` — feats=[1,64,T] row-major. 이 모델의 입력.
  - go_port/internal/sed/onnx/{model_onnx.go, logmel_model.go} ← ★ONNX 세션 관용구 정본★: `//go:build onnx`, `ort.GetInputOutputInfo`, `ort.NewDynamicAdvancedSession`, dynamic shape 텐서 구성, env ORT_DYLIB_PATH.
  - go_port/internal/sed/onnx/config.go, classmap.go ← 경로/자산 로딩·sha256·CSV/JSON 관례.
  - go_port/internal/app/backend*.go(sed 백엔드 tag 팩토리), internal/app/pipeline.go(AsrModel 주입 지점) ← 팩토리 tag 격리 + app 배선 관용구.
  - go_port/testdata/sed_onnx/, tools/golden/gen_sed_onnx_golden.py ← ONNX 골든 생성·대조 관례(모델은 미커밋, 기대 출력만 골든).

## 1) 이 작업의 성격
- **Python 원본이 있는 포팅**. mel(007)은 이미 골든 검증됨 — 이 슬라이스는 **ONNX 세션 + softmax + top-K + 라벨 매핑 + 텍스트 포맷**을 exact 이식하고 end-to-end를 완성한다.
- **CGO/ONNX는 `-tags onnx` 뒤로 격리**(GD-012). 기본 빌드는 CGO-free(DummyAsrModel까지). 실제 모델(`iitp_model.onnx`)·ORT dylib은 미커밋/로컬(GD-021, ORT_DYLIB_PATH).
- 순수 로직(softmax/top-K/라벨/텍스트)은 **tag-free로 분리**해 -race 단위 테스트, ONNX 세션 부분만 tag onnx.

## 2) ★착수 전 반드시 확정할 계약 (코드 쓰기 전에 설계표로 제시하고 승인받을 것)★

(A) 순수 로직 vs tag 격리 분리.
  - `_softmax`(float32: `x-=max(axis=1)`, `exp`, `/=sum`), top-K(argsort(-probs)[:k], k=min(top_k,C)), 라벨 매핑(top1_prob<confidence_threshold→"unknown"; top1_idx<len(labels)→labels[idx]; else `class_{idx}`), text 포맷(`"{label} | top{k}: name(p:.3f), …"`)은 **tag-free 순수 함수**로. `OnnxNemoAsrModel`(세션 보유)만 `//go:build onnx`. 확정 후 GD-061부터.
  - **argsort tie-break 주의**: numpy `argsort(-probs)`는 안정 정렬 아님(quicksort 기본). 동점 확률에서 Python과 순서가 갈릴 수 있으니, Python과 동일 결과를 보장할 정렬 규칙(예: prob desc, tie는 index asc)을 정하고 Python 실측과 대조. 근거 기록.

(B) ONNX I/O 계약.
  - 입력: `processed_signal` [1,64,T] float32(=ComputeMel feats), `processed_signal_length` [1] int64(=T). 출력: logits [1,C]. dynamic T → `NewDynamicAdvancedSession` + 매 호출 shape. 입력/출력 이름은 `GetInputOutputInfo`로 확인(하드코딩 금지, sed/onnx 관용구).
  - ComputeMel 반환(feats,T)을 ort 텐서로 구성(float32 [1,64,T], int64 [1]={T}). 짧은 입력(ComputeMel err)·빈 라벨 등 오류 경로 처리.

(C) 라벨·모델 경로 로딩(GD-021).
  - labels: JSON `{"labels":[...]}`; `labels_path` 비면 sidecar `<model_stem>.labels.json` 자동 탐색. (gitignore: `iitp_model.labels.json` 등 소형 라벨은 추적 유지 — 확인.)
  - model_path·providers·language·top_k·confidence_threshold를 config로. 모델·ORT dylib은 미커밋/env. 골든에 model sha256 기록(GD-011/021).

(D) 팩토리·배선.
  - app에 ASR 모델 팩토리(sed 백엔드처럼 tag 격리): 기본 `DummyAsrModel`, `-tags onnx`+`--asr-backend onnx`(+`--asr-model`/`--asr-labels`)면 `OnnxNemoAsrModel`. 기본 빌드에서 onnx 요청 시 친절한 error. `--enable-asr`와 조합.

(E) 검증/골든.
  - 순수 로직: 합성 logits로 softmax(수치 안정성·합=1)·top-K·라벨(unknown/labels/class_N)·텍스트·tie-break 단위 테스트(tag-free).
  - end-to-end 골든(tag onnx, 로컬 모델): `tools/golden/gen_asr_onnx_golden.py`(Python OnnxNemoAsrModel 호출)로 고정 PCM→기대 logits/probs/top1을 `go_port/testdata/asr_onnx/`에 덤프(모델은 미커밋, 기대 출력만). Go tag onnx 테스트가 대조(logits/probs tolerance, top1 라벨·인덱스 정확일치). 실행은 conda py310 + ORT(GD-011 관례).

승인받은 (A)~(E)를 decisions.md에 GD-061부터 추가한다.

## 3) 구현 (승인 후)
- go_port/internal/asr/nemo.go(또는 유사, `//go:build onnx`): `OnnxNemoAsrModel`(AsrModel 구현) — lazy `_ensure_session`(GetInputOutputInfo→NewDynamicAdvancedSession)·`_load_labels`(sidecar)·`Transcribe`(mono→ComputeMel→run→순수 로직→msg.AsrResult). duration_s=len/max(sr,1).
- go_port/internal/asr/classify.go(tag-free): `softmaxF32`·`topK`·`mapLabel`·`formatTopText`(순수, Python 대응). nemo.go가 이 함수들을 호출.
- go_port/internal/asr/nemo_config.go: `OnnxNemoConfig`(경로·language·top_k·confidence_threshold·providers) + Default.
- app: ASR 모델 tag 팩토리 + 플래그(`--asr-backend`/`--asr-model`/`--asr-labels`), `--enable-asr` 경로에 주입.
- tools/golden/gen_asr_onnx_golden.py + go_port/testdata/asr_onnx/.

## 4) 테스트
- classify_test.go(tag-free, -race): softmax(합=1·max 안정성·음수 logits), topK(k=min·정렬·tie-break Python 대조값), mapLabel(unknown/labels/class_N 경계), formatTopText, 빈/단일 클래스.
- nemo_onnx_test.go(`//go:build onnx`, 로컬 모델/ORT): 골든 PCM→Transcribe→기대 top1 라벨·인덱스 정확일치 + logits/probs tolerance. (모델 없으면 skip 처리.)
- 기존 asr 스테이지 테스트(005) 및 detect/전체 게이트 불변.

## 5) 검증 게이트 (변경 전/후 필수, 전부 green)
```
cd go_port
go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...              # 기본(CGO-free): 순수 로직·Dummy 경로
CGO_ENABLED=1 go build -tags onnx ./...                                           # ONNX 경로 컴파일
ORT_DYLIB_PATH=<lib> go test -tags onnx ./internal/asr/ ./internal/sed/onnx/      # 로컬 모델 있을 때 골든
# 기존 -tags live / -tags zmq / -tags 'onnx live' 빌드 불변 확인
# 골든 생성(참조): conda activate py310 && python tools/golden/gen_asr_onnx_golden.py
```

## 6) 기록 (완료 시) — CLAUDE.md "작업 기록·커밋·프롬프트 규칙" 준수
- docs/decisions.md: (A)~(E)를 GD-061부터 추가(요약표 행 + 상세 섹션 **둘 다**).
- **docs/history/008_asr_onnx_nemo.md** 신규 생성(자기완결형): 한 일 / 변경 파일 / 검증(순수 단위 + tag onnx 골든 tolerance·top1 정확일치) / 결정(GD) / 알려진 한계(모델 미커밋·tie-break) / 다음(ASR 완료 — 이후 크로스컴파일/배포·RKNN은 GD-032 순서).
- docs/impl_history.md: **인덱스/현황표만** 갱신(한 줄 요약 + history 008 링크 + 상태표 행 "ASR ONNX 완료").
- **docs/handoff.md "현재 상태"도 갱신**: ASR end-to-end 완료 반영(골격+전처리+mel+ONNX), "다음 할 일"에서 ASR 제거(다음=크로스컴파일/배포·RKNN, GD-032). (기록 3종 함께.)
- Python/src/ 는 절대 건드리지 않는다.

## 7) 커밋 (슬라이스) — CLAUDE.md 규칙
- 논리 슬라이스로 커밋(예: ①classify 순수 로직+테스트, ②OnnxNemoAsrModel(tag onnx)+팩토리+배선, ③골든 생성기+testdata, ④문서). 각 슬라이스 게이트 green 자족(기본 빌드는 tag 없이 green).
- 생성한 docs/history/008_*.md + impl_history 인덱스 + handoff 갱신을 커밋에 포함. 무관 파일 미스테이징. 커밋 후 해시 보고.

## 절대 규칙 재확인
- Python/src/ 참조 전용, 수정 금지(골든은 import/호출만). Go는 go_port/에만. 포팅 — 계산·순서·라벨 매핑 동등성.
- CGO/ONNX는 `-tags onnx` 뒤로만(GD-012). 기본 빌드 CGO-free 유지(Dummy까지). 모델/ORT는 미커밋·env(GD-021), 골든에 sha256.
- 순수 로직(softmax/top-K/라벨/텍스트)은 tag-free 분리해 -race 검증. argsort tie-break는 Python 실측 대조.
- 과설계 금지. 불확실한 계약(입출력 텐서 이름·tie-break·라벨 sidecar 경로)은 진행 전 나에게 확인.
````
