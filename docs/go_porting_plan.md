# Go 포팅 계획 (Porting Plan)

Python `acu_sed`의 **핵심 요소를 추출**하고, 각각을 **Go 관용구로 어떻게 옮길지** 설계한 문서. 구현 코드는 포함하지 않는다(설계·순서·검증만).

- 실제 구현 현황(정본): [python_dev_status.md](python_dev_status.md)
- 작업 규칙/계약: [../CLAUDE.md](../CLAUDE.md)
- 대상 코드베이스: [../go_port/](../go_port/) (도메인 그룹형 패키지)

원칙: **문법이 아니라 계약·상태 전이의 동등성**을 옮긴다. Python 구조를 1:1 복제하지 않고 goroutine/channel/context로 최적화하되, 실시간 정책(non-blocking + drop)과 timebase는 그대로 보존한다.

---

## 1. 핵심 요소 추출

포팅 가치가 높은 순서(순수 로직·계약 우선). 세부는 python_dev_status.md의 해당 절 참조.

| # | 핵심 요소 | Python 위치 | 왜 핵심인가 | Go 패키지 |
|---|---|---|---|---|
| C1 | **stream_ts 단일 timebase** | 전역(DEC-001) | 모든 정렬·FSM 경계·lag 계산의 기준. 어긋나면 전부 어긋남 | 전역 규약 |
| C2 | **Bounded drop 큐 정책** | `queues.py` | 실시간 보호의 핵심(DROP_OLD/DROP_NEW, non-blocking) | `rt` |
| C3 | **RingBuffer** | `ring_buffer.py` | 오디오 공유 유일 경로. 절대 샘플 인덱스 + overwrite + range read | `audio` |
| C4 | **Event Detection 순수 로직** | `event_detection.py`(+config) | 엔진의 실제 두뇌. 외부 의존 없어 parity 검증 최적 | `detect` |
| C5 | **메시지 스키마 + 정규화** | `messages.py`, `types.py` | 스레드/IPC 경계 계약. JSON dict, 공통 필드 | `msg` |
| C6 | **SED 루프(sliding window)** | `threads/sed_thread.py` | window/resync/lag 정책. RingBuffer↔모델 연결 | `sed` |
| C7 | **SedModel 인터페이스 + ONNX CPU** | `sed_model.py`, `sed_model_onnx.py` | 모델 추상화 + parity 기준 백엔드 | `sed`, `sed/onnx` |
| C8 | **런타임 배선 + 종료 전파** | `runtime_wiring.py`, `threading_runtime.py`, `system_bus.py`, `metrics.py` | 공유 리소스 조립 + graceful shutdown + 예외→이벤트 | `rt` |
| C9 | **오디오 입력(소스+retry)** | `audio_source.py`, `threads/audio_input_thread.py` | 라이브 입력, backoff/AUDIO_FATAL. HW 의존 | `audio` |

**포팅 아님(신규 설계, 이 계획 범위 밖)**: Speech FSM, Segment Extractor, ZeroMQ, Supervisor, ASR, RKNN, log-mel exact. → python_dev_status.md §10.

---

## 2. 동시성 모델 (Go 네이티브 설계)

Python 스레드 구조를 그대로 옮기지 않는다. **파이프라인 = 채널로 연결된 goroutine 스테이지**로 재설계하고, Go의 동시성 원칙("Share memory by communicating")을 따른다. 아래는 이식 시 일관되게 지키는 구조 규칙이다.

### 2.1 파이프라인 = 채널로 연결된 스테이지
- 각 처리 단계(audio-in → sed → detect → (asr))를 goroutine 스테이지로 두고, 스테이지 사이는 **채널로만** 연결한다. 스테이지는 서로를 직접 호출하지 않는다(Python의 "직접 호출 금지"를 채널로 강제).
- 예외: **오디오 PCM은 채널로 흐르지 않는다.** 고빈도·대용량이라 RingBuffer(공유 메모리 + 락)로 공유한다 — 채널이 부적합한 유일한 지점(§2.4).

### 2.2 취소는 단일 `context` 트리
- `stop_event` → 최상위 `context.WithCancel` 하나에서 파생. 모든 스테이지가 같은 `ctx`를 받는다.
- 모든 블로킹 지점은 `select`에 `case <-ctx.Done(): return`을 반드시 포함. 이것이 `while not stop_event.is_set()`의 Go 관용 대체.
- graceful shutdown: cancel → 각 goroutine이 정리 후 반환 → `sync.WaitGroup.Wait()`로 합류. 강제 종료 없음.

### 2.3 채널 소유권·방향·닫기 규칙 (Go 필수 관례)
- **생산자가 채널을 닫는다.** 소비자는 닫지 않는다. 팬아웃/다중 생산자면 아무도 닫지 않고 `ctx`로만 종료.
- 함수 시그니처에 방향 명시: 생산자는 `chan<- T`, 소비자는 `<-chan T`.
- bounded는 buffered channel 용량으로 표현. **드롭이 필요한 큐는 순수 채널이 아니라 `rt.Queue[T]` 래퍼**(§2.5)로 감싼다 — Go 채널은 "가득 차면 드롭" 의미가 없기 때문.

### 2.4 공유 상태는 RingBuffer 하나로 국한
- 채널로 표현하기 부적합한 것(최근 N초 오디오, overwrite 링)만 `sync.RWMutex` 공유 상태로 둔다. writer 1 = `Lock`, reader N = `RLock`.
- 그 외 스테이지 로컬 상태(EMA/FSM 등)는 **해당 goroutine 소유**로 두고 공유하지 않는다 → 락 불필요, 데이터 경쟁 원천 차단.

### 2.5 non-blocking + drop 은 `select`/`default`로
- 실시간 보호 정책을 blocking으로 단순화하지 않는다.
- DROP_NEW: `select { case ch <- v: default: /* drop new */ }`.
- DROP_OLD: full이면 non-blocking으로 하나 빼고 다시 넣기. 채널만으로는 race → `rt.Queue[T]`가 `sync.Mutex`로 "빼고-넣기" 원자성 보장(상세 §3 C2).

### 2.6 에러는 crash 대신 이벤트로
- goroutine panic → `defer recover()` → SystemEvent(THREAD_DIED)를 이벤트 채널로 발행하고 프로세스 유지.
- 스테이지 실패는 반환하지 않고 이벤트로 승격(Python 정책 보존). 이벤트 소비자(로그/종료 판단)는 최소만.

### 2.7 콜백보다 채널 / dict보다 struct
- Python 콜백(`on_block`, `on_system_event`)은 스테이지 경계면 **채널**로, 얇은 주입이면 함수 값으로. 시스템 이벤트는 채널 권장.
- JSON `dict` 메시지 → 타입드 struct + `json:"snake_case"` 태그. 제네릭 `rt.Queue[T]`로 타입 안전 확보.

### 참고 대응표 (요약)

| Python | Go 네이티브 |
|---|---|
| `threading.Thread` | goroutine 스테이지 (+ `WaitGroup` 합류) |
| `threading.Event`(stop) | 단일 `context.Context` 트리 |
| `queue.Queue`+drop | `rt.Queue[T]`(buffered chan + `select`/`default` + mutex) |
| `threading.Lock`(RingBuffer) | `sync.RWMutex` (오직 RingBuffer) |
| 예외 → THREAD_DIED | `recover()` → 이벤트 채널 |
| 콜백 | 채널(경계) / 함수 값(주입) |
| `dict` 메시지 | struct + json 태그, 제네릭 채널 |

---

## 3. 요소별 Go 이식 설계

각 항목: **계약(보존) / Go 접근 / parity 리스크**. 시그니처는 설계 의도 스케치이며 구현이 아니다.

### C1. stream_ts timebase
- **계약**: 스트림 시작 = 0 기준 monotonic seconds. 모든 timestamp/윈도우/이벤트가 이 축.
- **Go 접근**: `float64` 초 단위 유지(Python과 동일 정밀도). RingBuffer가 첫 write에서 원점 고정, 이후 샘플 카운트로 ts 산출. wall-clock 미사용.
- **리스크**: `float64` 반올림. ts↔샘플 변환은 Python `round()` 규칙과 동일하게(§C3).

### C2. Bounded drop 큐 — `rt`
> **구조 결정(Go 최적화)**: 스레드 간 시스템은 Python을 1:1로 옮기지 않는다. **타입드 채널을 backbone**으로, `RuntimeWiring` god-object와 콜백(`on_system_event`) 대신 **명시적 채널 배선 + `context`**를 쓴다(§C8). 이 계층은 detect parity에 영향 없어(골든은 큐를 거치지 않음) 자유롭게 최적화 가능.
- **계약**: bounded, full 시 절대 block 안 함. `sed_score`/`event_output`/asr 큐 = DROP_OLD(최신 유지), `segment_cmd` = DROP_NEW + full 시 SystemEvent. 드롭 카운터 집계.
- **Go 접근**: 제네릭 `rt.Queue[T]`(buffered channel 래퍼).
  - DROP_NEW: `select { case q.ch <- v: default: metrics.dropNew++ }` — 순수 채널로 관용적.
  - DROP_OLD: full이면 하나 빼고 다시 넣기. **순수 채널로는 원자적 구현 불가**(race) → 래퍼가 내부에 `sync.Mutex` 하나를 둬 "빼고-넣기" 원자성 확보. "채널만으로 다 된다"는 사실이 아니며, drop 큐가 유일하게 mutex를 쓰는 지점.
  - `PutNowait(v, streamTs, threadName) bool` 시그니처 유지, 드롭 시 false + full 이벤트는 채널로 발행.
- **대안**: `sed_score`는 "최신만 유지"라 cap-1 mailbox(덮어쓰기)가 더 Go답지만, **드롭 관측성**(카운터)을 위해 cap-N drop 큐 권장. 관측 요구에 따라 선택.
- **리스크**: DROP_OLD 원자성. 단위 테스트로 드롭 카운트·정책 동등성 검증(`-race`).

### C3. RingBuffer — `audio`
> **구조 결정(유지)**: Python 설계(공유 버퍼 + 락, 절대 샘플 카운터, stream_ts range read, overwrite)는 이미 Go 정석이다. 오디오는 고빈도·overwrite·임의 과거 구간 read라 **채널로 표현 불가** → 공유 메모리 + `RWMutex`가 정답. 구조를 바꾸는 것이 오히려 불리하다.
- **계약**: single-writer/multi-reader. `Append(pcm, streamTs)`, `ReadRange(start, end, allowPartial) → ([]float32 or nil)`. overwrite 허용. capacity 초과 write 시 마지막 capacity만 정렬 보존. 항상 복사본 반환.
- **Go 접근**: `[]float32` 고정 링 + `totalWritten int64`(절대 카운터) + `streamStartTs float64` + `sync.RWMutex`. 모듈로 인덱싱, wrap 시 2구간 copy.
- **하지 말 것(과설계)**: (a) lock-free seqlock — 16kHz/0.48s hop은 경합이 낮아 `RWMutex`로 충분, 복잡도·버그만 증가. (b) "링을 goroutine이 소유하고 read를 채널 요청으로" — 오디오 write는 콜백에서 논블로킹이어야 하는데 채널 전송이 블록될 수 있어 hot path에 불리. mutex 소유가 우월.
- **할 것(Go 개선)**: 매 read마다 새 슬라이스 할당 대신 `ReadInto(dst []float32, ...)`로 호출자 버퍼 재사용 → hop마다 도는 SED window read의 GC 압력 감소(Python 대비 실질 이득). 기존 복사본 반환 API도 편의용으로 병행 가능.
- **리스크**: (a) ts↔샘플 반올림을 Python `int(round(...))`와 동일하게. (b) `ReadRange`의 `nil`/partial 반환 규칙이 SED resync 동작(§C6)과 직결 → 정확히 복제. (c) 다채널 레이아웃: mono 기본이므로 interleaved `[]float32` + stride 권장.

### C4. Event Detection 순수 로직 — `detect` (최우선·최복잡)
- **계약**: EMA + peak-hold, per-class FSM(IDLE→ONSET→ACTIVE→DECAY, 히스테리시스+hold+latch), aggregate severity FSM(상승 즉시/하강 hold), 그리고 보조 메커니즘 전체: subpattern bonus, cooccur latch, repeat tracker, level gate, level residual, sustained escalation, soft policy, emergency confirm, score influence. 카테고리 내부 MAX·카테고리 간 SUM. (python_dev_status.md §5)
- **Go 접근**: 스레딩 0. 순수 struct + 메서드.
  - `type Detector struct{...}`; `func (d *Detector) ProcessScores(scores map[string]float64, streamTs float64, rmsDbfs *float64) ([]ClassTransition, *SeverityTransition)`.
  - 상태 상수: `ClassState`, `SeverityLevel` (Go `iota` + `String()`), `stateRank`/`stateMultiplier` 맵을 Python 값 그대로.
  - `EmaTracker`, `ClassFsm`, `AggregateFsm`, `repeatTracker` 각각 struct.
  - 설정: frozen dataclass → 불변 struct(값 전달). YAML 로더는 `gopkg.in/yaml.v3` + `defaults` deep-merge 재현.
- **리스크**: **부동소수 연산 순서**가 전이 결과를 좌우. EMA(`α·raw+(1-α)·prev`), peak-hold(`max(raw,peak·γ)`), signal=`max(smoothed,peak)`, contrib 곱셈 순서(`weight·mult·scoreFactor·escMult`)를 Python과 동일 순서로. YAML defaults 병합 규칙, tier 정렬(after_steps 오름차순)까지 복제. **가장 먼저 골든 대조할 것.**

> **설정 포맷 결정(변경 없음)**: 데이터 성격별로 현재 혼합을 유지한다. **YAML**=사람이 튜닝하는 설정(`event_detection.yaml`; 주석·중첩·defaults 필요) — 정본 1개를 Python·Go가 **같이 읽어** parity 보장. **JSON**=기계 교환(런타임 메시지, 골든 fixture). **CSV**=`yamnet_class_map.csv`(YAMNet 표준). YAML→JSON 변환은 주석 소실·이중 관리·parity 위험 때문에 하지 않는다. `yaml.v3`는 순수 Go라 크로스컴파일 무관.

### C5. 메시지 스키마 — `msg`
- **계약**: 공통 필드 `type`/`schema_version`(=1)/`stream_ts`. snake_case JSON. `normalize`는 없을 때만 채움(호출자 값 우선). **실제 발행 타입 기준**(sed_score, class_event, severity_change[+repeat_categories], severity_status, yamnet_scores, asr_result, system_event). segment_cmd/event는 미구현이라 제외.
- **Go 접근**: 타입별 struct + `json:"snake_case"` 태그. 공통 필드는 임베딩 `type Base struct{ Type string; SchemaVersion int; StreamTs float64 }`. 정규화는 생성자 함수로.
- **리스크**: messages.py 정의만 믿지 말 것(§6 불일치). `yamnet_scores` struct 추가 필요, `severity_change`에 `repeat_categories` 포함.

### C6. SED 루프 — `sed`
- **계약**: `available_window()` 폴링 → window_start = next_end − window. 뒤처지면 oldest로 resync. 전체 window 확보 전엔 poll sleep. `ReadRange` nil이면 resync. `predict` → levels + lag(`max(0, newest − msgTs)`) → sed_score 발행. score_ts = window_end(기본)|window_mid. `max_windows`.
- **Go 접근**: `func Run(ctx context.Context, rb *audio.RingBuffer, m Model, out *rt.Queue[msg.SedScore], p Params)`. `select`에 `ctx.Done()`, 폴링은 `time.Sleep(pollSleep)` 또는 `time.Ticker`.
- **리스크**: resync 경계 조건을 정확히(python_dev_status.md §11의 file replay로 검증). 폴링 sleep 값이 타이밍에 영향.

### C7. SedModel + ONNX — `sed`, `sed/onnx`
- **계약**: `predict(pcm float32(frames,ch), sampleRate) → map[label]score`. ONNX: waveform pad/trim, `(N,)` 또는 `(1,N)` feed, 출력 (T,C) 정규화 후 axis=0 max|mean 집계, class map CSV 로딩.
- **Go 접근**: 인터페이스는 **소비자(sed)에 정의** `type Model interface{ Predict(pcm []float32, sampleRate int) (map[string]float64, error) }`. `sed/onnx`가 구현. ONNX 런타임은 `onnxruntime_go` 또는 CGO 바인딩(결정 필요).
- **리스크**: (a) ORT Go 바인딩 성숙도/배포. (b) 출력 텐서 rank 처리·aggregation을 Python과 동일하게. (c) `DummyModel`(항상 0.0)부터 만들어 루프/이벤트 파이프라인을 모델 없이 검증.

### C8. 런타임 배선 + 종료 — `rt`
> **구조 결정(Go 최적화)**: Python `RuntimeWiring`(모든 큐·버스를 들고 스레드에 넘기는 god-object)과 콜백 주입을 1:1로 옮기지 않는다. Go에선 **각 goroutine에 필요한 채널만 명시적으로 전달**(소유권 명확, 테스트 용이), 콜백 대신 채널, stop은 단일 `context` 트리로 통일.
- **계약**: 공유 리소스 조립(RingBuffer + 큐 5종 + 이벤트 버스 + metrics + stop). 예외→SystemEvent(THREAD_DIED) 승격, crash 금지. SystemEventKind 4종(AUDIO_ERROR/FATAL, THREAD_DIED, QUEUE_FULL).
- **Go 접근**: `Build(cfg) → Wiring`은 채널/버퍼를 생성만 하고, **배선은 `cmd`(또는 얇은 조립 함수)에서 goroutine마다 방향 명시 채널(`chan<-`/`<-chan`)로 연결**. goroutine 러너 `Go(ctx, name, fn)`가 `defer recover()`로 THREAD_DIED 이벤트 발행. `context.WithCancel`로 stop → 각 stage가 `select`의 `ctx.Done()`에서 반환 → `sync.WaitGroup.Wait()`로 합류. `SystemEvent` struct, 버스는 DROP_OLD 채널.
- **리스크**: Supervisor 미구현 → 이벤트 소비자(로그/종료 판단)는 최소만. 과설계 금지. goroutine 누수/닫기 규칙은 `-race`로 검증.

### C9. 오디오 입력/출력 — `audio` (플랫폼 의존, 조기 검증 대상)

> **중요**: 오디오 스트림을 안정적으로 캡처/재생하는 것이 실사용의 **첫 관문**이다. 엔진 로직(RingBuffer/SED/detect)과 달리 **플랫폼·디바이스에 강하게 의존**하므로, 인터페이스 뒤로 격리하고 조기에 실기 검증한다.

- **계약**: `Source.Start(onBlock)/Stop()`, `onBlock(pcm, streamTs)`. 입력 루프: RingBuffer append + backoff retry(max 5, base 0.25s, max 5s) + AUDIO_FATAL. USB 분리 등 장치 오류도 이 경로(AUDIO_ERROR→재시도→AUDIO_FATAL)로 처리.

#### 플랫폼 매트릭스
| 환경 | 용도 | 백엔드 |
|---|---|---|
| **macOS** (개발) | 로컬 테스트 | CoreAudio |
| **Linux** (타깃) | 실사용, **USB 오디오** | ALSA(USB=`hw:X,Y` 또는 이름) / PipeWire·PulseAudio |
| 전 플랫폼 | 결정적 테스트 | **WAV 파일 리플레이**(하드웨어 무관) |

#### 포맷 적응 — 엔진 고정 포맷과 분리 (핵심)
- **엔진 고정 계약**: 16kHz **mono float32**(YAMNet 표준). RingBuffer/SED/detect는 이것만 본다 — 플랫폼 차이가 절대 새어들지 않게.
- **왜 float32 웨이브폼인가**: YAMNet이 분류하는 건 log-mel(FFT 스펙트로그램)이지만, **FFT의 입력이 곧 시간영역 float32 샘플([-1,1])** 이다. 버퍼는 변환 전 raw 웨이브폼(float32)을 담고, FFT는 다운스트림(Phase 1은 waveform-ONNX **그래프 내부**, 로그멜 직접이식은 유예)에서 처리한다. 레퍼런스 프런트엔드도 float32 end-to-end(실측: `rfft(float32)`→complex64, `abs`→float32; matmul도 float32). 따라서 float32가 버퍼·FFT입력 양쪽에 최적 — float64는 메모리 2배+레퍼런스와 불일치, int16 저장은 변환을 read hot path로 밀어 손해.
- **정밀도 parity 주의(로그멜 이식 시)**: float32 FFT 라운딩은 라이브러리마다 다르다(numpy pocketfft ↔ Go FFT lib) → log-mel exact는 비트일치 어렵고 허용오차 기반. 이것이 Phase 1에서 FFT를 onnxruntime 그래프에 맡기고 로그멜 직접이식을 유예하는 근거.
- **디바이스 실제 포맷은 다르다**: USB 마이크는 보통 44.1/48kHz, 스테레오/다채널, int16일 수 있음. 따라서 **캡처 경계에 적응 레이어**를 둔다: `resample(→16k) + downmix(→mono) + dtype(int16→float32)`. 이 변환은 `audio` 안, 엔진 밖.
- **설정 표면(플랫폼/배포별)**: `device`(id 또는 이름), `sample_rate_hz`, `channels`, `dtype`, `block_size` + 목표 포맷(16k/mono) + resample 정책. Python `SoundDeviceConfig`(sample_rate/channels/dtype/block_size/device)를 확장. **엔진 `Settings`와 분리된 별도 config**로 둬 플랫폼마다 교체.

#### Go 접근
- `type Source interface{ Start(onBlock func(pcm []float32, ts float64)) error; Stop() error }`. 구현 2종:
  - `FileSource`(WAV 리플레이) — **결정적, 테스트/개발 주력**. 먼저 만든다.
  - `LiveSource`(플랫폼 캡처) — smoke 전용, 실기에서만.
- 라이브 캡처 라이브러리: `malgo`(miniaudio; CoreAudio/ALSA 등 크로스플랫폼) 또는 `portaudio`. **결정 필요**(plan §6).
- 재생(playback): 모니터링/디버그용 선택 기능. 개발·테스트 주 구동은 파일 리플레이.

#### 리스크
- **CGO**: 캡처 라이브러리(miniaudio/ALSA/portaudio)는 대개 CGO → mac에서 Linux 타깃 크로스컴파일 시 타깃 C 크로스툴체인 필요(또는 타깃에서 네이티브 빌드). **ONNX CGO 결정(§6-1)과 함께 판단.** 파일 리플레이 경로는 순수 Go로 유지 가능.
- **비결정성**: 라이브 캡처는 하드웨어·타이밍 의존 → 결정적 테스트에서 배제(파일 리플레이 사용). stream_ts는 샘플 카운트 기반으로 주입.
- **디바이스 선택/핫플러그**: Linux USB는 장치 열거·이름 매핑·분리 재연결이 실제 실패 모드 → retry/AUDIO_FATAL 계약으로 흡수, 실기 스모크로 확인.

---

## 4. 포팅 순서 & 마일스톤

순수 로직·검증 쉬운 것부터. 각 단계는 **산출물 + 검증**을 함께 낸다.

| 단계 | 대상 | 산출물 | 검증 |
|---|---|---|---|
| **M0** | 스캐폴드(완료) + 공용 타입 | go.mod, 패키지, `ClassState`/`SeverityLevel`/stream_ts 타입 | `go build ./...` |
| **M1** | C2 큐/드롭 + C8 metrics/event 골격 | `rt.Queue[T]`, `DropPolicy`, metrics, SystemEvent | 단위 테스트: 드롭 카운트/정책 동등 |
| **M2** | C3 RingBuffer | `audio.RingBuffer` | 단위 테스트: append/wrap/overwrite/ReadRange nil·partial |
| **M3** | C4 Event Detection + 설정 + YAML | `detect.Detector`, config structs, YAML 로더 | **골든 대조**: `go_port/testdata/detect/`(생성 완료, `tools/golden`) |
| **M4** | C5 메시지 + C6 SED 루프 (+DummyModel) | `msg.*`, `sed.Run` | 결정적 fake audio로 sed_score 발행 확인 |
| **M5** | C8 wiring + context 종료 + C9 파일 리플레이 소스 | `rt.Wiring`, `rt.Go`, `audio` file source | end-to-end(모델 없이) 파이프라인 기동/종료 |
| **M6** | C7 ONNX CPU 백엔드 | `sed/onnx` | **골든 대조**: `smoke_phase3_file_sed_onnx.py` class_scores/이벤트 |
| **M7** | cmd 스모크 러너 | `cmd/acu-sed-smoke` | 파일 입력 → 이벤트 출력 재현 |

의존 방향: `config`/`msg` ← `rt` ← `audio`/`sed`/`detect` ← `cmd`. 순환 없음.

> **병렬 트랙 — 오디오 I/O 조기 스파이크(권장)**: 실사용 첫 관문은 "오디오를 잘 캡처/재생하는가"이다. 이는 parity-critical 로직과 독립적이라 **M1~M3와 병렬로 진행 가능**. 최소 walking skeleton(`LiveSource`→RingBuffer→레벨/피크 출력)으로 mac(CoreAudio)·Linux USB(ALSA)에서 조기에 실기 검증해 플랫폼·CGO 리스크를 앞당겨 걷어낸다. 파일 리플레이(`FileSource`)는 결정적 테스트 주력으로 별도. 상세는 §C9.

---

## 5. Parity 검증 전략

- **골든 출력원**: `Python/src/scripts/smoke_phase4_event_detection.py`(모델 없이 결정적 — detect 검증), `smoke_phase3_file_sed_onnx.py`(파일 리플레이 — SED+ONNX 검증).
- **방법**: 동일 결정적 입력에 대해 Python이 발행하는 메시지 시퀀스(class_event/severity_change의 상태 전이, sed_score의 class_scores)를 JSON으로 덤프 → `testdata/`에 fixture로 저장 → Go 결과와 비교.
- **비교 기준**: "완전 비트 일치"가 아니라 **상태 전이 시퀀스 동등**과 수치 허용오차(예: score ±1e-4). FSM 전이 타이밍(어느 프레임에서 ONSET/ACTIVE/severity 변화)은 정확히 일치해야 함.
- **우선 검증**: M3(detect)가 가장 먼저·가장 엄격하게. 여기서 어긋나면 이후 전부 어긋난다.

---

## 6. 착수 전 결정 필요 사항 (사용자 확인)

미결(사용자 확인):
1. **ONNX 런타임 바인딩**: `onnxruntime_go`(순수 바인딩) vs CGO 직접 vs 외부 프로세스. 타깃(Linux/RTOS, NPU 여부)에 따라. → M6 착수 전.
2. **오디오 캡처 라이브러리**: 라이브 입력용(malgo/portaudio 등). Phase 1은 파일 리플레이면 보류 가능.

결정됨:
3. **다채널 PCM 레이아웃**: interleaved `[]float32` + stride (mono 기본). §C3.
4. **YAML 라이브러리**: `gopkg.in/yaml.v3`(순수 Go, defaults deep-merge 재현). §C4 설정 포맷 결정.
5. **detect golden**: 생성 완료 — `tools/golden/gen_detect_golden.py` → `go_port/testdata/detect/`. (SED+ONNX golden은 M6, onnxruntime+wav 필요)

RKNN/ASR 착수 시점은 CLAUDE.md 규칙대로 Phase 1 안정화 후 별도 확인한다.
