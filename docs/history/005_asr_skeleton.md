# 005 — ASR (1/3) orchestration 골격 (포팅, DummyAsrModel까지)

- **일자**: 2026-07-08
- **상태**: ✅
- **성격**: Python 원본 있는 **포팅**(asr_thread.py/asr_config.py/asr_model.py). 상태기계·구간·트리거 계약을 동등하게 이식. 골든은 없고 합성 트리거 시퀀스 + 합성 RingBuffer로 대조. 전처리 exact(006)·OnnxNemoAsrModel(007) 유예.

## 배경

`AsrTrigger`/`AsrOutput` 큐(wiring)는 있었으나 생산자(detect forward)·소비자(ASR 스테이지)가 없었다. 이 슬라이스는 asr_thread를 포팅해: detect가 human_speech class_event를 asr_trigger로 forward → ASR 스테이지가 RingBuffer에서 speech 구간을 읽어 전처리·추론 → asr_result 발행. 이번엔 DummyAsrModel + Identity 전처리까지(orchestration 골격).

## 착수 전 확정한 계약 (사용자 승인, GD-048~052)

- **(A)**[GD-048]: `AsrModel`+`DummyAsrModel` 포팅, `Preprocessor`+**Identity** 기본. 전처리 exact=006, OnnxNemoAsrModel=007 유예.
- **(B)**[GD-049]: asr_trigger 발행 = **detect 스테이지 훅**(`StageParams.AsrTrigger`, 가산, event_output/골든 불변).
- **(C)**[GD-050]: 구간 경계 = start=max(0,onset−lookback), tail 대기 후 end=min(buffer_newest, start+max_audio), ReadRange(allowPartial), actual_speech<min_segment 스킵.
- **(D)**[GD-051]: 순수 Machine(monotonic 시계 주입) + I/O 스테이지. pending_reentry + get_trigger_active(optional) **충실 포팅**. lastAsrEnd 초기값=큰 음수(Python monotonic 효과 재현).
- **(E)**[GD-052]: msg.AsrResult→AsrOutput(stream_ts=segment_latest), app `--enable-asr`(기본 off), 디버그 WAV는 옵션(기본 off).

## 한 일

- **신규 패키지 `internal/asr`**:
  - `config.go` — `Config`(AsrConfig 대응 + DebugWavDir) + `PreprocessConfig`(AsrPreprocessConfig 대응, 006용) + Default*.
  - `model.go` — `AsrModel` 인터페이스 + `DummyAsrModel`(text=`[dummy] N samples (D.DDs)`).
  - `preprocess.go` — `Preprocessor` 인터페이스 + `IdentityPreprocessor`(무변환).
  - `machine.go` — 순수 `Machine`(State IDLE/COLLECTING/PREPROCESSING/PROCESSING, monotonic 시계 주입). `HandleIdleTrigger`/`HandleCollectingEvent`/`CheckCollectingTimeouts`/`SegmentEnd`/`MinSegmentOK`/`RecordDone`/`BeginReentryFromRing`/`ConsumeReentry`. lastAsrEnd 초기값 −1e9.
  - `stage.go` — `RunStage`: asr_thread 루프 포팅(IDLE→COLLECTING→PREPROCESSING→PROCESSING→IDLE). 큐 소비/드레인/재진입, tail_margin·cooldown sleep(ctx 존중), ReadRange, transcribe(panic-safe→THREAD_DIED), asr_result 발행. 디버그 WAV 옵션.
- **detect 훅**(`internal/detect/stage.go`): `StageParams.AsrTrigger`/`AsrTriggerCategory` 추가 — class_event 발행 시 trigger_category면 asr_trigger로도 가산 발행. event_output 경로 불변.
- **app 배선**(`internal/app/pipeline.go`): `Options.EnableAsr`/`AsrModel`/`AsrConfig`/`AsrPreprocessConfig` + `Result.AsrResults`. EnableAsr면 detect.AsrTrigger 세팅 + ASR 스테이지 + asr_consumer(카운트) + 취소 후 asr_output 배수. `--enable-asr` 플래그(smoke·prod 러너).

## 변경 파일

- 신규: `go_port/internal/asr/{config,model,preprocess,machine,stage}.go` + `{machine,stage}_test.go`
- 신규: `go_port/internal/app/asr_test.go`
- 수정: `go_port/internal/detect/stage.go`(asr_trigger 훅), `go_port/internal/app/pipeline.go`(EnableAsr 배선 + Result.AsrResults)
- 수정: `go_port/cmd/acu-sed/main.go`·`cmd/acu-sed-smoke/main.go`(`--enable-asr` + asr_result 로그)
- 문서: `docs/decisions.md`(GD-048~052 요약표+상세), `docs/impl_history.md`, `docs/handoff.md`, 본 파일.

## 검증

- **기본 게이트 전부 green**: `cd go_port && go build ./... && go vet ./... && gofmt -l .(clean) && go test -race ./...`. asr/app/detect/cmd 포함. asr·app 테스트 `-count=3` 무플레이크.
- **tag 빌드 불변**: `-tags zmq/live/'live zmq'/onnx`(CGO_ENABLED=1) 전부 exit 0.
- **machine 단위 테스트**(순수, fake clock): IDLE 트리거 수용/무시·start clamp, 쿨다운 무시→경과 후 수용, COLLECTING ACTIVE 연장·DECAY 확정·역행 ts max, collect_timeout, max_audio, segment_end/min_segment 경계.
- **stage 테스트**(합성 ring + DummyAsrModel, `-race`): ONSET→DECAY→구간 읽기→asr_result 1건(경계 start=0.5·end=buffer_newest·stream_ts=latest·dummy 필드·duration), ctx 취소 즉시 반환, panic 모델→THREAD_DIED(발행 없음, transcribed 카운트), min_segment 스킵, goroutine 누수 없음.
- **detect 트리거 회귀**: detect 골든 12종 그대로 green(가산 발행이 event_output parity 불변).
- **app 통합**: `--enable-asr`에서 detect가 human_speech class_event를 forward → DummyAsrModel asr_result 1건(3회 반복 결정적); 기본 off면 asr_result 0. 실 바이너리 `acu-sed --enable-asr`(dummy) graceful exit 0.

## 결정 / 링크

- [GD-048](../decisions.md)(인터페이스·슬라이스 경계) · [GD-049](../decisions.md)(detect 트리거 훅) · [GD-050](../decisions.md)(구간 경계) · [GD-051](../decisions.md)(상태기계 parity·lastAsrEnd) · [GD-052](../decisions.md)(발행·배선).
- 입력 계약: [GD-005](../decisions.md)(16k mono) · [GD-035](../decisions.md)(추출 경계) · [GD-036](../decisions.md)(WAV writer).

## 알려진 한계 / 다음

- **전처리 = Identity**(GD-048): `preprocess_for_asr`의 noise gate/trim silence/peak norm 미이식. DummyAsrModel은 길이 기반이라 무해하나, 실모델(007) 전엔 반드시 **006(전처리 exact 이식)**이 선행돼야 정확도 parity가 성립.
- **OnnxNemoAsrModel 없음**(007): mel feature 추출(preemphasis/hann/slaney mel/z-score) + ONNX 추론 + top-K 라벨링은 007에서 tag 격리로 추가.
- **get_trigger_active 미배선**: pending_reentry의 "큐 비었으나 ClassFSM ACTIVE" 경로 훅은 optional로 두되 app에서 미주입(=Python None 모드). detect ClassFSM ACTIVE 상태 노출은 후속(필요 시).
- **테스트 artifact**: FileSource는 realtime 페이싱이 없어 unbounded run에서 sed가 sed_score 큐(DROP_OLD)를 flood → 초반 프레임 드롭. app ASR 테스트는 큐를 키워 회피(라이브 mic에선 비발생). 실제 parity 골든은 006/007에서 실오디오로.
- 다음: **006** ASR 전처리 exact 이식, **007** OnnxNemoAsrModel(mel+ONNX). 그 후 실오디오 parity 골든.
