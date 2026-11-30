# 결정 로그 (Go 포팅) — GD-xxx

Go 포팅 과정에서 내린 **정책·구조 결정**을 한 곳에 모은다. 상세 근거는 각 항목이 가리키는 문서 절 참조.

- 상태: **Accepted**(확정) / **Pending**(미결, 사용자 확인 필요) / **Superseded**(대체됨, 대체 ID 명시)
- 확정된 결정을 바꿀 땐 새 GD를 추가하고 이전 것을 Superseded로 표시(조용히 수정 금지).
- Python 측 원본 결정은 `Python/src/docs/decision.md`(DEC-xxx) — 참조 전용.

| ID | 결정 | 상태 |
|---|---|---|
| GD-001 | 포팅 원칙: 계약·상태전이 동등성, Go 관용구 최적화 | Accepted |
| GD-002 | Python 원본 불변(참조 전용), 권한으로 강제 | Accepted |
| GD-003 | Go 모듈·도메인 그룹형 패키지 구조 | Accepted |
| GD-004 | go.mod 지시어 `go 1.23` | **Superseded by GD-092** |
| GD-005 | 오디오 포맷 = 16kHz mono float32 웨이브폼 | Accepted |
| GD-006 | RingBuffer 구조 유지(RWMutex 공유 버퍼) | Accepted |
| GD-007 | 스레드간 시스템 = 채널 + context + 명시 배선 | Accepted |
| GD-008 | 설정 포맷 YAML/JSON/CSV 혼합 유지 | Accepted |
| GD-009 | parity 기준 = 상태전이 시퀀스 일치 + 수치 ±1e-4 | Accepted |
| GD-010 | detect 골든 생성 방식 | Accepted |
| GD-011 | 기준 백엔드 = waveform-input ONNX CPU, 나머지 유예 | Accepted |
| GD-012 | ONNX Go 바인딩 = onnxruntime_go(CGO), build tag 격리 | Accepted |
| GD-013 | 라이브 오디오 캡처 라이브러리 = malgo(miniaudio, CGO), build tag `live` 격리 | Accepted |
| GD-014 | detect 순회 순서 = config 정의 순서 슬라이스(부동소수 SUM parity) | Accepted |
| GD-015 | detect 반올림: ts는 math.Round, decay_hold는 RoundToEven(Python round 대응) | Accepted |
| GD-016 | detect 골든에 보조 메커니즘 시나리오 추가(생성기 확장) | Accepted |
| GD-017 | sed 루프 배선: sink func + MaxWindows<=0 무제한 + select 기반 graceful poll | Accepted |
| GD-018 | Settings=internal/config; audio input 루프는 rt 비의존(AudioEvent sink) — 순환 회피 | Accepted |
| GD-019 | FileSource는 sample_rate 일치 요구(resample 유예), downmix+dtype만 적응 | ~~Accepted~~ **Superseded by [GD-068](#gd-068--파일-리플레이-캡처-적응-경로-정합--리샘플러-품질-스펙)** |
| GD-020 | 조립은 cmd(runPipeline) 얇게, Runner(rt)로 goroutine+panic 승격, context+WaitGroup 종료 | Accepted |
| GD-021 | ONNX 모델 런타임 경로 로딩(go:embed 금지), CGO는 tag/인터페이스 뒤 격리, 골든에 model sha256 기록 | Accepted |
| GD-022 | detect 스테이지=internal/detect.RunStage(rt 소비), event_output=다타입 Queue[msg.Message], backend factory tag 격리 | Accepted |
| GD-023 | 파일 리플레이는 ring≥파일길이 요구(경고 추가); ComputeLevels rms는 numpy와 ~1e-6 차(허용오차 내) | Accepted |
| GD-024 | log-mel 프론트엔드 pure-Go 이식(유예 부분해제); backend fft(기본)/matmul(참조); 상수 자산·tolerance 근거 | Accepted |
| GD-025 | CNN-only(logmel→CNN) ONNX 백엔드(logmel-onnx); fp32 정본 parity·입력 rank 자동배치·fp16은 RKNN 후속 | Accepted |
| GD-026 | 캡처 경계 적응(resample 안티앨리어싱+downmix+dtype, 순수 Go); stream_ts=출력 샘플카운트; 캡처 config 분리 | Accepted |
| GD-027 | 캡처 중간 디바이스 분리 복원력: ErrSource(선택적 확장)로 기존 RunInput retry/AUDIO_FATAL 경로에 흡수, sustained 성공 시 연속 실패 카운터 리셋 | Accepted |
| GD-028 | stream_ts는 LiveSource reopen 넘어 단조 증가(누적 샘플카운터 보존, 리샘플러 상태만 재생성); 불연속은 AUDIO_ERROR로만 표시 | Accepted |
| GD-029 | sed_score fan-out = rt.RunTee(제네릭, 기본 off); Speech FSM 활성 시에만 raw 큐→tee→{detect,speech} 2개 DROP_OLD 큐로 복제 | Accepted |
| GD-030 | SegmentCmd 메시지: Python messages.py 정의(segment_type 필드로 type 충돌 회피)를 그대로 이식, Go에서 생산자 최초 배선 | Accepted |
| GD-031 | Speech FSM(신규 설계): IDLE/SPEECH_CANDIDATE/SPEECH_ACTIVE/SILENCE_CANDIDATE, evidence=ops YAML human_speech 5개 라벨, 히스테리시스+hold+hangover+lookback/lookahead | Accepted |
| GD-032 | 타깃 순서: mac/Linux **CPU 기본 버전 먼저 완성·안정화** → 그다음 RockChip NPU(RKNN fp16) 추가. 배포/백엔드 확장은 CPU 기준선 안정화 후 착수 | Accepted |
| GD-033 | ZeroMQ 바인딩 = 순수 Go `go-zeromq/zmq4`(CGO-free); 실제 PUSH 소켓은 `-tags zmq` 뒤, 기본 빌드는 no-op notifier로 CGO-free 유지 | Accepted |
| GD-034 | Segment Extractor는 구체 ZeroMQ가 아닌 `Notifier` 인터페이스에 의존(tag-free·CGO-free 추출 로직 → -race 전면 테스트); ZeroMQ PUSH는 한 구현 | Accepted |
| GD-035 | RingBuffer 추출 경계: 과거 유실=교집합만 저장(AllowPartial), 빈 교집합만 skip+AUDIO_ERROR; 미래 EndTs=bounded 대기 후 available로 clamp(무한 대기 금지, ctx 존중) | Accepted |
| GD-036 | Segment WAV writer = 16k mono **PCM16 LE**(`EncodeWAVMono`/`WriteWAVMono`), float32→int16 포화·반올림, `ParseWAVMono`와 int16-grid round-trip | Accepted |
| GD-037 | 세그먼트 파일 저장 = `.tmp`→(fsync)→`rename()` 원자적; 명명 `seg_<startMs>_<endMs>.wav`(충돌 시 카운터 접미사), 출력 dir·정책은 `segment.Config` | Accepted |
| GD-038 | Supervisor 정책표(순수 `Decide`): AUDIO_FATAL→Shutdown, THREAD_DIED→치명 스레드(audio_input/sed/event_detection)면 Shutdown·아니면 Continue, QUEUE_FULL/AUDIO_ERROR→Continue | Accepted |
| GD-039 | Supervisor 재시작 스코프 = graceful-shutdown-only; stage 재시작은 유예(Runner 재시작 부재, PRD §6.8도 shutdown 판단만) | Accepted |
| GD-040 | AUDIO_ERROR 연속 escalation은 이번 스코프 밖(유예); 오디오 스레드가 backoff→AUDIO_FATAL 승격을 소유 | Accepted |
| GD-041 | SystemBus 단일 소비자 = Supervisor; UI/집계는 2차 소비 없이 Supervisor `Snapshot()`으로 노출 | Accepted |
| GD-042 | Shutdown = graceful only(주입받은 cancel 1회 idempotent 호출), os.Exit/panic/강제 종료 금지; 트리거 후 ctx.Done까지 관측·배수 | Accepted |
| GD-043 | 공유 조립부 = `internal/app.Run(ctx, Options) Result`(runPipeline 이전); bounded(MaxWindows>0)/unbounded(<=0) 파라미터화, backend/source/notifier tag 팩토리도 app으로 co-locate | Accepted |
| GD-044 | Exit code: 정상/시그널 종료=0, Supervisor 치명 shutdown(Result.ShutdownTriggered)=1, setup 오류=2; os.Exit는 main 끝 1회만 | Accepted |
| GD-045 | 생산 러너 notifier = tag 격리 `app.NewNotifier`(기본 CollectorNotifier, `-tags zmq`+endpoint면 ZmqNotifier); backend/source 팩토리와 동일 관용구, 기본 빌드 CGO-free | Accepted |
| GD-046 | `cmd/acu-sed` 플래그 표면 = unbounded 기본(`--max-windows` 없음, `--timeout` 0=무제한); source/backend/model/config/ring/speech-fsm/segment-dir/zmq-endpoint 등 | Accepted |
| GD-047 | 종료 트리거 3소스(OS 시그널·Supervisor 치명·작업 완료)가 단일 context cancel로 수렴; root ctx=signal.NotifyContext(SIGINT/SIGTERM), 강제 종료 없음 | Accepted |
| GD-048 | ASR 골격(1/3): `AsrModel`(Transcribe)+`DummyAsrModel` 포팅, `Preprocessor` 인터페이스+Identity 기본(전처리 exact=006, OnnxNemoAsrModel=007 유예) | Accepted |
| GD-049 | asr_trigger 발행 = detect 스테이지 훅(StageParams.AsrTrigger); trigger_category(human_speech) class_event를 asr_trigger 큐로 가산 발행, event_output 경로/골든 불변 | Accepted |
| GD-050 | ASR 구간 경계 포팅: start=max(0,onset−lookback), tail_margin 대기 후 end=min(buffer_newest, start+max_audio), ReadRange(allowPartial), actual_speech<min_segment면 스킵 | Accepted |
| GD-051 | ASR 상태기계 = 순수 Machine(monotonic 시계 주입, 결정적 테스트) + I/O 스테이지; pending_reentry/get_trigger_active(optional) 충실 포팅; lastAsrEnd 초기값=큰 음수(Python monotonic 효과 재현) | Accepted |
| GD-052 | ASR 발행/배선: msg.AsrResult→AsrOutput(stream_ts=segment_latest), app `--enable-asr`(기본 off) 조건부 배선, 디버그 WAV는 DebugWavDir 옵션(기본 off) | Accepted |
| GD-053 | ASR 전처리 exact 포팅(006): `StandardPreprocessor`=preprocess_for_asr 1:1(copy→gate?→trim?→normalize?); RMS/dBFS는 float64 누산, PCM 입출력 float32; 꼬리 프레임·margin 절단·all-silence 원본반환 충실 | Accepted |
| GD-054 | ASR 전처리 골든: `tools/golden/gen_asr_preprocess_golden.py`(Python import만) → `go_port/testdata/asr_preprocess/<scn>/`(config/input/expected, PCM=base64 float32 LE); 7 시나리오; 대조=샘플 ±1e-6 + 길이/인덱스 정확일치 | Accepted |
| GD-055 | ASR 전처리 배선: app/러너 ASR 경로 기본 Preprocessor를 `StandardPreprocessor`로 교체(IdentityPreprocessor는 테스트/폴백 유지); PreprocessConfig zero(TrimFrameLength=0)면 DefaultPreprocessConfig로 방어적 폴백 | Accepted |
| GD-056 | ASR mel 기준 구현 = **torchaudio**(librosa fallback은 py310 미설치·프로덕션 경로 아님). 골든 앵커·자산 모두 torchaudio에서 추출 | Accepted |
| GD-057 | ASR mel 자산 = torchaudio 추출 커밋(`internal/asr/assets/`: hann(320) + slaney filterbank(257×64), float32 LE, sha256 PROVENANCE); slaney mel 수학 재구현 회피 | Accepted |
| GD-058 | ASR mel 수치 parity: pre-emphasis→center reflect pad(256)→hann offset 96→rfft512→power→mel matmul→log(+2⁻²⁴)→per-freq z-score(ss clamp guard/denom). float64 누산·최종 float32. tolerance **±1e-3**(실측 real ~4e-5, silence noise floor ~4.5e-4) | Accepted |
| GD-059 | ASR mel 출력 계약: `ComputeMel(wav []float32, sr int) (feats []float32, nMels, T int, err error)`, feats=[1,64,T] 배치 제거 row-major([mel*T+t]); 입력 ≤256 샘플은 error(reflect pad 불가, torch도 crash 구간·min_segment 가드) | Accepted |
| GD-060 | ASR mel 골든: `tools/golden/gen_asr_mel_golden.py`(torchaudio 호출) → `testdata/asr_mel/<scn>/`; 6 시나리오; silence는 bit-zero 대신 노이즈 플로어(bit-zero면 torch z-score가 float32 mean 반올림 잡음만 내는 degenerate) | Accepted |
| GD-061 | ASR 분류 순수 로직(008) tag-free 분리: `softmaxF32`·`topK`·`mapLabel`·`formatTopText`·`classify`(`internal/asr/classify.go`)는 CGO 없이 -race 단위 테스트. `OnnxNemoAsrModel`(세션 보유)만 `//go:build onnx`. top-K tie-break=**확률 desc·동점 index asc**(안정; numpy argsort는 미정이나 501-클래스 float 정확 동점 사실상 없음, 골든 top1 정확일치로 대조) | Accepted |
| GD-062 | ASR ONNX I/O 계약: 입력 2개를 `GetInputOutputInfo`로 발견(이름 하드코딩 금지), **DataType로 판별**(int64→`processed_signal_length`[1], float32→`processed_signal`[1,64,T]=ComputeMel). 출력 `logits`[1,C], `NewDynamicAdvancedSession`+매 호출 dynamic shape. 실측 모델: C=501, feats [batch,64,time]/length [batch] int64 | Accepted |
| GD-063 | ASR 라벨·모델 로딩: `OnnxNemoConfig`(ModelPath·LabelsPath·Providers·Language(ko)·TopK(3)·ConfidenceThreshold(0.0)·ExpectedSampleRateHz(16000)); labels JSON `{"labels":[...]}`, LabelsPath 비면 sidecar `<stem>.labels.json`; 모델·ORT dylib 미커밋/env(GD-021), 라벨 sidecar는 소형 텍스트라 추적 유지 | Accepted |
| GD-064 | ASR 모델 tag 팩토리(sed 백엔드 동형): `app.NewAsrModel`(`backend_asr.go` + `backend_asr_onnx.go`/`_noonnx.go`); 기본 `DummyAsrModel`(CGO-free), `--asr-backend onnx`(+`--asr-model`/`--asr-labels`)면 `OnnxNemoAsrModel`(tag 없으면 친절한 error); `--enable-asr` 경로에 `opts.AsrModel` 주입 | Accepted |
| GD-065 | ASR ONNX end-to-end 골든: `tools/golden/gen_asr_onnx_golden.py`(Python `OnnxNemoAsrModel` 호출) → `testdata/asr_onnx/<scn>/`(logits/probs/topk/top1/text, model+labels sha256); 4 시나리오; Go tag onnx 테스트가 대조: **top1 인덱스·라벨 정확일치 + probs ±1e-3 + confidence ±1e-3**(실측 probs 1.3e-6·logits 2e-4, 모델 saturate). 모델/ORT 없으면 skip | Accepted |
| GD-066 | 러너 관측성(파이프라인 계약 불변): `asr_result`를 OnEvent sink로 라우팅(AsrResults 카운트는 1회 유지) + **OnEvent 직렬화 호출을 계약화**(event_consumer·asr_consumer 동시 호출 race 제거) + `--log-events`(기본 off; class_event·severity_change·asr_result만, `--out`과 독립·병용) + 순수 포매터 `app.FormatEventLine` | Accepted |
| GD-067 | ASR 대기 구간 관측성 + Go 런타임 config 분리(관측·설정만, 파이프라인 계약/parity 불변): ①`asr.StageParams.OnStatus` 훅으로 ASR 상태 전이(COLLECTING/PREPROCESSING/PROCESSING/IDLE)를 콘솔 노출 — ASR은 `collect_timeout`(2.5s)+`tail_margin`(0.5s) 동안 **설계상 대기**하는데 그 사이 detect 전이가 없어 콘솔이 죽어 보였다(추론은 6ms로 무관). ②`--log-verbose`로 per-frame `severity_status`/`yamnet_scores` 하트비트. ③`go_port/configs/event_detection.yaml`(Python/src는 수정 금지 SSoT라 사본) — `human_speech` onset 0.35→0.60·active 0.55→0.75 | Accepted |
| GD-068 | 파일 리플레이 캡처 적응 경로 정합 + 리샘플러 품질 스펙(GD-019 supersede): ①`NewFileSourceFromWAV`가 sr≠16k를 에러가 아니라 **라이브와 동일한 `audio.Adapter`**로 적응(16k 입력은 `ident` 바이트 동일 유지). ②`ResampleTaps` 기본 **32→128**(실측: 10kHz 앨리어싱 -21.9→-119.9dB, 7kHz 통과대역 -2.5dB→-0.02%; 비용 RTF 0.003). ③리샘플러 parity를 **"torchaudio 샘플 재현"이 아니라 "절대 스톱밴드 스펙 + 느슨한 교차검증"**으로 정의 | Accepted |
| GD-069 | 리플레이 기반 튜닝·회귀 하네스 `acu-sed-eval`(P1): 판정 로직은 `internal/eval` 순수 패키지(tag·모델·클립 없이 테스트) + cmd는 `app.Run` 재사용하는 **오프라인 소비자**. ①기준선을 **"추측한 도메인 기대"가 아니라 "실측 후 고정"**으로 정의 — FAIL 시 엔진/기대치 중 무엇이 틀렸는지 구분 가능하게. ②분포 수집은 `yamnet_scores`(상위 8개)가 아니라 **모델 데코레이터로 전체 class_scores** 관측(저점수 클래스 유실 방지). ③**P5(aggregate_groups, 016) 착수 권고** — 실측상 비명 1건이 3~6 카테고리 동시 점화로 aggregate 7~9.4(EMERGENCY 임계 3.0) | Accepted |
| GD-070 | 상관 카테고리 그룹 `aggregate_groups`(P5, Go 확장): 한 사건이 상관 카테고리 여러 개를 동시 점화해 aggregate가 과도 상승하는 것을 제어. **미선언 시 기존 SUM과 비트 동일**(골든 12종이 증명). mode `max`(+`secondary_weight`)와 `residual_max`. ①순수 MAX는 **과교정**이라 동반 증거 계수 0.25 도입(설계 의도는 동반 증거를 요구하는 것이지 무시하는 게 아니다). ②`loud_unknown`은 latch 아티팩트가 아니라 **대수적 항등식**(raw 합이 정확히 1.0000) → `residual_max`. ③soft/nonsoft 판정은 **억제 이전** 기여로(WARNING 캡 오작동 방지) | Accepted |
| GD-071 | Speech/ASR 설정 YAML 외부화 + 발화 기준선(P2+P3, Go 확장): 운영 YAML에 `speech_fsm:`/`asr:` 섹션 추가, 로더는 **소비자 패키지**(`speech.LoadFromYAML`/`asr.LoadFromYAML`) — 공용 `internal/config`는 speech·asr가 이미 그걸 import해 **순환이라 불가능**. 섹션 없으면 Default 그대로(동등성 테스트로 증명). 부분 지정은 **키 존재 검사**라 "0 명시"와 "미지정"이 구분된다. ★P2 재정의: detect(0.60/0.75)와 speech_fsm(0.35/0.20)은 "같은 값의 이원화"가 아니라 **서로 다른 신호**를 본다 — detect는 `max(EMA, peak_hold)`, speech FSM은 **EMA만**. ★실측 발견: detect가 잡는 발화의 **10건 중 1건**을 speech FSM이 못 자른다(candidate_hold 미충족) → 기준선 `speech_weak_cut`으로 고정 | Accepted |
| GD-072 | speech 경로 품질 결함 2종 해소(설정 튜닝 + 기존 훅 배선, 코어/parity 불변): ①**`speech_fsm.ema_alpha` 0.25→0.35** — 015가 0으로 잠가둔 `speech_weak_cut`(detect는 잡는데 FSM은 못 자름) 해소. 근본 원인은 임계값이 아니라 **EMA가 짧은 발화 안에서 enter까지 못 올라오는 것**. 2차원 그리드 18조합 실측: α≥0.35면 enter/hold 어느 조합에서도 해소, `candidate_hold` 2→1로도 되지만 **지속성 요구를 없애는** 것이라 미채택. 시드 12클립 오탐 0. ②**`TriggerActive` 배선**(app 레벨 관찰, detect 코어 불변) — 연속 발화 시 재진입 경로가 죽어 첫 결과 후 ASR이 멈추던 갭. **라벨별 집합**으로 추적(Python `is_category_active` = 카테고리 안 어느 한 클래스라도 ONSET/ACTIVE) | Accepted |
| GD-073 | 실기 발화 onset 미탐 진단(017) — **임계값 변경 없음**: ①착수 즉시 막힌 갭을 먼저 해소(`WAVE_FORMAT_EXTENSIBLE`+int32 PCM 미지원 → 실기 녹음을 아예 못 읽었다. SubFormat GUID 환원 + int32 디코딩, 오독 방지 테스트). ②실측 결과 **세 가설이 전부 반증**: (a)임계값 과상향 아님(missed 클립 Speech raw **p50 0.9952** ≫ onset 0.60) (b)레벨 게이트 아님(rms **p50 -38.4dB** ≫ -55) (c)모델 한계 아님(YAMNet이 거의 1.0). ③**미탐이 재현되지 않았다** — missed 4종이 control과 구분 없이 정상 점화. 결함은 파일/detect 경로가 아니라 **라이브 캡처 경로**에 있을 가능성이 크다. ④onset 하향은 **역효과 실측**: 0.60→0.45만 해도 사용자 ambient 녹음이 human_speech 오탐 → GD-067의 0.60은 이 환경에서 정당하다(Supersede 안 함) | Accepted |
| GD-074 | 라이브 캡처 덤프 `--capture-dump`(진단 도구) + ORT 종료 abort 수정: ①캡처 적응 후·RingBuffer 직전, 즉 **detect가 실제로 본 16k mono**를 WAV로 남겨 라이브↔파일 경로를 직접 대조. Source 데코레이터라 파이프라인 불변이나 **ErrSource를 보존**해야 한다(RunInput의 타입 단언으로 디바이스 복원이 켜지므로 그냥 감싸면 GD-027/028이 조용히 죽는다). ②기존 결함: 세션·ORT 환경을 닫지 않고 `os.Exit`해 C++ 정적 소멸자가 `mutex lock failed`로 abort → **exit code 0이 아니라 SIGABRT(2)**(GD-044 위반). model/asrModel을 `io.Closer`로 닫고 `app.ShutdownBackend()`(tag 격리)로 환경 파괴 | Accepted |
| GD-075 | ASR 재진입 **전진 가드**: 016이 살린 재진입 경로가 링 전진량을 보지 않아 **같은 오디오를 반복 인식**했다(실측 33초 녹음에서 17건 중 16건이 동일 구간). `Machine.lastProcessedEndTs` + `ShouldReenterFromRing`으로 "직전 처리 구간을 `min_segment_seconds` 이상 지났을 때만" 재진입 → 같은 녹음 **17건→2건**. Python 원본엔 없는 가드다(재진입을 살리자 드러난 rough edge라 Go에서 개선). 016의 end-to-end 테스트는 `pacedSource`로 교체(FileSource는 링이 정지해 가드가 올바르게 막는다) | Accepted |
| GD-076 | Scream 헤드(전이학습) 통합 — YAMNet **분류기 불변**, `output_1`(1024 임베딩)→얕은 MLP 헤드→`sigmoid`를 **`__scream_head__` 2차 합성 클래스**로 class_scores에 가산 주입(`__loud_unknown__`과 동일 패턴). opt-in(`--scream-head`), 미지정 시 바이트 동일 → sed_onnx 골든 불변. parity 골든(logit_abs<1e-4) + **sha256 feature-parity 가드**(YAMNet 교체 시 조용한 정확도 누수 차단). 헤드 onnx는 `*.onnx` 정책상 미추적, 텍스트 계약만 커밋. 018=스코어 생성까지(detect 연결은 019) | Accepted |
| GD-077 | Scream 헤드 **detect 연결**(019): `human_scream_shout`에 `__scream_head__`를 **추가 클래스**로(카테고리 내부 MAX — YAMNet Screaming 유지, INTEGRATION.md §3의 '신호 교체'가 아니라 사용자 결정 '2차 합성 클래스'). 임계값은 헤드 스케일(active 0.915 등). 실측: head off→on 12클립 중 **2건만** 변화 — **scream_2 ATTENTION→WARNING**(YAMNet이 놓친 비명을 헤드가 0.989로 잡아 014 민감도 손실 회복)·scream_4 final EMERGENCY→WARNING(max EMERGENCY 유지). 기준선 2개(head-off seed_clips.yaml 불변 + head-on seed_clips_scream_head.yaml). FA 감소는 시드셋에 오탐-비명이 없어 미측정(020 관문) | Accepted |
| GD-078 | 헤드 효과 측정 하네스 `compare`(프레임 레벨 미탐/오탐) + 멀티라벨 계약: detect FSM 없이 YAMNet-scream vs 헤드-scream을 프레임 단위 비교(2×2 혼동표·결합 4종 augment/replace/gate/weighted·recall/fa_proxy·네거 자동수집). **오프라인 소비자**(코어 불변). 멀티라벨 헤드는 eval 전용 배선(`HeadClasses`→`__head_<class>__` 주입, binary·런타임 불변). 실측: 헤드는 **미탐 감소는 확실**(YAMNet 놓친 32프레임 회복·손실 0), **오탐은 augment(019)면 늘지만 weighted/gate로 YAMNet veto해 완화**(싸움 fa 27%→1%) | Accepted |
| GD-079 | `compare` 관측성(022): 프레임 **타임라인**(`--timeline`) + **YAMNet top-K**(`--show-top`). 산식·판정 불변(FrameFlag가 021 지표 재사용), 기본 off. **관측이 021 해석을 교정**: 헤드 오탐은 '싸우는 말소리'가 아니라 **침묵(YAMNet Silence 1.000)·한숨/신음** 프레임에서 난다(실제 발화 구간은 헤드 옳게 낮음). 클립-max가 그 해석을 가렸다. weighted-veto 전제(YAMNet=0) 확정 · 오탐 최장 3.4s 연속(FSM latch로 못 지움) | Accepted |
| GD-080 | `compare` 레벨 게이트 관측(023): 022가 밝힌 침묵-오탐을 detect `min_rms_db_for_onset`(-55dB)가 막는지 측정(프레임 근사·기본 off·산식 불변). 실측: **augment fa 26.9%→4.5%**(제거분 전부 -72~-84dB 깊은 침묵), recall 93.2%→88.6%(소폭). **우선순위 재조정**: 침묵 오탐은 결합 방식(weighted)·v3 재학습이 아니라 **이미 있는 레벨 게이트로 해결** → augment 유지가 더 단순·고recall. 잔존 4.5%는 큰 소리 한숨/신음(게이트 무관, v3 대상) | Accepted |
| GD-081 | 네거티브 매니페스트(`negative_clips.yaml`, `must_not_trigger`) + 레벨 게이트 **이벤트 층위** 검증(024): evaluate(detect FSM 전체)로 023 프레임 근사를 확인. 침묵-오탐은 게이트가 이벤트 층위에서도 차단 ✅. 그러나 **게이트 통과 잔존 오탐 = 큰 소리 격앙 말소리**(sample_4 ts19.68 head 0.952 > onset 0.824, YAMNet=Speech) → head-on에서 실제 `human_scream_shout` 오탐 이벤트. 023의 "잔존=한숨" 지목은 타임라인 40행 절단 때문이라 **정정**. v3 하드네거 최우선 = loud/격앙 말소리 | Accepted |
| GD-082 | **AND 게이트** 결합(측정 전용, detect 미연결)(025): `head≥0.824 AND yamnet_scream≥0.15`. POS 5·NEG 3에서 **and_gate 5/5·0/3**(augment 3/3 오탐, weighted 3/5·gate 1/5로 진짜 비명 사망) → **021 weighted 권고 정정**. 평탄 구간 yamnet_thr [0.06, 0.30], 안전 마진 6.6배. 네거 `neg_fight_1/2/3` 추가. **약점: recall이 YAMNet 비명 민감도에 종속**(YAMNet이 놓친 비명은 미탐). 다음: positive 확충 → 026 detect 연결 | Accepted |
| GD-083 | **브라우저 실시간 모니터**(026, 신규 설계): `internal/web`(순수 Go, 기본 빌드 포함) + `acu-sed --web`. 엔진 메시지는 JSON 그대로 WebSocket `/ws`로, 보조 메시지 4종(hello·audio_level·asr_status·segment) 추가. 브라우저별 bounded 큐 DROP_OLD(Publish 무블록), 새 접속엔 최근 기록 스냅샷. 화면은 go:embed. 음량은 SED 관측 훅 `OnScore`/`OnSedScore`(nil이면 불변). 발화 WAV 제공은 `--web-audio`로만(프라이버시). 기기가 준 페이지는 끊겨도 시뮬레이션으로 넘어가지 않는다. 인증 없음(LAN 데모 전제) | Accepted |
| GD-084 | **사이렌 음높이 패턴 검출기**(027, 신규 설계, 학습 없음): `internal/siren` — 32ms 프레임 FFT로 주 음높이·배음 순도를 구해 최근 4초 궤적에서 미끄러짐·주기 반복·지속음·단속음 4패턴을 0~1로 매기고 `__siren_dsp__`로 주입(`--siren-dsp`, 모델 래퍼). 근거: YAMNet은 0.96초 조각이라 음이 머물거나 좁게 오가는 경보를 Music으로 본다(실녹음 경보 프레임 52%). 실녹음 경보 인식 YAMNet 36%/30% → 합집합 52%/51%, 음성 21클립 오탐 소수 프레임(onset_hold 2로 차단). 비용 hop당 0.1ms | Accepted |
| GD-085 | **복합 사건 검출**(027, 신규 설계): `internal/composite` + YAML `composite_events:` — 성분(라벨 묶음)을 최근 3.84초에서 모아 서로 다른 성분 N종↑ + required_any 포함이면 사건. 521개 점수 전체를 보는 모델 래퍼가 `__vehicle_crash__` 주입, 전용 카테고리 `vehicle_crash`(가중치 3.0)가 받는다(`--composite`). subpattern_bonus(기준 클래스 필수·같은 프레임·≤0.10)로는 "가중치 낮은 생활음으로 쪼개지는 사고"를 못 푼다. 구분자=차량 성분. 실측: 사고 긴급 1%→10~11%, 주방·문 0% | Accepted |
| GD-086 | **캡처 백엔드 명시·장치 선택·소프트웨어 게인**(028): `audio.CaptureConfig.Backend`(""자동\|alsa\|pulseaudio\|coreaudio) → malgo 백엔드 강제, `--device`를 실제 장치 선택에 적용(그동안 무시되던 결함 — 이름 정확/부분 일치, 못 찾으면 목록과 함께 실패), `Gain`/`--mic-gain`(적응 후 배율·클리핑). 근거: Ambarella에서 Pulse가 자동 선택되어 ALSA softvol(dmic_gain +33dB)을 건너뛰어 −71dBFS | Accepted |
| GD-087 | **Ambarella CV72 배포 기준선**(028): 설치는 `/mnt/data/siren`(루트 여유 22MB라 금지), ORT는 보드 venv의 1.25.1 재사용(API 22 하위호환), `--capture-backend alsa --capture-rate 16000 --capture-channels 2`, **DMIC Gain 189(+18.6dB)**(출고 237은 조용한 방 −36dBFS·피크 −4로 과함 → −51/−40), 실행은 `tools/board/run_ambarella.sh`. 모니터에 엔진 CPU·메모리(`sys_stats`). 보드 골든 PASS, CPU ~11%/1코어 | Accepted — **(C) 오디오 값(16k·DMIC 189)은 GD-091로 대체** |
| GD-088 | **총성 순간음 검출기**(029): `internal/impulse` — 100Hz 고역통과·5ms 에너지 점프 후보 → 상승(10%→50%)·크레스트·초반 20ms 중심·고역 비율·상대 크기 → 0~1, `__gun_impulse__`(`--gun-impulse`, 모델 래퍼). 근거: 총성 vs 폭죽·문 실측 상승 1.0 vs 13ms·중심 1.7k vs 0.57kHz. 강한 순간음 총성 30 / 헷갈리는 소리 0~2 | Accepted |
| GD-089 | **총성 복합 사건 + 복합 사건 우선순위**(029): `composite_events`에 `exclude_any`·`component_min_score`·`suppressed_by` 추가, `gunfire_event`(총 라벨≥0.3 또는 순간음≥0.5 필수 + 폭발류, 강한 유리면 제외, 가중치 3.0, blast_impact 그룹), `vehicle_crash`는 총성이면 제외·총성 사건이 성립하면 억제. 총성 긴급 51→60%, 폭죽·문·유리 오판 0, 총성의 사고 오인 2→0 | Accepted |
| GD-090 | **조건부 정규화**(030): `internal/normalize`(`--normalize`) — 창 RMS가 최근 30초 바닥(하위 10%)보다 6dB↑일 때만 **모델에 넘기는 사본**을 목표 −20dBFS로(최대 +20dB, 피크 0.9) 키운다. 가장 안쪽 래퍼라 사이렌·순간음·위험 가중치 음량은 원본. 입력 게인을 올리면 잡음까지 커져 "차량" 오인(DMIC 255) → 소리가 있을 때만. 총성 −10dB 긴급 25→47%. 대가 폭죽·문 총성 오판 0→2. 보드·맥 실행 스크립트 기본 켬(보드 비교에서 켠 쪽이 좋음) | Accepted |
| GD-091 | **Ambarella 오디오 기준선 갱신 + 데모 실행**(030, GD-087 (C) 대체): 캡처 **48kHz**(16k는 ALSA plug 변환으로 총성이 헤어드라이어로 들림 → 엔진 리샘플러), **DMIC Gain 210(+25.1dB) 고정**(실행마다 재설정·확인, `DMIC=` 제거), 컨트롤 없으면 `arecord -D dmic_gain`으로 생성. 보드 총성은 음향 경로로 고음 −4~7dB·상승 19.5ms → **소프트웨어 EQ 보정은 적용 안 함**, 스피커 배치로 해결. `./run.sh` = 정리·믹서·백그라운드·웹 확인 | Accepted |
| GD-092 | **go.mod 지시어 `go 1.25.0`**(031, GD-004 대체): SIREN 워크스페이스(`go.work`)의 Go 모듈 4개를 가장 높은 버전(`Motion_Sensor`의 1.25.0)에 맞춤 — PyToGo가 통합 메인으로 Motion_Sensor 패키지를 쓰게 되므로. 루트 결정 SD-008 | Accepted |
| GD-093 | **CCTV 제품 보드 오디오 = ipnc 플러그인 포트**(034, `--source ipnc`): 127.0.0.1:60001, G.711 µ-law 8k, 믹서는 카메라 설정 | Superseded → GD-099 (2026-11-27, 입력은 대체 경로로 남김) |
| GD-094 | **AcuSed 재구성**(036): 이름·go.mod 루트·SEIREN이 import하는 공개 API `acused`·플랫폼 폴더·입력은 `source/`. **(A)의 저장소·모듈 경로는 GD-098로 대체** | Accepted (A 일부 Superseded → GD-098) |
| GD-095 | **추론 백엔드**(036): 공통 ONNX(CPU) `backend/onnx`, 플랫폼 전용(RKNN·CVflow)은 나중에 플랫폼 폴더에 | Accepted |
| GD-096 | **자산·빌드**(036): 자산은 `platforms/<p>/assets/`(git 제외, ASSETS.md), 빌드는 각 플랫폼 환경, CGO만 태그 격리 | Accepted |
| GD-097 | **설정**(036): 엔진 규칙 `configs/engine/` 4파일 + 플랫폼 `config.yaml`, 플래그 최소화 | Accepted |
| GD-098 | **저장소·모듈 경로 변경**(038, GD-094 (A) 일부 대체): 원격 `AcurisDev/AcuSed`(SSH 별칭 `github.com-acurisdev`), 모듈 **`github.com/acurisdev/acused`** | Accepted |
| GD-099 | **CPRO 플러그인 SDK(Compass) 연동**(039, 041에서 보드 확인 → GD-093 대체): cgo 한 바이너리(`-tags compass`, C 호출부만 얇게, 청크 처리는 순수 Go) · 위치 `platforms/ambarella/compass/`(헤더 git, `libcompass.so.1`은 assets) · 입력 `compass_audio` PCM **16 kHz** mono mix · 빠진 청크는 seq 기준 무음 채움(최대 3초) · generation 변경은 무음 없이 리셋 · REFUSED면 캡처 속도로 다시 열기 · 제품 보드 기본값 = compass(보드 확인 2026-11-27) | Accepted |
| GD-100 | **CCTV 플러그인 패키지**(041): 이름 `acuris_sed`·APPNAME `acused`·첫 버전 0.1.0 · SDK `default_plugin` 틀 복사(설치·부팅 스크립트는 그대로, `startapp.sh`는 `--config`·8090 방화벽만 추가) · 모델·설정·규칙은 `bin/`, lib은 `lib/` · 로그는 앱이 `output.log_file`(5MB 회전) · 서명은 SDK `enc2_sign.sh`를 제자리에서 · 8090 모니터는 시험 동안 켬 | Accepted |
| GD-101 | **원음 듣기**(042): 입력 원음(SDK가 준 PCM 그대로, 게인·변환 전)을 웹 모니터 별도 WebSocket `/audio`로(헤더 32B "ACA1" + S16LE) · 화면 Play/Stop·형식/크기/레벨 표시 · `output.web.live_audio`(기본 끔, 개인정보) · 듣는 브라우저 없으면 무비용, 있으면 브라우저별 32청크 DROP_OLD · tap은 `acused.RawTapper`(compass만) | Accepted |

---

## GD-001 — 포팅 원칙
- **Accepted.** 문법이 아니라 **계약과 상태 전이의 동등성**을 옮긴다. Python 구조를 1:1 복제하지 않고 goroutine/channel/context로 최적화한다. "동등해 보이는 새 구현"으로 대체하지 않는다.
- 근거: [../CLAUDE.md](../CLAUDE.md), [go_porting_plan.md](go_porting_plan.md) §2.

## GD-002 — Python 원본 불변
- **Accepted.** `Python/src/`는 SSoT, 변경 금지(참조·골든 생성 목적의 import만). `.claude/settings.json`의 deny 규칙으로 편집을 물리적으로 차단.
- 근거: CLAUDE.md 절대 규칙, `.claude/settings.json`.

## GD-003 — Go 모듈·패키지 구조
- **Accepted.** module `github.com/acuris/pytogo`. **도메인 그룹형**: `config` / `msg` / `rt`(큐·드롭·메트릭·시스템이벤트·wiring·러너) / `audio`(ringbuffer·levels·source) / `sed`(loop·Model, `onnx` 백엔드) / `detect`. `internal/` 중심.
- 근거: [go_port/README.md](../go_port/README.md), go_porting_plan.md §C.
- 비고: 초기 Python 1:1 미러링(config/queue/metrics/… 개별 패키지)에서 도메인 그룹형으로 재구성. `runtime` 이름은 표준 라이브러리 충돌로 배제.

## GD-004 — go.mod 지시어 go 1.23
- **Superseded by [GD-092](#gd-092--gomod-지시어-go-1250-워크스페이스-통일) (2026-10-29).** 당시 결정: 개발 툴체인 최신(1.26.x)이라도 최소 버전은 1.23으로 낮게 유지 → Linux 배포판/오프라인·펌웨어 빌드 범용성. 1.22+ for 루프 변수 per-iteration(goroutine 안전), 제네릭 1.18+ 충족.
- 근거: CLAUDE.md Go 개발 환경.

## GD-005 — 오디오 포맷
- **Accepted.** 엔진 고정 = 16kHz **mono float32** 웨이브폼([-1,1]). 디바이스 실제 포맷(48k·스테레오·int16 등)은 `audio` 캡처 경계에서 resample·downmix·변환해 흡수. 캡처 config는 엔진 `Settings`와 분리.
- **왜 float32**: YAMNet은 log-mel(FFT)을 분류하지만 FFT 입력이 곧 float32 시간영역 샘플. 레퍼런스 프런트엔드도 float32 end-to-end(실측). float64 불필요, int16 저장 금지.
- 근거: go_porting_plan.md §C9, python_dev_status.md §7.3.

## GD-006 — RingBuffer 구조 유지
- **Accepted.** single-writer/multi-reader + `sync.RWMutex` 공유 버퍼(절대 샘플 카운터, stream_ts range read, overwrite)를 유지 — 이미 Go 정석. lock-free seqlock/goroutine-owned ring은 배제(과설계·hot path 불리). 할당 절감용 `ReadInto(dst)` 추가.
- 근거: go_porting_plan.md §C3.

## GD-007 — 스레드간 시스템 = 채널 기반
- **Accepted.** Python `RuntimeWiring`(god-object)+콜백을 1:1 이식하지 않는다. **타입드 채널 backbone + 단일 `context` 취소 트리 + 명시적 배선(방향 지정 채널) + `WaitGroup` 합류**. 예외→SystemEvent(THREAD_DIED) 승격(`recover`).
- **예외**: DROP_OLD는 순수 채널로 원자적 구현 불가 → `rt.Queue[T]` 래퍼가 내부 `sync.Mutex`로 "빼고-넣기" 원자성 보장. 드롭 큐가 유일하게 mutex를 쓰는 지점.
- 이 계층은 detect parity에 영향 없어(골든이 큐를 거치지 않음) 자유롭게 최적화.
- 근거: go_porting_plan.md §2, §C2, §C8.

## GD-008 — 설정 포맷 혼합 유지
- **Accepted.** **YAML**=사람이 튜닝하는 설정(`event_detection.yaml`; 주석·중첩·defaults) — 정본 1개를 Python·Go가 같이 읽어 parity 보장. **JSON**=기계 교환(메시지, 골든 fixture). **CSV**=`yamnet_class_map.csv`. YAML→JSON 변환은 주석 소실·이중 관리·parity 위험으로 하지 않음. `yaml.v3`는 순수 Go(크로스컴파일 무관).
- 근거: go_porting_plan.md §C4 설정 포맷 결정.

## GD-009 — parity 판정 기준
- **Accepted.** 완전 비트 일치가 아니라 (1) FSM 상태전이 시퀀스·프레임 **정확히 일치** + (2) 수치 허용오차 **±1e-4**. detect(M3)를 가장 먼저·가장 엄격히.
- 근거: [test_plan.md](test_plan.md) §2, [../tools/golden/README.md](../tools/golden/README.md).

## GD-010 — detect 골든 생성 방식
- **Accepted.** `tools/golden/gen_detect_golden.py`가 Python 원본을 **import만** 하여 결정적 시나리오를 `EventDetector.process_scores`에 통과, 프레임별 결과(class_transitions/severity_transition/snapshot)를 `go_port/testdata/detect/<scenario>/`에 JSONL로 덤프. smoke_phase4는 시나리오 착안용(assert/print라 덤퍼 아님).
- 근거: tools/golden/README.md.

## GD-011 — 기준 백엔드 = waveform-input ONNX CPU
- **Accepted.** Phase 1 모델 실행 기준선은 waveform-input ONNX CPU(FFT가 그래프 내부). **유예**: log-mel exact 이식, RKNN(NPU), ASR. **미구현(신규 설계)**: Speech FSM, Segment Extractor, ZeroMQ, Supervisor.
- 근거: CLAUDE.md 범위, python_dev_status.md §10.

## GD-014 — detect 순회 순서 = config 정의 순서
- **Accepted.** Go map 순회는 무작위라, 순회가 결과에 영향을 주는 지점(카테고리 간 SUM `agg_score += contrib`, per-class 전이 목록 순서)은 반드시 **config 정의 순서**(=Python dict 삽입 순서)로 순회한다. Detector는 카테고리/클래스를 **슬라이스**로 보관하고 조회만 map으로 한다. class_fsms는 라벨 first-occurrence 위치·last-write 값(Python dict 의미)으로 dedup. 순서가 틀리면 float SUM이 ±1e-4 밖으로 새어 parity 실패.
- 근거: [go_porting_plan.md](go_porting_plan.md) §C4, event_detection.py의 dict 순회 지점들.

## GD-015 — detect 반올림 규칙
- **Accepted.** RingBuffer ts↔샘플은 `math.Round`(M2, GD 지시). **detect의 `int(round(decay_hold_steps*scale))`는 `math.RoundToEven`**으로 Python `round()`(banker's rounding)를 정확히 복제 — silence 구간(scale=0.5)에서 x.5가 실제 발생할 수 있어 half-to-even이 필요. 골든 3종은 rms=None이라 이 경로를 안 밟지만, `level_gate` 시나리오(rms 제공)로 커버.
- 근거: event_detection.py ClassFsm.step decay_hold 계산.

## GD-016 — detect 골든에 보조 메커니즘 시나리오 추가
- **Accepted.** 기존 골든 3종(siren_gunshot_ramp/emergency_confirm/preset_siren_ramp)은 rms=None·보조 메커니즘 비활성이라 subpattern·cooccur·repeat·level_gate·level_residual·sustained·soft·score_influence 경로를 안 밟는다. `tools/golden/gen_detect_golden.py`(Python **import만**, 원본 불변 — GD-010 방식 유지)를 확장해 per-frame rms 지원 + 위 메커니즘 시나리오 9종을 추가, 총 **12 시나리오**. 기존 3종은 byte-identical 유지 확인. YAML 로더는 골든이 안 다루므로 별도로 Python `load_config_from_yaml`→asdict JSON을 정답으로 교차검증(`testdata/detect_yaml/`).
- 근거: [test_plan.md](test_plan.md) §3(detect 매트릭스), GD-010.

## GD-017 — sed 루프 배선(M4)
- **Accepted.** Python `run_sed_thread`의 `on_system_event` 콜백·`ThreadContext.stop_event`를 1:1 이식하지 않는다(GD-007). Go에선 **`Params.OnSystemEvent func(rt.SystemEvent)` sink**(nil-safe, 예: `bus.Emit`에 배선)와 **`context.Context` 취소**를 쓴다. 폴링은 `time.Sleep` 대신 `select{ctx.Done(); timer}`로 취소에 즉시 반응(graceful). `MaxWindows`는 `int`로 **<=0이면 무제한**(Python `None` 대응, Go zero-value 관용). predict 에러·**panic 모두** `recover`로 THREAD_DIED 승격(crash 금지). Model 인터페이스는 소비자(sed)에 정의(plan §C7).
- **주의**: `msg` 공통 필드 normalize의 `StreamTs`는 typed struct 한계로 0.0을 "없음"으로 본다(발행 경로는 생성자가 명시 설정하므로 무해).
- 근거: [go_porting_plan.md](go_porting_plan.md) §C5·C6·C7, sed_thread.py, [GD-007](decisions.md).

## GD-018 — Settings 위치 + audio↔rt 순환 회피
- **Accepted.** `Settings`는 `internal/config`(GD-003 도메인 패키지). `rt.Wiring`은 Python `RuntimeWiring`처럼 공유 리소스(RingBuffer 포함)를 묶으므로 `rt→audio` 의존이 생긴다. 따라서 audio는 rt에 의존하면 안 된다(순환). **audio input 루프는 rt.SystemEvent 대신 중립 `audio.AudioEvent` sink 콜백**으로 이벤트를 내보내고, `cmd`가 이를 `rt.SystemEvent`로 어댑트한다(kind 문자열은 rt.SystemEventKind 값과 동일). GD-007(god-object 대신 명시 배선) 정신에 부합.
- 근거: go_porting_plan.md §C8, GD-007.

## GD-019 — FileSource 포맷 적응 정책
> **Superseded by [GD-068](#gd-068--파일-리플레이-캡처-적응-경로-정합--리샘플러-품질-스펙) (2026-07-20).**
> "파일은 오프라인 변환 권장"이 실사용에서 막혔다: 시드 클립(`Python/src/sample_sound/`)이 전부
> 44.1k/48k/24k 스테레오라 P1 튜닝 하네스가 **클립을 열 수조차 없었다**. 아래는 당시 판단의 기록이다.

- **Accepted (resample은 GD-026에서 해제 → 파일 경로는 GD-068에서 해제).** FileSource는 **WAV sample_rate가 엔진 sample_rate와 일치**해야 한다(다르면 `NewFileSourceFromWAV` 에러). FileSource 자체는 downmix(다채널→mono)+dtype(int16·float32→float32 [-1,1])만 하고 **resample은 하지 않는다**(파일은 오프라인 변환 권장). **LiveSource(라이브 캡처)는 resample 필요** → GD-026에서 순수 Go 안티앨리어싱 리샘플러로 해제. stream_ts는 누적 샘플수/sr로 주입(결정적, wall-clock 미사용).
- 근거: go_porting_plan.md §C9, GD-005, [GD-026](decisions.md).

## GD-020 — 조립/종료 방식
- **Accepted.** `Build`는 리소스 생성만. 배선·실행은 `cmd`의 얇은 `runPipeline`에서: 방향 명시 없이(내부 큐) FileSource→input→RingBuffer→sed.Run(DummyModel)→sed_score 소비자, SystemBus 소비자를 `rt.Runner`로 기동. `Runner.Go`는 `defer recover()`로 panic→THREAD_DIED 승격(crash 금지). 종료는 `context.WithCancel` 전파 + `Runner.Wait()`(WaitGroup) 합류. Supervisor 미구현이라 이벤트 소비자는 로그/카운트 최소만(과설계 금지).
- 근거: go_porting_plan.md §C8, threading_runtime.py(ManagedThread), GD-007.

## GD-021 — ONNX 모델 경로/자산 관리
- **Accepted.** 모델 가중치는 **리포에 넣지 않는다**(`.gitignore`가 `Python/src/models/*.onnx` 제외). `go:embed` **금지**(대용량·라이선스·drift). config의 `model_path`/`class_map_path`로 **런타임 경로 로딩**. Phase 1은 기존 `Python/src/models/`를 그대로 가리켜 Python 골든과 **동일 가중치** 사용(drift 방지). 골든 fixture(`testdata/sed_onnx/`)는 결정적 합성 16k mono 입력 + 기대 class_scores만 커밋하고, 사용한 **모델 파일명 + sha256**을 `config.json`에 기록해 재현자가 동일 파일을 쓰게 한다. ORT 공유 라이브러리 경로는 env `ORT_DYLIB_PATH`.
- 근거: CLAUDE.md 자산 규칙, [GD-012](decisions.md).

## GD-025 — CNN-only(logmel→CNN) ONNX 백엔드
- **Accepted.** `OnnxYamnetLogMelSedModel`를 `internal/sed/onnx` `LogMelOnnxModel`(sed.Model, tag onnx)로 이식. 경로: pcm → `logmel.Streamer`(CPU, 순수 Go, GD-024) → (96,64) → CNN-only ONNX(model_logmel_in_96x64) → class_scores. 사용자 실배포(Rockchip RKNN)를 위한 portable parity 앵커.
- **CNN 특성**: waveform 모델과 달리 **(T,C) aggregation 없음** — CNN이 클래스 벡터를 직접 출력. 후처리 = vectorize((1,C)→row0 / (C,)→그대로 / else flat) + class map. 후처리·config는 **tag 밖 순수 Go**로 분리(유닛 테스트 tag 무관).
- **입력 배치 자동판별**: CNN input rank로 결정(rank 2 → (96,64) = model_logmel_in_96x64 / rank 3 → (1,96,64) = ..._b1_96x64). waveform용 `--force-batch-dim`(기본 true)을 logmel-onnx엔 적용하지 않는다(적용 시 rank 불일치 에러 — 실측 확인).
- **스트리머 재사용**: 모델이 `logmel.Streamer`를 보유. sed.Run의 연속 hop-정렬 윈도우(0.96s/0.48s)에서 fast-path가 물림(실측 FastRate 0.75, HopFrames 48) — Python OnnxYamnetLogMelSedModel와 동일. 미정렬/overlap 미스매치는 full fallback(정확성 동일).
- **parity(GD-009)**: fp32 CNN-only 정본. Go(logmel fft→CNN) class_scores vs Python(logmel fft→CNN) **max|Δ|≈1.4e-6 ≤ 1e-4**. end-to-end(FileSource→logmel-onnx→detect→event)가 Phase 1 waveform ONNX 경로와 **동일 이벤트 카운트**(교차 sanity).
- **fp16(후속)**: 이 리포의 fp16은 **RKNN 전용**(model_logmel_in_96x64_fp16.rknn; fp16 ONNX는 없음). fp16 CNN은 Float16 텐서 I/O + tolerance 완화(~5e-4) 필요 → **RKNN 백엔드 단계에서 배선**(이 fp32 ONNX 경로를 parity 앵커로). Go 인터페이스(LogMelOnnxConfig/sed.Model)는 임의 CNN 모델 경로를 받도록 이미 설계.
- **backend factory**: `--backend logmel-onnx`(-tags onnx). tag 없이 지정 시 명확한 에러.
- 근거: sed_model_onnx.py OnnxYamnetLogMelSedModel, smoke_logmel_input_onnx.py, [GD-011](decisions.md)·[GD-012](decisions.md)·[GD-024](decisions.md).

## GD-024 — log-mel 프론트엔드 pure-Go 이식
- **Accepted.** `logmel_frontend.py`(yamnet_log_mel_from_waveform, YamnetLogMelStreamer)를 `internal/logmel`(순수 Go, CGO 없음)로 이식. **GD-011 유예의 부분 해제** — waveform→CNN-only(model_logmel_in_96x64, NPU 친화) 경로의 **선처리(log-mel)만** Go로. RKNN/ASR·log-mel exact 비트일치는 여전히 유예.
- **파라미터**: 자산에서 로드(하드코딩 금지) — patch=15600(0.975s; SED window 15360과 달라 내부 pad/trim), frame 400/step 160/fft 512/mel 64/frames 96/eps 1e-3.
- **backend 2종**: `fft`(기본, 순수 Go radix-2 float64 FFT → magnitude float32; Python fft/pocketfft 참조, 고성능). `matmul`(참조/ONNX-exact, float32 rfft_const_t matmul; ONNX 그래프=RKNN ground truth). matmul의 rfft_const_t(~1MB)는 **미커밋**(WithRFFTConstT 주입, parity/디버그 전용).
- **상수 자산(GD-021 방식)**: npz에서 추출한 `window.bin`(1.6KB)+`mel_weights.bin`(65.8KB)만 **커밋**(`internal/logmel/assets/`, sha256은 PROVENANCE.txt; npz==model.onnx initializer bit-identical 확인). go:embed로 로드. npz/rfft_const_t는 리포 미포함.
- **tolerance 근거**: log-mel은 FFT 라운딩으로 bit-exact 불가 → tolerance 기반. **실측**: Go fft vs Python fft log-mel max|Δ|≈**1.2e-6**(tol 1e-4), Go matmul vs Python matmul≈**2.4e-7**(tol 1e-5). **정본 기준**: Go fft log-mel→CNN-only→class_scores가 Python 대비 max|Δ|≈**8.9e-7 ≤ 1e-4**(GD-009). 즉 fft backend가 충분히 정확하며 실시간 경로로 적합.
- **성능(M1 Pro)**: full compute **0.58 ms/window**(RTF 0.0012), 스트리밍 fast-path **0.30 ms, 0 alloc**(RTF 0.0006, hop 정렬 시 head 재사용). 무할당 hot-path(scratch/더블버퍼).
- **희소 mel 최적화**: mel_weights는 삼각 필터뱅크라 **97.2% 0**(mel bin당 평균 7 탭). dense matmul(257 탭) 대신 **nonzero 탭만 k 오름차순 순회** → mel 단계 지배 비용 제거, 전체 **~4.2× 가속**. 0 항 스킵은 부동소수 no-op이라 **결과 비트 동일**(golden diff 불변). FFT는 정확도 우선 float64 radix-2 유지(추가 여지: real-FFT ~2×·split-radix, 현재 RTF≪1이라 불필요).
- **스코프**: 이번은 프론트엔드 라이브러리 + 골든/벤치. CNN-only ONNX wrapper(-tags onnx frontend→CNN)·RKNN는 후속(API만 맞춤).
- 근거: [logmel] `Python/src/acu_sed/logmel_frontend.py`, go_porting_plan.md §C7·C9, [GD-011](decisions.md)·[GD-021](decisions.md), [validation_phase1.md](validation_phase1.md).

## GD-023 — 파일 리플레이 링 용량 + ComputeLevels 수치 노트
- **Accepted (Phase 1 검증).** **파일 리플레이(FileSource)는 realtime 페이싱이 없어** 전체 오디오를 즉시 RingBuffer에 전달한다. 따라서 `ring_buffer_seconds < 파일 길이`면 링 overwrite → SED가 뒤처져 resync·초반 윈도우 스킵(무음 손실). **운영 요구: 파일 리플레이 시 ring ≥ 파일 길이**(또는 realtime 페이싱 — 후속/GD-013 범위). 하드닝: `FileSource.DurationSeconds()` + 러너가 ring 부족 시 경고 로그. (이식 로직 버그 아님 — 타이밍 특성.)
- **ComputeLevels 수치**: Go는 float32 **순차 합산**, numpy `np.mean(dtype=float32)`은 **pairwise 합산** → rms가 ~1e-6 차이, level_gate/level_residual 통해 aggregate에 ~3.77e-6 전파. **모든 상태전이 동일**, GD-009(±1e-4) 이내라 parity 유지. pairwise 하드닝은 선택(현재 불필요).
- 근거: [validation_phase1.md](validation_phase1.md) §5, [GD-019](decisions.md), [GD-009](decisions.md).

## GD-022 — detect 스테이지 위치 + event_output 다타입 큐 + backend factory
- **Accepted (M7).** event_detection 스테이지는 `internal/detect.RunStage(ctx, in *rt.Queue[msg.SedScore], out *rt.Queue[msg.Message], StageParams)`로 detect 패키지에 둔다(순수 로직 `Detector`와 같은 패키지, `detect→rt/msg` 의존은 plan §4 방향과 합치). **sed_score의 유일한 소비자**(별도 카운터로 훔치지 않음). `event_output`은 class_event/severity_change/severity_status/yamnet_scores를 함께 담으므로 **`rt.Queue[msg.Message]`**(M4 마커 인터페이스). backend 선택은 `cmd`의 factory를 build tag로 분리(`backend_noonnx.go`=dummy만+명확한 에러, `backend_onnx.go`=onnx.New). 종료는 sed+detect 완료(WaitGroup)→context 취소→Runner.Wait 합류(GD-020). `RunStage`는 처리 프레임 수를 반환.
- **주의**: yamnet_scores top-8 동점은 Go map 순서 부재로 label 오름차순 안정화(Python 삽입순서와 다를 수 있으나 yamnet_scores는 비-parity, §6). severity_status의 active_categories는 snapshot class_states에서 카테고리별 max rank(statusRank)로 재계산(event_detection_thread.py와 동일).
- 근거: event_detection_thread.py, go_porting_plan.md §C8, [GD-007](decisions.md)·[GD-017](decisions.md)·[GD-020](decisions.md).

## GD-012 — ONNX Go 바인딩
- **Accepted (M6).** `github.com/yalue/onnxruntime_go`(공식 ORT C API의 CGO 바인딩, `dlopen`으로 런타임 로딩) 채택. 근거: (1) waveform 모델의 **그래프 내 FFT/mel op**를 실제 ORT가 실행 → Python과 **동일 ORT** 사용 시 ±1e-4 넘어 **비트 일치** 달성(실측 max diff 0). (2) 순수 Go ONNX 런타임은 이 op들 미지원. (3) `SetSharedLibraryPath`로 라이브러리를 런타임 주입 → 빌드 시 ORT 불필요.
- **CGO 격리**: 세션 코드는 build tag `onnx` 뒤에만 둔다(`model_onnx.go`). tag 없는 기본 빌드는 순수 Go(prepare/aggregate/classmap/scores)만 컴파일 → detect/RingBuffer/sed 루프/DummyModel/FileSource는 **CGO-free 유지**. `sed.Model` 인터페이스로 소비자와 분리.
- **버전 핀**: onnxruntime_go 버전은 대상 ORT의 `ORT_API_VERSION`과 맞춰야 한다(불일치 시 "API version not available" 에러). ORT 1.22.x ↔ onnxruntime_go **v1.22.0**(bundled ORT_API_VERSION=22). ORT 업그레이드 시 바인딩도 함께 올린다.
- **크로스컴파일 주의**: CGO라 `GOOS=linux GOARCH=amd64|arm64` 빌드 시 **타깃 C 크로스툴체인(`CC=`)** + 타깃 `libonnxruntime` 필요. 순수 Go 경로(tag 없음)는 종전대로 크로스컴파일 무부담. 오프라인 빌드는 `GOTOOLCHAIN=local` 고려.
- 근거: go_porting_plan.md §6·§C7, [GD-011](decisions.md), [GD-021](decisions.md).

## GD-013 — 라이브 오디오 캡처 라이브러리
- **Accepted.** `github.com/gen2brain/malgo`(miniaudio 바인딩) 채택. 근거: 단일 C 소스로 **크로스플랫폼**(mac CoreAudio / Linux ALSA·PulseAudio / Windows) — portaudio보다 의존성 단순, cgo 빌드 용이. CGO라 **build tag `live`로 격리**(tag 없으면 LiveSource 미포함, FileSource만 = 기본 CGO-free green). 크로스컴파일 시 타깃 C 툴체인 필요(GD-012 ONNX와 동일 제약).
- **LiveSource**: `Source` 구현. 캡처 콜백은 non-blocking(적응 후 onBlock=RingBuffer.Append; 복사·논블록). 디바이스 open 실패는 Start error → 기존 RunInput retry/backoff/AUDIO_FATAL(M5)이 흡수. 중간 분리(언플러그) 승격은 후속(sink 배선).
- **실기 검증(mac CoreAudio)**: `-tags live`로 실제 mic 캡처 성공 — 48k int16 mono → 16k 적응 → SED → detect(yamnet_scores 발행), 실시간 캡처 타이밍이 구동. `-tags 'onnx live'`로 **mic→logmel-onnx→CNN→detect** 풀 경로도 실동작. THREAD_DIED 없음. (비결정적이라 CI 제외, 수동/tag 게이트.)
- 근거: go_porting_plan.md §C9, [GD-012](decisions.md)·[GD-026](decisions.md).

## GD-027 — 캡처 중간 디바이스 분리 복원력
- **Accepted.** 기존 `RunInput`(M5)은 `source.Start()` **최초** 실패만 retry/backoff/AUDIO_FATAL로 흡수했고, **캡처 도중** 디바이스가 사라지는 경우(USB 언플러그 등)는 대응 경로가 없었다(Start 성공 후 ctx.Done()만 대기). 이를 흡수하기 위해 `audio.ErrSource`(선택적 `Source` 확장, `Err() <-chan error`)를 추가했다: 소스가 구현하면 `RunInput`이 실행 중에도 이 채널을 함께 select해, 전달되는 오류를 **Start() 실패와 완전히 동일한 경로**(AUDIO_ERROR emit → attempts++ → MaxRetries 초과 시 AUDIO_FATAL, 아니면 backoff 후 `Start()` 재호출로 reopen)로 처리한다. 미구현 소스(FileSource 등)는 기존과 동일하게 ctx 취소까지만 실행 — 동작 변화 없음.
- **연속 실패 카운터 리셋**: `RetryPolicy.ResetAfter`(신규 필드, Python 원본에 없는 Go 확장, 0=비활성)만큼 소스가 실패 없이 계속 실행되면 `attempts`를 0으로 리셋한다(`waitRunning` 내부 1회성 타이머). 장시간 서비스에서 드문드문(예: 시간당 1회) 튀는 분리가 누적되어 AUDIO_FATAL로 이어지지 않게 하기 위함. `DefaultRetryPolicy()`는 `ResetAfter=30s`.
- **LiveSource(tag live) 연결**: malgo `DeviceCallbacks.Stop`(디바이스가 멈추면 항상 호출 — 의도적 Stop()과 하드웨어 상실 모두 포함)을 `errCh`에 연결하되, `LiveSource.Stop()`이 스스로 부른 것이면(`stopping` 플래그) 억제해 정상 종료와 구분한다.
- **재시도/backoff/이벤트/카운터 로직은 tag 무관**(`waitRunning`/`RunInput`은 순수 Go, malgo 없이 stub `ErrSource`로 단위 테스트 가능 — `scriptedSource`). malgo 특유부(`onStop` 콜백 배선)만 tag `live`.
- 근거: audio_input_thread.py(원본엔 이 경로 자체가 없음 — Go 전용 하드닝), [GD-013](decisions.md)·[GD-018](decisions.md).

## GD-028 — stream_ts는 LiveSource reopen 넘어 단조 증가
- **Accepted.** GD-026에서 stream_ts를 "출력(16k) 샘플카운트 누적"으로 정했다(`captureCore.outSamples`). 중간 분리 후 reopen 시 이 카운터를 **그대로 보존**한다 — `LiveSource.core`를 Start() 호출 간 유지하고, reopen 시 `captureCore.resetAdapter()`로 **리샘플러(Adapter) 상태만** 새로 만든다(디바이스가 바뀌었을 수 있어 이전 필터 히스토리를 이어 쓰면 안 됨). `outSamples`를 리셋하거나 다운타임을 벽시계 gap으로 채우지 않는다 — 대신 불연속은 그 순간 발행되는 AUDIO_ERROR 이벤트로만 표시된다. 최초 Start()는 `core == nil`이라 새로 만든다(카운터 0에서 시작).
- **왜**: RingBuffer/SED/detect의 시간축은 전부 stream_ts 기반(누적, 단조 증가 전제) — reopen 때마다 0으로 되돌리면 그 구간에서 ts 역행·중복이 생겨 다운스트림 계약이 깨진다. 벽시계 기반으로 다운타임을 메우는 대안은 실시간성 없는 결정적 카운터 원칙(GD-026)과 상충해 배제.
- 근거: [GD-026](decisions.md), [GD-027](decisions.md).

## GD-026 — 캡처 경계 적응 + stream_ts + config 분리
- **Accepted.** 디바이스 실제 포맷(48k/스테레오/int16 등)을 **audio 캡처 경계에서 흡수**해 엔진(16k mono float32 고정)에 새어들지 않게 한다(GD-005/§C9). 세 변환은 **순수 Go(tag 무관, 핵심 테스트 자산)**:
  - **resample**: 유리수 폴리페이즈 FIR(`Resampler`), **Kaiser windowed-sinc 안티앨리어싱**(기본 32탭/phase, β=8.6). 안티앨리어싱은 SED 정확도 직결(에일리어싱이 8k 이하로 접혀 오분류). 실측: 통과대역 완벽 보존, 14kHz(>8k Nyquist) **93dB 감쇠**. 스트리밍(블록 간 history) == 단발 비트 동일. 48k→16k 정수 3:1, 44.1k→16k 유리수 160:441 등 처리. 품질/지연 트레이드: 탭 수↑ = 감쇠↑·지연↑(group delay ~ P/2).
  - **downmix**(다채널→mono 평균), **dtype**(int16→/32768, IEEE float32 통과).
- **stream_ts = 출력(16k) 샘플카운트/16000**: wall-clock 드리프트/지터를 피하고 RingBuffer 타임라인과 정합(누적 출력 프레임 기반, 결정적).
- **캡처 config 분리**: `CaptureConfig`(device/capture_rate/channels/dtype/block_size/resample 품질)를 엔진 `Settings`와 **분리** — 플랫폼/배포별 교체(§C9). `--source file|live` + `--capture-*` 플래그.
- **공유 코어**: `captureCore`(적응+stream_ts)를 LiveSource(tag live)와 합성 디바이스 소스(테스트)가 공유 → 하드웨어 없이 통합 테스트.
- 근거: go_porting_plan.md §C9, GD-005·GD-019.

## GD-029 — sed_score fan-out (Speech FSM 추가 소비자)

- **Accepted.** Phase 2(Speech FSM)에서 sed_score를 detect와 동시에 소비해야 하는데(PRD §6.4/§6.6은 같은 source), 기존 `Wiring.SedScore`는 단일 큐+단일 소비자(`detect.RunStage`가 `TryGet`으로 훔쳐감) 구조라 두 번째 소비자를 그대로 붙이면 프레임을 서로 훔쳐 detect parity가 깨진다.
- **설계**: `internal/rt`에 제네릭 `RunTee[T any](ctx, in *Queue[T], outs []*Queue[T], streamTsOf func(T) float64, pollTimeout, threadName) error`를 추가한다. `in`의 유일한 소비자로 동작하며, 꺼낸 항목마다 `outs`의 각 큐에 `PutNowait`으로 복제한다(각 큐는 자기 자신의 drop 정책/maxsize 유지). msg 패키지에 대한 지식 없이 재사용 가능하도록 `streamTsOf` 추출 함수를 인자로 받는다(제네릭 T가 필드 접근을 보장 못 하므로).
- **기본(Speech FSM 비활성) 경로는 완전히 불변**: `sed.Run`이 그대로 `Wiring.SedScore`에 직접 쓰고 `detect.RunStage`가 그대로 직접 읽는다 — 오늘과 동일한 단일 홉. 이는 시험이 아니라 구조로 보장된다: detect 골든 테스트(`TestGoldenParity`)는 큐를 전혀 거치지 않고 `Detector.ProcessScores`를 직접 호출하므로 fan-out 유무와 무관하다.
- **Speech FSM 활성 시**: `sed.Run`의 출력 대상을 새 "raw" 큐로 바꾸고, `rt.RunTee`가 그 raw 큐의 유일한 소비자가 되어 `Wiring.SedScore`(detect 소비, 기존과 동일 spec)와 신규 `speech` 소비용 큐(동일 spec) 2개로 복제한다. 두 큐 모두 기존과 동일한 DROP_OLD·maxsize를 유지.
- **기각한 대안**: (1) `sed.Run`이 N개 큐에 직접 multi-put — 이미 검증된 SED 루프를 Phase 2 전용 기능 때문에 건드리게 됨. (2) 범용 pub/sub 브로드캐스터 — 소비자 2개뿐인 현재 요구에 비해 과한 설계.
- 근거: PRD §6.4/§6.6(같은 source), §5.2(제어 데이터는 drop 허용), [GD-002](decisions.md)(큐 드롭 정책), [GD-007](decisions.md)(채널 backbone).

## GD-030 — SegmentCmd 메시지 스키마

- **Accepted.** PRD §6.4는 출력을 `{start_ts, end_ts, type}`로 서술하지만, 메시지 envelope 자체가 `type`(예: `"segment_cmd"`) 필드를 이미 쓰므로 payload의 세그먼트 종류 필드와 이름이 충돌한다. Python 원본(`Python/src/acu_sed/messages.py`)이 이미 이 문제를 풀어놨다 — `SegmentCmd` TypedDict가 payload 필드명을 `segment_type`(`Literal["speech"]`)으로 정의해 충돌을 피한다(생산자는 없지만 스키마는 정의돼 있음). 새로 발명하지 않고 이 정의를 그대로 이식한다.
- **Go 스키마**: `Base`(type="segment_cmd"/schema_version=1/stream_ts) + `SegmentType string`(json `segment_type`) + `StartTs`/`EndTs float64` + 선택적 `Reason string`/`Meta map[string]any`(`omitempty`, Python `total=False`와 동일하게 옵션 취급). `NewSegmentCmd(streamTs, m)`으로 정규화.
- Speech FSM 스테이지는 `segment_type="speech"` + `start_ts`/`end_ts`만 채운다. `Reason`/`Meta`는 스키마 parity를 위해 필드는 두되 지금은 채우지 않는다(투기적 사용 금지).
- `internal/msg/messages.go` 상단 주석("segment_cmd 생산자 없음")을 실제와 맞게 갱신.
- 근거: Python/src/acu_sed/messages.py `SegmentCmd`, [GD-003](decisions.md)/DEC-003(메시지 정규화).

## GD-031 — Speech FSM 계약 (신규 설계, 포팅 아님)

- **Accepted.** Speech FSM은 Python 코드 원본이 없다(PRD/todo 문서에만 존재, python_dev_status §10). 상태 4종(IDLE/SPEECH_CANDIDATE/SPEECH_ACTIVE/SILENCE_CANDIDATE)은 PRD §6.4 고정값을 그대로 쓰고, 나머지(evidence·임계값·hold·경계 산출)는 이번에 확정한다.
- **Speech evidence**: 운영 YAML(`Python/src/configs/event_detection.yaml:1179-1211`)의 `human_speech` 카테고리가 이미 5개 라벨(`Speech`, `Conversation`, `Narration, monologue`, `Babbling`, `Whispering`)로 "대화/음성" 그룹을 정의해뒀다 — 이를 evidence 라벨 집합으로 채택(발명하지 않고 기존 운영 설정을 근거로 사용). 신호 = `EMA(max(class_scores[label] for label in evidence), alpha)`. peak-hold는 쓰지 않는다(임펄스성 아닌 지속음이라 EMA만으로 충분, detect의 gunshot류 peak-hold 근거와 대비됨).
- **히스테리시스/hold/hangover** (hop=0.48s 단위):
  | 필드 | 기본값 | 근거 |
  |---|---|---|
  | EmaAlpha | 0.25 | 운영 YAML `human_speech` 클래스 값과 동일 |
  | EnterThreshold | 0.35 | 운영 YAML `human_speech` onset_threshold와 동일 |
  | ExitThreshold | 0.20 | enter와의 히스테리시스 갭(detect onset/idle 갭 관용구) |
  | CandidateHoldSteps | 2 (~0.96s) | 1프레임 스퓨리어스 트리거 방지 |
  | SilenceHangoverSteps | 6 (~2.88s) | 문장 중 호흡 등 짧은 끊김에 세그먼트 분할 방지; detect `AggregateFsmConfig.HoldSteps` 기본값과 동일 관용구 |
  | LookbackSeconds | 0.5s | 후보 확정 지연(EMA lag) 보정용 시작 경계 당김 |
  | LookaheadSeconds | 0.2s | hangover 전체를 패딩하지 않고 소량만 종료 경계 늘림 |
- **상태 전이표**(signal=EMA'd evidence):
  | From | 조건 | To | 비고 |
  |---|---|---|---|
  | IDLE | signal≥Enter | SPEECH_CANDIDATE | candidateTs=현재 프레임 stream_ts |
  | SPEECH_CANDIDATE | signal<Exit | IDLE | false trigger, 명령 없음 |
  | SPEECH_CANDIDATE | signal≥Enter & steps≥CandidateHoldSteps | SPEECH_ACTIVE | segStart=candidateTs−Lookback |
  | SPEECH_ACTIVE | signal<Exit | SILENCE_CANDIDATE | silenceTs=현재 프레임 stream_ts |
  | SILENCE_CANDIDATE | signal≥Enter | SPEECH_ACTIVE | 재개, segStart 불변(세그먼트 분할 안 함) |
  | SILENCE_CANDIDATE | signal<Exit & steps≥SilenceHangoverSteps | IDLE | **SegmentCmd 발행**(start=segStart, end=silenceTs+Lookahead) |
- 모든 ts는 sed_score.stream_ts(단일 timebase, 초) 기준.
- **알려진 한계(의도적 스코프 제한)**: ctx 취소로 스트림이 SPEECH_ACTIVE/SILENCE_CANDIDATE 도중 종료되면 미완성 세그먼트는 flush 없이 버려진다(사용자 승인 하에 Phase 2 범위 밖으로 확정, 후속 필요 시 별도 GD).
- 근거: PRD §6.4, todo.md Phase 4, Python/src/configs/event_detection.yaml(운영 human_speech), fsm_analyze.md(히스테리시스/hold/latch 관용구 스타일).

## GD-032 — 타깃 순서: CPU 기본 버전 먼저, RockChip NPU는 후속

- **결정**: mac/Linux에서 도는 **CPU 기본 버전을 먼저 완성하고 안정화**한 뒤, 그다음에 **RockChip NPU(RKNN fp16) 버전을 추가**한다. 크로스컴파일/배포·NPU 백엔드 확장은 CPU 기준선이 안정화된 후 착수한다.
- **이유**:
  - CPU 경로(순수 Go + waveform/logmel ONNX)는 이미 parity 앵커이자 개발·테스트 주력이라 여기서 기능/계약을 먼저 확정하는 게 리스크가 낮다.
  - RKNN은 Rockchip 보드 + rknn SDK(aarch64/CGO) 하드웨어 의존이고 int8 정확도 붕괴 → fp16 필요 등 별도 변수라, 안정된 CPU 기준선을 대조군으로 두고 CNN 세션만 교체하는 방식이 안전하다(`logmel-onnx` fp32가 대조 앵커).
  - CGO/크로스툴체인 도입은 기본 빌드 CGO-free 원칙과 배포 복잡도에 영향 → 기준선 확정 후 격리해 붙인다.
- **범위 함의**: Phase 2(음성 분기)·Supervisor·통합 러너 등 남은 코어는 CPU 기준선 위에서 진행한다. RKNN/ASR 등 하드웨어·별도 워크스트림 착수 시점은 CLAUDE.md 규칙대로 진행 전 사용자 확인.
- 근거: CLAUDE.md(범위·Go 개발환경 CGO 주의), handoff.md(유예/다음 후속), python_dev_status §1(RKNN 유예).

## GD-033 — ZeroMQ 바인딩 = 순수 Go, `-tags zmq` 게이팅 (Segment Extractor A)

- **Accepted.** ZeroMQ 바인딩은 순수 Go **`github.com/go-zeromq/zmq4`**(CGO-free)를 채택한다. 대안 `github.com/pebbe/zmq4`는 libzmq CGO가 필요해 타깃 C 크로스툴체인(`CC`) 없이는 크로스컴파일이 막힌다 — CLAUDE.md의 "기본 빌드 CGO-free / 크로스컴파일 타깃 Rockchip arm64" 원칙과 정면충돌이라 배제.
- **빌드 게이팅**: 실제 PUSH 소켓 코드(`notifier_zmq.go`)는 `//go:build zmq` 뒤에 둔다(기존 `-tags onnx`/`-tags live` 관용구와 정합). 기본 빌드는 no-op/collector notifier만 링크해 의존 최소·CGO-free 유지. `go mod tidy`가 tag 파일의 import를 스캔해 zmq4를 direct require로 유지함을 확인.
- **트레이드오프**: go-zeromq는 순수 Go라 libzmq 대비 일부 최신 소켓 옵션/성능이 뒤질 수 있으나, KWS 알림용 PUSH 한 소켓엔 충분하고 크로스컴파일 단순성이 압도적으로 중요. 순수 Go라 `-tags zmq` 테스트도 CGO-free로 돈다.
- 근거: CLAUDE.md(핵심 계약·CGO 주의), PRD §6.7(PUSH→PULL KWS 알림), [GD-012](decisions.md)/[GD-013](decisions.md)(tag 격리 관용구).

## GD-034 — Notifier 추상화 (Segment Extractor B)

- **Accepted.** Segment Extractor는 구체 ZeroMQ가 아니라 `Notifier` 인터페이스(`Notify(SegmentFile) error` + `Close() error`)에만 의존한다. ZeroMQ PUSH는 이 인터페이스의 한 구현(`ZmqNotifier`, `-tags zmq`)일 뿐이고, 테스트·기본 러너는 `NoopNotifier`/`CollectorNotifier`를 쓴다.
- **효과**: 추출·저장 로직(`extractor.go`/`stage.go`)이 tag-free·CGO-free로 유지돼 `go test -race ./...`(태그 없이)로 전면 검증된다. `SegmentFile`은 파일 경로 + 메타(StartTs/EndTs/DurationS/Reason)만 담고 **오디오 데이터 자체는 전달하지 않는다**(PRD §6.7).
- 근거: PRD §6.7(경로·메타만 전달), [GD-033](decisions.md).

## GD-035 — RingBuffer 추출 경계 정책 (Segment Extractor C)

- **Accepted.** segment_cmd `[StartTs, EndTs]`를 RingBuffer에서 추출할 때:
  | 상황 | 결정 |
  |---|---|
  | 구간이 링 용량 밖으로 **일부** 덮여쓰임(오래된 시작) | `ReadRange(allowPartial=true)`로 **available과의 교집합만 저장**(best-effort). effStart는 available oldest로 clamp. |
  | 구간이 **완전히** 과거(교집합 없음) / 링이 빔 / 역전·빈 구간 | 저장 **skip** + `AUDIO_ERROR` SystemEvent로 관측(crash 아님). |
  | EndTs가 아직 **미래**(lookahead>newest available) | `MaxFutureWaitSeconds`까지만 폴링 대기해 채운 뒤, 못 채우면 available newest로 **clamp**. **무한 대기 금지**, ctx 취소 즉시 존중. |
- **왜**: KWS 세그먼트는 잘린 오디오라도 없는 것보다 낫다(교집합 저장). 그러나 완전히 유실된 세그먼트를 조용히 0바이트로 만들지 않고 SystemEvent로 관측한다. 미래 대기는 실시간·취소 존중 원칙상 bounded여야 한다 — 실사용상 silence confirm 지연(~2.88s) 덕에 lookahead(0.2s)는 대개 이미 채워져 있어 clamp까지 갈 일이 드물다.
- 모든 ts는 stream_ts 단일 timebase(초). effEnd는 저장한 실제 프레임 수에서 유도(정직).
- 근거: [ring_buffer] `AvailableWindow`/`ReadRange(allowPartial)`, CLAUDE.md(실시간 non-blocking·graceful shutdown), [GD-031](decisions.md)(lookback/lookahead).

## GD-036 — Segment WAV writer 포맷 (Segment Extractor D)

- **Accepted.** `internal/audio`에 `EncodeWAVMono([]float32,int)[]byte` + `WriteWAVMono(path,...)`를 추가한다. **16k mono PCM16 LE**(KWS 친화, 표준). float32[-1,1]→int16 변환: `clamp(x,-1,1)·32768 → math.Round → int16`(포화 [-32768,32767]). 기존 `ParseWAVMono`(리더, `v/32768`)의 정확한 역이라 **int16 격자(k/32768) 샘플은 무손실 round-trip**, 그 밖은 양자화 오차 ≤ 1/32768(테스트로 증명).
- 근거: [audio/source.go] `ParseWAVMono`(round-trip 참조), PRD §6.5(wav 생성).

## GD-037 — 원자적 파일 저장·명명 (Segment Extractor E)

- **Accepted.** 세그먼트 저장은 `.tmp`로 write → (`FsyncBeforeRename`이면 fsync) → `os.Rename()`으로 최종 `.wav`(같은 파일시스템 원자적 교체). 소비자(KWS)가 부분 쓰인 파일을 보지 않게 보장(PRD §6.5).
- **명명**: `<FilePrefix>_<startMs>_<endMs>.wav`(기본 `seg_`, ms는 9자리 zero-pad로 시간순 정렬). 동일 경계 충돌 시 `_<n>` 카운터 접미사로 회피. 출력 dir·prefix·fsync·partial/미래대기 파라미터는 `segment.Config`(엔진 `Settings`와 분리).
- 근거: PRD §6.5(.tmp→rename), CLAUDE.md(캡처 config 분리 관용구).

## GD-038 — Supervisor 이벤트→액션 정책표 (Supervisor A)

- **Accepted.** Supervisor(신규 설계, Python 원본 없음 — PRD §6.8 문서에만 존재)의 정책은 순수 함수 `SupervisorConfig.Decide(SystemEvent) SupervisorAction`(Continue|Shutdown, 부작용 없음)으로 둔다.

  | SystemEventKind | Action | 근거 |
  |---|---|---|
  | `AUDIO_FATAL` | **Shutdown** | 회복 불가(오디오 스레드가 backoff/retry 소진) → graceful shutdown 트리거. |
  | `THREAD_DIED` | **치명 스레드면 Shutdown, 아니면 Observe** | Runner에 재시작 없음([GD-039]) → 코어 스테이지 사망 = 파이프라인 열화. 단 KWS/segment 사이드 브랜치 사망은 메인을 내리지 않음(PRD §8). |
  | `QUEUE_FULL` | **Observe** | 비치명 backpressure(카운트/로그). |
  | `AUDIO_ERROR` | **Observe** | 비치명. 오디오 스레드가 backoff→`AUDIO_FATAL` 승격을 소유([GD-040] escalation 스코프 밖). |

- **치명 스레드 집합(`CriticalThreads`)**: 기본 `audio_input`/`sed`/`event_detection`(코어 파이프라인). 비치명: `speech_fsm`/`segment_extractor`/`sed_score_tee`/`event_consumer`. Config로 노출해 `Decide`는 순수 유지.
- **왜**: 재시작이 없는 현 구조에서 코어 스테이지가 죽으면 파이프라인이 조용히 열화되므로 종료가 정직하다. 반면 PRD §8("KWS 지연/중단이 메인 파이프라인에 영향 없어야 함")에 따라 사이드 브랜치 사망은 관측만 한다.
- 근거: PRD §6.8(Supervisor 책임), PRD §7(강제 종료 ❌·stop 전파), PRD §8, [runner.go]/[event.go](decisions.md).

## GD-039 — 재시작 스코프: graceful-shutdown-only (Supervisor B)

- **Accepted.** 이번 슬라이스는 **graceful-shutdown-only**로 한정한다. stage 재시작은 범위 밖 — `Runner`엔 재시작 기능이 없고(THREAD_DIED는 발행 후 프로세스 유지가 전부), PRD §6.8도 "shutdown 판단"만 명시한다. stage 재시작(팩토리 추적·재spawn)은 필요 시 별도 GD/프롬프트로 유예.
- **왜**: "최소·명확한 정책 엔진"(CLAUDE.md·runner.go 주석 과설계 금지) 원칙. 재시작은 Runner 구조 변경을 요구해 슬라이스가 커진다.
- 근거: PRD §6.8, [runner.go](decisions.md)(재시작 부재), CLAUDE.md(과설계 금지).

## GD-040 — AUDIO_ERROR escalation 유예 (Supervisor C)

- **Accepted.** `AUDIO_ERROR`는 **Observe만** 한다. "짧은 창에서 N회 초과 → Shutdown" escalation은 이번 슬라이스에 넣지 않는다(명시적 스코프 아웃). 이유: (1) `Decide`를 순수·무상태로 유지해 단위 테스트가 쉽고, (2) 오디오 입력 스레드가 이미 backoff→`AUDIO_FATAL` 승격을 소유(handoff "LiveSource 하드닝")해 supervisor escalation은 부분 중복. 향후 필요하면 `SupervisorConfig`에 창/임계 파라미터를 더해 재개(별도 GD).
- 근거: CLAUDE.md(과설계 금지·비차단), handoff.md(LiveSource 하드닝: 연속 초과 시 AUDIO_FATAL), [GD-038].

## GD-041 — SystemBus 단일 소비자 = Supervisor (Supervisor D)

- **Accepted.** Supervisor가 `SystemBus`의 **유일 소비자**가 된다(GD-029 sed_score와 동형: 두 소비자가 같은 채널을 get하면 서로 훔친다). `cmd/acu-sed-smoke`의 기존 `bus_consumer`(단순 수집)를 Supervisor 스테이지로 **대체**한다. UI/집계/테스트가 봐야 할 관측 이벤트는 버스를 2차 소비하지 않고 Supervisor가 노출하는 **스냅샷**(`Snapshot()`: 처리한 이벤트 목록 + kind별 카운트 + ShutdownTriggered, 동시성 안전)으로 제공한다. 취소 후 잔여 이벤트는 `Drain(bus)`로 배수해 스냅샷에 반영(결정성).
- 근거: [GD-029](decisions.md)(단일 소비자 채널 훔침 방지), event.go(`C()`/`TryGet()`).

## GD-042 — Shutdown 메커니즘: graceful only, idempotent (Supervisor E)

- **Accepted.** Supervisor는 생성 시 주입받은 `shutdown func()`(= root context의 `cancel`)을 호출해 종료를 트리거한다. `os.Exit`·`panic`·강제 종료 금지(PRD §7). 치명 판단은 **정확히 1회**만 트리거(idempotent: `triggered` 플래그, 락 밖 호출로 재진입/데드락 회피), 트리거 후에도 `ctx.Done`까지 계속 이벤트를 관측·배수한다. `shutdown` 호출은 파일 write 완료(파이프라인 각 스테이지의 ctx 존중)를 존중하는 graceful 전파.
- **배치**: Supervisor는 `internal/rt`에 둔다(`SystemBus`/`Runner`/`SystemEvent`와 강결합·co-locate, import cycle 없음). 신규 `internal/supervisor` 도메인 분리 대신 rt 코어에 co-locate.
- 근거: PRD §7(강제 종료 ❌·파일 write 완료 후 종료), CLAUDE.md(context 전파 graceful shutdown), [GD-007](decisions.md)(채널 backbone+context).

## GD-043 — 공유 조립부 추출 = `internal/app` (통합 러너 A)

- **Accepted.** 전 스테이지 배선(audio_input→sed→detect→(+speech→segment)→supervisor)이 `cmd/acu-sed-smoke`의 `runPipeline`에 갇혀 있어 생산 러너가 재사용 못 했다. 이 조립 로직을 신규 패키지 **`internal/app`**로 추출한다: `app.Run(ctx, Options) Result`. goroutine 구성·`Runner`(panic→THREAD_DIED)·`Supervisor`(버스 단일 소비자)·`work.Wait()→cancel()` 수렴은 **오늘 로직 그대로 이전**(동등해 보이는 새 구현 아님).
- **bounded/unbounded 파라미터화**: `Options.MaxWindows>0`=bounded(smoke: 그만큼 처리 후 작업 완료로 cancel), `<=0`=unbounded(prod: sed/detect가 스스로 끝나지 않아 시그널/치명 cancel로만 종료). `work.Wait()→cancel()`는 unbounded에서 ctx 취소 후에야 반환하므로 idempotent no-op — **같은 코드가 두 모드 처리**.
- **팩토리 co-locate**: backend(`NewModel`)·source(`NewLiveSource`)·notifier(`NewNotifier`) tag 격리 팩토리를 `internal/app`으로 이동해 두 cmd(smoke·prod)가 공유(중복 제거). tag 파일(`//go:build onnx|live|zmq`)은 패키지 단위로 컴파일되므로 cmd는 팩토리 호출만 하면 된다.
- **smoke 동작·테스트 불변**: smoke는 `app.Run` 호출자로 리팩터, 카운트/집계 결과 동일. 파이프라인 조립 테스트(카운트·fan-out parity·goroutine 누수·onnx e2e)는 `internal/app`으로 이동해 추출 후에도 green(회귀 없음 증명). `SegmentCmds` 집계는 주입 notifier를 감싸는 `countingNotifier`로 Collector/Zmq 무관하게 정확.
- 근거: [GD-020](decisions.md)(조립 얇게·Runner·context+WaitGroup 종료의 자연스러운 다음 단계), [GD-041](decisions.md)/[GD-042](decisions.md)(Supervisor 배선), CLAUDE.md(기존 스테이지 재사용).

## GD-044 — Exit code 정책 (통합 러너 B)

- **Accepted.** `cmd/acu-sed`의 종료 코드:

  | 종료 사유 | 판별 | exit |
  |---|---|---|
  | 정상 완료(bounded 작업 끝) | `Result.ShutdownTriggered=false` | 0 |
  | OS 시그널(SIGINT/SIGTERM) | `Result.ShutdownTriggered=false` | 0 |
  | Supervisor 치명 shutdown(AUDIO_FATAL/코어 THREAD_DIED) | `Result.ShutdownTriggered=true` | 1 |
  | setup 오류(백엔드/소스/설정 로드 실패) | `run()`이 error 반환 | 2 |

- `os.Exit`는 `main` 끝에서 **1회만**(exit code 목적). 파이프라인 중간에 os.Exit/panic 금지 — 시그널·치명·완료 모두 context cancel로 수렴해 graceful 종료(파일 write 완료 존중, PRD §7). `run(ctx, o) (Result, error)` 헬퍼로 로직을 분리해 exit code 매핑(`exitCode`)과 함께 단위 테스트 가능하게 유지.
- 근거: PRD §7(강제 종료 ❌), [GD-042](decisions.md)(ShutdownTriggered), CLAUDE.md(과설계 금지·테스트 가능한 얇은 main).

## GD-045 — 생산 러너 notifier tag 격리 (통합 러너 C)

- **Accepted.** segment 스테이지 Notifier를 생산 러너에서 tag 격리 팩토리 `app.NewNotifier(ctx, endpoint, bind)`로 선택한다: 기본(`endpoint=""` 또는 tag 없음)=`CollectorNotifier`(집계), `-tags zmq`+`--zmq-endpoint`=`ZmqNotifier`(PUSH). backend/source 팩토리와 동일한 `//go:build zmq`/`!zmq` 관용구([GD-033](decisions.md)/[GD-034](decisions.md)). tag 없이 endpoint를 주면 "requires -tags zmq" 에러로 안내. 기본 빌드 CGO-free 유지(go-zeromq는 순수 Go라 zmq 빌드도 CGO-free).
- 근거: [GD-033](decisions.md)/[GD-034](decisions.md)(ZMQ tag 격리·Notifier 추상화), [GD-012](decisions.md)/[GD-013](decisions.md)(tag 격리 팩토리 관용구).

## GD-046 — `cmd/acu-sed` 플래그 표면 = unbounded 기본 (통합 러너 D)

- **Accepted.** 생산 러너는 **unbounded 기본**: `--max-windows` 플래그 없음, `--timeout` 기본 `0`(무제한, 시그널/치명으로만 종료). smoke의 플래그 집합을 참고하되 생산 기본값으로 조정 — `--source`(기본 `live`), device/capture-*, backend/model/class-map/config(detect yaml), ring-buffer-seconds, enable-speech-fsm, segment-dir, block-size, out(JSONL), `--zmq-endpoint`/`--zmq-bind`(-tags zmq). smoke는 반대로 `--max-windows`(기본 20)·`--timeout`(기본 30s)로 bounded 유지.
- 근거: CLAUDE.md(생산 러너 실시간 상시 구동), [GD-043](decisions.md)(bounded/unbounded 파라미터화).

## GD-047 — 종료 트리거 3소스 단일 cancel 수렴 (통합 러너 E)

- **Accepted.** 종료 트리거 3소스가 **하나의 context cancel로 수렴**한다: ①OS 시그널(root ctx = `signal.NotifyContext(ctx, SIGINT, SIGTERM)`), ②Supervisor 치명 이벤트(내부 cancel, [GD-042](decisions.md)), ③(bounded) 작업 완료(`work.Wait()→cancel()`). 어느 소스든 전 스테이지가 `ctx.Done()`으로 graceful 종료하고 `Runner.Wait()`로 합류한다. 강제 종료·os.Exit 중간 사용 금지(마지막 exit code만). 관측/로깅은 최소·구조적(시작 요약·시스템 이벤트·종료 사유+exit code); 주기적 상태 출력은 이번 스코프 밖(필요 시 후속 `--status-every`).
- 근거: PRD §7·§8(강제 종료 ❌·입력 지연 최소화·KWS 격리), [GD-007](decisions.md)(채널 backbone+context), CLAUDE.md(graceful shutdown).

## GD-048 — ASR 인터페이스 & 골격 슬라이스 경계 (ASR 1/3 A)

- **Accepted.** ASR은 Python 원본(`asr_thread.py`/`asr_config.py`/`asr_model.py`)이 있는 **포팅**이다(신규설계 아님). 이번 슬라이스(1/3)는 orchestration 골격까지:
  - `AsrModel` 인터페이스 `Transcribe(pcm []float32, sampleRateHz int) (msg.AsrResult, error)` + `DummyAsrModel`(Python DummyAsrModel 대응: text=`[dummy] N samples (D.DDs)`, confidence 1.0).
  - `Preprocessor` 인터페이스 + **`IdentityPreprocessor`**(무변환) 기본. `PreprocessConfig`는 Python `AsrPreprocessConfig` 필드/기본값을 담되 이 슬라이스는 소비하지 않음.
- **유예**: 전처리 exact 이식(`preprocess_for_asr`의 noise gate/trim/peak) → **006**. `OnnxNemoAsrModel`(mel feature + ONNX, tag 격리 GD-021 관용구) → **007**. 인터페이스 뒤로 분리해 골격은 최소 유지.
- 근거: python_dev_status §9(ASR 유예), CLAUDE.md(포팅=계약 동등성·과설계 금지), [GD-021](decisions.md)(CGO tag 격리).

## GD-049 — asr_trigger 발행 = detect 스테이지 훅 (ASR 1/3 B)

- **Accepted.** `detect.RunStage`가 `trigger_category`(기본 `human_speech`) class_event를 `AsrTrigger` 큐(DROP_OLD)로도 **가산 발행**한다. `StageParams.AsrTrigger`(nil이면 미발행=오늘과 동일) + `AsrTriggerCategory`. 발행하는 값은 event_output에 넣는 것과 **동일한 `msg.ClassEvent`**(stream_ts=transition ts). Python `event_detection_thread`의 `asr_trigger_queue.put_nowait` 위치와 동형.
- **event_output/골든 불변**: 트리거는 기존 발행 뒤에 붙는 가산 경로라 detect의 event_output 시퀀스·수치 parity에 영향 없음(detect 골든 테스트 그대로 green으로 확인).
- 근거: Python event_detection_thread.py L101-105, python_dev_status §2/§5(speech 카테고리 class_event → asr_trigger_queue), [GD-029](decisions.md)(단일 소비자 원칙 — asr_trigger는 ASR 스테이지가 유일 소비자).

## GD-050 — ASR 구간 읽기 경계 (ASR 1/3 C)

- **Accepted.** asr_thread 계산식을 그대로 포팅:
  | 요소 | 계산 |
  |---|---|
  | 구간 시작 | `segment_start = max(0, onset_ts − lookback_seconds)` |
  | tail 대기 | PREPROCESSING에서 `tail_margin_seconds` 대기(추가 오디오 축적, ctx 취소 존중) |
  | 구간 종료 | `segment_end = min(buffer_newest, segment_start + max_audio_seconds)` — **buffer_newest = RingBuffer.AvailableWindow() newest**(segment_latest가 아님) |
  | 읽기 | `RingBuffer.ReadRange(start, end, allowPartial=true)` — 유실=교집합만, 빈/실패면 스킵 후 IDLE |
  | 최소 구간 | `actual_speech = segment_latest − segment_start < min_segment_seconds`면 스킵(발행 없음) |
- 모든 ts는 stream_ts 단일 timebase(초). lookback≥min_segment면 actual_speech는 스트림 시작 근처(onset<lookback)에서만 짧아짐 — Python과 동일.
- 근거: asr_thread.py PREPROCESSING 브랜치, [ring_buffer] `ReadRange`/`AvailableWindow`, [GD-035](decisions.md)(추출 경계 관용구).

## GD-051 — ASR 상태기계 parity (ASR 1/3 D)

- **Accepted.** asr_thread `_AsrState`(IDLE/COLLECTING/PREPROCESSING/PROCESSING)를 **순수 `Machine`(부작용 없음, monotonic 시계 주입)** + I/O 스테이지로 분리 포팅. Machine은 상태 전이·구간 경계·쿨다운만 판단(결정적 단위 테스트), 큐/링/sleep/transcribe는 스테이지가 담당.
  - **전이**: IDLE에서 ONSET/ACTIVE만 수용(그 외 무시=dedup), 쿨다운 중이면 무시. COLLECTING에서 ACTIVE 연장·DECAY/IDLE 확정(→PREPROCESSING), `collect_timeout`/`max_audio` 도달 시 확정.
  - **pending_reentry 충실 포팅**: PROCESSING 후 쿨다운 대기 → 큐 드레인(최신 ACTIVE 재수집) → 없으면 `get_trigger_active`(optional 훅) 확인해 링 최신 지점 재진입. 훅 미주입 = Python `get_trigger_active=None`(유효한 설정).
  - **lastAsrEnd 초기값 = 큰 음수**: Python은 `last_asr_end_mono=0`에 큰 monotonic 값을 빼 초기 쿨다운이 지난 상태다. Go 시계는 0 근처에서 시작하므로 같은 효과를 내려면 음수 초기값이 필요(안 하면 첫 트리거가 `cooldown`초 동안 phantom 쿨다운으로 차단되는 실버그).
- 근거: asr_thread.py 상태 변수·루프, CLAUDE.md(상태전이 동등성).

## GD-052 — ASR 발행/배선 (ASR 1/3 E)

- **Accepted.** 결과는 `msg.AsrResult`(text/language/confidence/segment_start_ts/segment_end_ts/duration_s)로 `AsrOutput` 큐에 발행(stream_ts=segment_latest, Python normalize 대응). transcribe 에러/panic은 crash 대신 `THREAD_DIED` SystemEvent로 승격(Python PROCESSING except 대응) 후 쿨다운/IDLE로 계속.
- **배선**: `internal/app.Run`에 `--enable-asr`(기본 off) — on이면 detect가 asr_trigger를 forward하고 ASR 스테이지 + asr_output 소비자를 구동. ASR 스테이지는 작업 스테이지 아님(ctx까지 상시, 취소 후 asr_output 잔여 배수). smoke/prod 러너 모두 `--enable-asr` 노출.
- **디버그 WAV**: `Config.DebugWavDir`가 비어있지 않으면 raw/processed WAV 저장(`audio.WriteWAVMono` 재사용, best-effort). 기본 off. 대응: asr_thread `_save_debug_wav`.
- 근거: asr_thread.py PROCESSING 발행부·_save_debug_wav, [GD-036](decisions.md)(WAV writer), CLAUDE.md(예외→system event 승격).

## GD-053 — ASR 전처리 exact 포팅 (ASR 2/3 A)

- **Accepted.** `asr_preprocess.preprocess_for_asr`를 `StandardPreprocessor`로 1:1 이식(신규 구현 대체 금지). 파이프라인·함수 경계 그대로:
  - **파이프라인**: `copy` → (`noise_gate_enabled`) `noiseGate` → (`trim_silence`) `trimSilence` → (`normalize_peak`) `normalizePeak`. 입력 슬라이스는 변형 안 함(Python 시작 `pcm.copy()` 대응).
  - **수치 순서(numpy 대응)**: RMS=`sqrt(mean(x**2))`·dBFS=`20*log10(max(linear,1e-10))`는 **float64** 누산, PCM 입출력은 **float32**. FFT 없음(RMS·슬라이싱)이라 parity 리스크 낮음.
  - **`rmsEnergyFrames`**: `num_frames = n // frame_length`; **0이면** 전체 mono 단일 RMS 1개, 아니면 `num_frames*frame_length`까지만 프레임화(**꼬리 샘플은 에너지 계산에서 버려짐**).
  - **`noiseGate`**: 프레임별 RMS<임계면 0. **꼬리 프레임(tail_start<n)은 별도 판정·zeroing**. num_frames=0이면 전체 단일 RMS로 전량 0/원본. 반환은 copy.
  - **`trimSilence`**: `above=frames(dBFS>=threshold)`; **없으면 원본 그대로 반환**(전부 묵음 → ASR 모델이 판단). `margin_samples=int(margin_s*sr)`(0 방향 절단), `start=max(0, first*fl - margin)`, `end=min(len, (last+1)*fl + margin)` 슬라이스.
  - **`normalizePeak`**: `peak=max(abs)`; `peak<1e-10`면 그대로, 아니면 `pcm/peak`(float32/float32).
  - 엔진은 mono float32 고정([GD-005](decisions.md))이라 Python의 `(frames,channels)` 분기는 mono 경로만 옮긴다(계약은 동등).
- **mel feature(`_compute_mel_features`)는 007(OnnxNemoAsrModel) 소속**이라 이번 범위 밖(전처리는 FFT 없음).
- 근거: `asr_preprocess.py`, CLAUDE.md(exact 포팅=계산·순서·경계 동등성), [GD-009](decisions.md)(parity 기준), [GD-024](decisions.md)(numpy 대응 float64 순서).

## GD-054 — ASR 전처리 골든 생성·검증 (ASR 2/3 B)

- **Accepted.** `tools/golden/gen_asr_preprocess_golden.py`가 Python `preprocess_for_asr`를 **import만** 해(원본 불변) 결정적 합성 PCM 시나리오의 (입력·config·출력)을 `go_port/testdata/asr_preprocess/<scenario>/`에 덤프. PCM은 **base64(float32 LE bytes)**로 비트 정확 재현(트리밍/게이팅 출력은 슬라이스·0·나눗셈이라 사실상 exact). conda `py310` 실행(CLAUDE.md).
- **대조 기준**: 출력 샘플 **±1e-6** + **길이/인덱스 정확일치**([GD-009](decisions.md)). 잡음/음성 레벨을 임계에서 크게(-13 vs -80 dBFS, 임계 -30/-45) 떨어뜨려 boolean 판정 flip을 배제 → 출력은 exact.
- **7 시나리오**: ①`basic_trim`(trim만, margin<묵음이라 실제 길이 축소) ②`all_silence`(전부 묵음→원본 반환) ③`sub_frame`(num_frames=0) ④`noise_gate`(프레임+꼬리 zeroing) ⑤`normalize_peak`(peak→1.0) ⑥`all_on`(3단계 조합) ⑦`tail_boundary`(n이 frame_length 배수 아님, trim 에너지 꼬리 버림).
- 근거: `tools/golden/README.md`(골든 관례: Python import만·원본 불변), [GD-009](decisions.md), [GD-053](decisions.md).

## GD-055 — ASR 전처리 배선 (ASR 2/3 C)

- **Accepted.** app/러너 ASR 경로(`internal/app.pipeline`)의 기본 `Preprocessor`를 `IdentityPreprocessor`에서 **`StandardPreprocessor`로 교체**(EnableAsr 기본 경로). `IdentityPreprocessor`는 **테스트/폴백용으로 유지**([GD-048](decisions.md) 골격 기본 → 상위 스택 실전 전처리로 승격).
- **PreprocessConfig 폴백**: `opts.AsrPreprocessConfig`가 zero(`TrimFrameLength==0`)면 `DefaultPreprocessConfig()`(trim_silence=true, frame_length=512) 채택. 이유: zero면 `n/frameLength` 나눗셈 위험 + 전처리 무효화. `AsrConfig` 폴백([GD-052](decisions.md) 배선)과 동형 방어.
- 근거: [GD-048](decisions.md)(골격은 Identity 기본), [GD-053](decisions.md)(exact 전처리), CLAUDE.md(과설계 금지·기본 CGO-free — 전처리는 순수 Go).

## GD-056 — ASR mel 기준 구현 = torchaudio (ASR 3a A)

- **Accepted.** `asr_model._compute_mel_features`는 `try torchaudio → except librosa`이지만, **py310에 librosa가 미설치**라 torchaudio(2.9.1)가 항상 성공한다 → **프로덕션 경로 = torchaudio**. 실제 ONNX 모델이 먹는 입력도 torchaudio 산출이므로 골든 앵커·자산을 **torchaudio로 확정**. torchaudio-vs-librosa 실측은 librosa 부재로 불가(설치는 사용자 환경 변경이라 하지 않음) — "모델이 실제 먹는 입력 = torchaudio"라는 더 강한 근거로 대체.
- 근거: `asr_model.py`(폴백 순서), CLAUDE.md(exact 포팅=실동작 동등성), [GD-024](decisions.md)(FFT tolerance parity 방식).

## GD-057 — ASR mel 상수 자산 = torchaudio 추출 커밋 (ASR 3a B)

- **Accepted.** hann 윈도우(320, `periodic=False` 대칭)와 slaney mel filterbank(257×64, `[freq][mel]` row-major)를 `_compute_mel_features`와 **동일 파라미터**의 `torchaudio.transforms.MelSpectrogram`에서 추출해 `go_port/internal/asr/assets/`에 float32 LE로 커밋(`asr_hann_320.bin`·`asr_mel_fb_257x64.bin` + sha256 `PROVENANCE.txt`). slaney mel scale·정규화 수학을 Go에서 재구현하지 않아 parity 리스크 제거([internal/logmel] embed 관용구 동일). Go는 embed 로드 후 float64로 승격해 계산.
- **FFT**: `internal/asr/mel_fft.go`에 512 radix-2 DIT FFT를 **자체 포함**(logmel `fft512`는 unexported·YAMNet 상수 결합이라 재사용 대신 복제 — 패키지 디커플). numpy rfft/torch.stft 대응 성질 유지.
- 근거: [GD-021](decisions.md)(자산 런타임 로딩·sha256), [GD-024](decisions.md)(pure-Go FFT), `internal/logmel/logmel.go`(embed+PROVENANCE 관례).

## GD-058 — ASR mel 수치 parity 파이프라인·tolerance (ASR 3a C)

- **Accepted.** `_compute_mel_features`(torchaudio) 1:1 이식:
  1. **pre-emphasis**: `y[0]` 보존, `y[i]=wav[i]-0.97*wav[i-1]`(float64).
  2. **center reflect pad** `n_fft//2=256`(torch `center=True, pad_mode="reflect"`) — 좌 `padded[j]=y[pad-j]`, 우 `padded[pad+n-1+m]=y[n-1-m]`.
  3. **프레임**: `hop=160`, 프레임 길이 `n_fft=512`; 대칭 hann(320)을 **offset `(512-320)/2=96`**에 배치(torch.stft가 win<n_fft를 중앙 배치 — 실측 검증: offset 96 power diff 1.8e-5 vs offset 0의 91% 오차).
  4. **rfft512 → power** `|·|²`(magnitude 아님).
  5. **slaney mel matmul** `mel[m]=Σ_k power[k]·fb[k][m]`.
  6. `log(mel + 2⁻²⁴)`.
  7. **per-frequency(mel row) z-score**: `mean=Σ/T`; `std=sqrt( clamp(Σ(x-mean)², 2⁻²⁴) / max(T-1,1) )`; `(x-mean)/(std+1e-5)`. (torch는 **합(ss)을 clamp** 후 나눔 — librosa는 var를 clamp; torchaudio 기준이라 ss-clamp.)
- **정밀도**: numpy/torch 대응은 **float64 누산, 최종 float32**. torch.stft vs 순수 Go rfft(power ~1.8e-5)가 log·z-score로 증폭 → **tolerance ±1e-3**(GD-009보다 느슨, GD-024 방식). 실측: real 신호 max abs diff ~1-4e-5, silence(노이즈 플로어) ~4.5e-4.
- 근거: `asr_model.py` `_compute_mel_features`, [GD-009](decisions.md)/[GD-024](decisions.md), 실측(offset·tolerance).

## GD-059 — ASR mel 출력 계약·짧은 입력 (ASR 3a D)

- **Accepted.** 공개 함수 `ComputeMel(wav []float32, sr int) (feats []float32, nMels, T int, err error)`. `feats`는 torch `[1,64,T]`에서 배치 제거한 **row-major `[mel*T + t]`**(길이 `nMels*T`), `nMels=64`, `T=1+n//160`. 008(OnnxNemoAsrModel)이 소비.
- **짧은 입력**: `n ≤ 256`이면 center reflect pad(256)가 불가하므로 **error**(원본 torchaudio도 이 구간 crash → 계약 밖). 실사용은 ASR `min_segment_seconds`(0.5s=8000)로 가드돼 도달하지 않음. `sr`은 자산이 16k 고정이라 참조만(계약 유지).
- 근거: 실측(reflect pad `pad<len` 요구 → `n>256`), asr_thread `min_segment` 가드, `asr_model.py` 출력 shape.

## GD-060 — ASR mel 골든 생성·검증 (ASR 3a E)

- **Accepted.** `tools/golden/gen_asr_mel_golden.py`가 `_compute_mel_features`(torchaudio 경로)를 **호출만** 해 결정적 합성 웨이브폼의 feats를 `go_port/testdata/asr_mel/<scn>/`에 덤프(wav 입력·feats 기대, float32 LE base64) + 동일 스크립트가 자산 추출. Go 테스트가 로드→비교(±1e-3, shape 정확일치) + 자산 sha256 PROVENANCE 검증.
- **6 시나리오**: `sine_440`·`multi_tone`·`white_noise`·`silence`·`speech_like`·`short_gt_win`(전부 >256; reflect pad 제약). **silence는 bit-zero가 아닌 노이즈 플로어(≈-80 dBFS)** — bit-zero면 log-mel이 완전 상수라 torch z-score가 **float32 mean 반올림 잡음(±0.03)**만 내는 degenerate 케이스이고 pure-Go float64 reduction은 정확히 0을 내 발산(현실 묵음은 노이즈 플로어라 이 경로가 더 대표적). 이 float32-reduction 발산은 알려진 한계로 문서화.
- 근거: `tools/golden/README.md`(골든 관례), [GD-058](decisions.md)(tolerance), 실측(bit-zero silence 발산 원인).

## GD-061 — ASR 분류 순수 로직 tag-free 분리·tie-break (ASR 3b A)

- **Accepted.** `OnnxNemoAsrModel.transcribe`의 softmax→top-K→라벨→텍스트 부분을 **CGO 없는 순수 함수**로 분리(`internal/asr/classify.go`, tag-free): `softmaxF32`(`x-=max; exp; /=sum`, float32 — `_softmax` 대응), `topK`(상위 k 인덱스), `mapLabel`(thr 미만→`unknown`; idx<len→labels[idx]; else `class_{idx}`), `formatTopText`(`"{label} | top{k}: name(p:.3f), …"`), 진입점 `classify`. ONNX 세션(`nemo.go`)만 `//go:build onnx`. 순수 로직은 `classify_test.go`로 -race 단위 검증(수치 안정성·경계·tie-break).
- **tie-break**: numpy `argsort(-probs)`는 불안정 정렬(quicksort)이라 동점 확률 순서 미정. Go는 재현성을 위해 **확률 desc·동점 시 index asc**(`sort.SliceStable`)로 확정. 실 모델(501 클래스 float 확률)은 정확 동점이 사실상 없어 Python과 갈리지 않으며, 골든의 top1 인덱스·라벨 **정확일치**로 대조해 확인(실측 4 시나리오 전부 일치).
- 근거: `asr_model.py`(`_softmax`·transcribe), [GD-009](decisions.md), 실측(golden top1 일치).

## GD-062 — ASR ONNX I/O 계약 (ASR 3b B)

- **Accepted.** 입력 2개를 `ort.GetInputOutputInfo`로 발견하고 이름을 하드코딩하지 않는다(sed/onnx 관용구). 각 입력의 **DataType로 종류 판별**: `TensorElementDataTypeInt64`→length 입력(`processed_signal_length`, shape `[1]={T}`), 그 외(float32)→feature 입력(`processed_signal`, shape `[1,64,T]`=`ComputeMel` feats). 출력 `logits[1,C]`. `NewDynamicAdvancedSession`(inputNames 순서 보존) + 매 호출 dynamic shape 텐서. 실측 모델(`iitp_model.onnx`): `processed_signal` float32 `[batch,64,time]`, `processed_signal_length` int64 `[batch]`, `logits` float32 `[batch,501]`.
- `inferLogits`가 mel→텐서 구성→run→logits[C] 복사(내부 C 버퍼 해제 전)를 담당하고 `Transcribe`가 이를 `classify`에 넘긴다(테스트도 `inferLogits`로 raw logits 대조).
- 근거: `asr_model.py` transcribe(inputs dict), 실측 onnx I/O(`onnx.load` inspect), `internal/sed/onnx/model_onnx.go`(세션 관용구).

## GD-063 — ASR 라벨·모델 경로 로딩 (ASR 3b C)

- **Accepted.** `OnnxNemoConfig`(tag-free, `nemo_config.go`): `ModelPath`·`LabelsPath`·`Providers`·`ExpectedSampleRateHz`(16000)·`Language`("ko")·`TopK`(3)·`ConfidenceThreshold`(0.0) — `OnnxNemoAsrConfig` 대응. `loadLabels`는 JSON `{"labels":[...]}`를 읽고, `LabelsPath`가 비면 sidecar `<model_stem>.labels.json`(Python `with_suffix("").with_suffix(".labels.json")` 대응)을 자동 탐색; 파일 없으면 error.
- 모델(`iitp_model.onnx`)·ORT dylib은 **미커밋/로컬**(GD-021, `ORT_DYLIB_PATH`). 라벨 sidecar(`iitp_model.labels.json`, 501개)는 소형 텍스트라 **추적 유지**(gitignore 예외 확인). 골든 `config.json`에 model+labels **sha256** 기록.
- 근거: `asr_model.py` `OnnxNemoAsrConfig`/`_load_labels`, [GD-021](decisions.md), `.gitignore`(라벨 추적).

## GD-064 — ASR 모델 tag 팩토리·배선 (ASR 3b D)

- **Accepted.** sed 백엔드 팩토리와 동형으로 tag 격리: `app.NewAsrModel(AsrModelSpec)`(`backend_asr.go`, tag-free 스위치) → 기본/`dummy`는 `DummyAsrModel`(CGO-free), `onnx`는 `newOnnxAsrModel`(`backend_asr_onnx.go` `//go:build onnx` → `asr.NewOnnxNemoAsrModel` / `backend_asr_noonnx.go` `//go:build !onnx` → 친절한 error). cmd(`acu-sed`·`acu-sed-smoke`)에 `--asr-backend`(dummy|onnx)·`--asr-model`·`--asr-labels` 플래그, `--enable-asr` && backend≠dummy일 때만 모델 구성해 `opts.AsrModel` 주입(nil이면 app이 Dummy 기본).
- **ORT env 협조**: asr `ensureEnv`는 `ort.IsInitialized()` 가드 후 `InitializeEnvironment`(재호출 시 에러라 SED onnx + ASR onnx 병용 대비). cmd는 SED 모델을 먼저 구성하므로 sed/onnx가 env를 선점 → asr는 스킵(순서 의존, 알려진 한계).
- 근거: `internal/app/backend*.go`(tag 팩토리 관용구), `onnxruntime_go`(InitializeEnvironment 단일 초기화), `pipeline.go`(AsrModel 주입 지점).

## GD-065 — ASR ONNX end-to-end 골든·검증 (ASR 3b E)

- **Accepted.** `tools/golden/gen_asr_onnx_golden.py`가 Python `OnnxNemoAsrModel`(`_ensure_session`→세션 run + `_compute_mel_features`·`_softmax`)을 **호출만** 해 결정적 합성 16k mono PCM(≥0.75s, min_segment 가드)의 `logits`/`probs`/`topk_idx`/`top1`/`text`/`confidence`를 `go_port/testdata/asr_onnx/<scn>/`에 덤프(float32 LE base64) + `config.json`에 model/labels **sha256**·클래스 수·top_k. 모델은 미커밋(기대 출력만 커밋).
- **4 시나리오**: `sine_440`·`multi_tone`·`white_noise`·`speech_like`. Go tag onnx 테스트(`nemo_onnx_test.go`)가 대조: **top1 인덱스·라벨 정확일치 + probs 벡터 ±1e-3 + confidence ±1e-3**, logits는 gross-error 가드(±2.0). 모델 sha256이 골든과 다르거나 모델/ORT 부재 시 **skip**. 실측: probs max diff **1.3e-6**, logits **2.0e-4**, confidence **1.3e-6**(모델이 top1으로 saturate해 mel ±1e-3 차가 softmax로 흡수 — ±1e-3 tolerance는 넉넉한 상한).
- **top-K 순서 주의**: 확률이 saturate(top1≈1.0)하면 top2·top3는 near-zero라 순서가 불안정해질 수 있어 **전체 텍스트 완전일치는 강제하지 않고** top1 인덱스·라벨·probs·confidence로 대조.
- 근거: `tools/golden/README.md`, [GD-011](decisions.md)/[GD-021](decisions.md)(모델 sha256·미커밋), 실측(tolerance·saturation).

## GD-066 — 러너 관측성: asr_result 라우팅 + OnEvent 직렬화 + `--log-events`

**관측성(UX) 전용.** 파이프라인 계약(큐/드롭 정책·stream_ts·graceful shutdown·이벤트 발행 로직·parity)은 일절 건드리지 않는다. 기본 동작 불변(`--log-events` 기본 off).

- **(A) `asr_result` → OnEvent 라우팅.** 기존 `asr_consumer`는 `asr_result`를 **카운트만** 하고 sink를 태우지 않아 `--out` JSONL·콘솔 어디에도 나타나지 않았다([history/009](history/009_integration_smoke.md)에 "asr_result 텍스트 미노출" 한계로 기록). 이제 `asr_consumer`(및 취소 후 asr_output 드레인)가 `collectEvent(m)`를 호출한다. `Result.AsrResults` 카운터는 **여전히 1회만** 증가(이중 계상 없음), 요약 집계 루프의 타입 switch는 `msg.AsrResult`를 매치하지 않으므로 `ClassEvents`/`SeverityChanges` 등 **기존 카운트는 불변**.
- **(B) OnEvent 직렬화 계약(발견된 race 제거).** `collectEvent`는 원래 mutex **밖에서** `opts.OnEvent`를 호출했다. 호출자가 `event_consumer` 단일 goroutine뿐이라 무사했으나, (A)로 `asr_consumer`가 합류하면 **두 goroutine이 OnEvent를 동시 호출** → `cmd/acu-sed`의 json encoder + bufio writer에서 data race. 해결: `collectEvent`가 **mu를 잡은 채 OnEvent를 호출**해 직렬화하고, "OnEvent는 직렬화되어 호출된다(sink는 자체 동기화 불필요)"를 `Options.OnEvent` 계약으로 문서화. 이벤트 레이트가 낮아(class_event/severity_change/asr_result) 락 유지 중 I/O는 무해. `asr_consumer`는 `collectEvent` 호출과 카운터 갱신을 분리해 중첩 락을 피한다. 이 계약 덕에 `cmd/acu-sed-smoke`의 자체 mutex는 제거.
- **(C) `--log-events` 플래그(기본 false).** 켜면 이벤트 발생 즉시 사람이 읽는 한 줄을 `log.Print`. `--out`(파일 JSONL)과 **독립·병용**(OnEvent를 멀티플렉서로 fan-out). 노이즈 억제를 위해 콘솔 대상은 **class_event·severity_change·asr_result**만 — per-frame으로 다발하는 `yamnet_scores`·`severity_status`는 제외(verbose 확장은 유예). `--out` JSONL에는 종전대로 전부 기록.
- **(D) 포매터.** `app.FormatEventLine(m msg.Message) (line string, show bool)` — 순수 함수(tag-free, 단위 테스트). 두 러너(`cmd/acu-sed`·`cmd/acu-sed-smoke`)는 별개 main 패키지라 파일 공유가 불가하므로 둘 다 import하는 `internal/app`에 둔다. `severity_change`의 `active_categories`는 **키 정렬** 후 출력(맵 순회 비결정성 제거).
- **GD-047과의 관계**: GD-047의 "주기적 상태 출력"(타이머 기반 스냅샷)은 여전히 유예. 이번은 **이벤트 발생 시 출력**이라 별개 기능.
- 근거: [history/009](history/009_integration_smoke.md)(관측성 한계 기록), `internal/app/pipeline.go`(collectEvent·asr_consumer), 실기 확인(`--log-events`로 SED 이벤트·실제 ASR 라벨 실시간 출력, `--out`에 asr_result 포함).

## GD-067 — ASR 대기 구간 관측성 + Go 런타임 config 분리

**관측성·설정 전용.** 파이프라인 계약(큐/드롭·stream_ts·graceful·이벤트 발행 로직·parity)과 메시지 스키마는 불변.

- **(A) 문제 진단(측정).** "ASR로 넘어간 뒤 로깅이 대기 상태로 멈춘 느낌"을 실측으로 분해했다. **추론 비용은 무죄**: 2.5s 오디오 Transcribe = **6.1ms**(ComputeMel 5.1ms + ONNX 1.0ms, 실시간 대비 0.0024x). SED/detect는 별개 goroutine이고 ASR의 sleep은 어떤 락도 잡지 않아 **아무것도 블록되지 않는다**. 실제 원인은 둘의 합:
  1. **설계상 대기**: ONSET → `COLLECTING`(말 끝남 신호=DECAY/IDLE class_event 또는 `collect_timeout` 2.5s까지 대기) → `tail_margin` 0.5s sleep → 추론 → 결과. 이후 `cooldown` 1.0s 동안 트리거 무시. 즉 ONSET→asr 줄까지 최대 ~3s, 그 뒤 ~1s 무반응.
  2. **찍힐 게 없음**: `class_event`는 **상태 전이 시에만** 나오는데 발화 지속 중엔 Speech가 ACTIVE에 머물러 전이가 없다. per-frame `severity_status`는 GD-066에서 노이즈로 콘솔 제외했다 → 콘솔 완전 침묵.
- **(B) `asr.StageParams.OnStatus`**(nil 허용): 상태 전이 시 `(state, segStart, segLatest)`를 알리는 **관측용 훅**. `RunStage`가 루프 상단에서 이전 상태와 비교해 전이할 때만 호출. 메시지 스키마·발행·parity 불변(asr_result만 발행). `app.Options.OnAsrStatus`로 전달, cmd가 `asr[COLLECTING] seg=[…]` 형태로 로깅. **OnEvent와 달리 직렬화되지 않는다**(ASR goroutine 직접 호출) → sink는 goroutine-safe여야 함(cmd는 `log.Print` 사용, JSONL로는 보내지 않음).
- **(C) `--log-verbose`**(기본 off, `--log-events`와 조합): `FormatEventLine(m, verbose)`가 verbose에서 per-frame `severity_status`·`yamnet_scores`를 하트비트로 낸다(들여쓰기로 전이 이벤트와 구분). `sed_score`는 verbose에서도 콘솔 제외(내부 메시지). `--out` JSONL은 verbose와 무관하게 항상 전부 기록.
- **(D) `go_port/configs/event_detection.yaml`**: `Python/src/`는 수정 금지 SSoT라 Go 런타임 config는 **사본**으로 분리한다(배포 시 Python 트리 의존 제거 효과도 있음). 원본과의 유일한 차이는 `human_speech`: `onset_threshold` 0.35→**0.60**, `active_threshold`(기본 0.55)→**0.75**(히스테리시스 순서 idle<decay<onset<active 유지). 나머지 516개 클래스는 원본과 **완전 동일**(521 클래스 전 필드 덤프 diff로 확인).
  - **주의(실측)**: raw Speech 점수는 **이봉분포**라(진짜 음성 0.98~0.999 / 비음성 0.01~0.22) 이 문턱 조정은 실사용에서 거의 아무것도 바꾸지 않는다. FSM 게이트가 EMA가 아니라 **raw의 peak-hold**(`signal = max(smoothed, peak_hold)`)인 것도 확인. "Go가 음성을 과하게 잡는다"의 진짜 원인은 민감도가 아니라 **config 차이**였다 — Python은 `--event-config` 없이 돌면 `human_speech`가 **아예 없는** 내장 프리셋(7 카테고리/29 클래스)을 쓴다. 이 조정은 안전 마진일 뿐이다.
- 근거: 실측(latency probe 6.1ms, config 521 클래스 diff, raw Speech 분포), `internal/asr/stage.go`(COLLECTING/tail_margin), `internal/detect/detector.go:87`(peak-hold 게이트), `internal/asr/config.go`(타이밍 상수).

## GD-068 — 파일 리플레이 캡처 적응 경로 정합 + 리샘플러 품질 스펙
- **Accepted.** [GD-019](#gd-019--filesource-포맷-적응-정책)(FileSource는 sr 일치 요구)를 **Superseded**한다. 세 결함이 한 코드에 모여 있었다: ①시드 클립이 전부 44.1k/48k/24k 스테레오라 **P1 튜닝 하네스가 착수 즉시 막힘**, ②리샘플러 안티앨리어싱 부실, ③**어떤 골든도 이 경로를 통과하지 않음**(기존 골든은 전부 16k 입력 → `ident` 패스스루). ①을 풀면 48k 파일 리플레이가 곧 ③의 회귀 테스트가 되고, 그 위에서 ②를 고쳐야 P1이 **결함 섞인 스펙트럼 위에서 임계값을 잡는 사고**를 피한다.

- **(A) 파일 리플레이 적응 정책**: `NewFileSourceFromWAV`가 sr≠target일 때 에러 대신 **`audio.Adapter`를 경유**해 16k mono로 적응한다. 리샘플러를 직접 호출하지 않고 **LiveSource가 쓰는 바로 그 적응기**를 `Channels: 1`로 쓴다(ParseWAVMono가 이미 downmix를 마쳐 `downmixInto`는 무비용 패스스루). 목적은 "파일과 라이브가 **같은 적응 코드**를 탄다"는 것 — 경로가 갈리면 골든의 의미가 준다. 라이브와 동일하게 **블록 단위 스트리밍**으로 밀어넣어 리샘플러 history 유지까지 같은 상태를 거친다(블록 크기 불변성 테스트로 잠금). 적응 목적지는 엔진 고정 16k(GD-005)뿐이며 그 외 target은 에러. `sampleRate`/`DurationSeconds()`/`stream_ts`는 **적응 후 16k 기준**으로 일관.
  - **16k 입력은 오늘과 바이트 동일**(`ident` 패스스루). 기존 골든 전부 green이 이것의 증명이고, `TestFileSource16kIsBytewisePassthrough`가 국소 증명이다.

- **(B) `ResampleTaps` 기본 32 → 128** (`DefaultResampleTaps`, beta는 8.6 유지). 48k→16k는 gcd 약분으로 L=1·M=3이라 `designPolyphase`의 프로토타입 길이 `n = p*l = p` — **phase당 탭 수가 곧 총 필터 길이**다. 실측 근거(`resample_quality_test.go`):

  | | 32탭(구) | 128탭(신) | torchaudio |
  |---|---|---|---|
  | 10kHz 앨리어싱 감쇠 | **-21.9dB** | **-119.9dB** | -45.2dB |
  | 9kHz | -12.2dB | -72.8dB | -16.8dB |
  | 7kHz 통과대역 | **-24.6%(-2.5dB)** | -0.02% | -18.5%(-1.8dB) |

  - **부수 발견**: 문서화돼 있던 앨리어싱 누출 외에, 32탭은 전이대역이 너무 넓어 **7kHz 통과대역까지 -2.5dB 깎아먹고 있었다**(리뷰 문서에 없던 두 번째 결함).
  - 96탭도 앨리어싱 스펙은 만족하나 7kHz가 -1.17%라 통과대역 평탄성(±0.5%)에서 탈락 → 128 채택.
  - **비용(추정 아닌 측정)**: 48k 1초 리샘플 1.03ms → 2.85ms(Apple M1 Pro, RTF 0.003). 실시간 대비 무시할 수준. group delay는 p/(2·inRate)=1.33ms로 hop 0.48s 대비 무의미.

- **(C) 리샘플러 parity의 정의 — ★후임자가 가장 헷갈릴 지점★**: 이 골든은 **"torchaudio 출력을 재현한다"가 목표가 아니다.** detect/asr 골든은 Python 원본의 **1:1 포팅**이라 ±1e-4(GD-009)가 옳지만, 리샘플러는 **독립 구현**이다 — torchaudio는 Hann 창 sinc 보간(`sinc_interp_hann`, width=6, `rolloff=0.99`), Go는 Kaiser windowed-sinc 폴리페이즈. 임펄스 응답이 다르므로 **샘플 단위 일치는 원리적으로 불가능**하며, tight tolerance를 걸면 영원히 red다. 대신 3층으로 잠근다:
  1. **절대 스톱밴드 스펙**(fixture 불필요, 진짜 게이트): 10kHz 이상 앨리어싱 누출 ≤ -45dB. **하한이 8kHz가 아닌 이유**: 전이대역은 0폭일 수 없어 "8kHz 바로 위 -45dB"는 어떤 FIR로도 불가능하고, 기준인 torchaudio 자신도 8.5kHz에서 -10.8dB뿐이다. 리뷰 문서가 인용한 "torchaudio -45dB"는 **10kHz 실측치**였다.
  2. **torchaudio 교차검증**(느슨): `stopband.json` 대비 **모든 프로브에서 torchaudio 이상** + 대역 에너지비(≤6kHz ±0.5dB / 6~8kHz ±6dB — 이 구간은 롤오프 설계 차이가 **정당하게** 드러난다) + 시간영역 상관.
  3. **16k 패스스루 바이트 동일**.
  - **지표 선택에서 배운 것(재현 방지용 기록)**: ⓐ **잡음 바닥 가드 필수** — 1kHz 순음의 2~4kHz 대역은 전체 대비 -148dB라, 가드 없이는 두 구현의 *잡음 바닥*을 비교해 오탐한다(전체 에너지 대비 -60dB 미만 대역은 건너뛴다). ⓑ **스윕(chirp)을 시나리오로 쓰면 안 된다** — 처프는 대역 에너지가 곧 "그 주파수를 지나던 시각"이라 판정 창 가중과 얽혀, **앨리어싱을 더 잘 막는 구현이 오히려 낮은 점수**를 받는다(실측: Go가 2~4kHz에서 -7.6dB로 "실패"). 정상(stationary) 신호로 대체했다. ⓒ **원파형 상호상관은 주 지표로 부적합** — group delay 차이가 **분수 샘플**이라 정수 lag 정렬로는 고역 위상이 안 맞는다(1kHz 순음 0.998 vs 5kHz 성분 신호 0.07). 크기 영역 비교가 표준이고, 타이밍은 지연에 둔감한 **포락 상관**이 맡는다.

- **검증**: 기존 골든 전부 green(16k 경로 불변 증명). 신규 스톱밴드 테스트는 **32탭에서 fail·128탭에서 pass**(회귀 테스트가 실제로 회귀를 잡는다는 증명 — `TestLegacy32TapsFailsSpec`으로 상시 고정). 실증: `sample_sound/` **12개 클립 전부**(48k/44.1k/24k 스테레오) `acu-sed-smoke` 리플레이 성공 — 변경 전에는 `scream_1.wav`가 `sample rate 48000 != engine 16000` 에러로 종료했다.
- 근거: [Review_Improve.md](Review_Improve.md) §2 P0, `go_port/testdata/resample/README.md`, [GD-005](decisions.md)·[GD-009](decisions.md)·[GD-019](decisions.md)·[GD-026](decisions.md).

## GD-069 — 리플레이 기반 튜닝·회귀 하네스 `acu-sed-eval`
- **Accepted.** [Review_Improve.md](Review_Improve.md) §2 **P1**(+P6 흡수) 구현. 임계값 튜닝을 "마이크 재실행 반복"에서 "녹음 클립 + 기대치 선언 + 자동 평가"로 전환한다. 부수적으로 **행동 회귀 스위트**가 된다 — 골든 parity는 "Python과 같은가"를 잠그지만 "감지 품질이 나빠지지 않았는가"는 아무도 잠그지 않고 있었다.

- **(A) 위치·구조**: 판정·집계·파싱은 `internal/eval`(순수, tag 무관), 배선만 `cmd/acu-sed-eval`. 도구는 `app.Run`(GD-043)을 그대로 재사용하는 **순수 오프라인 소비자**이며 detect 코어·실시간 경로·`app.Options`를 **일절 수정하지 않는다**. 기본 빌드 CGO-free 유지: tag 없이 빌드·테스트되고, 모델/클립이 없으면 SKIP(CI red 금지). 실제 점수는 `-tags onnx`.

- **(B) 매니페스트 스키마**: `clips[].{wav, note, expect}`. `expect`의 모든 필드가 **선택적**이며 지정한 것만 판정한다(`final_severity`/`max_severity`/`must_include_categories`/`must_not_trigger`/`min|max_class_events`/`min|max_aggregate`).
  - 정수 필드는 **포인터** — 0을 "미지정"이 아니라 "0이어야 한다"로 표현해야 한다.
  - YAML 디코더는 `KnownFields(true)`. 오타난 키를 조용히 무시하면 **기대치를 썼는데 아무것도 검사하지 않는** 상태가 되는데, 이건 테스트가 통과하면서 아무 보증도 없는 최악의 실패 모드다.
  - `final_severity`는 **정확 일치**, `max_severity`는 **"이상"**으로 판정한다. 감지가 기대보다 강한 것은 이 지표의 실패가 아니다(과검출 감시는 `must_not_trigger`/`max_aggregate` 담당). 짧은 이벤트는 종료 시점엔 이미 디케이해 있어(실측: `Explosion_3`은 max EMERGENCY인데 final NORMAL) `max_severity`가 감지 여부의 실질 지표다.

- **(C) ★기준선을 "실측 후 고정"으로 정의한 이유★**: Review 문서는 "scream→EMERGENCY, glass→WARNING↑"라고 **예상**을 적어놨지만 그건 검증된 값이 아니다. 추측으로 기대치를 박아넣고 FAIL이 나면 **엔진이 틀린 건지 기대치가 틀린 건지 구분할 수 없다.** 그래서 순서를 뒤집었다: ①현 운영 YAML로 12클립을 돌려 실측 → ②그 실측을 기준선으로 커밋(`--write-baseline`) → ③실측이 도메인 기대와 어긋나는 항목은 **FAIL로 만들지 않고** `note: TODO(tuning):`으로 남긴다. 이렇게 해야 **"회귀 검출"과 "품질 개선"이 섞이지 않는다.** 튜닝은 이 하네스를 근거로 별도 슬라이스에서 한다.
  - 기준선은 **의도적으로 엄격하다**(점화 카테고리 전수 고정). 임계값을 바꾸면 깨지는 것이 목적이다 — 변경의 영향 범위를 드러낸다. 의도한 튜닝 후에는 `--write-baseline`으로 재생성하고 그 **diff를 리뷰해 승인**하는 것이 워크플로우다.

- **(D) ★분포 수집이 `sed_score`(전체)를 보는 이유 — top-8 함정★**: `msg.YamnetScores.TopScores`는 매 프레임 **상위 8개**만 담는다. 분포 수집을 그 이벤트 위에 만들면 **top-8에 한 번도 못 드는 저점수 클래스의 통계가 통째로 사라지는데, P6가 문제 삼는 대상이 정확히 그 클래스들**("0.3을 못 넘는 클래스 존재")이다. 전체 `class_scores`는 `sed_score` 메시지에만 있고 그건 `OnEvent`로 흐르지 않는다(detect가 큐로 직접 소비). → `app.Options`에 훅을 추가하는 대신 **`sed.Model`을 데코레이터로 감쌌다**(`Predict` 하나뿐인 인터페이스). 파이프라인 계약·parity를 건드리지 않고 손실 없는 표본을 얻는 경로다. **실측 검증**: 521 클래스 전수가 150 표본씩 남았고, 최댓값이 2e-5인 클래스(top-8에 영원히 못 드는)까지 통계가 보존됐다.

- **(E) 결정성**: `app.Run`은 goroutine + 폴링 + drop 정책 위에서 도는데, 동일 입력 **3회 반복 실행이 aggregate 궤적까지 바이트 동일**함을 확인했다(JSON 덤프 diff). 기대치를 범위가 아니라 **정확값**으로 선언해도 안전하다. 클립 길이에서 `MaxWindows`를 정확히 계산하고 `RingBufferSeconds`를 클립 이상으로 잡는 것이 전제다(둘 다 틀리면 **에러 없이 조용히** 결과가 달라진다).

- **(F) ★P5(aggregate_groups, 016) 착수 권고 — 실측 근거★**: Review §P5는 "실측 전 착수 금지"로 못박혀 있었다. 이번 실측이 **우려를 확인**했다. EMERGENCY 임계는 **3.0**인데:

  | 클립 | 최대 동시 점화 | max aggregate | 동시 점화 카테고리 |
  |---|---|---|---|
  | scream_3 | 4 | **8.12** | human_crying_wailing + human_pain_groan + human_scream_shout (+loud_unknown) |
  | scream_5 | 6 | **9.37** | alarm + siren + animal_domestic + human_pain_groan + human_scream_shout + loud_unknown |
  | scream_4 | 5 | **7.35** | children_emergency + human_crowd + human_speech + human_scream_shout + loud_unknown |
  | scream_1 | 4 | **6.14** | alarm + human_pain_groan + human_scream_shout + loud_unknown |

  `scream_3`이 §P5가 예측한 시나리오 그대로다: **비명 1건이 상관 카테고리 3개를 동시 ACTIVE로 점화**해 1.44s에 WARNING, 1.92s에 EMERGENCY를 관통한다. Review §1.2가 기록한 설계 의도("단독 2.8 < EMERGENCY 3.0이라 반복/동반 증거를 요구")가 **상관 카테고리 SUM으로 우회되고 있다**.
  - 다만 **레벨 자체는 EMERGENCY가 맞는 케이스**라(비명은 실제 응급) 이 실측만으로 "오탐"이라 단정하지 않는다. 문제는 **마진 소실**이다 — 임계 3.0 대비 7~9는 어떤 임계값 조정도 무의미하게 만든다. → **016 착수를 권고**하되, 그룹 MAX 도입 시 `loud_unknown`(level_residual, 거의 전 클립에서 점화)을 그룹에 넣을지부터 정해야 한다.
- 근거: 실측(12클립 × ORT 1.22.2 waveform ONNX), `go_port/testdata/eval/seed_clips.yaml`, [Review_Improve.md](Review_Improve.md) §2 P1·P5·P6, [GD-043](decisions.md)·[GD-066](decisions.md)·[GD-068](decisions.md).

## GD-070 — 상관 카테고리 그룹 `aggregate_groups`
- **Accepted.** [Review_Improve.md](Review_Improve.md) §2 **P5** 구현. [GD-069](decisions.md)(013 하네스) 실측이 착수 조건을 충족시켰다. **detect 코어를 건드리는 첫 슬라이스**라 parity 보존이 최우선 제약이었다.
- **문제 정의**: "레벨이 틀렸다"가 아니라 **마진 소실**이다. EMERGENCY 임계 3.0인데 실측 aggregate가 6.1~9.4면 어떤 임계값 조정도 무의미해지고, Review §1.2의 설계 의도("단독 2.8 < 3.0이라 **반복/동반 증거를 요구**")가 상관 카테고리 SUM으로 우회된다.

- **(A) 스키마**(Go 확장 — Python 원본에 없다, Go 정본 YAML만):
  ```yaml
  aggregate_groups:
    - name: human_distress
      mode: max                 # 그룹 내 최대 + secondary_weight × (나머지 합)
      secondary_weight: 0.25
      categories: [human_scream_shout, human_crying_wailing, human_pain_groan, children_emergency]
    - name: unexplained_loudness
      mode: residual_max        # 그룹 밖 최대를 넘을 때만 반영
      categories: [loud_unknown]
  ```
  로더는 **로드 시점에 검증**한다(알 수 없는 mode/카테고리, 중복 선언, `secondary_weight` 범위, mode=max 외 secondary 금지). 잘못된 그룹은 **조용히 점수를 억제**해 "왜 EMERGENCY가 안 뜨지"로 나타나므로 런타임에 무시하면 안 된다. 반면 코드로 직접 구성한 config의 알 수 없는 카테고리는 조용히 건너뛴다(패닉 금지).

- **(B) ★그룹 미선언 시 비트 동일 보장 방식★**: `computeAggregateScore`는 기여 계산과 **누산 순서**(카테고리 정의 순서 = 부동소수 순서 = Python)를 그대로 두고, 억제 단계만 `len(d.groups) > 0`일 때 끼워넣는다. 기여를 슬라이스에 담았다가 같은 순서로 더하는 것은 float64 연산 시퀀스가 동일하므로 비트 동일이다. **detect 골든 12종 green이 그 증명**이며, 하위호환(기존 YAML 그대로 유효)은 협상 대상이 아니었다.

- **(C) ★순수 MAX는 과교정 → `secondary_weight` 0.25★**: Review 스케치대로 순수 MAX를 먼저 구현해 측정했더니 **scream_3이 8.115 → 2.715로 EMERGENCY→WARNING까지 떨어졌다**. 원인은 순수 MAX가 **동반 증거에 0점을 준다**는 것이다 — §1.2의 의도는 동반 증거를 **요구**하는 것이지 **무시**하는 게 아니므로 의도를 반대로 어긴다. 하네스 스윕으로 채택값 결정:

  | w | scream_1 | scream_3 | scream_4 | scream_5 |
  |---|---|---|---|---|
  | 0.00 | 3.208 | **2.715 (WARNING)** | 3.887 | 4.893 |
  | 0.15 | 3.360 | 3.398 | 4.050 | 5.291 |
  | **0.25** | **3.462** | **3.852** | **4.158** | **5.556** |
  | 0.50 | 3.717 | 4.989 | 4.428 | 6.219 |

  0.25 = "동반 증거는 1/4만 인정" — 코로보레이션은 살리되 선형 합산은 하지 않는다.

- **(D) ★`loud_unknown` 판단 — latch 아티팩트가 아니라 대수적 항등식★**: 013이 이 판단을 열어둔 채 끝냈고, 프롬프트는 두 가설(latch 아티팩트 / 진짜 동시 증거)을 제시했으나 **실측 결과는 제3의 답**이었다. `cmd/acu-sed-smoke --out` class_event 덤프:

  | 클립 | ts | 알려진 클래스 raw | `__loud_unknown__` raw | 합 |
  |---|---|---|---|---|
  | scream_1 | 0.96 | Screaming 0.6079 | 0.3921 | **1.0000** |
  | scream_1 | 1.92 | Buzzer 0.4966 | 0.5034 | **1.0000** |

  코드가 `weighted[__loud_unknown__] = levelFactor × (1 − maxKnown)`으로 만들기 때문이다 — 잔차는 **알려진 클래스의 여집합**이고, 동시 점화는 독립 증거가 아니라 **항등식**이다. 그대로 SUM하면 하나의 증거를 둘로 쪼개 **이중 계상**한다. 시간적 아티팩트가 아니므로 latch 조정으로는 고칠 수 없다 → **`residual_max`**(이미 설명된 소리면 잔차는 기여하지 않음; **설명되지 않은 큰 소리는 살아남음** — 과교정 방지). `weight 2.3`은 **건드리지 않았다**: 이중 계상이 해소되면 2.3은 "정말 정체불명의 큰 소리"에서만 온전히 실린다(Explosion_1에서 실제로 살아남아 4.488 유지).

- **(E) ★soft_policy 상호작용★**: 그룹 MAX가 비-soft 카테고리를 억제하면 `anyNonsoft`가 false로 뒤집혀 **의도치 않은 WARNING 캡**이 걸린다. → soft/nonsoft 판정은 **억제 이전** 기여로 한다. 그룹은 "점수 인플레이션"을 다루는 장치이지 "점화 여부"를 바꾸는 장치가 아니기 때문이다. 전용 테스트로 고정.

- **(F) 기타**: max 기준은 **최종 contrib**(state rank/weight 아님). 적용 순서는 **max → residual_max**(잔차의 비교 대상은 억제 후 실효 기여여야 한다). 억제는 `computeAggregateScore` 한 곳에만 넣어 `ProcessScores`·`Snapshot` **양 경로**가 자동으로 동일하다.

- **효과(12클립 실측)**: 비명 클립 max_agg **6.1~9.4 → 3.5~5.6**, EMERGENCY 도달 유지. scream_3은 EMERGENCY 도달이 **1.92s → 2.40s로 한 홉 늦춰졌다**(동반 증거 요구가 실제로 작동). glass_3은 EMERGENCY→WARNING(3.719→2.802)으로 **013의 `TODO(tuning)` 항목이 자연 해소**. **민감도 손실**: scream_2 WARNING→ATTENTION(2.034→1.151) — 이전 WARNING은 잔차 이중 계상 덕이라 정당한 탐지가 아니었으므로, 구조 교정을 되돌리는 대신 임계값 튜닝 슬라이스로 넘긴다.
- 근거: 실측(12클립 × ORT 1.22.2 waveform ONNX), [history/014_aggregate_groups.md](history/014_aggregate_groups.md), [Review_Improve.md](Review_Improve.md) §1.2·§2 P5, [GD-009](decisions.md)·[GD-069](decisions.md).

## GD-071 — Speech/ASR 설정 YAML 외부화 + 발화 기준선
- **Accepted.** speech·asr를 재빌드 없이 튜닝하기 위해 운영 YAML(`go_port/configs/event_detection.yaml`, Go 정본)에 **Go 확장 섹션** `speech_fsm:`·`asr:`을 추가한다. Python 원본 YAML에는 없는 섹션이고 Python 로더는 이를 보지 않는다(원본 불변).

- **(A) 로더 배치 — 공용 패키지는 불가능**: 최초 설계는 공용 `internal/config/runtime_yaml.go`였으나 **`speech`와 `asr`가 이미 `internal/config`를 import**하고 있어 순환이 된다(`go list -deps`로 확인). → 로더를 **소비자 패키지**에 둔다: `speech.LoadFromYAML`/`ParseFromYAML`, `asr.LoadFromYAML`/`ParseFromYAML`. `internal/detect/yaml.go`(parity 경로, 골든이 잠금)는 **손대지 않고** 같은 파일의 다른 섹션만 읽는다.

- **(B) 하위호환·동등성**: 섹션이 없으면 `DefaultConfig()`가 그대로 나온다. 확장 섹션의 초기값은 **현 코드 기본값과 동일**하게 채워, 외부화 시점에 동작이 변하지 않는다. 증명 2종: ①`ParseFromYAML(섹션 없음) == DefaultConfig` DeepEqual 단위 테스트 ②기존 12클립 기준선이 외부화 전후 **PASS 12·FAIL 0, max_agg 소수점까지 동일**.

- **(C) 부분 지정 zero-value**: 포인터가 아니라 **키 존재 검사**(`if v, ok := sec[key]; ok`)로 한다 — `detect/yaml.go`의 `getFloat(m, key, def)` 관용구와 동일하고, "0을 명시"와 "미지정"이 구분된다. 조용히 스테이지를 망가뜨리는 값은 **로드 시점에 거른다**(`enter<=exit`면 히스테리시스가 무너져 채터링, `trim_frame_length=0`이면 전처리 나눗셈 위험, `min_segment>max_audio`면 전 구간 스킵 — 전부 실행 전엔 안 드러난다). `Enabled`/`DebugWavDir`는 YAML로 받지 않는다(실행 스위치·디버그 편의).

- **(D) ★P2 재정의 — "임계값 이원화"가 아니라 "다른 신호"★**: Review_Improve P2는 detect `human_speech`(0.60/0.75)와 speech FSM(0.35/0.20)이 "같은 evidence를 다른 값으로 본다"고 기술했으나, 코드는 그보다 깊다:
  - detect: `signal = max(smoothed, peakHold)`를 onset 0.60과 비교 → **트랜지언트에 즉시 반응**
  - speech FSM: **EMA만**을 enter 0.35와 비교 → EMA가 차오르길 기다림
  실측에서 detect가 ONSET을 낸 프레임의 EMA는 **0.241**로 아직 0.35에 못 미쳤다(다음 홉 0.408에서 진입). 즉 0.35가 관대해 보여도 **컷팅이 이벤트보다 늦게 시작**한다. 두 숫자를 나란히 놓고 비교하는 것 자체가 오해다 → YAML 주석에 명문화.

- **(E) ★실측 발견 — detect는 잡는데 컷팅이 안 되는 케이스가 실재★**: 소재 10개를 개별 검사한 결과 **1개(0002)**에서 detect는 `class_event=4`(IDLE→ONSET→ACTIVE→DECAY→IDLE)를 내는데 speech FSM은 `segment_cmd=0`이다. 원인: EMA가 enter 0.35를 넘은 뒤 `candidate_hold_steps=2`를 채우기 전에 exit 아래로 떨어져 **CANDIDATE→IDLE로 되돌아간다**(ACTIVE 도달 실패 → 세그먼트 없음). P2가 우려한 비대칭이 **실제 미탐**을 만든다는 증거다. 기준선 클립 `speech_weak_cut`에 **0으로 고정**해, 임계값을 고치면 이 테스트가 깨지도록 남겼다. **값 조정은 하지 않았다** — 튜닝은 별도 슬라이스.

- **(F) 발화 기준선 자산**: 소재 `Python/src/temp_record/*_raw.wav`는 실측 녹음이 아니라 **ASR 디버그 덤프**(`asr_thread.py`의 `_wav_dir`)로 166/167개가 정확히 2.5초(=`max_audio_seconds` 상한)이고 트리거 경계에서 잘려 있다 → 그대로는 `silence_hangover_steps`(2.88s)를 채울 뒤꼬리가 없어 **세그먼트가 원리적으로 안 닫힌다**(실측 0). `tools/eval/gen_speech_clips.py`로 무음 갭(7.0s)과 20ms 페이드를 넣어 합성한다(갭 5.0s는 부족, 직접 접합은 클릭이 `Hammer`/`Knock`으로 오분류 — 둘 다 실측 교정). 클립은 소재가 미추적이라 **미커밋**(생성기·매니페스트만 커밋, 없으면 SKIP).

- **(G) ASR은 기준선에서 제외**: `collect_timeout`/`cooldown`이 **wall clock**(monotonic, Python `time.monotonic()` parity)이라 즉시 끝나는 파일 리플레이에서 재현성이 없다. `enable_speech_fsm`은 **클립별 opt-in** — 켜면 sed_score가 tee로 fan-out되므로(GD-029) 기존 12클립 기준선을 건드리지 않기 위함.
- 근거: 실측(소재 10개 개별 검사 + 12클립 전후 대조), [history/015_runtime_yaml.md](history/015_runtime_yaml.md), [Review_Improve.md](Review_Improve.md) §2 P2+P3, [GD-029](decisions.md)·[GD-031](decisions.md)·[GD-067](decisions.md)·[GD-069](decisions.md).

## GD-072 — speech 경로 품질 결함 2종 해소(weak_cut 튜닝 + ASR 재트리거 배선)
- **Accepted.** 실측으로 확인·잠금돼 있던 동작 결함 2건을 해소한다. 015까지로 도구가 완비돼(YAML 런타임 설정 + eval 하네스) **재빌드 없이 튜닝하고 전후를 기준선으로 증명**할 수 있게 된 뒤의 첫 품질 슬라이스다. detect 코어·parity·골든 불변, speech FSM **코드도 불변**(설정만).

### ① `speech_weak_cut` 미탐 해소 — `ema_alpha` 0.25 → 0.35

- **문제(015에서 잠금)**: detect가 발화로 잡는 **10건 중 1건**에서 Speech FSM이 세그먼트를 만들지 못했다. detect는 `max(EMA, peak_hold)` vs onset 0.60, FSM은 **EMA만** vs enter 0.35 + `candidate_hold_steps=2`라 신호가 다르다.
- **근본 원인은 임계값이 아니라 EMA 속도였다**: α=0.25에서 짧은 발화의 EMA 궤적이 `0.40 → 0.30 → 0.225 → 0.169`로, enter를 넘은 직후 hold 2스텝을 채우기 전에 떨어져 `CANDIDATE→IDLE`로 되돌아간다.
- **탐색 방법**: `acu-sed-eval sweep`은 detect 카테고리 파라미터 전용 + 1차원이라 쓸 수 없었다. 이번 결함은 두 파라미터를 함께 움직여야 풀리므로 **1회성 2차원 스크립트**(`tools/eval/sweep_speech.py`, 18조합)로 탐색하고 결과표를 [history/016](history/016_speech_quality.md)에 남겼다. speech 파라미터는 4개뿐이고 자주 건드리지 않아 sweep 도구를 2차원으로 키우는 것은 과설계로 판단.
- **채택 근거**: ①α≥0.35면 enter/hold **어느 조합에서도** 해소된다(경계에 걸쳐 있지 않다) ②`candidate_hold` 2→1로도 해소되지만 **1프레임 초과만으로 확정**돼 순간 잡음에 취약해진다 — hold는 그걸 막으라고 있는 파라미터라 미채택 ③시드 12클립에 speech FSM을 켜고 확인한 오탐 검사에서 폭발·유리 **전 조합 0** ④세그먼트 경계 개선(2번 세그먼트 시작 11.50→11.02로 발화에 근접, 꼬리 무음 단축).
- **기준선**: 시드 12클립 **불변**(PASS 12), 발화 기준선은 `speech_weak_cut` 0→1만 변경(diff 리뷰 후 재생성). 다시 0이 되면 회귀다.

### ② ASR 연속 발화 재트리거 — `TriggerActive` 배선

- **문제**: detect는 class_event를 **상태 전이에만** 발행한다. 연속 발화 중에는 시작의 ONSET/ACTIVE 이후 새 트리거가 오지 않으므로, `TriggerActive`가 nil이면 쿨다운 후 큐가 빈 시점에 ASR이 "음성이 끝났다"고 보고 IDLE로 남는다(재진입 경로가 `asr/stage.go`에 이미 있지만 훅이 없어 죽어 있었다, GD-051). 실측: 연속 3발화에서 `asr_result=1`, 구간도 `[0.90,13.44]`로 잡혀 `max_audio` 2.5s만 처리되고 **나머지 10초분 발화가 버려진다**.
- **배선 위치 — app 레벨 관찰**: `event_output`이 이미 `collectEvent`로 흐르므로 **관찰만** 추가한다. detect 코어·큐 계약·소비자 수가 전부 불변이다. 대안(Detector 스냅샷 API)은 parity 경로의 표면을 넓힌다.
- **★단일 bool이 아니라 라벨별 집합**: Python `is_category_active`는 "그 카테고리의 **어느 한 클래스라도** ONSET/ACTIVE"다(`event_detection.py:826`). 한 카테고리에 여러 클래스가 있으므로(human_speech = Speech/Conversation/…) 단일 bool로 마지막 이벤트만 반영하면 `Speech:ACTIVE` 뒤의 `Conversation:IDLE`이 활성을 **거짓으로 꺼버린다**. 전용 테스트로 고정.
- **EnableAsr일 때만** 추적기를 만들고 훅을 주입한다 — off면 오늘과 동일(Python도 `get_trigger_active=None`이면 동일).
- **검증 3층(전부 결정적·tag-free)**: 추적기 단위 3종 / `asr.RunStage` 재진입(Clock 주입: nil→1건, 훅→2건 이상, false→1건) / `app.Run` end-to-end(카테고리를 ACTIVE로 유지 → `asr_results>=2`; **배선을 빼면 1로 FAIL**하는 것을 확인해 회귀 검출력 확보).
- **왜 하네스 기준선에 못 넣는가**: 파일 리플레이를 빠르게 돌리면 오디오 소진 후 detect가 IDLE로 내려가 **재진입 조건 자체가 사라진다**(smoke 실측은 수정 후에도 1). ASR은 wall clock 의존이라 애초에 기준선에서 제외돼 있다(GD-071 (G)). → end-to-end 증명은 점수를 유지하는 합성 모델로 만들었다.
- 근거: 2차원 스윕 18조합 + 오탐 검사 12클립 + 전후 기준선, [history/016_speech_quality.md](history/016_speech_quality.md), [GD-031](decisions.md)·[GD-051](decisions.md)·[GD-069](decisions.md)·[GD-071](decisions.md).

## GD-073 — 실기 발화 onset 미탐 진단(측정 결과: 임계값 변경 없음)
- **Accepted.** 사용자 보고("실제 발화인데 detect human_speech가 ONSET조차 못 하는 미탐")를 실측으로 가렸다. 프롬프트가 세운 세 가설 — (a)임계값 과상향 (b)레벨 게이트 (c)모델 한계 — 이 **전부 반증**됐고, 규율대로(**측정 전에 임계값을 움직이지 않는다**) 값은 하나도 바꾸지 않았다.

### (A) 선행 갭: 실기 녹음을 아예 읽지 못했다

`ParseWAVMono`가 `WAVE_FORMAT_EXTENSIBLE`(0xFFFE)을 지원하지 않아 10개 클립 전부 `unsupported WAV format=65534`로 거부됐다. 실제 포맷은 fmt 확장부 **SubFormat GUID** 첫 2바이트에 있고, 이 파일들은 **SubFormat=1(PCM) + 32bit = int32 정수 PCM**이었다. macOS/Windows 녹음 도구가 흔히 쓰는 형식이라 앞으로도 반복된다.
**함정**: `bitsPerSample`만 보고 float32로 처리하면 int32를 **조용히 오독**한다(에러 없이 값만 쓰레기). → SubFormat 환원 + int32 전용 디코딩, 오독 시 범위를 벗어나는 것으로 검출하는 테스트를 함께 넣었다.

### (B) 측정 결과 (4 missed / 3 control / 3 ambient, 각 6초 48k 스테레오)

| 클립군 | Speech raw p50 | p90 | >0.3 비율 | rms_dbfs p50 |
|---|---|---|---|---|
| **missed** | **0.9952** | 0.9998 | 81.8% | **-38.4** |
| control | 0.9774 | 0.9997 | 60.6% | -36.6 |
| ambient | 0.0120 | 0.2161 | 9.1% | -46.7 |

- **(a) 반증**: onset은 0.60인데 missed의 Speech가 **p50 0.9952**다. 여유가 0.39 이상이다.
- **(b) 반증**: `min_rms_db_for_onset`이 -55인데 missed의 rms는 **p50 -38.4dB**다.
- **(c) 반증**: YAMNet이 거의 1.0을 낸다 — 모델은 이 발화를 아주 잘 잡는다.
- **★미탐 자체가 재현되지 않았다**: `evaluate`에서 missed 4종이 전부 `human_speech` 정상 점화(class_events 2, ATTENTION)로 **control과 구분되지 않는다**. missed 쪽이 오히려 >0.3 비율이 더 높다.

### (C) 임계값 하향은 역효과 — 실측

| onset | ambient 오탐 |
|---|---|
| 0.60(현행) | 없음 |
| 0.45 | **ambient_03이 human_speech 점화** |
| 0.35 | **ambient_03이 human_speech 점화** |

사용자 환경의 배경음은 Speech raw **p95 0.63 / max 0.87**로, 0.60 바로 아래까지 올라온다. → **GD-067의 0.60은 이 환경에서 정당하다. Supersede하지 않는다.**

### (D) 결론과 남은 가설

파일 리플레이·detect 경로에는 결함이 없다. 미탐은 **라이브 캡처 경로**에서 발생하거나, 이번 녹음이 미탐 조건을 담지 못했다는 뜻이다. 남은 후보: 캡처 디바이스/게인 차이(녹음 도구는 AGC가 걸렸을 수 있다), `--capture-dtype/-rate/-channels` 불일치, 디바이스 선택 오류. **다음 진단은 라이브 경로에서** 해야 하며, `--log-events --log-verbose`(GD-067)가 per-frame raw 점수를 출력하므로 **코드 변경 없이** 미탐 순간의 Speech 점수·레벨을 볼 수 있다.
- 근거: [history/017_speech_onset_calibration.md](history/017_speech_onset_calibration.md), 실기 녹음 10종 실측, [GD-067](decisions.md)(유지)·[GD-068](decisions.md)·[GD-069](decisions.md).

## GD-074 — 라이브 캡처 덤프 + ORT 종료 abort 수정
- **Accepted.** 017 진단의 남은 가설(라이브 캡처 경로)을 재려면 "엔진이 실제로 받은 소리"가 필요했다. 녹음 도구로 딴 파일은 AGC·다른 디바이스 설정이 끼어들어 대조가 되지 않는다.
- **`--capture-dump <path>`**: 캡처 적응(GD-068) **이후**, RingBuffer **직전**의 16k mono를 그대로 WAV로 남긴다 = detect가 본 신호. `Source` 데코레이터라 `app.Run`·파이프라인은 불변이다.
- **★ErrSource 보존**: `RunInput`은 `src.(ErrSource)` 타입 단언으로 디바이스 중간 분리 복원을 켠다(GD-027/028). 데코레이터가 이 인터페이스를 삼키면 **복원이 조용히 죽는다** → 내부 소스가 ErrSource면 그것도 구현하는 타입을 반환한다. 전용 테스트로 고정.
- **스트리밍 WAV**: 라이브는 길이를 미리 모르므로 헤더를 placeholder로 쓰고 Close에서 RIFF/data 크기를 되짚는다.
- **★부수 수정(기존 결함)**: 파이프라인이 정상 완료한 뒤 `os.Exit`에서 ORT의 C++ 정적 소멸자가 `mutex lock failed: Invalid argument`로 abort해 **exit code가 0이 아니라 SIGABRT(2)**였다 — GD-044(정상 0/치명 1/setup 2) 계약 위반. 원인은 세션·환경 미정리. `model`/`asrModel`을 `io.Closer`로 닫고(defer LIFO) `app.ShutdownBackend()`로 ORT 환경을 파괴한다. `ShutdownBackend`는 tag 격리(비-onnx는 no-op). 실측 exit 0.
- 근거: [history/017_speech_onset_calibration.md](history/017_speech_onset_calibration.md), [GD-027](decisions.md)·[GD-044](decisions.md)·[GD-068](decisions.md).

## GD-075 — ASR 재진입 전진 가드
- **Accepted.** [GD-072](decisions.md)가 `TriggerActive`를 배선해 연속 발화 재트리거를 살렸는데, 재진입이 **링 전진량을 보지 않는다**는 것이 실기 녹음에서 드러났다.
- **실측**: 33.7초 라이브 녹음으로 ASR을 돌리자 `asr_result` **17건 중 16건이 동일 구간 `[32.21,33.71]`** 중복이었다. 파일 리플레이는 EOF에서 링이 멈춰 극단적으로 드러나지만, 라이브에도 같은 문제가 남는다: 말을 멈춰도 latch(4.8초) 동안 detect는 ACTIVE라 **침묵을 쿨다운마다 반복 인식**하고, 말하는 중에도 lookback 1.5초 때문에 구간이 크게 겹친다.
- **처방**: `Machine.lastProcessedEndTs`(마지막 처리 구간 끝) + `ShouldReenterFromRing(newest)` — 링이 그보다 `min_segment_seconds` 이상 전진했을 때만 재진입한다. 기준을 `min_segment`로 잡은 이유: 그보다 적게 전진했으면 어차피 새로 인식할 분량이 없다.
- **효과**: 같은 녹음에서 **17건 → 2건**(실제 발화 2건만 남음).
- **Python 원본엔 이 가드가 없다.** 재진입 경로를 살리자 드러난 rough edge라 Go에서 개선했다 — 포팅 충실성보다 동작 정확성을 택한 사례로 명시해 둔다.
- **016 테스트 교체**: `TestPipelineAsrReentersWhileCategoryActive`가 FileSource를 쓰는데, 즉시 전량 전달 후 링이 멈추므로 가드가 **올바르게** 재진입을 막아 실패했다. 그 테스트가 검증하려는 건 "라이브에서 오디오가 계속 들어올 때 재진입한다"이므로 `pacedSource`(시간에 걸쳐 흘리는 소스)로 교체했다 — 전제가 틀렸던 것이지 가드가 틀린 게 아니다.
- 근거: 실기 녹음 실측, [history/017_speech_onset_calibration.md](history/017_speech_onset_calibration.md), [GD-051](decisions.md)·[GD-072](decisions.md).

## GD-076 — Scream 헤드(YAMNet 임베딩 전이학습) 통합
- **Accepted.** 남자 비명/고함 인지를 강조하려 외부 팀이 **YAMNet 1024-d 임베딩(`output_1`) 위에 얕은 MLP**(Gemm/BatchNorm/Relu, opset17)를 전이학습한 `scream_head_v1`(`tl_model/deploy/`)을 통합한다. 018 슬라이스는 **스코어 생성까지** — detect config 연결·FSM·임계 튜닝은 019, 연속오디오 FA/hour(배포 관문)는 020.

- **(A) ★통합 전략: YAMNet 분류기를 건드리지 않는 2차 합성 클래스★**(사용자 결정): YAMNet 521-class 출력(`output_0`)은 **불변**. `output_1`(1024 임베딩)만 헤드에 통과시켜 `sigmoid(logit)`을 `class_scores["__scream_head__"]`로 **가산** 주입한다. 이는 이미 있는 `__loud_unknown__`(level_residual 합성 라벨)과 **동일 메커니즘**이다. 결과: YAMNet 재export 없음 → `model_fixed_b1_15360.onnx`(sha256 134b1567…462c) 불변 → **sed_onnx 골든 불변**. 대안(INTEGRATION.md §3의 "YAMNet Screaming 신호 교체")은 detect parity에 영향을 줘 배제.

- **(B) 임베딩 식별**: 출력 텐서에 이름이 없어(`outTensor`는 data+shape만) **크기로 식별**한다 — YAMNet 출력 521/1024/6144이 서로 달라 1024가 임베딩을 유일하게 지목(출력 순서 변화에 견고). `findEmbedding`.

- **(C) opt-in = 바이트 동일**: `cfg.ScreamHeadPath == ""`이면 헤드 세션을 열지 않고 주입도 없다 → **오늘과 완전히 동일**. 기존 골든이 그 증명. `--scream-head <path>`(acu-sed / acu-sed-smoke, backend=onnx)로만 활성.

- **(D) ★2단 parity 방어★**:
  1. **헤드 회귀**(`scream_head_golden_test.go`): `run_parity.py`의 Go 포팅. 골든 임베딩 10쌍 → logit이 expected와 `logit_abs<1e-4`. 실측 max|Δ|=6.6e-7. 헤드 모델이 바뀌면 잡는다.
  2. **런타임 임베딩 분포**(sha256 가드): 헤드는 **특정 YAMNet 임베딩으로 학습**됐다. parity 벡터는 "헤드가 스스로를 재현하는가"만 잠그고 "런타임 YAMNet이 학습과 같은 임베딩을 내는가"는 못 잠근다. → 헤드 활성 시 로드된 YAMNet(`ModelPath`)의 sha256이 학습 골든과 다르면 `New()`가 **에러**(경고 아님 — "조용히 정확도가 샌다"가 두려운 실패 모드라 가장 강한 가드). 실측: 다른 YAMNet 투입 시 실제로 에러.

- **(E) ★자산 정책★**(사용자 확정): `scream_head_v1.onnx` 본체는 **`*.onnx` gitignore 정책 일관성 유지로 미추적**(`.gitignore`에 `tl_model/**/*.onnx`), 경로는 `--scream-head` 플래그로 주입(GD-021 방식). **텍스트 계약**(`meta.json`·`INTEGRATION.md`·`README.md`·`parity_vectors.json`·`run_parity.py`)은 리포에 **커밋**해 계약을 보존. parity 골든 fixture는 `go_port/testdata/scream_head/`에 사본으로 커밋(테스트 self-contained).

- **정규화 주의**: 헤드는 **raw 임베딩 그대로** 받는다 — 정규화(train-only mean/std)가 헤드 첫 Linear에 folding 돼 있어 **런타임 전처리 금지**(meta.json.norm).

- **실증(-tags onnx)**: scream_1 `__scream_head__` 0.98~0.997(top 스코어), Explosion_1 0.06(대부분 top-8 미진입) — 독립 Python end-to-end와 일치. Explosion_1이 순간 0.807까지 오른 프레임 있음(발성 고혼동, 019 하네스에서 neg 오탐 주시 대상).

- **알려진 한계**: 임계값 0.915는 **클립 5%FA 프록시**지 FA/hour 아님(020 관문). 헤드는 통합 활성화용이지 최종 production 아님(발성 고혼동 네거 미포함, INTEGRATION.md §5). 라벨 귀 검증 미완(review_status=pending).
- 근거: [tl_model/deploy/INTEGRATION.md](../tl_model/deploy/INTEGRATION.md), [history/018_scream_head.md](history/018_scream_head.md), [GD-011](decisions.md)·[GD-021](decisions.md)·[GD-070](decisions.md)(합성 라벨 선례 __loud_unknown__).

## GD-077 — Scream 헤드 detect 연결 (__scream_head__ → human_scream_shout)
- **Accepted.** [GD-076](decisions.md)(018 배선)의 후속. 헤드가 생성하는 `__scream_head__` 스코어를 detect FSM에 연결한다. 019 = detect 연결 + 하네스 실측. 배포 관문(연속오디오 FA/hour)은 020.

- **(A) ★추가 클래스(augment) — 신호 교체 아님★**: `human_scream_shout` 카테고리에 `__scream_head__`를 **새 클래스로 추가**한다(기존 Screaming/Shout/… 유지). 카테고리 내부 MAX(state rank)라 헤드와 YAMNet 중 더 높은 상태가 카테고리를 구동한다. INTEGRATION.md §3은 "YAMNet Screaming 신호를 헤드 prob로 **교체**"를 제안했으나, 사용자가 "YAMNet 분류기를 건드리지 않는 2차 합성 클래스"(GD-076)를 택했으므로 augment로 간다.
  - **함의(실측으로 확인)**: augment-MAX는 헤드가 YAMNet의 오탐을 **억제하지 못한다**(MAX가 더 높은 상태를 취하므로). 대신 **YAMNet이 놓친 비명을 헤드가 추가 검출**할 수 있다. 시드셋에서 드러난 실제 이득이 정확히 이것이다(scream_2).

- **(B) 임계값**: 헤드 스케일(base T=0.915, INTEGRATION.md §3): onset 0.824(0.90T)·active 0.915(T)·decay 0.732(0.80T)·idle 0.503(0.55T)·ema 0.55·latch 20. YAMNet 클래스(0.3~0.4대)와 스케일이 다르다(헤드는 sigmoid 확률). subpattern bonus **없음**(헤드는 강한 단독 신호라 혼선 방지). **§3 경고대로 시작점이지 확정 아님** — 연속오디오 FA/hour(020) 전엔 미확정.

- **(C) ★실측 델타(head off→on, 12클립 중 2건만 변화)★**:
  | 클립 | 변화 | 기전 |
  |---|---|---|
  | **scream_2** | ATTENTION→WARNING (agg 1.151→3.078) | **YAMNet Screaming이 놓친 비명을 헤드가 0.989로 잡아** human_scream_shout 점화 → **014 민감도 손실 회복**(핵심 성과) |
  | scream_4 | final EMERGENCY→WARNING (max EMERGENCY **유지**, 4.158→3.806) | 강한 헤드 신호 → maxKnown↑ → loud_unknown residual_max 억제(GD-070). 검출 자체는 보존, 잔차 이중계상만 감소(더 정확) |

  나머지 10클립 비트 동일. **non-scream 6클립 전부 불변**(head max ≤0.321 < onset 0.824) — 헤드가 비명/비-비명을 깨끗이 분리(scream 0.98~1.0 / non-scream ≤0.32).

- **(D) 기준선 2개**: 헤드는 opt-in이라 모드별 기준선을 둔다. `seed_clips.yaml`(head-off)은 `__scream_head__` 클래스가 스코어 없으면 IDLE이라 **불변**(12/12). `seed_clips_scream_head.yaml`(head-on, 신규)이 델타를 고정(12/12). 둘 다 PASS.

- **(E) ★미측정: FA 감소★**: 헤드의 헤드라인 가치(정밀도, 클립 5%FA 학습 타깃)는 **시드셋에서 측정 불가** — 시드셋엔 YAMNet이 비명으로 오탐하는 클립이 없다(non-scream 6클립 모두 human_scream_shout 미점화). augment-MAX라 애초에 YAMNet 오탐 억제도 불가. FA 감소 검증은 **020 연속오디오/네거 데이터** 관문. Explosion_1이 순간 head 0.807까지 오른 프레임(§018 관찰)도 거기서 주시.
- 근거: 실측(12클립 × ORT 1.22.2), [history/019_scream_head_detect.md](history/019_scream_head_detect.md), [tl_model/deploy/INTEGRATION.md](../tl_model/deploy/INTEGRATION.md) §3, [GD-070](decisions.md)(residual_max·category MAX)·[GD-076](decisions.md).

## GD-078 — 헤드 효과 측정 하네스 `compare` + 멀티라벨 계약
- **Accepted.** [GD-076](decisions.md)(018 배선)·[GD-077](decisions.md)(019 detect 연결)의 후속. 019는 severity 델타(대리지표)로 헤드 효과를 봤는데, 021은 **프레임 레벨 미탐/오탐을 직접** 재는 `acu-sed-eval compare`를 만들었다. 목적은 **특정 모델 배포가 아니라 "전이학습 헤드 추가"라는 접근법 검증**.

- **(A) 설계**: detect FSM을 거치지 않고 프레임 레벨 비교(해석 깔끔). `FrameObs`(YamnetScream=카테고리 YAMNet 라벨 MAX[합성 제외] + HeadScores + **클립 GT** Truth). `internal/eval/compare.go`는 순수 로직(tag 밖, 단위 테스트). `FrameRecorder`는 `sed.Model` 데코레이터(distribution `RecordingModel` 패턴)로 파이프라인·detect 무수정. `compare`는 **오프라인 소비자**.

- **(B) 결합 방식 4종**: `augment`=max(019 현행) · `replace`=h · `gate`=min · `weighted`=α·y+(1-α)·h. 각 방식에 임계 스윕 → (recall_proxy, fa_proxy) 곡선.

- **(C) 클립 GT proxy(정직한 한계)**: Truth는 프레임 GT가 아니라 **클립 라벨**(must_include→positive / must_not_trigger→negative → 기존 매니페스트 재사용, 신규 라벨링 0). 지표에 `_proxy`를 붙여 **FA/hour 아님**(020 관문)을 코드 레벨에서 못박음. 네거티브 부재가 병목이라 `--collect-negatives <dir>`로 자동 수집.

- **(D) 멀티라벨 계약 도입**: `multilabel_head_v1`(6클래스 scream/pain/crying/gasp/cough_sneeze/laughter, logits[1,6])을 `tl_model/deploy/`로 도입. onnx `HeadClasses` 지정 시 `__head_<class>__` 주입(scream은 `__scream_head__`로도 → 019 호환). **binary 경로 불변**(019 12/12 확인), **eval 전용**(app/cmd 런타임 미배선). 이전 binary 계약은 `tl_model/deploy/backup/scream_binary_v1/`로 복원(018/019 히스토리가 참조).

- **(E) ★실측 결과(방향성)★**: 멀티라벨 헤드 + seed 4 positive + 네거 3(Explosion/glass/**sample_4 싸움**):
  - **미탐**: positive headOnly 32 / yamOnly 0 → 헤드가 YAMNet 놓친 32프레임 회복, 손실 0. recall **20%→93%**(YAMNet 단독 → augment; 44는 positive 프레임 수이지 recall이 아님). **확실히 감소**.
  - **오탐**: 헤드가 sample_4(싸움)에 0.952로 오탐(YAMNet 0.011). augment/replace는 이걸 그대로 통과(fa 27%). **그러나** YAMNet이 그 케이스에 near-zero라 **weighted(α0.5, thr0.4)로 결합하면 recall 84% @ fa 1%** — YAMNet이 헤드 오탐을 veto. **019 augment(max)가 구조적으로 못 하던 오탐 완화가 결합 방식으로 가능**.
  - 최선 방식: 미탐 최소=augment, 균형=weighted, gate=과교정.

- **(F) 한계**: 데이터 얇음(pos 44/neg 67 프레임, 네거 대부분 sample_4 단일). `scream_2`는 매니페스트가 human_scream_shout positive로 라벨 안 해 집계 제외. FA/hour 아님.
- 근거: 실측(멀티라벨 v2 × ORT 1.22.2), [history/021_head_effect_harness.md](history/021_head_effect_harness.md), [GD-076](decisions.md)·[GD-077](decisions.md).

## GD-079 — `compare` 관측성 (타임라인 + YAMNet top-K)
- **Accepted.** [GD-078](decisions.md)(021 compare)의 후속. compare가 집계 숫자(혼동표·recall/fa)만 내 "왜 그런 결과인지"를 못 봐서, **출력 가시성**을 올렸다. **산식·판정 로직 불변** — `FrameFlag`가 021 지표와 **동일 판정**을 재사용하고, 기존 compare 단위 테스트가 그대로 green. 새 플래그는 **기본 off**(미지정 시 021과 출력 동일).

- **(A) 추가**: `FrameObs.YamnetTop`(--show-top>0일 때만, omitempty로 기존 JSON 불변) · `FormatTimeline`(클립별 프레임 궤적 + flag) · `LongestFlaggedRun`(연속 오탐 길이). flag 규칙: negative≥thr→FA · positive<thr→MISS · positive headOnly→RECOVER(021 headOnly와 동일 의미).

- **(B) ★관측이 해석을 교정★**: sample_4(싸우는 목소리) 타임라인에서 **헤드 오탐 18프레임이 전부 YAMNet top=Silence 1.000**(+ Sigh/Groan 1)이었고, **실제 발화 구간(Speech 0.98~1.0)에서는 헤드가 옳게 낮다(<0.04)**. 즉 021/RUNTIME_FINDINGS가 "격앙 말소리 혼동"으로 본 것은 **클립-max 아티팩트**(max값이 하필 침묵 프레임에서 남)였고, **실제 오탐원은 침묵·저에너지·한숨/신음**이다.
  - 부수 확정: YAMNet이 FA 구간 전체에서 scream 0.000 → **weighted-veto 전제 확정**. 헤드 오탐 **최장 3.4s 연속** → FSM latch로는 못 지운다.
  - **v3 가이드 갱신**: 하드 네거 최우선은 싸움이 아니라 **침묵·한숨·신음**. detect `min_rms_db_for_onset` 레벨 게이트로 침묵 오탐을 거를 수도 있다(기존 메커니즘).

- **(C) 한계**: sample_4 단일 네거 관측(여러 네거로 재확인 필요). flag는 클립 GT 기준.
- 근거: 실측(멀티라벨 v2 × ORT 1.22.2, `--timeline --show-top`), [history/022_compare_observability.md](history/022_compare_observability.md), [GD-078](decisions.md).

## GD-080 — `compare` 레벨 게이트 관측
- **Accepted.** [GD-079](decisions.md)(022 타임라인)의 후속. 022가 "헤드 오탐의 원인=침묵 프레임"을 밝혔고, detect에 **이미 있는 레벨 게이트**(`min_rms_db_for_onset` -55dB)가 이를 막는지 `compare`에서 실측했다. **detect 값·산식 불변**, 프레임 근사·측정 전용.

- **(A) 설계**: `FrameObs.RmsDbfs`(frame_recorder가 **audio.ComputeLevels**로 채움 — SED 루프와 동일 계산). `LevelGate.Passes(rms)=rms≥min`. `EvaluateGated`로 게이트 적용 지표. `Evaluate`는 게이트 미적용 래퍼로 유지(기존 테스트 green). ⚠️ **프레임 근사임을 주석에 명시**: detect는 ONSET 진입만 막고 ACTIVE는 유지하는데 compare는 프레임 단위라 "게이트 아래=발화 안 함"으로 근사. 정확한 확인은 evaluate(013).

- **(B) ★실측★**: augment **fa 26.9%→4.5%**(-55dB). 게이트 dB 스윕에서 fa가 -70dB에 이미 4.5%로 떨어져 -40dB까지 평탄 → 제거된 22.4pt는 **전부 -70dB 이하 깊은 침묵**. recall 93.2%→88.6%(비명 클립의 조용한 부분만 걸림, 피크는 통과). 타임라인 확인: sample_4 침묵 FA(rms -72~-84dB) 전부 ⊘GATED, **유일 잔존 FA는 ts10.56 큰 소리(-13.6dB) 한숨/신음**(YAMNet Sigh 0.508).

- **(C) ★우선순위 재조정★**:
  - 021 "오탐엔 weighted 결합" → **augment+게이트(recall 88.6/fa 4.5)가 weighted(72.7/0)보다 recall 훨씬 높다**. 침묵 오탐은 결합 방식이 아니라 **이미 있는 레벨 게이트로 해결** — augment 유지가 단순·고recall.
  - 022 "v3 하드 네거 최우선=침묵" → **침묵은 런타임 게이트가 해결하므로 v3 우선순위 내려감**. v3는 **큰 소리 한숨/신음**(게이트로 못 막는 잔존)에 집중(RUNTIME_FINDINGS 갱신).

- **(D) 한계**: 프레임 근사(정확 확인은 evaluate/013 — detect FSM 전체). sample_4 단일 네거. 잔존 한숨/신음은 별도. → **024/GD-081이 이벤트 층위로 확인하며 (B)의 "유일 잔존 FA=ts10.56"를 정정한다.**
- 근거: 실측(멀티라벨 v2 × ORT 1.22.2, `--level-gate --gate-sweep`), [history/023_level_gate_effect.md](history/023_level_gate_effect.md), [GD-079](decisions.md), detect `LevelGateConfig`.

## GD-081 — 네거티브 매니페스트 + 레벨 게이트 이벤트 층위 검증
- **Accepted.** [GD-080](decisions.md)(023 프레임 근사)의 후속·부분 정정. 023이 `compare` 프레임 근사로 낸 게이트 결론을 **evaluate(detect FSM 전체)**로 검증했다. **detect 코어·event_detection.yaml·기존 기준선 전부 불변** — 네거 매니페스트 1건 추가 + 관측.

- **(A) 자산**: `testdata/eval/negative_clips.yaml` 신규 — 오탐 회귀 감시(`must_not_trigger: [human_scream_shout]`), seed_clips(검출 회귀)의 짝. 클립 gitignore → 로컬 없으면 SKIP(CI 무영향, 어떤 `_test.go`도 미참조). 헤드 off/on 둘 다 돌려 비교하는 사용법을 헤더에 명시.

- **(B) ★실측(sample_4=싸우는 목소리)★**: head **OFF PASS**(scream 미점화) / head **ON(멀티라벨 v2) FAIL** — `human_scream_shout` ONSET 이벤트 발생(ts≈20.6). 원인 규명(compare max-rows 0 전 49프레임): 침묵 FA 15프레임은 전부 게이트 차단(023 침묵 결론 ✅ 이벤트 층위 확정). 하지만 **게이트 통과 LOUD FA 3프레임**(ts10.56 head 0.704 / **ts19.68 head 0.952** / ts21.12 head 0.725) 중 **ts19.68이 onset 0.824를 단일 프레임으로 초과**(rms -18dB, `scoreWeight`≈1.0, YAMNet=Speech 0.777) → 격앙 말소리를 scream으로 오인해 실제 이벤트를 낸다.

- **(C) ★023 (B) 정정★**: 023의 "유일 잔존 FA=ts10.56 한숨/신음"은 **틀렸다** — `--timeline-max-rows 40`(기본)이 프레임 40(ts19.2)에서 잘려 **바로 다음 ts19.68(head 0.952) 스파이크를 못 본 관측 절단**이었다. 진짜 오탐 트리거는 한숨이 아니라 **큰 소리 격앙/고성 말소리**다.

- **(D) ★v3 우선순위 재-재조정★**: 022→023의 "침묵 하향 / 큰소리 한숨·신음 집중"에 더해, 024는 **"loud/격앙 말소리(YAMNet Speech 고득점·비명 아님)를 하드 네거 최우선"**으로 올린다 — 이게 게이트를 통과해 실제 오탐 이벤트를 내는 유일한 부류다. 침묵은 하드네거 불필요(게이트가 해결). RUNTIME_FINDINGS 갱신.

- **(E) 근사 보정치**: compare 프레임 근사는 **전 프레임을 볼 때(`--timeline-max-rows 0`)** 이벤트 예측기로 유효하다 — "게이트 통과 프레임 중 head ≥ 해당 클래스 `onset_threshold`가 하나라도 있으면 → 이벤트"(peak-hold가 단일 스파이크를 잡음). **fa_proxy%(head≥0.5 기준)는 그대로 믿지 말 것** — 이벤트 예측은 onset_threshold(0.824)로 재판정. 023의 낙관은 근사 결함이 아니라 타임라인 절단.

- **(F) 한계**: 네거 1클립. 멀티라벨 v2 특정(loud-speech 네거 미학습). onset 0.824는 binary v1 기준(019)이라 멀티라벨엔 재튜닝 필요할 수 있음(이 슬라이스는 튜닝 안 함).
- 근거: 실측(evaluate head off/on × 멀티라벨 v2 × ORT 1.22.2 + compare max-rows 0), seed_clips 12/12·seed_clips_scream_head 12/12 회귀 green, [history/024_gate_event_verification.md](history/024_gate_event_verification.md), [GD-080](decisions.md).

## GD-082 — AND 게이트 결합 방식(측정 전용) + 네거 확충 + 021 weighted 권고 정정
- **Accepted.** [GD-081](decisions.md)(024 loud-speech 오탐)의 해결안 측정. 024가 밝힌 "게이트 통과 loud-speech 오탐"을 어떤 결합이 막는지 `compare`에서 positive/negative 양쪽으로 재측정했다. **detect 코어·event_detection.yaml·기준선 전부 불변** — 측정·권고까지(detect 미연결).

- **(A) 설계**: `Fires(o, mode, p CombineParams) bool`로 발화 판정 일원화. `and_gate` = **단일점수 아님**: `head≥HeadThr AND yamnet_scream≥YamnetThr`. 기존 4종은 `Combined≥HeadThr`로 위임 → **비트 동일**(단위·기존 compare 테스트 green이 증명). `ClipFires`(연속 hold)·`ClipCounts`(클립 단위)·`SafetyMargins`. 플래그 `--yamnet-thr`(0.15)·`--and-head-thr`(0.824)·`--yamnet-sweep`. 네거 `neg_fight_1/2/3`(유튜브 말싸움 30초, 게이트 차단 0) 추가.

- **(B) ★실측(멀티라벨 v2, POS 5 scream + NEG 3 neg_fight)★** — 클립 단위 검출/오탐(hold=1):
  - augment/replace 5/5 · **3/3**(loud-speech 전부 오탐) · weighted α0.5 **3/5** · 0/3 · gate(min) **1/5** · 0/3 · **and_gate 5/5 · 0/3**.
  - **and_gate만 검출 완전+오탐 0.** YAMNet 임계 스윕 평탄 구간 **[0.06, 0.30]**(폭 0.24, 강건). 안전 마진: 최저 POS 0.315(scream_2) / 최고 NEG 0.048 = **6.6배**. sample_4는 삭제로 SKIP됐으나 024 덤프상 유일 head≥onset 프레임(ts19.68)의 yamnet_scream 0.004 << 0.15라 필터됨(0/4 성립 추론).

- **(C) ★021 weighted 권고 정정★**: 021의 "오탐엔 weighted"는 **틀렸다** — positive 포함 재측정 시 weighted 3/5·gate 1/5로 **진짜 비명을 죽인다**. 두 모델 **스케일 불일치**(YAMNet 0.38~0.84 vs 헤드 0.98+)라 평균/최솟값이 YAMNet 저값에 끌린다. **오탐·검출 동시 보존은 AND 게이트(조건 결합, 스케일 무관)가 유일.**

- **(D) ★AND의 약점(반드시 인지)★**: recall이 **YAMNet 비명 민감도에 종속**. YAMNet이 비명을 놓치거나 "Dog"로 오인하는 프레임(019 scream_2·022 sample_3 실측 존재)에선 and_gate가 진짜 비명을 놓친다 — augment가 잡던 "YAMNet 완전 침묵 비명"은 못 잡는 트레이드오프.

- **(E) v3 우선순위**: 024의 "loud/격앙 말소리 하드네거 최우선"은 유지하되, **and_gate로 런타임에서도 완화 가능**하므로 v3와 병행 옵션(TL 팀이 우선순위 오판 않게 RUNTIME_FINDINGS 명시).

- **(F) 한계·다음**: 표본 비대칭(POS 5 짧은 크롭·효과음 vs NEG 3 30초·유튜브 → recall 낙관·FSM hold 미검증). detect 미연결(026 이후). **positive 확충 선결**(YAMNet 침묵 비명 빈도 정량화 → and_gate 미탐 리스크).
- 근거: 실측(compare `--yamnet-sweep` × 멀티라벨 v2 × ORT 1.22.2), 배경 표(5/5·0/3) 재현, [history/025_and_gate_combine.md](history/025_and_gate_combine.md), [GD-081](decisions.md).

## GD-083 — 브라우저 실시간 모니터 (`internal/web` + `acu-sed --web`)
- **Accepted.** 신규 설계(Python 원본 없음). Ambarella CCTV 보드 데모에서 외부 브라우저로 감지 결과를 보여 주기 위한 것. 화면 시안은 사용자 승인(2026-10-21).

- **(A) 위치·빌드**: 새 패키지 `internal/web`(순수 Go). WebSocket은 `github.com/coder/websocket` v1.8.12 — CGO-free라 **기본 빌드에도 들어간다**(ONNX가 준비 안 된 보드에서도 dummy로 화면 시연 가능). 화면 HTML은 `go:embed`로 바이너리에 내장 → 보드엔 바이너리 하나만 올리면 된다.
- **(B) 메시지 계약**: 엔진이 이미 내보내는 `class_event`·`severity_change`·`severity_status`·`yamnet_scores`·`asr_result`는 **JSON을 바꾸지 않고** 그대로 보낸다(웹 쪽 스키마 분기 금지). 모니터 전용 보조 메시지 4종을 같은 공통 필드(type/schema_version/stream_ts)로 추가: `hello`(device·meta·wall_ms — stream_ts→벽시계 환산), `audio_level`(rms/peak dBFS, SED 창마다), `asr_status`(GD-067 OnStatus), `segment`(파일명 + `--web-audio`일 때만 `audio_url`). 원본 `sed_score`(521개 점수)는 보내지 않는다.
- **(C) 실시간 보호**: `Hub.Publish`는 절대 블록하지 않는다. JSON 직렬화 1회 후 브라우저마다 bounded 큐(256)에 **DROP_OLD**로 넣는다(빼고-넣기는 허브 락 안). 쓰기 5초 초과 브라우저는 끊는다. 느린/끊긴 브라우저가 엔진을 늦출 수 없다(DEC-002 원칙의 웹 판).
- **(D) 스냅샷**: 새 브라우저는 접속 즉시 JSON 배열 하나로 hello + 최근 audio_level 130개(≈62초 = 그래프 폭) + 최근 이벤트 200개 + 최신 severity_status·yamnet_scores·asr_status를 받는다. 스냅샷과 구독 등록을 같은 락에서 해 누락·중복이 없다. NORMAL로 내려가면 낡은 severity_status를 지운다(NORMAL에선 status가 발행되지 않음).
- **(E) 데이터 출처(엔진 불변)**: 이벤트는 기존 `OnEvent`(직렬화 호출), ASR 상태는 기존 `OnAsrStatus`, 세그먼트는 Notifier를 감싼 `web.SegmentNotifier`(기존 collector/ZeroMQ에 먼저 알림), 음량은 **새 관측 훅** `sed.Params.OnScore` → `app.Options.OnSedScore`(nil이면 바이트 동일, 켜도 detect 결과 동일 — 테스트로 고정).
- **(F) 프라이버시**: 발화 WAV 제공(`/segments/<file>`)은 `--web-audio`로 명시할 때만. 세그먼트 파일명 형식(`<prefix>_<9자리>_<9자리>[_n].wav`)만 허용해 디렉터리 밖 접근 차단. 기본은 이벤트·키워드만 나간다([Plan/05](../../Docs/Plan/05_privacy_policy.md) 경계).
- **(G) 화면 연결 규칙**: 기기(이 서버)가 준 페이지는 `SIREN_SERVED=true`로 바뀌어 같은 주소의 `/ws`에만 붙고, 끊기면 **재연결만** 한다 — 데모 중 엔진 재시작 시 시뮬레이션(가짜 데이터)이 섞이지 않게. 파일로 연 페이지·미리보기는 시뮬레이션, `?demo=1` 강제 시뮬레이션, `?ws=` 수동 지정.
- **(H) 표시 정책(화면 쪽)**: 막대는 0.01 이상만(조용할 때 YAMNet이 0.00 값을 알파벳 순으로 채움), 이벤트 기록은 위험 카테고리 ONSET/ACTIVE + 대화 시작만(YAMNet 곁가지 예: 비명 중 "개 짖음" 제외), 기록은 도착 순이 아니라 stream_ts 순(ASR 결과는 1~2초 늦게 도착).
- **(I) 수명주기**: `--web` 포트 충돌은 setup 오류(exit 2). 종료 시 브라우저에 1001(going away) 후 graceful(닫기 응답은 500ms만 기다림). exit code 계약(GD-044) 불변.
- **(J) 한계(의도적 범위 밖)**: 인증·TLS 없음(LAN 데모 전제 — 인터넷 노출 시 토큰/`wss` 필요). system_event는 Supervisor가 버스 유일 소비자(GD-041)라 화면에 아직 안 흐른다. 웹 폰트는 Google Fonts(오프라인이면 시스템 한글 폰트로 대체).
- 근거: [history/026_web_monitor.md](history/026_web_monitor.md).

## GD-084 — 사이렌 음높이 패턴 검출기 (`internal/siren`, `--siren-dsp`)
- **Accepted.** 신규 설계. 전이학습이 아니라 **신호 처리 규칙** 검출기다(학습 데이터 불필요).
- **(A) 문제**: 실녹음 2건(경보·사이렌 모음, 2026-10-21)에서 YAMNet이 경보 프레임의 52%를 Music·Choir·Theremin으로, 경보·사이렌으로는 30%만 봤다. 원인: 0.96초 창 하나에 들어온 "느린 wail의 꼭대기(음 유지)·hi-lo 교대·단음 삑삑"은 악기 한 음과 구분할 단서가 없다. 사이렌의 정체는 **1~4초 음높이 패턴**이다.
- **(B) 설계**: 32ms 프레임(FFT512, 300~3000Hz) 주 음높이 + 배음 순도(기본음 정수배 ±2빈 에너지 비). 옥타브 튐 보정 + 5점 중앙값 평활 후 최근 4초 궤적에서 sweep(같은 방향 미끄러짐 폭 4~7반음, 점프 비율 낮음)·periodic(궤적 자기상관 0.16~2초 지연 봉우리 + 폭 2.5반음↑)·sustained(점프 없이 이어진 음 2~3초)·pulsed(같은 음 켜짐/꺼짐 주기) → max. 지속음·단속음은 악기와 겹칠 수 있어 상한 0.6.
- **(C) 연결**: `siren.WrapModel`이 SED 모델을 감싸 0.48초 hop만 이어 붙여(연속 스트림과 동일 점수, 테스트 고정) `__siren_dsp__` 주입. Close는 inner 위임(GD-074 유지). 운영 YAML siren 카테고리에 클래스 추가(onset 0.28·active 0.45·**onset_hold 2**로 단발 오탐 차단). 플래그 없으면 점수가 없어 IDLE — seed 12/12 불변.
- **(D) 측정**(`acu-sed-eval siren`): 합성 사이렌 5종 전부 발화 · 실녹음 경보 인식(프레임) 합집합 52%/51% · 비명·유리·폭발·대화·말싸움 21클립 중 비명 2·말싸움 1에서 소수 프레임. 비용 hop당 0.107ms(M1).
- **(E) 한계**: 민방위형 지속음·350Hz 저음 경보는 아직 못 잡음. **실제 음악 오탐 미측정**(가장 중요한 빈칸). 도로변 등 다른 환경 미검증.
- 근거: [history/027](history/027_siren_crash_detectors.md).

## GD-085 — 복합 사건 검출 (`internal/composite`, `composite_events:`, `--composite`)
- **Accepted.** 신규 설계. 사용자 관찰: "주 사건이 터지면 파생되는 부가 소리 묶음을 무시하면 중요 사건으로 못 넘어간다."
- **(A) 문제**: 차량 사고음(실녹음)이 0.96초 조각마다 Glass·Coin·Scissors·Cutlery·Bicycle·Rattle 등 **가중치 낮은 생활음 카테고리로 분산**되어, 유리 소리가 이어지지 않으면 경고→정상으로 떨어진다(긴급 1%). 기존 `subpattern_bonus`는 ①기준 클래스가 켜져 있어야 하고 ②같은 프레임 동반만 보며 ③보너스가 기준 점수 +≤0.10이라 해결 못 한다.
- **(B) 설계**: 사건마다 성분(라벨 묶음)을 선언. 최근 `window_seconds` 안에 서로 다른 성분이 `min_components`종↑이고 `required_any` 중 하나 포함 → 점수 0.6+0.1×(추가 성분), 아니면 부분 증거 <0.4. 모델 래퍼가 **521개 점수 전체**로 판정해 합성 클래스 주입, 같은 이름의 전용 카테고리가 받는다. detect 코어 불변. 로더는 소비자 패키지(GD-071 관례).
- **(C) vehicle_crash 값**: 성분 = vehicle·glass·impact·debris, **required_any = vehicle**(사고 16% vs 주방·문 0~1% — 유리·파편은 주방에도 많다), min_score 0.15, N=2, 3.84초. 카테고리 가중치 3.0(단독으로 긴급), onset_hold 2. 라벨 철자는 YAMNet 클래스 맵으로 검증.
- **(D) 실측**(엔진, 사고음 206초 + 2차 45초 + 유리창·문·주방 녹음): 사고 구간 긴급 1%→**10%**/0%→**11%**(7회·2회 발화), 문·주방 **0%**, 유리창 1%. 기존 클립 22개 중 폭발 1개가 "차량 사고"로 오분류(위험 등급은 원래 높음). 플래그 없으면 seed 12/12·speech 6/6 불변.
- **(E) 한계**: 표본 2건·스피커 재생(음량 작아 충격 성분 거의 없음). **도로변처럼 차 소리가 늘 있는 곳에선 구분자가 약해진다** → 음량 급변(충격 에너지) 조건이 다음 후보. 학습형(분포 기반 로지스틱/K프레임 헤드)은 데이터가 쌓이면 비교 대상.
- 근거: [history/027](history/027_siren_crash_detectors.md).

## GD-086 — 캡처 백엔드 명시 · `--device` 실제 적용 · 소프트웨어 게인
- **Accepted.** [history/028](history/028_ambarella_board_bringup.md).
- **(A) 문제**: Ambarella 보드의 `/etc/asound.conf`는 ALSA 기본 캡처를 softvol `dmic_gain`(+33dB)으로 두는데, PulseAudio가 상주해 miniaudio 자동 백엔드가 Pulse를 골라 하드웨어를 직접 잡으며 softvol을 건너뛰었다 → −71dBFS. 예전 Python은 `--audio-backend alsa-pcm --device dmic_gain`이었다.
- **(B) 결정**: `CaptureConfig.Backend`로 백엔드를 강제(빈 값 = 기존 자동, 동작 불변). `--device`는 그동안 **장치 선택에 쓰이지 않던 결함**(오류 메시지에만 등장)이라, 캡처 장치 목록에서 이름 정확 일치 → 대소문자 무시 부분 일치로 `DeviceID`를 지정하고, 못 찾으면 사용 가능한 이름 목록과 함께 실패한다(조용히 기본 장치로 가지 않음). `Gain`은 적응 후 16k mono에 곱하고 [−1,1]로 자르며 디바이스 버퍼는 건드리지 않는다(테스트 고정). 레벨 조정의 1차 수단은 ALSA softvol(클리핑이 그 단계에서 생기므로), `--mic-gain`은 보조.
- **(C) 영향**: 맥은 플래그를 안 주면 그대로. 보드는 `--capture-backend alsa`로 −36dBFS(게인 237 기준).

## GD-087 — Ambarella CV72 배포 기준선
- **Accepted.** [history/028](history/028_ambarella_board_bringup.md). GD-032(RockChip 우선)와 별개의 **추가 타깃**(데모). NPU(CVflow)는 다음 문제로 미룸(사용자 결정).
- **(A) 설치**: `/mnt/data/siren`(eMMC, 여유 1.7GB) — 루트는 여유 22MB라 쓰지 않는다. 바이너리·모델·설정·`run.sh` 약 36MB.
- **(B) ORT**: 보드 Python venv(`/mnt/data/venvs/acu_sed`)의 `libonnxruntime.so.1.25.1` 재사용. onnxruntime_go v1.22.0이 요청하는 C API 22를 1.25가 하위호환으로 제공(실동작 확인). 보드에 인터넷이 없어 새 ORT가 필요하면 맥에서 받아 scp.
- **(C) 오디오** — **Superseded by [GD-091](#gd-091--ambarella-오디오-기준선-갱신--데모-실행)(캡처 48kHz·DMIC 210 고정, 2026-10-23).** 당시 값: `--capture-backend alsa --capture-rate 16000 --capture-channels 2`(DMIC 2ch 고정, 16k 직접 → 리샘플 없음). **DMIC Gain 189(+18.6dB)**: 출고 237(+33.5dB)은 조용한 방 RMS −36dBFS·말소리 피크 −4dBFS로 엔진 음량 기준(−55/−60dB, GD-080)을 무력화하고 큰 소리를 자른다. 189에서 조용한 방 −51/피크 −40dBFS(맥과 같은 범위). 가까운 박수 피크 −0.6 → 근거리 데모는 180 권장. `run.sh`가 시작 때 설정(`DMIC=` 변경).
- **(D) 검증**: 크로스 컴파일 골든 테스트를 보드에서 실행 — detect 37·logmel 8·audio 80·asr 68 PASS. 전 기능 실시간 CPU ~11%(코어 하나 기준, 2코어 A76)·보드 전체 5~6%·RSS 66~74MB.
- **(E) 관측**: 모니터 머리글에 `sys_stats`(엔진 CPU % — getrusage·코어 하나 기준, RSS — 리눅스 현재값/맥 최대치, 기기 전체 CPU — 리눅스만) 2초 주기. unix 공통 코드, 그 외 스텁.
- **(F) 미결**: 부팅 자동 시작(systemd)·장시간 안정성·보드 마이크 감지 품질·보드별 음량 하한(−48dB 후보).

## GD-088 — 총성 순간음 검출기 (`internal/impulse`, `--gun-impulse`)
- **Accepted.** 신규 설계, 학습 없는 신호 처리(GD-084와 같은 계열). [history/029](history/029_gunshot_impulse.md).
- **(A) 근거**: 총성은 YAMNet이 폭발·폭죽·문으로 이름을 쪼개고, 멀리서는 잔향을 생활음으로 본다. 반면 물리 모양이 독특하다 — 실녹음 총성(크게) 72개 vs 폭죽·문 31개: 상승 중앙 1.0 vs 13ms, 스펙트럼 중심 1.7k vs 0.57kHz, 3kHz↑ 비율 0.22 vs 0.03.
- **(B) 설계**: 100Hz 1차 고역통과(맥 마이크 저역 웅웅거림 제거) → 5ms 에너지가 직전 150ms 중앙값보다 18dB↑ 뛰면 후보(100ms 재검출 금지) → 50ms 뒤 평가: 피크(절대 −45dBFS↑), **상승 = 10%→50% 도달 시간**(10%→피크는 잡음성 충격에서 최댓값이 늦게 나와 오판), 크레스트(피크 대 50ms RMS), 초반 20ms 스펙트럼 중심·3kHz↑ 비율. 점수 = sharp(≤1.5ms→1, 5ms→0) × bright(max(중심 0.8~1.6k, 고역 0.08~0.2)) × crest(10~14dB) × loud(점프 18~26dB). Score = 최근 0.96초 최고, Count = 최근 4초 0.5↑ 개수(보관 4.5초).
- **(C) 연결**: `impulse.WrapModel`(siren과 같은 hop 이어 붙이기, Close 위임). composite보다 **안쪽**에 감싸야 복합 사건이 성분으로 본다.
- **(D) 한계**: 먼 총성(잔향으로 상승 흐림)은 못 잡음 → YAMNet 총 라벨이 보완. 유리 깨짐·카메라 셔터에도 일부 반응 → 단독으로 위험을 올리지 않고 복합 사건 성분으로만 쓴다.

## GD-089 — 총성 복합 사건 + 복합 사건 우선순위
- **Accepted.** [history/029](history/029_gunshot_impulse.md). GD-085 확장.
- **(A) 엔진 확장**: `exclude_any`(창 안에 이 성분이면 사건 아님, 제외 성분은 개수에도 안 셈) · `component_min_score`(성분별 출현 기준 — 척도가 다른 합성 점수용) · `suppressed_by`(다른 사건이 최근 창에서 성립했으면 이 사건 점수를 0.39로 — 모델 래퍼 안에서 사건 간 우선순위). 이름·성분 참조 오류는 로드 시 실패.
- **(B) gunfire_event**: 성분 gun(Gunshot·Machine gun·Fusillade·Cap gun·Artillery fire, ≥0.3) · blast(Explosion·Burst/pop·Boom·Fireworks·Firecracker·Crack·Crackle·Bang) · impulse(`__gun_impulse__` ≥0.5) · glass(Glass·Shatter·Chink/clink ≥0.6, 제외용). required_any [gun, impulse], N=2, 3.84초, exclude_any [glass]. 카테고리 가중치 3.0·onset_hold 1, **blast_impact 그룹(max)**에 넣어 gunshot·explosion·pyrotechnics와 이중 계산 없음.
- **(C) vehicle_crash 보정**: gunfire 성분(총 라벨) `exclude_any` + `suppressed_by: [gunfire_event]`. exclude만으로는 사고(폭발+자전거)가 총 라벨보다 먼저 성립해 효과가 없었다(2→2) → 우선순위로 해결(2→0).
- **(D) 값의 근거(반복)**: 총 라벨 0.15 → 문 쾅·노크·폭죽에 약한 Gunshot으로 오판 2회 → 0.3. 유리 깨짐 클립(순간음 0.64+약한 Crack) 오판 → 강한 유리 제외. 최종: 총성 크게 59%·6회(긴급 51→60%), 먼 거리 24%, 헷갈리는 소리·사고·경보·주방·유리 0회, 폭발 클립 1개만 "총성" 이름(같은 그룹).
- **(E) 한계**: 차량 사고의 약한 차량 라벨 오탐은 기준 조정으로 못 푼다(진짜 사고도 약함) — 충격 크기 조건이 다음 수. 연발 Count 미사용.

## GD-090 — 조건부 정규화 (`internal/normalize`, `--normalize`)
- **Accepted.** 신규 설계. [history/030](history/030_board_audio_normalize.md).
- **(A) 문제**: 같은 소리도 작게 들어오면 모델이 덜 또렷하게 본다(로그 스펙트럼에서 특징이 바닥으로 눌림). 보드에서 스피커 총성은 피크 −10dBFS 근처는 돼야 잡혔다. 입력 게인(DMIC)을 올리면 잡음도 커져 255에서 바닥 −31dBFS·조용한 방 잡음을 "Vehicle"로 들어 차량 사고 오탐.
- **(B) 설계**: SED 모델 래퍼. 창 RMS가 최근 64창(≈30초) 하위 10% 분위 바닥보다 `GateDB` 6dB↑일 때만 모델 입력 사본을 목표 RMS −20dBFS로 키운다(최대 +20dB, 키운 뒤 피크 0.9 상한). 조용할 때는 그대로. **가장 안쪽**(normalize → siren → impulse → composite) — 사이렌·순간음 검출기와 sed 루프의 음량(위험 가중치·레벨 게이트)은 원본을 본다. 플래그 없으면 동작 불변.
- **(C) 측정**(같은 총성의 크기만 줄여, 끔→켬): −10dB 총 라벨 7→19%·긴급 25→47%, 먼 거리 녹음 긴급 24→32%, −20dB는 총 라벨 1→15%지만 등급 불변(위험 가중치가 원본 음량 기준 — 의도). 대가: 폭죽·문 총성 오판 0→2, 경보 녹음 차량 사고 0→1. 조용한 구간·기존 클립 21개는 나빠진 것 없음.
- **(D) 기본값**: 보드 `run.sh`·맥 `acu-run.sh web` 기본 켬(`NORM=0` 끔). 2026-10-23 보드에서 끔/켬 비교 — 사용자 판단으로 켠 쪽이 더 좋았다. 엔진 플래그 기본은 끔(`--normalize` opt-in) 유지.
- **(E) 같이 바꾼 것**: impulse 크기 점수 범위 설정화(`LoudLoDB`/`LoudHiDB`). 기준을 낮추면 먼 총성 0→4·유리창 오탐 2→13이라 기본값 유지.

## GD-091 — Ambarella 오디오 기준선 갱신 + 데모 실행
- **Accepted.** [history/030](history/030_board_audio_normalize.md). **GD-087 (C)를 대체**(나머지 GD-087 항목은 유효).
- **(A) 캡처 48kHz**: `--capture-rate 48000 --capture-channels 2`. 16k로 받으면 ALSA `plug`의 단순 변환이 고음을 접어 총성이 "헤어드라이어·믹서기"로 들렸다. 48k에서 엔진 `Adapter`(128탭)로 내리면 타악기·망치·접시로 바뀜(개선, 총 라벨은 아직 약함). 시험용 `RATE=`.
- **(B) DMIC Gain 210(+25.1dB) 고정**: 189에서 스피커 총성 피크 약 −27dBFS로 작아 200 → 210(조용할 때 약 −46dBFS). 255는 잡음 오인. 실행마다 `amixer cset`으로 쓰고 `cget`으로 확인(저장값·수동 조작에 흔들리지 않게), `DMIC=` 환경변수 제거. 컨트롤이 없으면 `arecord -D dmic_gain -d 1 -f S16_LE -r 16000 -c 2 /dev/null`로 생성(CPRO SW팀 안내). 보드 믹서 컨트롤은 이것 하나뿐.
- **(C) 고음 보정 안 함**: 보드 원음 대 맥 녹음 — 2~4kHz −12.2 vs −5.3dB, 4~8kHz −9.4 vs −5.2dB, 상승 19.5 vs 1.3ms, SNR 17.4 vs 27.2dB, L=R 동일. 음향 경로(거리·방향·하우징·스피커) 문제로 판단, 사용자 결정으로 **소프트웨어 EQ는 적용하지 않고** 스피커를 마이크 정면 가까이 두는 배치로 해결. 보정 버전은 만든다면 스위치(기본 끔)로 비교용.
- **(D) 데모 실행**: `./run.sh`(인자 없음) = 파일 확인 → 기존 엔진 graceful 종료(10초 초과 시 강제) → 믹서 고정 → `setsid nohup` 백그라운드 → 웹 응답 대기(30초) → 주소 출력. `stop`·`status`·`log`·`fg`. 기본 동작이 포그라운드에서 백그라운드로 바뀜(터미널을 닫아도 유지). 시작 확인은 띄운 PID로(이름은 막 띄운 순간 `setsid nohup …`이라 오판).

## GD-092 — go.mod 지시어 go 1.25.0 (워크스페이스 통일)
- **Accepted.** [history/031](history/031_go_directive_1_25.md). **GD-004를 대체**. 루트 결정 `../../Docs/decisions.md` SD-008과 같은 결정.
- `go_port/go.mod`의 `go` 지시어를 `1.23` → `1.25.0`. 같은 `go.work`의 `go-xvf3800`·`go-xvf3800/benchmark`도 함께 올렸고 `Motion_Sensor`는 이미 1.25.0.
- 이유: PyToGo가 통합 메인으로서 `Motion_Sensor` 패키지(go 1.25.0)를 import하면 최소 버전이 어차피 1.25로 오른다. 모듈마다 다르게 두면 어느 쪽이 기준인지 흐려진다 → 사용자 결정으로 높은 쪽에 통일.
- 대가: 1.25 미만 툴체인(구형 배포판 패키지 Go)으로는 빌드 불가. 타깃 배포는 원래 크로스 컴파일 바이너리라 런타임 영향은 없다. 오프라인 빌드 머신은 Go 1.25 이상을 둔다.

## GD-093 — CCTV 제품 보드 오디오 입력 = ipnc 플러그인 포트(`--source ipnc`)
- **Superseded → [GD-099](#gd-099--cpro-플러그인-sdkcompass-연동-cgo-한-바이너리-compass_audio-16-khz-입력)**(2026-11-27): 제품 보드 기본 입력은 Compass `compass_audio` 16 kHz PCM. 플러그인 `acuris_sed` 0.1.0으로 보드 동작·인식 품질 향상을 사용자가 확인([history/041](history/041_plugin_packaging.md)). `--source ipnc`는 지우지 않고 대체 경로로 남긴다(Compass 없는 펌웨어용). 아래 본문은 당시 결정 그대로.
- **Accepted.** 신규 설계. [history/034](history/034_cctv_ipnc_audio.md). GD-091은 개발보드 기준으로 유지(이 결정은 ipnc가 있는 제품 보드에만 적용).
- **(A) 문제**: 제품 보드에서는 카메라 앱 ipnc가 마이크(hw:0,2)를 혼자 연다. 재생·캡처를 `snd_pcm_link`로 묶고 자동 리샘플도 끈다. 그래서 엔진이 같은 장치를 열 수 없고, dsnoop 공유도 link 미지원(ENOSYS)이라 ipnc가 실패한다(실측 후 원복). ipnc는 CPRO 코드라 고칠 수 없다.
- **(B) 결정**: ipnc가 플러그인에 주는 `127.0.0.1:60001`(port.conf AUDIO)을 읽는다. 64바이트 헤더(실측)를 읽고 G.711 µ-law를 풀어, LiveSource와 같은 `captureCore`로 16k mono·stream_ts(GD-026/028)를 만든다. 형식 불일치(AAC)·3초 무음 멈춤·끊김은 `Err()` → RunInput 재시도. 순수 Go(태그 없음).
- **(C) 입력 품질**: 8kHz(4kHz 대역)가 한계. 웹 설정 AAC 16k도 ipnc의 ALSA 캡처는 8k 고정이라 늘린 것뿐이어서 받지 않는다. 진짜 16k 이상은 ipnc 쪽 변경이 필요하다. 실사용 결과 개발보드보다 인식률이 크게 떨어졌다(특히 파열음, 클래스별 수치는 미측정).
- **(E) 방향(2026-11-04 사용자 결정)**: 우리 엔진은 카메라 입장에서 플러그인이다 → 오디오 드라이버·믹싱 공유(ALSA file 탭 등)는 시스템 변경이 커서 하지 않는다. **CPRO에 플러그인 오디오 스트림 품질 상향(캡처 16k 이상·플러그인용 무압축 PCM16·헤더 형식 명시·코덱 변경 시 끊김 수정)을 요청**하고 계속 60001을 받는다. 엔진은 헤더의 샘플레이트를 따르므로 속도 변경엔 수정이 필요 없고, PCM16은 형식 확정 후 추가.
- **(D) 실행**: `run.sh`가 `pidof ipnc`로 제품 보드를 알아보고 `--source ipnc`를 쓴다. 믹서(DMIC Gain)·`/etc/asound.conf`는 건드리지 않는다(카메라 웹 Audio Volume이 정한다). 웹 포트 8090(8080은 vca_core_app), 시작할 때마다 iptables ACCEPT(재부팅 시 사라짐). 설치 위치 `/mnt/plugin/acuris/siren`.


## GD-094 — 프로젝트 재구성: AcuSed (공통 엔진 + 플랫폼별 폴더)
- **Accepted.** 2026-11-27 사용자 결정. [history/036](history/036_restructure_acused.md). GD-004·GD-092의 go_port 위치 서술을 대체(지시어 1.25.0은 유지).
- **(A)의 저장소(`Milesgo/AcuSed`)·모듈 경로(`github.com/milesgo/acused`)는 GD-098(이 문서 끝)로 Superseded**(2026-11-27). 나머지(이름·위치·역할·플랫폼·입력)는 유효.
- **(A) 이름**: 프로젝트·저장소 **AcuSed**(GitHub `Milesgo/AcuSed`, 비공개). Go 모듈 경로 **`github.com/milesgo/acused`**(Go 관례대로 소문자), 공개 패키지 이름 `acused`, 실행 파일 `acused`. Python 참조 원본 `acu_sed`는 그대로. 제품·시스템 표기는 SEIREN(루트 규칙). "PyToGo"는 포팅 때 붙인 이름이라 더 쓰지 않는다.
- **(B) 위치**: `go.mod`를 `go_port/`에서 **저장소 루트**로 옮긴다(그래야 `github.com/milesgo/acused`로 import된다). `go_port/{cmd,internal,configs,testdata}` → 루트.
- **(C) 역할**: SEIREN(멀티센싱 상황 판단, Go)이 이 모듈을 **import**해서 쓴다. 종합 판단은 SEIREN 몫이고 AcuSed는 소리 인식 결과(이벤트)를 낸다 → 루트 공개 API 패키지 `acused`(Run·Options·Config·입력/출력/백엔드 인터페이스). 엔진 코어는 `internal/`에 둔다.
- **(D) 플랫폼**: `platforms/<mac|ambarella|rockchip>/`에 플랫폼마다 **자기 main**·설정·실행/패키징 스크립트를 둔다. 맥 + Ambarella를 먼저 만들고 Rockchip은 자리만 둔다.
- **(E) 입력**: 맥 = 오디오 장치(XVF3800 USB 포함), Rockchip = 오디오 장치(XVF3800 I2S 예정), Ambarella CCTV = 플러그인 오디오(현재 ipnc TCP 60001, 향후 CPRO C SDK). 입력 구현은 `source/`에 두고 플랫폼 설정으로 고른다.

## GD-095 — 추론 백엔드: 공통 ONNX, 플랫폼 전용은 나중에 추가
- **Accepted.** 2026-11-27 사용자 결정. GD-032(CPU 먼저 → RKNN 후속)와 같은 방향.
- 공통 개발·기본 백엔드는 **ONNX Runtime(CPU)** — `backend/onnx`. 엔진은 `sed.Model`(공개 이름 `acused.Model`) 인터페이스만 본다.
- RKNN(Rockchip NPU)·CVflow(Ambarella) 등 플랫폼 전용 백엔드는 **나중에** 해당 플랫폼 폴더에 아티팩트(모델·라이브러리)와 함께 추가한다.

## GD-096 — 자산은 플랫폼 폴더에 복사·git 제외, 빌드는 각 플랫폼 환경에서
- **Accepted.** 2026-11-27 사용자 결정.
- **(A) 자산**: 모델(.onnx 등)·ORT 라이브러리·SDK 라이브러리는 `platforms/<p>/assets/`에 **복사해 두고 git에서 제외**한다. 추적하는 것은 목록·출처·해시(`platforms/<p>/ASSETS.md`)뿐.
- **(B) 빌드**: 크로스 툴체인을 만들지 않는다. 소스는 GitHub로 공유하고 **각 플랫폼 환경에서 빌드**한다 — 맥은 맥에서, Rockchip·Ambarella는 Ubuntu에서 각 SDK 툴체인으로(`CC`·`CGO_*` 환경변수를 SDK가 준다). 지금 맥에서 쓰는 zig arm64 빌드는 개발 편의로만 남긴다.
- **(C) 빌드 태그**: CGO가 필요한 것만 태그로 격리 — `onnx`(ORT), `live`(malgo 오디오 장치), `zmq`. 태그 없는 `go build/vet/test ./...`는 CGO 없이 통과해야 한다(기존 게이트 유지).

## GD-097 — 설정: 엔진 규칙 + 플랫폼 설정, 플래그 최소화
- **Accepted.** 2026-11-27.
- **(A) 엔진 규칙**(`configs/engine/`): 판정 규칙을 성격별 파일로 나눈다 — `detect.yaml`(Python event_detection과 같은 스키마, parity), `speech.yaml`, `asr.yaml`, `composite.yaml`. 로더는 디렉터리면 4개 파일을, 파일이면 예전처럼 한 파일의 섹션을 읽는다(평가 도구 호환).
- **(B) 플랫폼 설정**(`platforms/<p>/config.yaml`): 입력(source·장치·속도·채널·게인·주소), 백엔드(모델·클래스맵·헤드·ORT 라이브러리), 검출기 on/off(정규화·사이렌·순간음·복합), 음성 구간·ASR, 출력(웹·콘솔·JSONL·ZMQ), 엔진(링 버퍼). 경로는 설정 파일 기준 상대 경로.
- **(C) 플래그**: `--config` 하나와 시험용 덮어쓰기 몇 개(`--wav`·`--web`·`--name`·`--timeout`·`--capture-dump`·`--log-verbose`·`--print-config`)만. 시작할 때 최종 적용 설정을 로그로 남긴다. 39개 플래그를 스크립트가 들고 다니던 방식(acu-run.sh·run.sh)을 대체.

## GD-098 — 저장소·모듈 경로 변경: AcurisDev/AcuSed
- **Accepted.** 2026-11-27 사용자 결정. [history/038](history/038_repo_module_path.md). GD-094 (A)의 저장소·모듈 경로 부분을 대체.
- **(A) 원격**: `origin = git@github.com-acurisdev:AcurisDev/AcuSed.git`(GitHub `AcurisDev/AcuSed`, SSH 별칭 `github.com-acurisdev` → 키 `~/.ssh/git_acuris`). 앞으로 계속 쓸 주소. 이전 `Milesgo/AcuSed`는 잘못 올린 원격이라 더 쓰지 않는다(GitHub 쪽 정리는 사용자 몫).
- **(B) 모듈 경로**: **`github.com/acurisdev/acused`**(Go 관례대로 소문자 — GitHub는 대소문자를 구분하지 않아 `go get`이 `AcurisDev/AcuSed`로 간다). 원격과 모듈 경로가 어긋나면 SEIREN이 워크스페이스 밖에서 `go get`할 때 경로 불일치가 나므로 함께 바꾼다.
- **(C) 시점 근거**: SEIREN 저장소가 아직 없어 이 모듈을 import하는 바깥 코드가 없다 → 지금 바꾸는 비용이 가장 작다. 같은 워크스페이스 안은 `go.work`(디렉터리 `./AcuSed`)로 연결돼 영향 없음.
- **(D) 바깥에서 받을 때**: `GOPRIVATE=github.com/acurisdev/*` + `git config --global url."git@github.com-acurisdev:AcurisDev/".insteadOf "https://github.com/acurisdev/"`.

## GD-099 — CPRO 플러그인 SDK(Compass) 연동: cgo 한 바이너리, compass_audio 16 kHz 입력
- **Accepted.** 2026-11-27 사용자 결정(cgo 방식 확정, "platforms/ambarella에서 작업"). [history/039](history/039_compass_audio_source.md). **GD-093을 대체**: 같은 날 플러그인 `acuris_sed` 0.1.0(입력 compass)을 CCTV 제품 보드에 설치해 동작과 8090 모니터에서 인식 품질 향상을 사용자가 확인([history/041](history/041_plugin_packaging.md)) → 제품 보드 기본 입력은 compass, `config.yaml` 기본값도 compass. ipnc 입력은 대체 경로로 남긴다.
- **배경**: CPRO가 플러그인 SDK v1.3.0(2026-11-17, libcompass 1.3)을 줬다. `compass_audio`가 마이크를 **PCM 8/16/48 kHz S16LE 100 ms 청크**로 준다(리샘플은 ipnc가, 플러그인은 올려 받지 못함). 034에서 CPRO에 요청한 "캡처 16k 이상·무압축 PCM16·형식 명시"가 이것으로 충족된다. 서명용 vendor 인증서도 받았다(vendor ID 1001, 체인 검증 OK).
- **(A) 연결 방식 — cgo 한 바이너리**: Go 실행 파일이 libcompass를 직접 링크한다. C 중계 프로세스(+소켓) 대안은 프로세스 2개·통신 규약·재시작 순서·C 코드 유지보수가 늘어 기각. 근거: compass API는 pull 방식(acquire/release)이라 C→Go 콜백이 없고, 라이브러리 스레드가 모든 시그널을 막아(compass.h) Go 런타임의 SIGTERM 처리와 부딪히지 않으며, 청크는 100 ms마다 3.2 KB를 복사하고 바로 release하면 된다.
- **(B) 위치·빌드**: `platforms/ambarella/compass/`(플랫폼 전용 → GD-095 원칙대로 플랫폼 폴더). C 호출은 `client_cgo.go`(`//go:build compass && cgo`)뿐, 나머지(`stream.go`·`source.go`)는 순수 Go라 가짜 client로 시험한다. 태그 없는 빌드는 `client_stub.go`로 CGO 없이 통과(GD-096 (C) 유지). 헤더 `compass/include/`는 SDK 원본을 git에, `libcompass.so.1`은 `assets/lib/`(git 제외, GD-096 (A)). 실행 파일 rpath `$ORIGIN/lib:$ORIGIN/assets/lib:$ORIGIN/../lib`(지금 묶음·플러그인 패키지 둘 다). 툴체인은 SDK의 cv72 gcc 14.2(`build.sh` `TOOLCHAIN`/`CC`).
- **(C) 입력 계약**: `rate` 16000(엔진 속도 → 리샘플 없음), `mono` mix((L+R)/2). 형식 흡수는 `audio.Capture`(= LiveSource·IpncSource와 같은 적응·게인·`stream_ts` 규칙, GD-026)로.
  - **빠진 청크**: seq가 건너뛴 만큼 **무음을 채워** `stream_ts`를 실제 시간과 맞춘다(SDK 안내). 최대 `MaxGapFill`(3초 = SDK 기본 큐)까지, 그보다 긴 공백은 채우지 않는다. GAP 플래그는 통계로만(판단은 seq).
  - **generation 변경**(카메라 오디오 설정 저장 → 캡처 재시작): 적응기만 새로 만들고 무음은 넣지 않는다(재접속과 같은 취급, GD-028). 속도·채널 변경도 같다.
  - **REFUSED**(카메라가 요청 속도를 안 줌): rate 0(카메라 캡처 속도)으로 다시 열고 엔진 쪽 적응기가 16k로 바꾼다. 이후 Start에도 유지.
  - **연결 대기**: NOT_CONNECTED·SUSPENDED·TIMEOUT은 라이브러리가 스스로 재연결하므로 기다린다. 첫 청크가 5초 안에 없거나, 오다가 3초 끊기면 `Err()` → RunInput 재시도 경로(AUDIO_ERROR·backoff·Start 재호출). VERSION·INVAL은 즉시 `Err()`(펌웨어·SDK 불일치).
  - **핸들 수명**: 루프 goroutine이 열고 닫는다(close한 핸들 재호출 금지 규칙) — Stop은 신호만, 루프가 acquire 대기(200 ms) 안에 닫는다.
- **(D) 아직 안 정한 것(다음 슬라이스)**: 결과 출력(`compass_event` user event 단위 — 16개 번호를 모든 플러그인이 나눠 씀), 플러그인 웹 메뉴 탭, `.enc` 패키징(`plugin.conf`·`info.dat`·`startapp.sh`), 제품 보드 기본값 전환.

## GD-100 — CCTV 플러그인 패키지: acuris_sed, SDK 틀 복사, 로그는 앱이 직접
- **Accepted.** 2026-11-27 사용자 결정(이름·버전·8090). [history/041](history/041_plugin_packaging.md). GD-099(Compass 연동)의 다음 단계.
- **(A) 이름·버전**: `PLUGIN_NAME=acuris_sed`(카메라 `/mnt/plugin/acuris_sed/`, 웹 메뉴 이름 — 설치 후 바꾸기 어려움), `APPNAME=acused`, 첫 버전 `0.1.0`(`web/info.dat`).
- **(B) 틀**: SDK v1.3.0 `install/default_plugin`을 `platforms/ambarella/plugin/`에 복사해 git으로 관리(SDK가 바뀌면 diff). 펌웨어가 부르는 `setup.sh`·`pre/post_startup.sh`·`script/uninstall·logbackup·factory_reset.sh`는 **그대로**. 고친 것은 `plugin.conf`·`web/info.dat`(웹 메뉴 `showingmenu no`, `<userevent>` 없음 — 이벤트 단위 결정 전)·`web/pluginlang.json`·`script/startapp.sh`(`ARGS="--config bin/config.yaml"` + 시작할 때 웹 포트 방화벽 ACCEPT — 카메라 iptables는 메모리에만 있음).
- **(C) 구성**: 카메라 `setup.sh`가 `pre/post_startup.sh·bin·lib·libs·script·web`만 복사하므로 실행 파일·`config.yaml`(= `config-plugin.yaml`)·`rules/`·`models/`·`BUILD_INFO`·`MANIFEST.md5`는 `bin/`(SDK 예제도 모델을 bin/에), `libcompass.so.1`·`libonnxruntime.so.1.25.1`은 `lib/`(rpath `$ORIGIN/../lib`).
- **(D) 로그**: `start-stop-daemon --background`가 표준 출력을 버린다 → 앱이 `output.log_file`(`../logs/acused.log`)에 직접 쓰고 `log_max_mb`(기본 5) 넘으면 `.1`로 회전(디스크 최대 약 2배). `startapp.sh` 리다이렉트 방식은 원본 수정이 커지고 회전이 안 돼 기각. 설정이 없으면 예전처럼 표준 에러.
- **(E) 빌드·서명**: `make_plugin.sh` = `build.sh`(cv72 gcc, `-s -w`) → `dist/plugin/_stage/<이름>/` → 치환 → `tar czf plugin-<이름>-V<버전>-<날짜>.bin` → SDK `install/enc2_sign.sh`(SDK 폴더에서, `protect/`는 SDK·펌웨어와 짝이라 복사 안 함) → `enc2_verify`. 키는 `ENC2_KEY_DIR`(git 밖). passphrase는 사람이 입력.
- **(F) 8090 모니터**: 시험 동안 켬(`output.web.addr ":8090"`, 인증 없음 — LAN 전제). 제품 배포 전에 끈다(설정 `""` + `startapp.sh WEB_PORT=`).

## GD-101 — 원음 듣기: SDK가 준 PCM을 받은 그대로 웹 모니터로
- **Accepted.** 2026-11-30 사용자 요청("SDK에서 받는 오디오를 8090으로 스트리밍, Play/Stop, 어느 정도 퀄리티·크기로 들어오는지, 들어오는 내용 그대로"). [history/042](history/042_live_audio_monitor.md). 진단용 — GD-083(웹 모니터)의 확장.
- **(A) 무엇을**: 입력 장치·SDK가 준 청크를 **변환 전 그대로**(S16LE, 받은 속도·채널, `audio.gain` 전) 보낸다. 엔진에 들어가는 16k float32가 아니다 — 들어오는 품질·크기를 보는 게 목적이라서.
- **(B) 경로**: `acused.RawTapper`(`SetRawTap(func(RawChunk))`)를 구현한 입력만(지금 compass). 받기 goroutine에서 `push` 전에 tap 호출. 공개 API에 `RawChunk`·`RawTapper` 별칭 추가(SEIREN 영향: 추가뿐, 기존 호출 그대로).
- **(C) 전송**: 웹 모니터에 별도 바이너리 WebSocket **`/audio`**(엔진 JSON `/ws`와 분리). 프레임 = 헤더 32바이트(`"ACA1"`, rate u32, channels u16, flags u16, seq u32, generation u32, frames u32, ts_mono_ns u64, 리틀엔디언) + S16LE PCM. 듣는 브라우저가 0이면 Publish가 곧바로 돌아온다(인코딩 안 함). 있으면 한 번 인코딩해 브라우저별 32청크(3.2초) 큐에 넣고 넘치면 DROP_OLD — 엔진을 늦추지 않는다(GD-083 원칙).
- **(D) 화면**: hello에 `live_audio:true`일 때만 "원음 듣기" 패널. Play = `/audio` 연결 + WebAudio 재생(지터 버퍼 300 ms, 1.5초 넘게 밀리면 버림), Stop = 연결 닫기. 형식·샘플레이트/채널·청크(frames/B/ms)·전송률(명목/실측 kbps)·받은 청크/초·빠짐(seq/GAP/캡처 재시작)·원음 RMS/피크 dBFS·재생 버퍼/끊김 표시. 재생 볼륨 슬라이더(×1~×16)는 브라우저 스피커에만 — 데이터·레벨 표시는 그대로.
- **(E) 개인정보**: 카메라 마이크가 그대로 네트워크로 나가는 경로 → **`output.web.live_audio`로 명시적으로 켤 때만**(기본 꺼짐, 꺼지면 `/audio` 404·패널 숨김). 모니터는 인증이 없다(LAN 전제, GD-083). 시험 패키지 `config-plugin.yaml`(0.1.1)에서만 켬, 제품 배포 전 false.


## GD-102 — 게인 단계: 게인 전 고역통과 + 게인 뒤 피크 리미터, 잡음 제거는 하지 않는다
- **Accepted.** 2026-11-30 사용자 요청("단순히 곱해서 올린 거잖아 — 음성인식뿐만 아니라 소음 인식을 해야 하니 잡음 없애면 안 돼, 추가되는 노이즈를 최소화"). [history/044](history/044_gain_stage.md). GD-101에서 SDK에 게인 API가 없음을 확인했고, 카메라 웹에도 마이크 볼륨이 없다(사용자 확인) → 소프트웨어 게인만 남았다.
- **(A) 측정**: compass 원음 조용할 때 -61, 보통 목소리 RMS -51 dBFS(개발보드 기준선보다 15 dB 작음). 조용할 때 바닥 잡음 에너지의 약 47%가 80 Hz 아래(직류 +15 LSB, 25·29·47·57·98 Hz 성분).
- **(B) 순서**: `audio.Capture` 적응 뒤(16k mono float32) **고역통과(`HighpassHz`) → 게인(`Gain`) → 피크 리미터(`Limiter`) 또는 [-1,1] 자르기**. 모든 입력(device·ipnc·compass)이 공유하는 `captureCore` 한 곳(`internal/audio/condition.go`).
  - 고역통과: 2차 버터워스(RBJ, Q=1/√2), 게인 **전**. YAMNet log-mel은 125 Hz부터, 순간음 판정은 자체 100 Hz 고역통과라 80 Hz 아래는 판정에 쓰이지 않는다 → 잃는 것 없이 키워지는 잡음·헤드룸 낭비·무음 채움 경계의 직류 계단을 줄인다. 실측(×10): 조용할 때 -41.1 → -45.8 dBFS, 목소리 피크 -10.1 → -10.6.
  - 리미터: 상한 -1 dBFS(0.891), 순간 어택, 피크가 상한 -1 dB 안이면 20 ms 홀드, 지수 릴리스 50 ms. 미리보기 없음 → 지연·`stream_ts` 영향 없음. 1 kHz 사인 ×10(+19.5 dBFS 상당) 왜곡: 하드 클리핑 -10 dB → 리미터 < -60 dB. 작은 소리는 정확히 ×10, 큰 소리 0.3초 뒤 배율 복귀.
  - 상태(필터·리미터)는 블록·`Reset`(generation 변경) 사이에 이어 간다 — 청크 경계 이음매 없음(블록 분할 불변 테스트).
- **(C) 기각**: 잡음 제거(WebRTC APM NS·RNNoise·SpeexDSP) — 음성용이라 음성이 아닌 소리(사이렌·유리·총성·소음)를 잡음으로 지운다. 자동 게인(AGC2 등) — 절대 음량 기준(level_gate -55/-35 dBFS)을 흔들고, 모델 입력 쪽은 이미 조건부 정규화(GD-090)가 한다. 미리보기 리미터 — 지연·Reset 처리가 늘어나는데 홀드로 충분. 외부 C 라이브러리 — cv72 cgo 빌드 부담에 비해 필요한 것이 50줄.
- **(D) 기본값**: `HighpassHz` 0·`Limiter` false = 예전과 같다(Python `--mic-gain` 곱하고 자르기, parity 유지). 설정 `audio.highpass_hz`·`audio.limiter`. 플러그인(`config-plugin.yaml`)·CCTV `config.yaml`만 `gain: 10`·`highpass_hz: 80`·`limiter: true`.
- **(E) 한계**: 소프트웨어 게인은 SNR을 좋게 하지 못한다 — 하드웨어(DMIC) 게인이 필요하면 CPRO에 요청. 공개 API(`acused.go`) 변경 없음, `source.DeviceConfig`에 `Highpass`·`Limiter` 필드 추가(추가뿐 — SEIREN 기존 호출 그대로).
