아래 코드블록 하나를 VS Code Claude Code에 그대로 붙여넣으면 된다. (콜드 스타트 전제 자기완결형)

````text
# 작업: ASR (1/3) — orchestration 골격 (포팅, DummyAsrModel까지. 전처리 exact·ONNX NeMo는 유예)

너는 PyToGo 리포에서 콜드 스타트로 시작한다. 대화 기억에 의존하지 말고,
SSoT는 리포 안의 문서·코드다. 아래를 순서대로 읽고 계약을 복원한 뒤 진행한다.

## 0) 먼저 읽어 오리엔트 (이 순서)
- docs/handoff.md            ← 진입점(현재 상태/게이트/작업방식). Phase 2 신규설계 완료, 다음 워크스트림 = ASR.
- CLAUDE.md                  ← 절대 규칙·핵심 계약 + "작업 기록·커밋·프롬프트 규칙"(§6/§7 근거)
- docs/python_dev_status.md  ← §2 데이터플로우(speech 카테고리→asr_trigger→ASR Thread→asr_result), §9(ASR 유예 — asr_config/asr_model/asr_preprocess/asr_thread 개요), §6.5(asr_result 메시지)
- docs/decisions.md          ← 최신 GD 번호 확인(현재 GD-047까지 → 다음은 GD-048부터). GD-005(16k mono float32), GD-007(채널+context), GD-017(sed 루프 관용구), GD-021(모델 경로 로딩·CGO tag 격리)
- ★Python 원본(참조 전용, 수정 금지 — 이 슬라이스가 포팅하는 계약)★:
  - Python/src/acu_sed/asr_config.py   ← `AsrConfig`(trigger_category=human_speech, lookback/tail_margin/max_audio/min_segment/collect_timeout/cooldown/poll_timeout), `AsrPreprocessConfig`
  - Python/src/acu_sed/asr_model.py    ← `AsrModel` Protocol(`transcribe(pcm, sample_rate_hz)->AsrResult`), `DummyAsrModel`, `AsrResult(text,language,confidence,...)`. ※`OnnxNemoAsrModel`/`_compute_mel_features`/CTC는 이번 슬라이스 범위 밖(007).
  - Python/src/acu_sed/threads/asr_thread.py ← ★핵심 포팅 대상★(~525 LOC): `_AsrState` 상태기계(IDLE/COLLECTING), `asr_trigger_queue` 소비 → RingBuffer에서 speech 구간(lookback/tail_margin/max_audio) 읽기 → 전처리 → `transcribe` → `asr_result` 발행. cooldown/collect_timeout/min_segment, 디버그 wav.
  - Python/src/scripts/smoke_phase5_asr.py ← 실행/조립 착안(시나리오)
- 기존 Go 자산(재사용/배선):
  - go_port/internal/msg/messages.go  ← `AsrResult{Text,Language,Confidence,SegmentStartTs,SegmentEndTs,DurationS}` + `NewAsrResult`(이미 있음 — 발행 타입 재사용)
  - go_port/internal/rt/wiring.go      ← `AsrTrigger`/`AsrOutput *Queue[msg.Message]`(DROP_OLD, 이미 배선). asr_trigger 생산자·asr_output 소비자가 아직 없다.
  - go_port/internal/config/…          ← `Settings`(AsrTriggerQueueMaxsize=16, AsrOutputQueueMaxsize=64)
  - go_port/internal/audio/ring_buffer.go ← `ReadRange(startTs,endTs,allowPartial)`, `AvailableWindow()` (ASR 구간 읽기)
  - go_port/internal/detect/…          ← event_detection: speech 카테고리(trigger_category) class_event가 asr_trigger의 소스(python_dev_status §2/§5 "asr_trigger_category=human_speech class_event → asr_trigger_queue")
  - go_port/internal/sed/… , internal/speech/stage.go ← 스테이지 포팅 관용구(폴링·취소·panic→THREAD_DIED) 참조
  - go_port/internal/app/pipeline.go   ← `Run(ctx, Options)` 조립부. ASR 스테이지/트리거 배선을 여기 옵션(`--enable-asr`)으로 추가.

## 1) 이 작업의 성격
- ASR은 **Python 원본이 있는 포팅**이다(신규설계 아님). 상태기계·경계·트리거 계약을 **동등하게** 옮긴다("동등해 보이는 새 구현" 금지).
- **이 슬라이스(1/3)는 orchestration 골격만**: `AsrModel` 인터페이스 + `DummyAsrModel` + ASR 스테이지(asr_thread 상태기계) + asr_trigger 생산/asr_result 소비 배선. **전처리 exact 이식(006)·`OnnxNemoAsrModel`(007)은 유예** — 인터페이스 뒤로 분리해 이번엔 최소 구현/기본값.
- 실시간 계약 유지: 큐 non-blocking·DROP_OLD, 오디오는 RingBuffer로만, ctx 취소 graceful, 예외→THREAD_DIED.

## 2) ★착수 전 반드시 확정할 계약 (코드 쓰기 전에 설계표로 제시하고 승인받을 것)★

(A) 슬라이스 경계 & 인터페이스.
  - `AsrModel` 인터페이스(`Transcribe(pcm []float32, sampleRateHz int) (msg.AsrResult, error)` 형태) + `DummyAsrModel`(Python DummyAsrModel 대응). `OnnxNemoAsrModel`은 007로 유예(tag 격리 예정 — GD-021 관용구).
  - `Preprocessor` 인터페이스 + 이번 슬라이스용 **최소 기본 구현**(예: identity 또는 단순 trim만) — exact 파이프라인(noise gate/peak norm/mel)은 006으로 유예. 어디까지 최소로 둘지 표로 확정.
  - 확정 후 GD-048부터 기록.

(B) asr_trigger 생산자.
  - event_detection(detect 스테이지)이 `trigger_category`(기본 human_speech) class_event 발생 시 asr_trigger를 `AsrTrigger` 큐(DROP_OLD)로 발행하도록 배선. Python 계약(§2/§5) 확인 후, detect 스테이지에 hook(예: OnAsrTrigger)으로 붙일지 app 레벨에서 붙일지 결정. **detect 골든/parity 불변**(트리거는 부가 발행이라 기존 event_output 경로에 영향 없어야).

(C) 구간 읽기 경계(asr_thread 대응).
  - RingBuffer에서 speech 구간을 `lookback_seconds`(앞) + `tail_margin_seconds`(뒤) + `max_audio_seconds`(상한) + `min_segment_seconds`(하한 스킵)로 읽는다. `ReadRange(allowPartial)`; 유실/미래 경계 정책은 segment(GD-035) 관용구 참고. stream_ts 단일 timebase. asr_thread 계산식을 그대로.

(D) 상태기계 parity(asr_thread `_AsrState`).
  - IDLE/COLLECTING 전이, `collect_timeout_seconds`, `cooldown_seconds`(연속 실행 방지), 트리거 dedup을 원본대로 포팅. 순수 로직으로 분리(테스트 용이). 골든은 없더라도 **합성 트리거 시퀀스 → 상태전이/구간경계/발행 시점**을 asr_thread 동작과 대조.

(E) 발행/배선.
  - 결과는 `msg.AsrResult`로 `AsrOutput` 큐에 발행. app.Run에 `--enable-asr` 플래그로 ASR 스테이지 + asr_trigger 생산 + asr_output 소비(집계)를 조건부 배선. 기본 off. 디버그 wav 저장은 옵션(segment WAV writer 재사용) — 넣을지 결정.

승인받은 (A)~(E)를 decisions.md에 GD-048부터 추가한다.

## 3) 구현 (승인 후)
- 새 패키지 `go_port/internal/asr/`:
  - `config.go`     — `Config`(AsrConfig 대응) + `PreprocessConfig`(006에서 채울 필드 포함, 이번엔 최소만 사용) + Default.
  - `model.go`      — `AsrModel` 인터페이스 + `DummyAsrModel`.
  - `preprocess.go` — `Preprocessor` 인터페이스 + 최소 기본 구현((A) 확정). exact는 006.
  - `stage.go`      — `RunStage(ctx, in AsrTrigger, rb *RingBuffer, model, prep, out AsrOutput, cfg)`: asr_thread 상태기계 포팅(trigger 소비→구간 읽기→prep→transcribe→asr_result 발행, cooldown/collect_timeout/min_segment). detect/speech/segment.RunStage와 동일 폴링/취소/panic→THREAD_DIED 관용구.
  - 상태기계는 순수 로직으로 분리(예: `machine.go`)해 단위 테스트 용이하게.
- detect 트리거 배선((B)): trigger_category class_event → AsrTrigger 발행(비차단). 기존 detect 경로 불변.
- internal/app: `--enable-asr`로 ASR 스테이지·트리거·소비 배선(기본 off). smoke/prod 러너에서 노출.

## 4) 테스트 (tag-free/CGO-free, -race)
- machine_test.go: 합성 트리거 시퀀스 → IDLE↔COLLECTING 전이, collect_timeout·cooldown·min_segment 스킵·dedup 경계(asr_thread 대응).
- stage_test.go: 합성 RingBuffer + DummyAsrModel + 트리거 → 구간 경계(lookback/tail/max/min) 정확, asr_result 발행+정규화, ctx 취소 즉시 반환, panic→THREAD_DIED, goroutine 누수 없음.
- 트리거 생산 회귀: detect 골든 테스트가 트리거 배선 후에도 green(부가 발행이 event_output parity에 영향 없음).
- app 레벨: --enable-asr 스모크(DummyAsrModel로 trigger→asr_result 1건).

## 5) 검증 게이트 (변경 전/후 필수, 전부 green)
```
cd go_port
go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...
# 기존 -tags onnx / -tags live / -tags zmq 빌드 불변 확인
```

## 6) 기록 (완료 시) — CLAUDE.md "작업 기록·커밋·프롬프트 규칙" 준수
- docs/decisions.md: (A)~(E)를 GD-048부터 추가(요약표 행 + 상세 섹션 **둘 다**).
- **docs/history/005_asr_skeleton.md** 신규 생성(자기완결형): 한 일 / 변경 파일 / 검증 / 결정(GD 링크) / 알려진 한계(전처리·ONNX 유예) / 다음(006 preprocess, 007 ONNX NeMo).
- docs/impl_history.md: **인덱스/현황표만** 갱신(한 줄 요약 + history 005 링크 + 상태표 행 "ASR 골격").
- **docs/handoff.md "현재 상태"도 갱신**: 상태표에 ASR(골격) 행, "다음 할 일"에 ASR 006/007 명시. (기록 3종=history·impl_history·handoff 함께.)
- Python/src/ 는 절대 건드리지 않는다.

## 7) 커밋 (슬라이스) — CLAUDE.md 규칙
- 논리 슬라이스로 커밋(예: ①internal/asr 골격+테스트, ②detect 트리거+app 배선, ③문서). 각 슬라이스 게이트 green 자족.
- 생성한 docs/history/005_*.md + impl_history 인덱스 + handoff 갱신을 커밋에 포함. 무관 파일 미스테이징. 커밋 후 해시 보고.

## 절대 규칙 재확인
- Python/src/ 참조 전용, 수정 금지. Go는 go_port/에만. ASR은 포팅 — 계약·상태전이 동등성 유지.
- 오디오는 RingBuffer로만. 큐 DROP_OLD·비차단 유지. 모든 ts는 stream_ts. 강제 종료 금지(ctx cancel), 예외→THREAD_DIED.
- 기본 빌드 CGO-free 유지(ONNX NeMo는 007에서 tag 뒤). 이번 슬라이스는 DummyAsrModel까지만.
- 과설계 금지. 불확실한 스코프/계약은 진행 전 나에게 확인(특히 §2 (A) 슬라이스 경계·(B) 트리거 배선·detect parity 불변).
````
