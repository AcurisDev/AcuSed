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
- **계약**: bounded, full 시 절대 block 안 함. `sed_score`/`event_output`/asr 큐 = DROP_OLD(최신 유지), `segment_cmd` = DROP_NEW + full 시 SystemEvent. 드롭 카운터 집계.
- **Go 접근**: 제네릭 `Queue[T]` 래퍼.
  - DROP_NEW: `select { case q.ch <- v: default: metrics.dropNew++ }`.
  - DROP_OLD: full이면 non-blocking으로 하나 빼고(`select{case <-q.ch: default:}`) 다시 넣기. Python의 경쟁 방어 로직과 동일 의미. `sync.Mutex`로 "빼고-넣기" 원자성 확보 권장.
  - `PutNowait(v, streamTs, threadName) bool` 시그니처 유지, 드롭 시 false + full 이벤트 콜백.
- **리스크**: DROP_OLD 원자성. 채널만으로는 "가장 오래된 것 1개 제거 후 삽입"이 race 가능 → mutex 또는 전용 goroutine 중 택1. 단위 테스트로 드롭 카운트 동등성 검증.

### C3. RingBuffer — `audio`
- **계약**: single-writer/multi-reader. `Append(pcm, streamTs)`, `ReadRange(start, end, allowPartial) → ([]float32 or nil)`. overwrite 허용. capacity 초과 write 시 마지막 capacity만 정렬 보존. 항상 복사본 반환.
- **Go 접근**: `[]float32`(또는 `[][]float32` 채널별) 고정 링 + `totalWritten int64`(절대 카운터) + `streamStartTs float64` + `sync.RWMutex`. 모듈로 인덱싱, wrap 시 2구간 copy.
- **리스크**: (a) ts↔샘플 반올림을 Python `int(round(...))`와 비트 동일하게. (b) `ReadRange`의 `nil`/partial 반환 규칙이 SED resync 동작(§C6)과 직결 → 정확히 복제. (c) 다채널 레이아웃((frames,channels)) 결정: interleaved `[]float32` vs `[][]float32`. mono 기본이므로 `[]float32` + stride 방식 권장.

### C4. Event Detection 순수 로직 — `detect` (최우선·최복잡)
- **계약**: EMA + peak-hold, per-class FSM(IDLE→ONSET→ACTIVE→DECAY, 히스테리시스+hold+latch), aggregate severity FSM(상승 즉시/하강 hold), 그리고 보조 메커니즘 전체: subpattern bonus, cooccur latch, repeat tracker, level gate, level residual, sustained escalation, soft policy, emergency confirm, score influence. 카테고리 내부 MAX·카테고리 간 SUM. (python_dev_status.md §5)
- **Go 접근**: 스레딩 0. 순수 struct + 메서드.
  - `type Detector struct{...}`; `func (d *Detector) ProcessScores(scores map[string]float64, streamTs float64, rmsDbfs *float64) ([]ClassTransition, *SeverityTransition)`.
  - 상태 상수: `ClassState`, `SeverityLevel` (Go `iota` + `String()`), `stateRank`/`stateMultiplier` 맵을 Python 값 그대로.
  - `EmaTracker`, `ClassFsm`, `AggregateFsm`, `repeatTracker` 각각 struct.
  - 설정: frozen dataclass → 불변 struct(값 전달). YAML 로더는 `gopkg.in/yaml.v3` + `defaults` deep-merge 재현.
- **리스크**: **부동소수 연산 순서**가 전이 결과를 좌우. EMA(`α·raw+(1-α)·prev`), peak-hold(`max(raw,peak·γ)`), signal=`max(smoothed,peak)`, contrib 곱셈 순서(`weight·mult·scoreFactor·escMult`)를 Python과 동일 순서로. YAML defaults 병합 규칙, tier 정렬(after_steps 오름차순)까지 복제. **가장 먼저 골든 대조할 것.**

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
- **계약**: `build_runtime(settings) → Wiring`(RingBuffer + 큐 5종 + bus + metrics + stop). 예외→SystemEvent(THREAD_DIED) 승격, crash 금지. SystemEventKind 4종(AUDIO_ERROR/FATAL, THREAD_DIED, QUEUE_FULL).
- **Go 접근**: `type Wiring struct{...}` + `func Build(cfg config.Settings) *Wiring`. goroutine 러너 `func Go(ctx, name, fn)` 가 `recover()`로 THREAD_DIED 이벤트 발행. `context.WithCancel`로 stop. `SystemEvent` struct + 버스는 DROP_OLD 채널.
- **리스크**: Supervisor는 미구현이므로 이벤트 소비자를 어디에 둘지 최소 정의(로그/종료 판단)만. 과설계 금지.

### C9. 오디오 입력 — `audio`
- **계약**: `AudioSource.start(onBlock)/stop()`, onBlock(pcm, streamTs). 입력 스레드: append + backoff retry(max 5, base 0.25s, max 5s) + AUDIO_FATAL.
- **Go 접근**: `type Source interface{ Start(onBlock func(pcm []float32, ts float64)) error; Stop() error }`. 라이브 캡처는 `malgo`(miniaudio) 등 결정 필요. 파일 리플레이 소스를 먼저(테스트/parity용).
- **리스크**: 캡처 라이브러리 선택은 P2. Phase 1은 파일 리플레이로 충분.

---

## 4. 포팅 순서 & 마일스톤

순수 로직·검증 쉬운 것부터. 각 단계는 **산출물 + 검증**을 함께 낸다.

| 단계 | 대상 | 산출물 | 검증 |
|---|---|---|---|
| **M0** | 스캐폴드(완료) + 공용 타입 | go.mod, 패키지, `ClassState`/`SeverityLevel`/stream_ts 타입 | `go build ./...` |
| **M1** | C2 큐/드롭 + C8 metrics/event 골격 | `rt.Queue[T]`, `DropPolicy`, metrics, SystemEvent | 단위 테스트: 드롭 카운트/정책 동등 |
| **M2** | C3 RingBuffer | `audio.RingBuffer` | 단위 테스트: append/wrap/overwrite/ReadRange nil·partial |
| **M3** | C4 Event Detection + 설정 + YAML | `detect.Detector`, config structs, YAML 로더 | **골든 대조**: `smoke_phase4_event_detection.py` 출력 시퀀스 |
| **M4** | C5 메시지 + C6 SED 루프 (+DummyModel) | `msg.*`, `sed.Run` | 결정적 fake audio로 sed_score 발행 확인 |
| **M5** | C8 wiring + context 종료 + C9 파일 리플레이 소스 | `rt.Wiring`, `rt.Go`, `audio` file source | end-to-end(모델 없이) 파이프라인 기동/종료 |
| **M6** | C7 ONNX CPU 백엔드 | `sed/onnx` | **골든 대조**: `smoke_phase3_file_sed_onnx.py` class_scores/이벤트 |
| **M7** | cmd 스모크 러너 | `cmd/acu-sed-smoke` | 파일 입력 → 이벤트 출력 재현 |

의존 방향: `config`/`msg` ← `rt` ← `audio`/`sed`/`detect` ← `cmd`. 순환 없음.

---

## 5. Parity 검증 전략

- **골든 출력원**: `Python/src/scripts/smoke_phase4_event_detection.py`(모델 없이 결정적 — detect 검증), `smoke_phase3_file_sed_onnx.py`(파일 리플레이 — SED+ONNX 검증).
- **방법**: 동일 결정적 입력에 대해 Python이 발행하는 메시지 시퀀스(class_event/severity_change의 상태 전이, sed_score의 class_scores)를 JSON으로 덤프 → `testdata/`에 fixture로 저장 → Go 결과와 비교.
- **비교 기준**: "완전 비트 일치"가 아니라 **상태 전이 시퀀스 동등**과 수치 허용오차(예: score ±1e-4). FSM 전이 타이밍(어느 프레임에서 ONSET/ACTIVE/severity 변화)은 정확히 일치해야 함.
- **우선 검증**: M3(detect)가 가장 먼저·가장 엄격하게. 여기서 어긋나면 이후 전부 어긋난다.

---

## 6. 착수 전 결정 필요 사항 (사용자 확인)

1. **ONNX 런타임 바인딩**: `onnxruntime_go`(순수 바인딩) vs CGO 직접 vs 외부 프로세스. 타깃(Linux/RTOS, NPU 여부)에 따라.
2. **오디오 캡처 라이브러리**: 라이브 입력용(malgo/portaudio 등). Phase 1은 파일 리플레이면 보류 가능.
3. **다채널 PCM 레이아웃**: interleaved `[]float32` vs `[][]float32`. mono 기본이면 전자 권장.
4. **YAML 라이브러리**: `gopkg.in/yaml.v3` 사용 확정 여부(defaults deep-merge 재현 필요).
5. **golden fixture 생성 시점**: Python smoke 스크립트를 실제 실행해 fixture를 뽑을 환경(onnxruntime 설치)이 준비되는지.

이 결정들은 M1 착수 전까지 확정하면 되고, RKNN/ASR 착수 시점은 CLAUDE.md 규칙대로 Phase 1 안정화 후 별도 확인한다.
