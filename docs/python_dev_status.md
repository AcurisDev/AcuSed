# Python 구현 현황 (Go 포팅 기준 문서)

이 문서는 **실제 소스 코드(`Python/src/acu_sed/`, `Python/src/scripts/`)를 직접 분석한 결과**를 기준으로,
Go 포팅에 필요한 "현재 진짜로 구현되어 있는 것"을 정리한다.

- 작성 기준: **코드가 SSoT.** `Python/src/docs/`의 PRD/plan/todo/module_summary는 참조하되, 코드와 어긋나는 부분은 "문서↔구현 불일치"(§10)에 별도 기록했다.
- 목적: Go 포팅 시 문서만 보고 착각하지 않도록, 실제 구현된 계약·로직·자산·미구현 영역을 명확히 구분한다.
- 분석 대상 코드 규모: `acu_sed` 약 5,466 LOC (26개 모듈), `scripts` 약 6,914 LOC (19개).

> ⚠️ 핵심 요지: 문서(PRD/plan/todo)는 **Speech FSM + Segment Extractor + ZeroMQ** 중심으로 서술되어 있으나,
> 실제로 구현·동작하는 것은 **SED 스트리밍 + (Non-speech) Event Detection severity 엔진 + ONNX/RKNN 백엔드 + ASR** 이다.
> Speech FSM / Segment Extractor / ZeroMQ / Supervisor는 **코드에 존재하지 않는다.**

---

## 1. 구현 상태 한눈에

| 영역 | 모듈 | 상태 | 포팅 우선순위 | 비고 |
|---|---|---|---|---|
| 런타임 설정 | `config.py` (`Settings`) | ✅ 완성 | P1 | frozen dataclass, 순수 값 컨테이너 |
| 런타임 배선 | `runtime_wiring.py` (`build_runtime`) | ✅ 완성 | P1 | 큐 6종 + RingBuffer + bus + metrics 조립 |
| 큐/드롭 정책 | `queues.py` (`BoundedDropQueue`) | ✅ 완성 | P1 | DROP_OLD/DROP_NEW, non-blocking |
| 메트릭 | `metrics.py` | ✅ 완성 | P1 | drop 카운터만 |
| 시스템 이벤트 | `events.py`, `system_bus.py` | ✅ 완성 | P1 | 4종 kind, 버스는 내부적으로 큐 |
| 메시지 스키마 | `messages.py`, `types.py` | ⚠️ 부분/불일치 | P1 | 정의된 타입 ≠ 실제 발행 타입 (§6) |
| 스레드 런너 | `threading_runtime.py` (`ManagedThread`) | ✅ 완성 | P1 | 예외→SystemEvent 승격. **전체 조립 러너 없음** |
| RingBuffer | `ring_buffer.py` | ✅ 완성 | P1 | single-writer/multi-reader, overwrite, range read |
| 오디오 레벨 | `audio_levels.py` | ✅ 완성 | P1 | peak/rms/dBFS |
| SED 루프 | `threads/sed_thread.py` | ✅ 완성 | P1 | sliding window + resync + lag |
| SED 모델 IF | `sed_model.py` | ✅ 완성 | P1 | Protocol + DummySedModel |
| Event Detection | `event_detection.py` | ✅ 완성(고도화) | **P1(핵심)** | 문서보다 훨씬 복잡 (§5) |
| Event Det. 설정 | `event_detection_config.py` | ✅ 완성 | P1 | 다수 서브 config + YAML 로더 |
| Event Det. 스레드 | `threads/event_detection_thread.py` | ✅ 완성 | P1 | sed_score 소비 → 메시지 발행 |
| ONNX 백엔드 | `sed_model_onnx.py` | ✅ 완성 | P1 | waveform / log-mel 2종 |
| 오디오 소스 | `audio_source.py` | ✅ 완성(선택적 dep) | P2 | sounddevice 래퍼 |
| 오디오 입력 스레드 | `threads/audio_input_thread.py` | ✅ 완성 | P2 | backoff retry, AUDIO_FATAL |
| log-mel 프런트엔드 | `logmel_frontend.py` | ✅ 완성(복잡) | P2/유예 | 수치 exact 이식 리스크 |
| RKNN 백엔드 | `sed_model_rknn.py` | ✅ 완성(HW 의존) | 유예 | rknnlite, /dev/rknpu 필요 |
| ASR | `asr_*.py`, `threads/asr_thread.py` | ✅ 구현됨 | 유예 | 전처리 의존 큼, 별도 워크스트림 |
| Speech FSM | — | ❌ 미구현 | N/A | 문서에만 존재 |
| Segment Extractor | — | ❌ 미구현 | N/A | 문서에만 존재 |
| ZeroMQ / KWS 알림 | — | ❌ 미구현 | N/A | 문서에만 존재 |
| Supervisor 스레드 | — | ❌ 미구현 | N/A | ManagedThread만 존재 |
| 통합 러너/main | — | ❌ 미구현 | N/A | smoke 스크립트가 각자 조립 |

상태 범례: ✅ 구현·동작 / ⚠️ 부분 또는 불일치 있음 / ❌ 미구현(문서에만 있음).
우선순위: **P1** = Phase 1 포팅 대상(순수 로직·계약), **P2** = 라이브/파일 입력 단계, **유예** = 후속(HW/전처리 의존).

---

## 2. 실제 데이터 플로우 (구현된 것만)

```text
AudioSource(sounddevice)            [audio_source.py, 선택적]
      │ (pcm, stream_ts) 콜백
      ▼
Audio Input Thread ──append()──►  RingBuffer  [ring_buffer.py]
[audio_input_thread.py]              │  (16kHz mono float32, overwrite, stream_ts timebase)
                                     │ read_range(window_start, window_end)
                                     ▼
                          SED Thread  [sed_thread.py]
                          - sliding window(0.96s)/hop(0.48s)
                          - model.predict() → class_scores(dict)
                          - audio levels 계산, lag_s 계산
                          - normalize_message("sed_score")
                                     │ put_nowait → sed_score_queue (DROP_OLD)
                                     ▼
                    Event Detection Thread  [event_detection_thread.py]
                    - EventDetector.process_scores()  [event_detection.py]
                    - EMA + peak-hold + per-class FSM + aggregate severity FSM
                                     │ put_nowait → event_output_queue (DROP_OLD)
                                     ▼
                    발행 메시지: class_event / severity_change / severity_status / yamnet_scores
                                     │ (speech 카테고리면) → asr_trigger_queue
                                     ▼
                          ASR Thread  [asr_thread.py]  (구현됨, 선택적)
                                     │ → asr_output_queue : asr_result
```

- **오디오는 큐로 흐르지 않는다.** 오직 RingBuffer로만 공유(PRD/DEC-001 준수, 코드에서 확인됨).
- SED 모델은 `SedModel` Protocol(`predict(pcm, sample_rate_hz) -> dict[str,float]`) 하나로 추상화되어 있고, ONNX/RKNN/Dummy가 이를 구현.
- 스레드 간 직접 호출 없음. 전부 큐/RingBuffer 경유(코드에서 확인됨).
- **전체를 한 번에 기동하는 통합 러너는 없다.** 각 `scripts/smoke_*.py`가 필요한 스레드만 조립해 실행한다.

---

## 3. 런타임 코어 (P1 — 최우선 포팅 대상)

### 3.1 `Settings` — `config.py`
frozen dataclass, 순수 값 컨테이너. 실제 필드(기본값):

| 필드 | 기본값 | 의미 |
|---|---|---|
| `sed_score_queue_maxsize` | 64 | SED score 큐 |
| `event_output_queue_maxsize` | 256 | 이벤트 출력 큐 |
| `system_event_queue_maxsize` | 256 | 시스템 이벤트 큐 |
| `segment_cmd_queue_maxsize` | 512 | (미구현 소비자) 세그먼트 명령 큐 |
| `asr_trigger_queue_maxsize` | 16 | ASR 트리거 |
| `asr_output_queue_maxsize` | 64 | ASR 결과 |
| `thread_name_prefix` | `"acu_sed"` | — |
| `audio_sample_rate_hz` | 16000 | — |
| `audio_channels` | 1 | mono |
| `audio_dtype` | `"float32"` | — |
| `ring_buffer_seconds` | 10.0 | RingBuffer 용량 |
| `sed_window_seconds` | 0.96 | 윈도우(=15360 샘플 @16k) |
| `sed_hop_seconds` | 0.48 | 50% overlap |
| `sed_score_timestamp` | `"window_end"` | `window_end`\|`window_mid` |

> ⚠️ **윈도우 길이 불일치 주의**: `Settings.sed_window_seconds=0.96`(=15360 샘플)이지만, log-mel 프런트엔드의 YAMNet patch는 **15600 샘플(0.975s)**이다(§7.2). 모델 래퍼가 pad/trim으로 흡수한다. 포팅 시 두 값을 혼동하지 말 것.

### 3.2 `build_runtime(settings) -> RuntimeWiring` — `runtime_wiring.py`
공유 리소스 조립. 만드는 큐/정책(실제 코드 기준):

| 큐 | drop policy | full 시 SystemEvent |
|---|---|---|
| `sed_score_queue` | DROP_OLD (최신 유지) | 아니오 |
| `event_output_queue` | DROP_OLD | 아니오 |
| `segment_cmd_queue` | DROP_NEW (오래된 것 보존) | **예** (`emit_queue_full_event=True`) |
| `asr_trigger_queue` | DROP_OLD | 아니오 |
| `asr_output_queue` | DROP_OLD | 아니오 |
| `system_event_queue` | DROP_OLD (버스 내부) | 아니오 |

`RuntimeWiring`(frozen dataclass) 필드: `stop_event(threading.Event)`, `metrics`, `system_bus`, `ring_buffer`, 그리고 위 5개 큐. **`segment_cmd_queue`는 배선만 되어 있고 생산/소비 스레드가 없다.**

### 3.3 `BoundedDropQueue[T]` — `queues.py` (DEC-002 핵심)
- 내부적으로 `queue.Queue(maxsize)` 위에 non-blocking put + drop.
- `put_nowait(item, *, stream_ts, thread_name=None) -> bool`: 성공 True, 드롭 False.
- DROP_OLD: full이면 `get_nowait()`로 하나 버리고 재시도(경쟁 상황 방어 포함).
- DROP_NEW: 새 항목 드롭.
- `emit_queue_full_event=True`면 full 시 `SystemEventKind.QUEUE_FULL` 발행(콜백 있을 때).
- 드롭 시 `MetricsRegistry.inc_drop_old/new` 증가.
- **Go 이식 포인트**: buffered channel + `select { case ch<-x: default: drop }` 패턴. DROP_OLD는 "하나 빼고 넣기"를 원자적으로 흉내내야 함(mutex+len 또는 별도 goroutine).

### 3.4 시스템 이벤트 — `events.py` / `system_bus.py`
- `SystemEventKind`: `AUDIO_ERROR`, `AUDIO_FATAL`, `THREAD_DIED`, `QUEUE_FULL` (4종, 이게 전부).
- `SystemEvent(kind, stream_ts, detail: dict, thread_name)` frozen dataclass.
- `SystemEventBus`: 내부에 `BoundedDropQueue[SystemEvent]`(DROP_OLD). `emit()`, `try_get()`.

### 3.5 `ManagedThread` — `threading_runtime.py`
- `target(ThreadContext)` 실행, 예외 발생 시 재-raise하지 않고 `THREAD_DIED` SystemEvent 발행 후 프로세스 유지.
- `ThreadContext`는 `stop_event`만 보유.
- **Supervisor는 없다.** SystemEvent를 관측/판단하는 상위 로직 미구현.
- **Go 이식**: goroutine + `recover()` + `context.Context`(취소 = stop_event).

### 3.6 `MetricsRegistry` — `metrics.py`
`DropMetrics{dropped_new, dropped_old}`를 큐 이름별로 집계. `snapshot()`. Lock 보호. 그 외 메트릭 없음.

---

## 4. RingBuffer — `ring_buffer.py` (P1)

- `AudioFormat(sample_rate_hz, channels, dtype)` + `capacity_seconds`.
- 저장: `np.zeros((capacity_samples, channels))` 고정 크기. 최소 1초 보장.
- **절대 샘플 인덱스 기반**: `_total_samples_written` 단조 증가. `_stream_start_ts`는 **첫 append 시점의 stream_ts로 고정**되어 이후 ts↔샘플 변환의 기준.
  - `ts → abs_sample = round((ts - stream_start_ts) * sr)`
  - `abs_sample → ts = stream_start_ts + abs_sample/sr`
- `append(pcm(frames,channels), *, stream_ts)`:
  - shape/dtype 검증(dtype 다르면 astype). 모듈로 인덱스로 링에 기록.
  - wrap 및 **capacity 초과 쓰기**(frames ≥ capacity) 처리: 마지막 capacity 샘플만 정렬 유지하며 보존.
  - stream_ts는 첫 호출에만 start를 정의하고, 이후는 무시(순전히 샘플 카운트로 시간축 유지).
- `available_window() -> (oldest_ts, newest_ts) | None`.
- `read_range(start_ts, end_ts, *, allow_partial=False) -> ndarray | None`:
  - `end<=start`면 빈 배열. 데이터 없으면 None.
  - `allow_partial=False`: 요청 구간이 available을 벗어나면 None.
  - `allow_partial=True`: available과 교집합만 반환.
  - wrap 시 `np.concatenate`로 복원, 항상 `.copy()` 반환(리더 안전).
- 스레딩: 짧은 `threading.Lock`으로 메타/복사 보호(single-writer/multi-reader).

> **Go 이식 포인트**: `[]float32` 고정 링 + 절대 카운터 + `sync.RWMutex`. 부동소수 ts↔샘플 반올림 규칙(`round`)을 Python과 동일하게 맞춰야 parity 유지. `read_range`의 partial/None 반환 규칙이 SED resync 동작과 직결.

---

## 5. Event Detection — `event_detection.py` / `event_detection_config.py` (P1, 핵심·최복잡)

> **가장 중요한 발견**: 문서(module_summary/CLAUDE.md)는 "EMA + 단순 4상태 FSM"으로 서술하지만,
> 실제 구현은 여러 보조 메커니즘이 결합된 **훨씬 정교한 severity 엔진**이다. 이 로직 전체가 Go parity 대상이다.

### 5.1 순수 로직 구성요소 (스레딩 의존 없음, 단위 테스트 용이)

**`EmaTracker`** — 클래스별 EMA. 첫 값은 raw로 초기화, 이후 `α·raw + (1-α)·prev`.

**`ClassFsm`** — 종류별 FSM `IDLE → ONSET → ACTIVE → DECAY`. 단순 EMA 임계가 아니라:
- 입력 신호 = **`max(EMA smoothed, peak_hold)`**. `peak_hold = max(raw_eff, peak_hold·γ)` (γ 기본 0.85, 범위 벗어나면 0.85로 강제). 임펄스성 소리(총성/유리) 1프레임 피크 포착용.
- **subpattern bonus**(선택): anchor(해당 클래스 최근 활성) 구간에서 peer 클래스 점수 규칙(`any_of`, `min_score`, `weight`) 충족 시 raw에 bonus 가산/곱(mode additive|multiplicative), `bonus_cap` 제한, `min_rms_db` 게이트.
- 히스테리시스 임계: `onset/active/decay/idle_threshold`.
- 디바운싱: `onset_hold_steps`, `decay_hold_steps`(silence면 `decay_hold_scale`로 단축), `recent_latch_steps`(ONSET 진입 시 latch, IDLE 복귀 지연).
- `active_duration`: ACTIVE에서 증가, DECAY 유지, IDLE 리셋 → sustained escalation 입력.
- `onset_allowed`(레벨 게이트) False면 ONSET 진입 금지.
- 전이 시 `ClassFsmTransition`(label, category, prev/new state, smoothed, raw_eff, stream_ts) 반환.

**`AggregateFsm`** — 종합 severity `NORMAL → ATTENTION → WARNING → EMERGENCY`.
- **상승 즉시, 하강은 `hold_steps` 후**(히스테리시스). 하강 임계 별도(`normal/attention_down/warning_down`).
- `emergency_confirm_steps > 0`이면 WARNING→EMERGENCY에 연속 확인 스텝 요구(pending 카운터, threshold 미만이면 리셋).
- 전이 시 `SeverityTransition`(prev/new level, aggregate_score, active_categories, repeat_categories, stream_ts).

**`_RepeatTracker`** — 카테고리별 순환 버퍼로 최근 `window_steps` 내 ACTIVE hit ≥ `min_active_hits`면 repeat-confirmed, `repeat_latch_steps` 유지.

### 5.2 `EventDetector.process_scores(class_scores, stream_ts, *, rms_dbfs=None)` 프레임 처리 순서
1. **레벨 게이트(전역)**: `rms_dbfs`로 `weight`(score 감쇠), `onset_allowed`, `silence` 판정 → `decay_hold_scale`.
2. **co-occur latch(카테고리)**: 같은 카테고리에서 `score_threshold` 이상 라벨 수 ≥ `min_labels`면 카테고리 증거 latch 연장 → 소속 클래스 latch로 전파.
3. **가중 점수**: `weighted = class_score · weight`.
4. **level_residual 합성 점수**: `mode="level_residual"` 카테고리의 가상 라벨에 `level_factor·(1-max_known)` 부여(큰 소리인데 알려진 클래스 아님 처리).
5. **per-class FSM step** → 전이 수집.
6. **카테고리별 best state/best fsm** 산출(`_STATE_RANK`: IDLE<ONSET<DECAY<ACTIVE).
7. **repeat tracking** 갱신.
8. **aggregate score 계산**:
   `contrib = severity_weight · state_multiplier · score_factor · escalation_mult`
   - `state_multiplier` = {IDLE:0, ONSET:0.5, ACTIVE:1.0, DECAY:0.25}. repeat 확정이면 최소 1.0로 상향.
   - `score_factor = (1-score_influence) + score_influence·smoothed` (score_influence>0일 때).
   - `escalation_mult`: `sustained_escalation` tier(`after_steps`,`multiplier`), active_duration 기준.
   - `soft_policy.no_confirm_alone`: soft-only 활동만 있으면 aggregate를 WARNING 임계 미만으로 캡.
   - **카테고리 내부는 MAX(best 1개만 기여), 카테고리 간은 SUM(누적).**
9. `AggregateFsm.step()` → severity 전이 반환.

`get_snapshot()`은 현재 severity/aggregate/repeat/비-IDLE 클래스 상태(state, smoothed, peak_hold, active_duration, category)를 dict로 반환(모니터링/status 메시지용, aggregate를 재계산).

### 5.3 설정 구조 — `event_detection_config.py` (전부 frozen dataclass)
- `ClassSpec`: label, ema_alpha(0.30), peak_hold_gamma(0.85), onset/active/decay/idle_threshold(0.40/0.55/0.30/0.20), onset_hold_steps(1), decay_hold_steps(2), recent_latch_steps(10), `subpattern_bonus`.
- `SubpatternBonusConfig` + `SubpatternRule(any_of, min_score, weight)`.
- `RepeatConfig`, `SustainedEscalationConfig`+`Tier`, `LevelResidualConfig`, `SoftPolicyConfig`, `CooccurLatchConfig`.
- `CategorySpec`: name, severity_weight, classes, mode("normal"|"level_residual"), level_residual, repeat, soft_policy, cooccur_latch, sustained_escalation.
- `LevelGateConfig`: min_rms_db_for_onset(-55), silence_rms_db(-60), weight_lmin/lmax_db(-55/-18), silence_decay_hold_scale(0.5), `score_weight()` 선형 매핑.
- `AggregateFsmConfig`: attention/warning/emergency_threshold(1.0/2.0/3.0), normal/attention_down/warning_down(0.5/1.0/2.0), hold_steps(6), emergency_confirm_steps(0), score_influence(0.0).
- `EventDetectionConfig`: categories, aggregate, level_gate, poll_timeout_s(0.5), emit_class_events(True), emit_severity_events(True), enable_fsm_transition_logs(True).
- **YAML I/O**: `load_config_from_yaml()`/`save_config_to_yaml()`. `defaults:` 블록이 있으면 카테고리/클래스에 deep-merge 후 override(`_category_spec_from_dict_with_defaults`). YAML 없는 필드는 dataclass 기본값.
- **프리셋**: `default_emergency_categories()` = **7개 카테고리**(siren/alarm/gunshot_explosion/human_distress/glass_break/horn/thunder, 약 30클래스). ↔ **실제 `configs/event_detection.yaml`은 35개 카테고리**로 훨씬 방대(§12). 코드 프리셋과 운영 YAML이 다르다.

> **Go 이식 포인트**: 이 모듈은 외부 의존이 거의 없어 **가장 먼저·가장 검증하기 쉬운 parity 대상**. 부동소수 연산 순서(EMA, peak-hold, contrib 곱셈 순서)와 상태 랭크/멀티플라이어 상수를 정확히 복제해야 동일 전이가 나온다. YAML 로더의 defaults deep-merge 규칙도 이식 필요.

### 5.4 Event Detection 스레드 — `threads/event_detection_thread.py`
- `sed_score_queue`에서 `get_nowait()`. 비면 `stop_event.wait(poll_timeout_s)`로 협조적 종료.
- `type != "sed_score"`면 skip. `class_scores`, `rms_dbfs` 추출 → `detector.process_scores()`.
- 발행 메시지(모두 `normalize_message` 경유 → `event_output_queue`):
  - `class_event` (emit_class_events 시, 전이마다)
  - `severity_change` (emit_severity_events + 전이 시). **`repeat_categories` 필드 포함** (messages.py 정의엔 없음 — §6).
  - `severity_status` (emit_severity_events, level != NORMAL 프레임마다, snapshot 기반)
  - `yamnet_scores` (매 프레임 top-8 raw score). **messages.py에 스키마 미정의** (§6).
  - speech 카테고리(`asr_trigger_category="human_speech"`) class_event는 `asr_trigger_queue`로도 전달.
- 예외 시 `THREAD_DIED` 발행 후 계속. `max_steps`로 smoke test 종료 지원. `detector_holder`로 detector 외부 노출.

---

## 6. 메시지 스키마 실제 vs 정의 — `messages.py`

공통 필드(DEC-003): `type`, `schema_version`(=1), `stream_ts`. `normalize_message(msg, *, msg_type, stream_ts)`는 `set_if_absent`로 **없을 때만** 채움(호출자가 준 값 우선). snake_case.

| 메시지 type | messages.py 정의 | 실제 발행? | 발행 위치 |
|---|---|---|---|
| `sed_score` | ✅ `SedScoreMessage` | ✅ | sed_thread |
| `class_event` | ✅ `ClassEventMessage` | ✅ | event_detection_thread |
| `severity_change` | ✅ `SeverityChangeMessage` | ✅ (단, `repeat_categories` 추가 필드) | event_detection_thread |
| `severity_status` | ✅ `SeverityStatusMessage` | ✅ | event_detection_thread |
| `asr_result` | ✅ `AsrResultMessage` | ✅ | asr_thread |
| `system_event` | ✅ `SystemEventMessage` | ✅ | 각 스레드/버스 |
| `yamnet_scores` | ❌ **미정의** | ✅ 발행됨 | event_detection_thread |
| `segment_cmd` | ✅ `SegmentCmd` | ❌ 생산자 없음 | (미구현) |
| `event` | ✅ `EventMessage` | ❌ 생산자 없음 | (미구현, DEC-005 관련) |

`SedScoreMessage` 실제 필드: `window_start_ts`, `window_end_ts`, `peak`, `rms`, `peak_dbfs`, `rms_dbfs`, `class_scores(dict)`, `lag_s`.

> **Go 이식 포인트**: JSON 직렬화 dict 계약을 그대로 유지. 정의(messages.py)만 믿지 말고 **실제 발행 타입**(`yamnet_scores` 포함, `severity_change.repeat_categories` 포함)을 기준으로 struct 설계. `segment_cmd`/`event`는 미구현이므로 Phase 1 포팅 제외.

---

## 7. 모델 백엔드 & 프런트엔드

### 7.1 SED 모델 인터페이스 — `sed_model.py`
- `SedModel` Protocol: `predict(pcm: (frames,channels) float32, *, sample_rate_hz) -> dict[str,float]`.
- `DummySedModel`: 항상 `{class_name: 0.0}` (배선/테스트용).

### 7.2 ONNX 백엔드 — `sed_model_onnx.py` (P1 기준선)
- `OnnxYamnetConfig`(waveform 입력): model_path, class_map_path, providers(`CPUExecutionProvider`), expected_sample_rate_hz(16000), `expected_num_samples`(pad/trim 대상), `force_batch_dim`, `aggregation`("max"|"mean").
- `OnnxYamnetSedModel`: onnxruntime 세션 로드, class map(CSV `display_name`) 로드, waveform 준비(mono화·pad/trim), `(N,)` 또는 `(1,N)` feed(force_batch_dim/실패 시 재시도), 출력 텐서에서 score 선택 후 시간축 aggregate(max/mean) → `{label: score}`.
- `OnnxYamnetLogMelSedModel`(log-mel 입력): CNN-only 모델 + `frontend_model_path`(상수 로딩용) + log-mel을 Python에서 계산해 `(96,64)` 또는 `(1,96,64)`로 feed. `streaming_hop_seconds`(0.48).
- onnxruntime 미설치 시 import 단계에서 `ort=None` → 사용 시 런타임 에러.

> **Go 이식 포인트**: onnxruntime-go(또는 CGO 바인딩)로 CPU inference. **입출력 텐서 rank/aggregation 규칙**(1/2/3D 정규화 → (T,C) → axis=0 max/mean)과 pad/trim, class map CSV 파싱을 동일하게. 이것이 parity 측정 기준선.

### 7.3 log-mel 프런트엔드 — `logmel_frontend.py` (P2 / 수치 이식 유예 후보)
- `YamnetFrontendConfig`: patch_samples **15600**(0.975s), stft_frame_length 400, stft_frame_step 160, fft_length 512, mel_bins 64, `log(mel + 1e-3)`.
- waveform ONNX에서 window/RFFT/mel 상수 추출(`_load_weights`), 두 백엔드: **`fft`(기본, numpy FFT)** / `matmul`(내보낸 상수 행렬), `ACU_LOGMEL_BACKEND`로 선택.
- **dtype(실측)**: 프레임/윈도우/패딩은 float32. `fft` 백엔드 `np.fft.rfft(float32)`→complex64, `abs`→float32. `matmul` 백엔드도 float32. → **float32 end-to-end**(float64 개입 없음). 입력 웨이브폼도 float32 [-1,1] = FFT 입력 포맷이며, 이것이 RingBuffer/엔진 고정 포맷과 동일.
- `YamnetLogMelStreamer`(스트리밍, 겹치는 프레임 재사용), `stats()`.
- Conda/C++ ABI 회피 로직(`_prefer_conda_libs_for_cpp_extensions`) 포함 — 환경 의존.
- 재사용 자산: `scripts/yamnet_logmel_standalone.py`(단일 파일, NumPy만 필요) + `models/yamnet_frontend_constants_16k_15600_96x64.npz`.

> **Go 이식 리스크**: 수치 exact parity가 중요하지만 구현 리스크 큼. 문서 권고대로 **초기엔 waveform-input ONNX 우선**, log-mel은 별도 검증 단계로 분리. Go FFT(gonum 등) vs numpy FFT 미세 차이 주의.

### 7.4 RKNN 백엔드 — `sed_model_rknn.py` (유예)
- `RknnYamnetLogMelConfig`: model_path(RKNN), frontend_model_path(상수), core_mask, force_batch_dim, streaming_hop_seconds. log-mel `(96,64)`/`(1,96,64)` 입력.
- `RKNNLite`(rknn-toolkit-lite2) 런타임, `/dev/rknpu*` 필요. 미설치 시 `RKNNLite=None`.

> **Go 이식**: Rockchip NPU는 cgo/래퍼 필요 가능성. Phase 1 제외. CPU ONNX parity 확보 후 착수.

---

## 8. 오디오 입력 (P2)

### 8.1 `audio_source.py`
- `AudioSource` Protocol: `start(on_block)`, `stop()`. `on_block(pcm, stream_ts)` 콜백.
- `SoundDeviceConfig`(sample_rate, channels, dtype, block_size 1024, device).
- `SoundDeviceSource`: sounddevice 선택적 import(없으면 ImportError). 콜백에서 `stream_ts = monotonic - t0`만 계산해 전달(블로킹 금지).

### 8.2 `threads/audio_input_thread.py`
- `run_audio_input_thread(ctx, *, ring_buffer, source, on_system_event, retry, thread_name)`.
- `on_block`: pcm 1D면 `(-1,1)` reshape 후 `ring_buffer.append`. 예외는 `AUDIO_ERROR`(비치명)로 보고하고 계속.
- `source.start()` 실패 시 **exponential backoff retry**(`RetryPolicy`: max_retries 5, base 0.25s, max 5s). 초과 시 `AUDIO_FATAL` 후 종료.
- `finally`에서 `source.stop()`.

> **Go 이식**: 오디오 캡처는 OS/드라이버 의존. Go에선 별도 캡처 라이브러리(malgo/portaudio) 또는 파일 리플레이. 콜백→RingBuffer append 계약과 backoff/AUDIO_FATAL 정책만 보존.

---

## 9. ASR (유예 — 별도 워크스트림)

- `asr_config.py`: `AsrConfig`, `AsrPreprocessConfig`.
- `asr_model.py`: `AsrModel` Protocol(`transcribe`), `DummyAsrModel`, `OnnxNemoAsrConfig`/`OnnxNemoAsrModel`(NeMo 계열 ONNX + mel feature + CTC greedy + softmax). `AsrResult(text, language, confidence, ...)`.
- `asr_preprocess.py`: noise gate, peak normalize, silence trim, mel feature (`preprocess_for_asr`).
- `threads/asr_thread.py`(525 LOC): `asr_trigger_queue` 소비 → RingBuffer에서 speech 구간 읽어 전처리·추론 → `asr_result` 발행. 내부 상태기계(`_AsrState`), 디버그 wav 저장.
- 발행: `asr_result` (messages.py 정의됨).

> **Go 이식**: 전처리 의존(librosa/torchaudio류 수치) 큼. 문서 방침대로 Phase 1 제외, SED/Event 엔진 안정화 후 독립 착수.

---

## 10. 문서 ↔ 실제 구현 불일치 (포팅 시 반드시 인지)

1. **Speech FSM Thread(문서 Phase 4)**: PRD/plan/todo는 IDLE/SPEECH_CANDIDATE/SPEECH_ACTIVE/SILENCE_CANDIDATE FSM과 `segment_cmd` 생산을 상세히 서술하지만 **코드에 없음.**
2. **Segment Extractor + ZeroMQ(문서 Phase 6)**: `.tmp→rename` wav 생성, ZeroMQ PUSH 모두 **미구현.** `segment_cmd_queue`는 배선만 되어 소비자 없음.
3. **Supervisor(문서 Phase 7)**: `ManagedThread`(예외→SystemEvent)만 존재. SystemEvent를 소비/판단하는 Supervisor·graceful shutdown 오케스트레이션은 **미구현.** 각 smoke 스크립트가 stop_event를 직접 관리.
4. **Phase 번호 혼선**: 문서상 Phase 5 = "Non-speech Event Analyzer"지만, 실제 코드/스크립트에선 이 기능이 **`smoke_phase4_event_detection.py`(Phase 4)**로 구현됨. 그리고 **`smoke_phase5_asr.py`(Phase 5) = ASR**. 문서의 phase 매핑과 스크립트 번호가 다르다.
5. **Event Detection 복잡도**: module_summary/CLAUDE.md의 "EMA + 단순 FSM" 설명은 실제(peak-hold, subpattern bonus, cooccur latch, repeat tracker, level residual, level gate, sustained escalation, soft policy, emergency confirm, score influence)를 **크게 과소 서술.** §5가 실제 기준.
6. **메시지**: `yamnet_scores`는 발행되지만 messages.py 미정의. `severity_change`는 정의에 없는 `repeat_categories`를 실제로 포함. `event`/`segment_cmd`는 정의만 있고 생산자 없음(§6).
7. **카테고리 프리셋 vs 운영 YAML**: 코드 `default_emergency_categories()`=7개 ↔ `configs/event_detection.yaml`=35개. change_log의 "6 categories" 기록과도 다름(설정이 계속 진화 중). **운영 기준은 YAML.**
8. **윈도우 길이**: `Settings` 0.96s(15360) ↔ log-mel patch 0.975s(15600). 모델 래퍼가 흡수(§3.1).
9. **`iitp_model.onnx` + `iitp_model.labels.json`**: models/에 존재하나 acu_sed 코드에서 직접 참조 안 됨(별도/실험 모델로 추정). 포팅 범위 밖.

---

## 11. 실행 엔트리포인트 (실제 조립은 스크립트가 담당)

통합 러너가 없으므로, "실제로 어떻게 스레드를 조립·기동하는지"의 참조는 `scripts/`다.

| 스크립트 | 조립하는 것 | 용도 |
|---|---|---|
| `smoke_phase2_live_audio_input.py` | audio_input_thread + RingBuffer | 라이브 입력 확인 |
| `smoke_phase3_sed_thread.py` | sed_thread + Dummy/fake audio (deterministic) | SED 루프 계약 검증 (모델 불필요) |
| `smoke_phase3_sed_thread_onnx.py` | sed_thread + ONNX | SED+ONNX |
| `smoke_phase3_live_sed_onnx.py` (1038 LOC) | audio+sed(+event) 라이브 | 라이브 통합, `--enable-events`, `--backend onnx/rknn` |
| `smoke_phase3_file_sed_onnx.py` (1126 LOC) | 파일 리플레이 + sed(+event) | **deterministic replay 기반**, parity 검증에 유용 |
| `smoke_phase4_event_detection.py` (535 LOC) | event_detection (모델 불필요, 결정적) | **Event Detection parity 검증에 최적** |
| `smoke_phase5_asr.py` | asr_thread | ASR 확인 |
| 기타 | `make_*`(모델 생성), `bench/compare/check_*`(프로파일링), `analyze_pattern_logs.py`, `monitor_gui.py` | 도구 |

> **Go parity 착안점**: `smoke_phase4_event_detection.py`(모델 없이 결정적 입력)와 `smoke_phase3_file_sed_onnx.py`(파일 리플레이)가 **deterministic replay fixture 생성원**으로 가장 적합. Go 포팅 검증 시 이 경로의 Python 출력(class_event/severity_change 시퀀스)을 golden으로 삼는다.

---

## 12. 자산 (models / configs / class map)

- **class map**: `models/yamnet_class_map.csv`, 헤더 포함 522행 = **521 클래스**(`index,mid,display_name`). Event 설정의 `label`은 이 `display_name`과 정확히 일치해야 함(콤마 포함).
- **waveform ONNX**: `model.onnx`(동적 입력), `model_fixed_15360.onnx`, `model_fixed_b1_15360.onnx`, `model_fixed_b1_15360_outb1.onnx`.
- **log-mel 입력 ONNX**: `model_logmel_in_96x64.onnx`, `model_logmel_in_b1_96x64.onnx`.
- **RKNN**: `model_logmel_in_96x64.rknn`(int8), `_fp16.rknn`, `_op19.rknn`.
- **프런트엔드 상수**: `yamnet_frontend_constants_16k_15600_96x64.npz`.
- **운영 이벤트 설정**: `configs/event_detection.yaml`(35 카테고리), 참고본 `event_detection org.yaml`/`copy.yaml`.
- **별도 모델**(범위 밖): `iitp_model.onnx`, `iitp_model.labels.json`.

---

## 13. Go 포팅 관점 요약 (실제 구현 기준 우선순위)

1. **P1 순수 로직 먼저**: `queues`(drop policy) → `ring_buffer` → `event_detection`(+config/YAML) → `messages`. 외부 의존 없어 단위 테스트로 parity 확보 쉬움.
2. **P1 런타임 계약**: `Settings`/`build_runtime`/`system_bus`/`metrics`/`ManagedThread` → `sed_thread` 루프.
3. **기준선 백엔드**: waveform-input **ONNX CPU**(`OnnxYamnetSedModel`)를 먼저. log-mel/RKNN/ASR은 유예.
4. **검증 자산**: `smoke_phase4_event_detection.py`, `smoke_phase3_file_sed_onnx.py`로 golden 출력 생성 → Go 결과와 상태 전이/메시지 시퀀스 비교.
5. **미구현은 포팅이 아니라 신규 구현**: Speech FSM / Segment Extractor / ZeroMQ / Supervisor는 Go에서 새로 설계(문서 참조하되 "포팅"으로 다루지 말 것).
6. **parity 리스크 지점**: 부동소수 연산 순서(EMA/peak-hold/aggregate contrib), ts↔샘플 반올림, ONNX 출력 aggregation, YAML defaults deep-merge, DROP_OLD 원자성.

---

*이 문서는 소스 코드 직접 분석(2026-07-01 기준)으로 작성되었으며, `Python/src/docs/`의 서술과 코드가 어긋나는 경우 코드를 정본으로 한다.*
