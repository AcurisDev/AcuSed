# 파이프라인 개요: 마이크 입력 → SED → ASR

AcuSed(구 PyToGo, Go 포팅)의 실시간 오디오 파이프라인 전체 흐름을 한 장으로 이해하기 위한 참조 문서다. 마이크(또는 WAV) 입력이 어떻게 SED(사운드 이벤트 감지)·Event Detection·Speech 분기(FSM→세그먼트→ZeroMQ)·ASR까지 흐르는지, 각 스테이지가 어떤 큐/정책으로 연결되는지 정리한다.

- 조립부는 `internal/app.Run`(공개 API `acused.Run` → 플랫폼 실행 파일 `platforms/<p>`의 `acused`, 개발 도구 `cmd/acused-smoke`·`cmd/acused-eval`가 공유 — 036).
- 모든 스테이지는 **goroutine**이고 서로 **직접 호출하지 않는다** — 채널(큐)과 RingBuffer로만 연결.
- **오디오 데이터는 큐로 흐르지 않는다.** 오직 RingBuffer로만 공유(overwrite 허용). 큐에는 점수·이벤트·명령 같은 제어 메시지만.

---

## 전체 흐름 (diagram)

```mermaid
flowchart TD
    MIC["Microphone (tag live)<br/>or WAV file"]
    CAP["Audio Capture boundary<br/>adapt: resample + downmix<br/>to 16k mono float32"]
    RB[("RingBuffer<br/>16k mono f32, ~10s<br/>overwrite, stream_ts timebase")]
    SED["SED Loop<br/>sliding window 0.96s / hop 0.48s<br/>model.Predict to class_scores"]
    TEE{{"fan-out RunTee<br/>only when speech/ASR enabled"}}
    DET["Event Detection<br/>EMA + peak-hold<br/>per-class FSM + severity FSM"]
    SFSM["Speech FSM<br/>evidence = human_speech<br/>hysteresis + hold + hangover"]
    SEG["Segment Extractor<br/>read speech span from ring<br/>PCM16 WAV (.tmp then rename)"]
    NOTI["Notifier<br/>ZeroMQ PUSH (tag zmq)<br/>or in-memory collector"]
    ASR["ASR Stage<br/>FSM: IDLE / COLLECTING /<br/>PREPROCESSING / PROCESSING"]
    ASRM["ASR Model<br/>preprocess to mel to ONNX<br/>to softmax to top-1 label"]
    OUT["event_output messages<br/>class_event / severity_change<br/>severity_status / yamnet_scores"]
    ARES["asr_result message"]
    BUS(("System Event Bus"))
    SUP["Supervisor<br/>policy Decide"]
    CANCEL["context cancel<br/>graceful shutdown, no os.Exit"]

    MIC --> CAP
    CAP -->|"onBlock(pcm, stream_ts)"| RB
    RB -->|"read_range window"| SED
    SED -->|"sed_score DROP_OLD"| TEE
    TEE -->|"sed_score"| DET
    TEE -->|"sed_score"| SFSM
    DET -->|"event_output DROP_OLD"| OUT
    DET -->|"human_speech class_event<br/>asr_trigger DROP_OLD"| ASR
    SFSM -->|"segment_cmd DROP_NEW"| SEG
    SEG -->|"file path + meta"| NOTI
    SEG -.->|"read_range lookback/lookahead"| RB
    ASR -.->|"read_range lookback/tail/max"| RB
    ASR --> ASRM
    ASRM -->|"asr_output DROP_OLD"| ARES

    CAP -.->|"AUDIO_ERROR / AUDIO_FATAL"| BUS
    SED -.->|"THREAD_DIED"| BUS
    DET -.->|"THREAD_DIED"| BUS
    SEG -.->|"QUEUE_FULL / THREAD_DIED"| BUS
    ASR -.->|"THREAD_DIED"| BUS
    BUS --> SUP
    SUP -.->|"fatal event"| CANCEL
```

> 점선(-.->)은 제어/관측 경로(RingBuffer read, 시스템 이벤트), 실선은 주 데이터 흐름이다.

---

## 스테이지별 설명

### 1. Audio Capture (경계 적응) — `internal/audio` (`-tags live`)
마이크는 플랫폼마다 48kHz·스테레오·int16 등 제각각이다. 캡처 경계(`LiveSource` + `captureCore`)가 이를 **16kHz mono float32**로 resample·downmix·변환해 흡수한다(GD-005/026). 엔진은 항상 16k mono float32만 본다 — 플랫폼 차이가 새어들지 않음. 캡처 중 디바이스 분리(USB 언플러그)는 crash 없이 `AUDIO_ERROR`로 승격되고 backoff reopen, 연속 초과 시 `AUDIO_FATAL`(GD-027/028). 파일 소스(`FileSource`)는 같은 경계를 거쳐 결정적 리플레이.

### 2. RingBuffer — `internal/audio`
16k mono float32를 ~10초 유지하는 공유 링(single-writer/multi-reader, RWMutex, overwrite). **절대 샘플 인덱스** 기반이고 `stream_ts`(스트림 시작 기준 초)가 단일 시간축(GD-006). 모든 소비자(SED·Segment·ASR)는 `ReadRange(startTs, endTs)`로 시간 구간을 읽는다. **오디오는 여기로만 공유**(큐 금지).

### 3. Audio Input thread — `internal/audio.RunInput`
캡처 소스를 열어 `onBlock(pcm, stream_ts)` → `RingBuffer.Append`. 소스 실패/디바이스 분리를 retry/backoff/`AUDIO_FATAL` 경로로 흡수(non-blocking).

### 4. SED Loop — `internal/sed`
RingBuffer에서 **0.96초 윈도우(15360 샘플) / 0.48초 hop(50% overlap)**로 슬라이딩하며 읽어 `model.Predict` → 클래스별 점수(`class_scores`). 모델은 인터페이스로 추상화:
- `dummy` — 결정적 더미(모델 없이 배관 테스트)
- `onnx` — waveform-input ONNX(그래프 내부 FFT), `-tags onnx`
- `logmel-onnx` — 순수 Go log-mel → CNN-only ONNX(RKNN 대조 앵커)

결과를 `sed_score` 메시지로 `sed_score_queue`(DROP_OLD, 최신 유지)에 발행.

### 5. fan-out (RunTee) — `internal/rt`
Speech FSM/ASR가 켜지면 `sed_score`를 detect와 speech 두 소비자가 **모두** 봐야 한다. 단일 채널이면 서로 프레임을 훔치므로, `RunTee`가 raw 큐의 유일 소비자가 되어 두 큐로 복제한다(GD-029). **기본(off)에서는 tee 없이** SED가 detect 큐에 직접 써서 경로가 완전히 동일(parity 불변).

### 6. Event Detection — `internal/detect`
`sed_score` 시계열을 EMA + peak-hold로 평활하고, 클래스별 4-상태 FSM(IDLE/ONSET/ACTIVE/DECAY) + 카테고리 종합 severity FSM으로 사건을 해석한다. 발행: `class_event`·`severity_change`·`severity_status`·`yamnet_scores` → `event_output_queue`(DROP_OLD). Python 원본과 골든 parity(±1e-4, 상태전이 프레임 정확일치).

**ASR 트리거**: `--enable-asr`면 detect가 `human_speech` 카테고리 class_event를 `asr_trigger_queue`(DROP_OLD)로도 **가산 발행**(event_output 경로 불변).

### 7. Speech 분기 (컷팅 목적)
- **Speech FSM** — `internal/speech`: evidence(human_speech 라벨) EMA + 히스테리시스(Enter/Exit) + candidate-hold + silence-hangover로 발화 **경계**를 판정 → `SegmentCmd{start_ts,end_ts}`를 `segment_cmd_queue`(DROP_NEW + full 시 QUEUE_FULL 이벤트)에 발행.
- **Segment Extractor** — `internal/segment`: `segment_cmd`를 소비해 RingBuffer에서 lookback/lookahead 포함 구간을 읽어 **PCM16 WAV**로 저장(`.tmp`→`rename` 원자적, `seg_<startMs>_<endMs>.wav`).
- **Notifier** — ZeroMQ PUSH(`-tags zmq`, 순수 Go)로 KWS 프로세스에 **파일 경로/메타만** 전송(오디오 데이터 자체는 미전송), 또는 기본 in-memory collector.

### 8. ASR 분기 (인식 목적) — `internal/asr`
`asr_trigger`를 소비하는 상태기계(IDLE→COLLECTING→PREPROCESSING→PROCESSING). 발화 구간을 RingBuffer에서 lookback/tail_margin/max_audio/min_segment 규칙으로 읽어:
1. **전처리**(`StandardPreprocessor`): noise gate → silence trim → peak normalize (골든 ±1e-6)
2. **mel**(`ComputeMel`): pre-emphasis → hann → rfft512 → slaney mel(64) → log → per-freq z-score (torchaudio 기준, 골든 ±1e-3)
3. **모델**(`AsrModel`): `dummy` 또는 `OnnxNemoAsrModel`(mel→ONNX→softmax→top-1 라벨, `-tags onnx`)

결과를 `asr_result`(text=라벨, confidence, segment ts)로 `asr_output_queue`(DROP_OLD)에 발행. cooldown/collect_timeout로 연속 실행 방지.

### 9. Supervisor — `internal/rt`
`system_event` 버스의 **유일 소비자**. 이벤트 정책(`Decide`)으로 `AUDIO_FATAL`·코어 스테이지 `THREAD_DIED`는 **graceful shutdown**(주입받은 `cancel` 1회 호출, os.Exit 금지), `QUEUE_FULL`·`AUDIO_ERROR`·사이드브랜치 사망은 관측만(GD-038~042). Speech/Segment 사망이 메인 파이프라인을 내리지 않음(PRD §8).

### 10. 러너 / 수명주기 — `platforms/<p>`(`internal/platform` 실행기), `internal/app`
생산 러너는 `signal.NotifyContext(SIGINT/SIGTERM)`로 root context를 만들고, 종료 트리거 3소스(**OS 시그널 · Supervisor 치명 · 작업 완료**)가 모두 **하나의 context cancel로 수렴**한다. 모든 스테이지는 `ctx.Done()`으로 정리·합류(강제 종료 없음). exit code: 정상/시그널 0, 치명 shutdown 1, setup 오류 2. 예외는 crash 대신 `THREAD_DIED` system event로 승격(`Runner`).

---

## 큐 & 드롭 정책

| 큐 | 생산자 → 소비자 | 정책 | full 시 |
|---|---|---|---|
| `sed_score_queue` | SED → (tee) detect·speech | DROP_OLD(최신 유지) | 조용히 drop |
| `event_output_queue` | detect → 소비자/UI | DROP_OLD | drop |
| `segment_cmd_queue` | Speech FSM → Segment Extractor | **DROP_NEW**(오래된 것 보존) | **QUEUE_FULL 이벤트** |
| `asr_trigger_queue` | detect → ASR | DROP_OLD | drop |
| `asr_output_queue` | ASR → 소비자/UI | DROP_OLD | drop |
| `system_event_queue` | 모든 스테이지 → Supervisor | DROP_OLD(버스 내부) | drop |

모든 큐는 **bounded + non-blocking + drop** — 실시간 입력 보호가 최우선이라 어떤 큐도 block하지 않는다. 오디오(PCM)는 큐가 아니라 RingBuffer로만.

---

## 빌드 태그 & 백엔드

| 태그 | 켜지는 것 | 의존성 |
|---|---|---|
| (없음) | dummy SED/ASR, no-op notifier, 파일 소스 | 순수 Go, CGO-free |
| `onnx` | waveform/logmel-onnx SED, OnnxNemoAsrModel | CGO + libonnxruntime(ORT_DYLIB_PATH) |
| `live` | 마이크 캡처(LiveSource) | CGO + miniaudio/malgo |
| `zmq` | ZeroMQ PUSH notifier | 순수 Go(go-zeromq/zmq4) |

기본 빌드는 **CGO-free**로 유지(크로스컴파일 용이). 무거운/플랫폼 의존 백엔드만 태그 뒤로 격리.

---

## 핵심 계약 (요약)

- **시간축**: 모든 timestamp는 `stream_ts` 단일 timebase(초).
- **오디오 공유**: RingBuffer로만(큐 금지), overwrite 허용.
- **실시간 보호**: 모든 큐 bounded + non-blocking + drop. Speech/ASR/KWS 지연이 메인 파이프라인·입력에 영향 없어야 함.
- **종료**: 강제 종료 없음 — context cancel 전파로 graceful shutdown, 파일 write 완료 후 종료. 예외는 crash 대신 system event.
- **스테이지 독립**: 서로 직접 호출 금지, 채널·RingBuffer로만 연결.

상세 결정은 [decisions.md](decisions.md)(GD-xxx), 실행 방법은 [runbook_integration.md](runbook_integration.md) 참조.
