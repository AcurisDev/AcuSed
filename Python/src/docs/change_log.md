# Change Log

## 2026-03-11: OnnxNemoAsrModel 추론 로직 구현 (NeMo KWS ONNX)

### 배경

Phase 5에서 스켈레톤으로 남겨두었던 `OnnxNemoAsrModel.transcribe()`에 실제 ONNX 추론 로직을 구현.
참조 프로젝트(`bongu/iitp_server/onnx_server.py`)의 NeMo KWS 추론 파이프라인을 분석하여 동일한
전처리/추론/후처리를 적용.

### 모델 정보

- **모델 타입:** NeMo KWS (Keyword Spotting) — 503개 한국어 키워드 분류
- **모델 파일:** `models/iitp_model.onnx`
- **라벨 파일:** `models/iitp_model.labels.json` (sidecar, 모델과 같은 디렉토리)
- **도메인:** 긴급 신고(112/119), 인터컴 제어, 장비 상태, 공정 관리, 의료 용어 등

### 변경 파일

| 파일 | 변경 내용 |
|------|----------|
| `acu_sed/asr_model.py` | `OnnxNemoAsrModel.transcribe()` 구현 + mel-spectrogram 전처리 함수 추가 |
| `README.md` | ASR 모델 설정 상세, 추론 파이프라인 다이어그램, 프로그래밍 사용법 추가 |
| `docs/change_log.md` | 본 항목 |

### 구현 상세

**추론 파이프라인:**

```text
PCM float32 mono 16kHz
    ↓
Pre-emphasis (α=0.97)
    ↓
Mel-spectrogram (64 mel bins, win=320, hop=160, Hann window, Slaney norm)
    ↓
Log scaling (guard=2^-24)
    ↓
Per-frequency z-score normalization
    ↓
ONNX Inference
  Input: processed_signal [1, 64, T], processed_signal_length [1]
  Output: logits [1, 503]
    ↓
Softmax → Top-K → Label mapping
```

**신규 내부 함수 (`acu_sed/asr_model.py`):**

| 함수 | 설명 |
|------|------|
| `_compute_mel_features(wav, sample_rate)` | Log-mel spectrogram + per-freq z-score 정규화. torchaudio 우선, librosa fallback |
| `_softmax(logits)` | Numerically stable softmax |
| `_next_pow2(n)` | FFT 크기 계산용 |

**전처리 파라미터 (NeMo 학습 설정과 동일):**

| 파라미터 | 값 | 설명 |
|----------|------|------|
| `_PREEMPH` | 0.97 | Pre-emphasis 계수 |
| `_WIN_LENGTH` | 320 | 20ms @ 16kHz |
| `_HOP_LENGTH` | 160 | 10ms @ 16kHz |
| `_N_MELS` | 64 | Mel filter bank 수 |
| `_LOG_ZERO_GUARD` | 2^-24 | Log(0) 방지 |
| `_MEL_NORM` | "slaney" | Mel filter 정규화 방식 |

**`OnnxNemoAsrConfig` 변경:**

| 필드 | 이전 | 이후 |
|------|------|------|
| `model_path` 기본값 | `models/asr_model.onnx` | `models/iitp_model.onnx` |
| `labels_path` | (없음) | `Optional[Path]`, sidecar 자동 탐색 |
| `top_k` | (없음) | `int = 3`, 상위 K개 결과 |
| `confidence_threshold` | (없음) | `float = 0.0`, 미만 시 "unknown" 반환 |

**`AsrResult` 출력 형식:**

- `text`: `"살려주세요 | top3: 살려주세요(0.823), 도와주세요(0.045), 살려줘(0.032)"`
- `confidence`: top-1 확률 (0.0~1.0)
- `language`: `"ko"`
- `duration_s`: 입력 오디오 길이 (초)

### 의존성

mel-spectrogram 전처리:

- **우선:** `torch` + `torchaudio` (정확도 높음)
- **fallback:** `librosa` (torch 미설치 시 자동 전환)

### 검증

```bash
# 무음 입력 테스트 (낮은 confidence 정상)
python -c "
from acu_sed.asr_model import OnnxNemoAsrConfig, OnnxNemoAsrModel
from pathlib import Path
import numpy as np

model = OnnxNemoAsrModel(OnnxNemoAsrConfig())
result = model.transcribe(np.zeros(16000, dtype=np.float32), sample_rate_hz=16000)
print(result.text, result.confidence)
"

# Phase 5 스모크 테스트 (DummyAsrModel 파이프라인)
python scripts/smoke_phase5_asr.py
```

### 하위 호환성

- `DummyAsrModel`은 변경 없음 — 기존 스모크 테스트 그대로 통과
- `OnnxNemoAsrModel`의 `AsrModel` Protocol 준수 유지
- `--asr-model` CLI 미지정 시 기존대로 `DummyAsrModel` 사용

---

## 2026-03-09: Phase 5 — ASR (음성인식) 쓰레드 추가

### 배경

YAMNet 기반 SED 시스템에 음성인식(ASR) 기능을 추가. YAMNet이 음성(Speech)을 감지하면 해당 구간의 오디오를 RingBuffer에서 읽어 NeMo 기반 ONNX ASR 모델로 텍스트 변환. 최대 2.5초 오디오, 별도 백그라운드 쓰레드로 동작.

### 신규 파일

| 파일 | 설명 |
|------|------|
| `acu_sed/asr_config.py` | `AsrConfig` + `AsrPreprocessConfig` frozen dataclass |
| `acu_sed/asr_preprocess.py` | 전처리 파이프라인: peak 정규화, 에너지 기반 노이즈 게이팅, 묵음 트리밍 (순수 numpy) |
| `acu_sed/asr_model.py` | `AsrModel` Protocol + `DummyAsrModel` + `OnnxNemoAsrModel` 스켈레톤 |
| `acu_sed/threads/asr_thread.py` | ASR 쓰레드: 4-state FSM (IDLE→COLLECTING→PREPROCESSING→PROCESSING) |
| `scripts/smoke_phase5_asr.py` | 결정적 스모크 테스트 (더미 모델로 풀 파이프라인 검증) |

### 수정 파일

| 파일 | 변경 내용 |
|------|----------|
| `acu_sed/messages.py` | `AsrResultMessage` TypedDict 추가 |
| `acu_sed/config.py` | `asr_trigger_queue_maxsize`, `asr_output_queue_maxsize` 추가 |
| `acu_sed/runtime_wiring.py` | `asr_trigger_queue` + `asr_output_queue` 필드 및 생성 로직 추가 |
| `acu_sed/threads/event_detection_thread.py` | ASR 트리거 포워딩 (~4줄): `human_speech` 카테고리 class_event → asr_trigger_queue |
| `scripts/smoke_phase3_live_sed_onnx.py` | `--enable-asr`, `--asr-model` 플래그 + ASR 쓰레드 생성/drain/shutdown |
| `scripts/smoke_phase3_file_sed_onnx.py` | 동일 |

### 핵심 설계

**트리거 메커니즘:**

- EventDetection 쓰레드가 `human_speech` 카테고리의 `class_event`를 생성할 때 전용 `asr_trigger_queue`에도 복사
- 기존 `event_output_queue` 단일 소비자 구조 유지

**오디오 구간 수집 (hop 지연 보상):**

- SED hop=0.48초로 인해 ONSET 감지 시 실제 음성 시작은 ~0.48-0.96초 이전
- `lookback_seconds=1.0` (hop 2회분) + 고정 2.5초 윈도우로 앞부분 잘림 방지
- 음성이 2.5초 전에 끝나도 고정 2.5초 유지 (후행 묵음은 전처리에서 트리밍)

**전처리 파이프라인 (`asr_preprocess.py`):**

1. Peak normalization (-1.0 ~ 1.0)
2. 에너지 기반 노이즈 게이팅 (threshold 이하 프레임 → 0)
3. 선행/후행 묵음 트리밍 (에너지 VAD + 마진 유지)

**출력:**

- 별도 `asr_output_queue` (DROP_OLD, maxsize=64)로 `asr_result` 메시지 발행
- 히스토리 검색/저장 등 독립적 소비 가능

**데이터 플로우:**

```text
Audio → RingBuffer → SED Thread → sed_score_queue
                │                        │
                │                 EventDetection Thread
                │                   ├── class_event → event_output_queue
                │                   └── human_speech? → asr_trigger_queue
                │                                            │
                └─────────────────────── ASR Thread ◄────────┘
                                    (1) reads RingBuffer (고정 2.5초)
                                    (2) preprocess_for_asr() 전처리
                                    (3) asr_model.transcribe()
                                              │
                                        asr_result → asr_output_queue (별도)
```

### 하위 호환성

- `asr_trigger_queue`/`asr_output_queue` 파라미터는 Optional, None이면 오버헤드 제로
- 기존 스크립트는 `--enable-asr` 없이 동일하게 동작
- `OnnxNemoAsrModel.transcribe()`는 스켈레톤 (NotImplementedError) — 사용자 샘플 코드 제공 후 구현 예정

### 검증

```bash
python scripts/smoke_phase5_asr.py       # Phase 5 ASR 파이프라인 검증
python scripts/smoke_phase4_event_detection.py  # 기존 기능 회귀 없음
```

---

## 2026-03-04: HARD/SOFT 정책 + per-class threshold 감사/수정 + 코드 정리

### 1. HARD/SOFT 카테고리 정책 도입 및 severity_weight 재조정

**변경 파일:** `configs/event_detection.yaml`, `acu_sed/event_detection_config.py`

#### soft_policy defaults 전파 버그 수정

`defaults.soft_policy.no_confirm_alone: true`가 카테고리에 올바르게 전파되지 않던 버그 수정.
`_category_spec_from_dict_with_defaults()`에서 soft_policy 머지 로직 보완.

#### HARD/SOFT 분류 (35개 카테고리)

- **HARD** (17개): `no_confirm_alone: false` — 단독으로 WARNING/EMERGENCY 기여 가능
- **SOFT** (18개): `no_confirm_alone: true` — soft-only일 때 aggregate score가 `warning_threshold - 1e-6`으로 cap

| 정책 | 카테고리 |
|------|---------|
| HARD | gunshot, explosion, glass_break_hard, wood_impact, physical_impact, human_scream_shout, human_crying_wailing, human_pain_groan, human_respiratory, children_emergency, human_crowd, human_body_movement, animal_domestic, telephone, siren, alarm, loud_unknown |
| SOFT | pyrotechnics, thunder, human_speech, human_laughter, human_singing, children_normal, human_physiological, animal_livestock, animal_wild, music_instrument, music_genre, nature_weather, vehicle_transport, door_indoor, mechanism_tools, liquid, general_physical, acoustic_environment |

#### severity_weight 재조정 (13개 카테고리 변경)

기존 weight=0.5이던 환경/일반 카테고리에 차등 가중치 부여. 주요 변경:

| 카테고리 | 이전 | 이후 | 근거 |
|----------|------|------|------|
| human_scream_shout | 3.5 | 2.5 | 다른 위험 카테고리와 균형 |
| human_crying_wailing | 3.0 | 2.5 | 동일 |
| human_pain_groan | 2.7 | 2.5 | 동일 |
| children_emergency | 3.5 | 2.5 | 동일 |
| siren | 2.0 | 2.5 | 동일 |
| alarm | 1.5 | 2.3 | HARD 카테고리 승격 |
| loud_unknown | 1.5 | 2.3 | 동일 |
| human_crowd | 0.5 | 2.0 | HARD 승격, 군중소란 감지 강화 |
| human_body_movement | 0.5 | 2.0 | HARD 승격, 폭행 관련 |
| door_indoor | 0.5 | 1.8 | 문 부수기 등 |
| vehicle_transport | 0.5 | 1.5 | 차량 사고 등 |
| animal_domestic | 0.5 | 1.5 | HARD 승격, 동물 경보음 |
| telephone | 0.5 | 1.5 | HARD 승격, 경보 연관 |

#### level_gate 조정

- `weight_lmax_db`: -18.0 → **-25.0** (더 넓은 범위에서 score 가중치 적용)

### 2. Per-class threshold 감사 및 수정 (47개 클래스)

**변경 파일:** `configs/event_detection.yaml`

HARD 카테고리의 클래스가 기본 `active_threshold=0.55`를 사용하면 YAMNet softmax score로는
ACTIVE 상태에 도달하기 어려운 문제를 발견. 10개 카테고리 47개 클래스에 명시적 threshold 추가.

#### 수정 대상

| 카테고리 | 클래스 수 | 주요 변경 |
|----------|-----------|----------|
| animal_domestic | 14 | alert(Bark 등) active=0.45 / regular(Cat 등) active=0.48 / Purr α=0.22 |
| telephone | 7 | periodic(bell, ringtone) active=0.42 / one-time(DTMF) active=0.48 |
| human_body_movement | 8 | 동작음 active=0.48, decay=0.25, idle=0.18 |
| human_crowd | 5 | 군중 active=0.48, latch=14 |
| gunshot | 2 | Machine gun, Artillery fire: active=0.45 추가 |
| explosion | 2 | Explosion, Burst/pop: active=0.45 추가 |
| glass_break_hard | 4 | Shatter, Breaking, Crack, Smash: active=0.45 추가 |
| human_crying_wailing | 1 | Whimper: active=0.45 추가 |
| human_pain_groan | 2 | Grunt, Sigh + 주석 시간 계산 오류 수정 |
| human_respiratory | 4 | Wheeze, Gasp, Pant, Cough: active=0.45 추가 |

#### 설계 원칙

- **HARD 카테고리**: `active_threshold < 0.55` 필수 (ACTIVE 도달 보장)
- **음향 특성 반영**: alert/distress 소리는 낮은 threshold, 일반 소리는 높은 threshold
- **지속형 vs 충격형**: 지속형(Purr, bell) α=0.22, 충격형(Bark, DTMF) α=0.35~0.50

### 3. docs/sed_config.md 자동 생성

**변경 파일:** `docs/sed_config.md` (전체 재작성, 1091줄)

`load_config_from_yaml()`로 현재 YAML을 로드하여 markdown 자동 생성. 기존 수동 편집 대비:

- **HARD/SOFT 컬럼** 추가 (요약 테이블 + 카테고리 헤더)
- **severity_weight** 13개 카테고리 변경값 반영
- **per-class threshold** 47개 클래스 추가분 반영
- **level_gate.weight_lmax_db** -18.0 → -25.0 반영
- **통계 섹션** 전체 재계산 (weight 분포, ema_alpha 분포, HARD/SOFT 분포)
- full 8-column table: subpattern_bonus/escalation/cooccur 또는 non-default threshold가 있는 카테고리
- abbreviated 6-column table: 모든 클래스가 default threshold인 환경 카테고리

### 4. 죽은 코드 / 미사용 파라미터 정리

#### `compute_aggregate_score()` 함수 삭제

**파일:** `acu_sed/event_detection.py` (36줄 제거)

독립 함수였으나 어디서도 호출되지 않았으며, 실제 aggregate 계산(`process_scores()` 내부 인라인)에
포함된 repeat/sustained_escalation/soft_policy 로직이 누락된 stale 코드.

#### `peak_dbfs` 파라미터 삭제

**파일:** `acu_sed/event_detection.py`, `acu_sed/threads/event_detection_thread.py`

`process_scores()`에서 `peak_dbfs`를 받았지만 `_ = peak_dbfs`로 버리고 있었음.
시그니처에서 제거하고 thread에서 전달 코드도 제거.
(`peak_dbfs`는 sed_score 메시지/AudioLevels에는 그대로 존재 — EventDetector만 안 받음)

### 검증

- `python scripts/smoke_phase4_event_detection.py` 전체 통과
- HARD 17개 카테고리 전체 `active_threshold < 0.55` 확인 (loud_unknown 0.55는 의도적)
- 파라미터 전수 검증: YAML의 모든 파라미터가 알고리즘에서 올바르게 사용됨을 확인

---

## 2026-03-04: 사람 관련 카테고리 세분화 (2개 → 10개)

### 배경

기존 `human_scream_crying_vocal`(6개 클래스)과 `human_distress_pain`(7개 클래스) 2개 카테고리에
사람 관련 소리가 혼합되어 있었음. YAMNet 521개 클래스 중 사람 관련 67개를 체계적으로 분석하여
위험도별 10개 카테고리로 세분화.

### 변경 파일

**`configs/event_detection.yaml`** (유일한 변경 — 코드 변경 없음)

### 카테고리 구조 변경

| 기존 | 새 카테고리 | Weight | 클래스 수 | 용도 |
|------|-----------|--------|----------|------|
| human_scream_crying_vocal (3.5) | **human_scream_shout** | **3.5** | 5 | 비명/고함 (Screaming, Shout, Yell, Bellow*, Whoop*) |
| ↑ | **human_crying_wailing** | **3.0** | 3 | 울음/통곡 (Crying/sobbing, Wail/moan, Whimper) |
| human_distress_pain (2.7) | **human_pain_groan** | **2.7** | 3 | 신음/고통 (Groan, Grunt, Sigh*) |
| ↑ | **human_respiratory** | **2.5** | 5 | 호흡이상 (Breathing, Wheeze, Gasp, Pant*, Cough) |
| ↑ + human_scream_crying_vocal | **children_emergency** | **3.5** | 2 | 어린이 위급 (Children shouting, Baby cry*) |
| (없음) | **human_crowd** | **0.5** | 5 | 군중소란 (Crowd*, Hubbub*, Chatter*, Cheering*, Applause*) |
| (없음) | **human_speech** | **0** | 5 | 사람 존재 확인 (Speech*, Conversation*, etc.) |
| (없음) | **human_laughter** | **0** | 5 | 사람 존재 확인 (Laughter*, Giggle*, etc.) |
| (없음) | **human_singing** | **0** | 4 | 사람 존재 확인 (Singing*, Humming*, etc.) |
| (없음) | **children_normal** | **0** | 4 | 사람 존재 확인 (Child speech*, Baby laughter*, etc.) |

\* = 신규 등록 클래스

### 설계 근거

**위험도 기반 분리:**
- 비명/고함(충격형)과 울음/통곡(지속형)은 EMA 특성이 다르므로 분리
- 어린이 관련은 별도 카테고리로 분리하여 민감도 제어 (sustained_escalation 더 빠르게)
- 호흡이상은 의료 위급과 연관되므로 독립 카테고리로 분리
- 카테고리 간 SUM이 동작하여 복합 상황(비명+울음, 비명+호흡이상) 시 aggregate 점수 상승

**사람 존재 확인 (severity_weight: 0):**
- severity 경보에는 기여하지 않지만 class_event 메시지로 사람 존재 여부 확인 가능
- human_crowd만 severity_weight=0.5 (다른 위급 신호와 복합 시 에스컬레이션 기여)

**신규 클래스 7개:**
- Bellow, Whoop: 비명/고함 계열 보강
- Sigh: 신음/고통 보조 신호
- Pant: 호흡이상 보강
- Baby cry, infant cry: 어린이 위급 보강
- + 사람 존재 확인용 28개 클래스 (Crowd, Speech, Laughter, Singing 등)

### 결과 비교

| 항목 | 변경 전 | 변경 후 |
|------|--------|--------|
| 사람 관련 카테고리 | 2개 | 10개 |
| 사람 관련 클래스 | 13개 | 41개 |
| 위험 감지 클래스 | 13개 | 18개 |
| 사람 존재 확인 클래스 | 0개 | 23개 |
| 총 카테고리 (전체) | 9개 | 17개 |
| 총 클래스 (전체) | 36개 | 65개 |

### 시나리오 검증

| 시나리오 | 변경 전 | 변경 후 |
|---------|--------|--------|
| 비명+울음 동시 | MAX(3.5) = 3.5 | SUM(3.5+3.0) = 6.5 → EMERGENCY |
| 비명+호흡이상 동시 | MAX(3.5, 2.7) = 3.5 | SUM(3.5+2.5) = 6.0 → EMERGENCY |
| 어린이 울음 단독 | human_scream에 포함 | children_emergency 독립 감지 |
| 군중+비명 | 비명만 감지 | SUM(0.5+3.5) = 4.0 → EMERGENCY |
| 일반 대화 | 무시 | class_event 발생 (severity 무변동) |

### 하위 호환성

- 코드 변경 없음 — EventDetector는 YAML에서 카테고리를 동적 로드
- 기존 클래스의 개별 설정(ema_alpha, thresholds, subpattern_bonus)은 기존 값 유지
- smoke_phase4_event_detection.py 전체 통과

---

## 2026-02-26: loud_unknown — 미분류 큰 소리 감지 (Level-Residual)

### 배경

EventDetector는 YAML에 설정된 클래스(37개)만 모니터링한다. YAMNet 521개 클래스 중 나머지 484개에 해당하는
큰 소리는 완전 무시됨. 강한 충돌음이 발생해도 미설정 클래스로 분류되면 시스템은 NORMAL을 유지하는 문제.

### 해결: Level-Residual 합성 점수

가상 카테고리 `loud_unknown`을 추가. 합성 점수 공식:

```
unknown_score = level_factor × (1.0 - max_known_score)
```

- **level_factor**: RMS dB에서 산출 (소리 크기에 비례, 0.0~1.0)
- **max_known_score**: 설정된 모든 non-virtual 클래스 중 최고 weighted score
- 소리가 크고 + 아는 클래스가 아님 → 높은 점수
- 소리가 크지만 이미 알려진 위험 클래스 → 낮은 점수 (이중 카운팅 방지)

### 변경 파일

#### 1) `acu_sed/event_detection_config.py`

- `LevelResidualConfig` frozen dataclass 추가: `min_rms_db`, `rms_floor_db`, `rms_ceil_db`
- `CategorySpec`에 `mode: str = "normal"`, `level_residual: LevelResidualConfig` 필드 추가
- `_level_residual_from_dict()` 파싱 함수 추가
- `_category_spec_from_dict()`, `_category_spec_from_dict_with_defaults()` 에서 `mode`, `level_residual` 파싱
- `save_config_to_yaml()`에서 `mode`, `level_residual` 직렬화

#### 2) `acu_sed/event_detection.py`

- `LevelResidualConfig` import 추가
- `EventDetector.__init__()`: `_level_residual_labels` set 구축 (mode=="level_residual" 카테고리의 라벨)
- `process_scores()`:
  - first_call 라벨 체크에서 level_residual 라벨 제외 (YAMNet에 없으므로)
  - weighted_scores 계산 후, FSM loop 직전에 합성 점수 주입:
    - `max_known` = non-virtual 클래스 중 최고 weighted score
    - `level_factor` = clamp((rms_dbfs - rms_floor) / (rms_ceil - rms_floor), 0, 1)
    - `weighted_scores[virtual_label]` = level_factor × (1 - max_known)
  - 이후 FSM loop는 기존과 완전 동일하게 동작 (EMA, threshold, aggregate 기여 모두 재사용)

#### 3) `configs/event_detection.yaml`

```yaml
- name: loud_unknown
  severity_weight: 1.5
  mode: level_residual
  level_residual:
    min_rms_db: -25.0
    rms_floor_db: -30.0
    rms_ceil_db: -8.0
  sustained_escalation:
    enabled: false
  classes:
    - label: "__loud_unknown__"
      ema_alpha: 0.35
      onset_threshold: 0.45
      active_threshold: 0.55
      ...
```

### 시나리오 검증

| 시나리오 | level_factor | max_known | synthetic | 결과 |
|---------|-------------|-----------|-----------|------|
| 큰 미분류 소리 (RMS=-12dB) | 0.82 | 0.05 | 0.78 | ONSET→ACTIVE, ATTENTION |
| 큰 총소리 (RMS=-10dB) | 0.91 | 0.80 | 0.18 | IDLE (이중 카운팅 없음) |
| 작은 미분류 소리 (RMS=-35dB) | — | — | 0.0 | IDLE (무시) |
| 큰 음악 (RMS=-8dB, 오탐) | 1.0 | 0.05 | 0.95 | ACTIVE, WARNING 수준 |

오탐 리스크 완화: severity_weight=1.5 (단독 EMERGENCY 불가), sustained_escalation 비활성화.

### 하위 호환성

- `mode="normal"` 기본값 → 기존 카테고리는 영향 없음
- `_level_residual_labels` 빈 set → 합성 점수 로직 전혀 실행 안 됨
- 기존 smoke test 전부 통과

---

## 2026-02-26: gunshot_explosion 카테고리 3분할

### 배경

`gunshot_explosion` 카테고리(weight=3.0)에 성격이 다른 7개 클래스가 혼합되어 있었음:
- 총기류: Gunshot/gunfire, Machine gun, Artillery fire
- 폭발류: Explosion, Burst/pop
- 불꽃놀이류: Fireworks, Firecracker

카테고리 내부는 MAX 연산이므로, 총소리 + 폭발이 동시 감지되어도 **하나만 aggregate에 기여**.
실제로 총격 + 폭발 동시 발생은 훨씬 더 심각한 상황이므로, 독립 카테고리로 분리하여
cross-category SUM이 동작하게 함.

### 변경 파일

**`configs/event_detection.yaml`** (유일한 변경 — 코드 변경 없음)

### 분리 결과

| 기존 카테고리 | 새 카테고리 | 클래스 | Weight | Sustained Escalation |
|-------------|-----------|--------|--------|---------------------|
| gunshot_explosion (3.0) | **gunshot** | Gunshot/gunfire, Machine gun, Artillery fire | **2.5** | 6 steps→1.2x, 12 steps→1.5x |
| | **explosion** | Explosion, Burst/pop | **1.5** | 8 steps→1.3x, 20 steps→1.6x |
| | **pyrotechnics** | Fireworks, Firecracker | **1.0** | disabled |

### Weight 설계 근거

- **gunshot (2.5)**: 직접 인명 위협, 단독 WARNING 가능, sustained tier 2(12 steps=5.76s)에서 EMERGENCY: `2.5×0.94×1.5=3.53`
- **explosion (1.5)**: 간접/광역 위협, gunshot과 동시 발생 시 즉시 EMERGENCY: `2.5×0.94 + 1.5×0.94 = 3.76`
- **pyrotechnics (1.0)**: 낮은 위험도(축제/행사), 단독 ATTENTION만 가능

### YAMNet 상관 스코어 리스크 완화

순수 총소리에 YAMNet이 "Explosion"에도 점수를 줄 수 있으나:
- FSM threshold가 게이트 역할: Explosion onset_threshold=0.28 → 상관 점수 0.15~0.25 수준이면 ONSET 불가
- score_influence=0.3: 낮은 score는 기여를 추가 감소
- 진짜 폭발이 발생해야만 explosion 카테고리 활성화

### 시나리오 검증

| 시나리오 | Aggregate | 결과 |
|---------|-----------|------|
| 지속 총격 (sustained gunfire) | 2.5×0.94×1.5=3.53 (12 steps) | EMERGENCY |
| 총격+폭발 동시 | 2.35+1.41=3.76 | 즉시 EMERGENCY |
| 불꽃놀이만 | 1.0×0.94=0.94 | NORMAL~ATTENTION |
| 총소리+비명 | 2.35+1.97=4.32 | 즉시 EMERGENCY |
| 단순 총소리+YAMNet 상관 Explosion(0.2) | 2.35+0 (threshold 미달) | WARNING |

### 하위 호환성

- 코드 변경 없음 — EventDetector는 YAML에서 카테고리를 동적 로드
- 총 카테고리: 6 → 8개, 총 클래스 수: 36개 (동일)
- 각 클래스의 개별 설정(ema_alpha, thresholds, subpattern_bonus 등)은 기존 값 그대로 유지

---

## 2026-02-26: Sustained Escalation — ACTIVE 지속 시 severity 에스컬레이션

### 배경

ClassFsm이 ACTIVE 상태에 진입하면 `_STATE_MULTIPLIER[ACTIVE] = 1.0`으로 고정되어,
같은 클래스의 높은 score가 계속 들어와 이벤트가 확실하게 확인되더라도 aggregate 기여도가 변하지 않음.

- gunshot_explosion(weight=3.0) 단독 ACTIVE: `3.0 × 1.0 = 3.0` → score_influence로 인해 실제 ~2.64
- EMERGENCY threshold=3.0 → **반복 총성이어도 단일 카테고리로 EMERGENCY 도달 불가**
- 총소리 1발이든 100발이든 시스템이 보는 것은 "ACTIVE 상태" 하나

### 해결: Sustained Escalation

ACTIVE 상태가 지속되면 이벤트 확신도가 높아지므로, aggregate 기여에 점진적 multiplier를 적용.

```
contribution = severity_weight × state_multiplier × score_factor × escalation_mult
```

### 변경 파일

#### 1) `acu_sed/event_detection_config.py`

새 dataclass 추가:

- `SustainedEscalationTier`: `after_steps`(ACTIVE 누적 N step 이상) + `multiplier`(배수)
- `SustainedEscalationConfig`: `enabled` + `tiers` (after_steps 오름차순 정렬)
- `CategorySpec`에 `sustained_escalation: SustainedEscalationConfig` 필드 추가
- YAML 파싱: `_sustained_escalation_tier_from_dict()`, `_sustained_escalation_from_dict()` 추가
- `_category_spec_from_dict()`, `_category_spec_from_dict_with_defaults()`에서 파싱 연결
- `save_config_to_yaml()`에서 직렬화 추가

#### 2) `acu_sed/event_detection.py`

**ClassFsm 변경:**
- `__slots__`에 `_active_duration` 추가
- 카운터 동작:
  - ACTIVE 상태 매 step: `_active_duration += 1`
  - DECAY 상태: 유지 (리셋 안 함) — DECAY→ACTIVE 재진입 시 누적 계속
  - IDLE 진입 시: `_active_duration = 0` 리셋 (이벤트 종료)
- `active_duration` property 노출
- 전이 로그에 `active_duration` 필드 추가

**EventDetector.process_scores() 변경:**
- 카테고리별 기여 계산에서 `sustained_escalation` 조회
- best FSM의 `active_duration`으로 tier 순회 → 마지막 만족하는 tier의 multiplier 적용
- `get_snapshot()`에도 동일 로직 적용 + `active_duration` 포함

#### 3) `configs/event_detection.yaml`

defaults에 `sustained_escalation: { enabled: false }` 기본값 추가.

적용 카테고리:

| 카테고리 | weight | tier 1 | tier 2 | EMERGENCY 도달 |
|---------|--------|--------|--------|---------------|
| gunshot_explosion | 3.0 | 6 step(2.88s) → 1.2배 | 15 step(7.2s) → 1.5배 | 3.0×1.2=3.6 |
| glass_break_hard | 2.0 | 8 step(3.84s) → 1.3배 | 20 step(9.6s) → 1.6배 | 2.0×1.6=3.2 |
| human_scream_crying_vocal | 2.1 | 10 step(4.8s) → 1.2배 | 25 step(12.0s) → 1.5배 | 2.1×1.5=3.15 |
| human_distress_pain | 2.1 | 10 step(4.8s) → 1.2배 | 25 step(12.0s) → 1.5배 | 2.1×1.5=3.15 |

siren/alarm은 기존 repeat 메커니즘으로 충분하여 미적용.

### 동작 예시

**연속 총성 (rapid gunfire):**
```
Step 0-1: IDLE → ONSET → ACTIVE (duration=0)
Step 2~6: ACTIVE (duration=1→5), contrib=3.0×0.88=2.64 → WARNING
Step 7:   duration=6, escalation=1.2, contrib=3.0×1.2×0.88=3.17 → EMERGENCY
```

**간헐적 총성 (spaced shots):**
```
Step 0-4: ACTIVE (duration=1→3) → DECAY (duration=3 유지)
Step 8:   새 총성 → ACTIVE 재진입 (duration=3부터 누적 계속)
Step 12:  duration=6 → escalation=1.2 → EMERGENCY
```

**단발 총성:**
```
Step 0-3: ACTIVE (duration=1→2) → DECAY → IDLE (duration 리셋=0)
→ escalation 미발동, WARNING에서 정상 하강
```

### 하위 호환성

- `SustainedEscalationConfig(enabled=False)` 기본값 → escalation_mult 항상 1.0 (기존 동작)
- 기존 코드에서 `CategorySpec()`를 인자 없이 생성해도 동일하게 동작
- YAML에 `sustained_escalation` 항목이 없으면 기본값(disabled) 사용

### 검증

```bash
python scripts/smoke_phase4_event_detection.py
```

기존 5개 테스트 전부 통과, snapshot에 `active_duration` 필드 정상 출력 확인.


## 2026-02-19

### 목적

`ClassFsm` 및 종합 `AggregateFsm`의 상태 전이 상황을 런타임 로그에서 더 자세히 확인할 수 있도록 상세 로그를 추가함.

### 변경 파일

- `acu_sed/event_detection.py`

### 추가된 로그 상세

#### 1) Class FSM 전이 로그

- **로그 위치(함수):** `ClassFsm.step()`
- **출력 트리거:** `self._state != prev` (실제 상태 전이 발생 시)
- **로그 레벨:** `INFO`
- **표시 내용:**
  - 클래스/카테고리: `label`, `category`
  - 상태 전이: `prev_state -> new_state`
  - 점수 계열: `raw`, `smoothed`, `peak_hold`, `signal`
  - 임계값: `onset_threshold`, `active_threshold`, `decay_threshold`, `idle_threshold`
  - hold 설정: `onset_hold_steps`, `decay_hold_steps`
  - 내부 카운터: `steps_before`, `latch(before/after)`
  - 게이트 파라미터: `onset_allowed`, `decay_hold_scale`
  - 시간: `stream_ts`

#### 2) Aggregate FSM 전이 로그

- **로그 위치(함수):** `AggregateFsm.step()`
- **출력 트리거:** `self._level != prev` (severity 레벨 전이 발생 시)
- **로그 레벨:** `INFO`
- **표시 내용:**
  - 레벨 전이: `prev_level -> new_level`
  - 현재 집계 점수: `aggregate_score`
  - 상승/하강 임계값 전체:
    - 상승: `attention_threshold`, `warning_threshold`, `emergency_threshold`
    - 하강: `normal_threshold`, `attention_down_threshold`, `warning_down_threshold`
  - hold 정보: `hold_steps`, `steps_before`
  - 활성/반복 카테고리: `active_categories`, `repeat_categories`
  - 시간: `stream_ts`

#### 3) EventDetector 집계 기여도 로그

- **로그 위치(함수):** `EventDetector.process_scores()`
- **출력 트리거:** `severity_transition is not None` (종합 FSM 전이 발생 시)
- **로그 레벨:** `INFO`
- **표시 내용:**
  - 새 severity 레벨: `level`
  - 최종 집계 점수: `score`
  - 카테고리별 기여도: `category_contribs` (각 카테고리의 weight × state multiplier 결과)
  - 활성/반복 카테고리: `active_categories`, `repeat_categories`
  - 시간: `stream_ts`

### 참고

- 로그는 전이 발생 시점 중심으로 출력되도록 설계되어, 프레임마다 과도한 로그 폭주를 피함.
- 로그 확인을 위해 실행 시 로거 레벨이 `INFO` 이상으로 설정되어 있어야 함.

### 추가 변경 (로그 토글)

- `EventDetectionConfig`에 `enable_fsm_transition_logs` 필드 추가 (기본값: `true`).
- YAML 연동:
  - 로드: `load_config_from_yaml()`에서 `enable_fsm_transition_logs` 파싱.
  - 저장: `save_config_to_yaml()`에서 `enable_fsm_transition_logs` 저장.
  - 기본 설정 파일 반영: `configs/event_detection.yaml`에 항목 추가.
- 주입 위치:
  - `EventDetector.__init__()`에서 설정값을 읽어 `_enable_transition_logs`로 보관.
  - `ClassFsm(..., enable_transition_logs=...)` 생성 시 전달.
  - `AggregateFsm(..., enable_transition_logs=...)` 생성 시 전달.
- 적용 범위:
  - `ClassFsm.step()` 전이 상세 로그
  - `AggregateFsm.step()` 전이 상세 로그
  - `EventDetector.process_scores()`의 aggregate detail 로그
  - 위 3종 로그는 `enable_fsm_transition_logs=false`면 출력되지 않음.

### 추가 변경 (서브패턴 보너스)

- 목적: 단일 프레임에서 타깃 라벨이 빠르게 약해져도, 후속 패턴(`Burst, pop`, `Whoosh`, `Vehicle` 등)을 근거로 해당 클래스 FSM 입력 점수를 보강.
- 설정 추가: `ClassSpec.subpattern_bonus`
  - `enabled`, `mode(additive|multiplicative)`, `post_onset_window_steps`,
    `require_anchor_recent`, `min_rms_db`, `bonus_cap`, `rules`.
  - `rules[]`: `any_of`, `min_score`, `weight`.
- 코드 위치:
  - 설정 스키마/파서: `acu_sed/event_detection_config.py`
    - `SubpatternRule`, `SubpatternBonusConfig` dataclass 추가
    - `_subpattern_rule_from_dict()`, `_subpattern_bonus_from_dict()` 추가
    - `_class_spec_from_dict()`에서 `subpattern_bonus` 파싱
  - 계산 로직: `acu_sed/event_detection.py`
    - `ClassFsm`에 post-onset bonus window 카운터 추가
    - `ClassFsm._compute_subpattern_bonus()` / `_apply_bonus()` 추가
    - `ClassFsm.step()`에서 `raw_in -> raw_eff(보너스 반영)` 후 EMA/FSM 진행
    - `EventDetector.process_scores()`에서 class별 weighted score dict를 구성해 `peer_scores`로 전달
- 예시 설정 반영:
  - `configs/event_detection.yaml`의 `Gunshot, gunfire`에 `subpattern_bonus` 예시 추가.


## 2026-02-25: Aggregate FSM 고영향 개선 2건

### 배경

Aggregate FSM에 두 가지 구조적 약점이 확인됨:

1. WARNING→EMERGENCY가 단 1프레임 스파이크로 즉시 발생 가능 (모델 오분류 시 오탐)
2. `aggregate_score`가 FSM 상태(이산값)만 반영하여 확신도 정보가 손실됨

두 개선 모두 **기본값을 기존 동작과 동일**하게 설정하여 하위 호환성을 유지함.

---

### 개선 1: EMERGENCY 상승 확인 구간 (`emergency_confirm_steps`)

#### 문제

WARNING→EMERGENCY 전이가 즉시 발생하여, 모델이 단일 프레임에서 높은 스코어를 오분류하면 바로 EMERGENCY가 발행됨.

#### 해결

`AggregateFsmConfig`에 `emergency_confirm_steps` 필드 추가 (기본값 `0` = 즉시 전이, 기존 동작).

- WARNING 상태에서 `aggregate_score >= emergency_threshold`가 **N 스텝 연속** 유지되어야 EMERGENCY로 전이
- score가 threshold 미만으로 떨어지면 pending 카운터 리셋
- WARNING에서 벗어나면(하강 또는 확정 후) pending 카운터 리셋
- NORMAL→ATTENTION, ATTENTION→WARNING은 기존대로 즉시 전이

#### 동작 예시 (confirm_steps=2, hop=0.48s)

| Step | aggregate_score | emergency_threshold | pending | 결과 |
|------|----------------|-------------------|---------|------|
| 0 | 3.5 | 3.0 | 1/2 | WARNING 유지 |
| 1 | 3.2 | 3.0 | 2/2 | **EMERGENCY 확정** |

| Step | aggregate_score | emergency_threshold | pending | 결과 |
|------|----------------|-------------------|---------|------|
| 0 | 3.5 | 3.0 | 1/2 | WARNING 유지 |
| 1 | 2.8 | 3.0 | **리셋→0** | WARNING 유지 (score 하락) |
| 2 | 3.5 | 3.0 | 1/2 | WARNING 유지 (처음부터 재시작) |

#### 변경 파일

- **`acu_sed/event_detection_config.py`**
  - `AggregateFsmConfig`에 `emergency_confirm_steps: int = 0` 추가
  - `_aggregate_config_from_dict()`에서 파싱: `max(0, int(...))`

- **`acu_sed/event_detection.py`**
  - `AggregateFsm.__slots__`에 `_emergency_pending_steps` 추가
  - `AggregateFsm.__init__`에서 `_emergency_pending_steps = 0` 초기화
  - `AggregateFsm.step()`: WARNING→EMERGENCY 블록을 confirm 로직으로 교체
    - `confirm_steps <= 0`: 즉시 전이 (기존 동작)
    - `confirm_steps > 0`: pending 카운터 누적, 연속 N회 도달 시 전이
    - score < threshold 시 pending 리셋 + 로그
    - WARNING 이탈 시 pending 리셋

- **`configs/event_detection.yaml`**
  - `aggregate:` 섹션에 `emergency_confirm_steps: 2` 추가

---

### 개선 2: Smoothed Score 기반 Aggregate 기여도 조절 (`score_influence`)

#### 문제

`aggregate_score`가 FSM 상태(IDLE/ONSET/ACTIVE/DECAY)의 이산 가중치만 반영함. ACTIVE 상태에서 smoothed_score=0.95와 0.50이 동일한 기여도를 가짐 → 확신도 정보 손실.

#### 해결

`AggregateFsmConfig`에 `score_influence` 필드 추가 (기본값 `0.0` = 순수 상태 기반, 기존 동작).

```
score_factor = (1.0 - score_influence) + score_influence × smoothed_score
contribution = severity_weight × state_multiplier × score_factor
```

#### 동작 예시

| score_influence | smoothed_score | score_factor | 효과 |
|----------------|---------------|-------------|------|
| 0.0 | 0.95 | 1.0 | 기존 동작 (무시) |
| 0.0 | 0.50 | 1.0 | 기존 동작 (무시) |
| 0.3 | 0.95 | 0.985 | 거의 동일 |
| 0.3 | 0.50 | 0.85 | 15% 감소 |
| 0.5 | 0.95 | 0.975 | 2.5% 감소 |
| 0.5 | 0.50 | 0.75 | 25% 감소 |

- 높은 smoothed_score → factor ≈ 1.0 (영향 거의 없음)
- 낮은 smoothed_score → factor 감소 (aggregate 기여 축소)
- `score_influence=0.0` → factor 항상 1.0 (하위 호환)

#### 변경 파일

- **`acu_sed/event_detection_config.py`**
  - `AggregateFsmConfig`에 `score_influence: float = 0.0` 추가
  - `_aggregate_config_from_dict()`에서 파싱: `_clamp(float(...), 0.0, 1.0)`

- **`acu_sed/event_detection.py`**
  - `compute_aggregate_score()`: optional `score_influence` 파라미터 추가, `category_best_fsm` 추적 + `score_factor` 적용
  - `EventDetector.process_scores()`: `best_fsm_by_cat` 추적 추가, contribution 계산에 `score_factor` 적용
  - `EventDetector.get_snapshot()`: 동일한 `score_factor` 적용 (snapshot ↔ process_scores 일관성)

- **`configs/event_detection.yaml`**
  - `aggregate:` 섹션에 `score_influence: 0.3` 추가

---

### 검증 (Smoke Test)

`scripts/smoke_phase4_event_detection.py`에 3개 테스트 추가:

| 테스트 | 내용 | 검증 포인트 |
|--------|------|------------|
| Test 3: `test_emergency_confirmation()` | confirm_steps=2 | 1회 pending에서 WARNING 유지, 2회 연속 후 EMERGENCY 확정 |
| Test 3b: `test_emergency_confirmation_reset()` | confirm_steps=3 | score 하락 시 pending 리셋, 이후 3회 연속 필요 |
| Test 4: `test_score_influence()` | influence=0.0 vs 0.5 | agg=2.0 vs agg=1.5 차이 검증 |

```bash
python scripts/smoke_phase4_event_detection.py
```

```
=== Test 1: Pure EventDetector logic === ... OK
=== Test 2: EventDetection Thread === ... OK
=== Test 3: EMERGENCY Escalation Confirmation === ... OK
=== Test 3b: EMERGENCY Confirmation Reset === ... OK
=== Test 4: Score Influence === ... OK
phase4 event_detection smoke ok
```

### 하위 호환성

- `emergency_confirm_steps=0` → 즉시 전이 (기존 동작)
- `score_influence=0.0` → score_factor 항상 1.0 (기존 동작)
- 기존 코드에서 `AggregateFsmConfig()`를 인자 없이 생성해도 동일하게 동작
- 기존 Test 1, 2는 변경 없이 통과

### 권장 운영 설정 (configs/event_detection.yaml)

```yaml
aggregate:
  emergency_confirm_steps: 2   # ~1.0s at 0.48s hop
  score_influence: 0.3         # 적당한 확신도 반영
```


## 2026-02-25: 사이렌/알람 카테고리 추가 및 분리

### 배경

`configs/event_detection.yaml`에 사이렌/알람 관련 클래스가 없어 YAMNet이 사이렌을 높은 점수로 분류해도 EventDetector가 이를 무시하는 문제가 있었음 (Siren_2.wav 테스트 시 87 steps 동안 FSM 전이 0건, severity=NORMAL).

### 변경 내용

**파일:** `configs/event_detection.yaml`

#### 1) 사이렌/알람 클래스 추가 (총 11개)

`yamnet_class_map.csv`에서 사이렌/알람 특성에 맞는 라벨을 선별하여 두 카테고리에 배치:

| 카테고리 | 클래스 | 음향 특성 |
|---------|--------|----------|
| `siren` (6개) | Siren, Civil defense siren, Police car (siren), Ambulance (siren), Fire engine fire truck (siren), Emergency vehicle | TYPE D: sustained sweeping tone |
| `alarm` (5개) | Alarm, Fire alarm, Smoke detector smoke alarm, Buzzer, Foghorn | TYPE C: repetitive beeping/buzzing |

#### 2) 카테고리 분리 (siren + alarm)

처음 `siren_alarm` 단일 카테고리로 추가했으나, 집계 로직이 **카테고리 내 MAX**를 사용하므로 11개 클래스가 전부 ACTIVE여도 aggregate score가 severity_weight(2.5)를 넘을 수 없는 구조적 문제를 확인. `emergency_threshold=3.0` 도달이 불가능.

**해결:** 독립된 이벤트(긴급차량 사이렌 vs 건물 경보)를 별도 카테고리로 분리하여 **카테고리 간 SUM** 적용:

- `siren`: severity_weight=**2.0** (긴급차량 사이렌, 높은 우선순위)
- `alarm`: severity_weight=**1.5** (경보장치, 보통 우선순위)

#### 3) 파라미터 설계 근거

| 파라미터 | 사이렌류 (TYPE D) | 알람류 (TYPE C) | 근거 |
|---------|------------------|----------------|------|
| ema_alpha | 0.20~0.25 | 0.28~0.35 | 사이렌은 sustained → 느린 EMA, 알람은 repetitive → 빠른 EMA |
| peak_hold_gamma | 0.86~0.92 | 0.78~0.85 | 사이렌은 톤 지속 → 느린 감쇠, 알람은 on/off → 빠른 감쇠 |
| onset_threshold | 0.25~0.30 | 0.28~0.32 | 사이렌은 점진적 상승 → 낮은 임계, 알람은 명확한 시작 |
| decay_hold_steps | 5~8 | 3~5 | 사이렌 주기 간 pause 허용 위해 긴 hold |
| repeat | enabled | enabled | 두 유형 모두 주기적 신호 |
| cooccur_latch | enabled (min_labels=2) | enabled (min_labels=2) | 같은 카테고리 내 동시 활성 시 증거 보강 |

#### 4) subpattern_bonus 설정

사이렌 클래스: 같은 카테고리 사이렌 + 교통 소음(Vehicle, Traffic noise) 참조
알람 클래스: 같은 카테고리 알람 + Siren 참조
(peer_scores는 전체 class_scores를 참조하므로 카테고리 분리와 무관하게 교차 참조 동작)

### 결과 비교

| 시나리오 | 분리 전 (siren_alarm) | 분리 후 (siren + alarm) |
|---------|---------------------|----------------------|
| 사이렌만 ACTIVE | max 2.5 | max 2.0 |
| 알람만 ACTIVE | max 2.5 | max 1.5 |
| 사이렌+알람 동시 | max 2.5 (MAX) | **max 3.5** (SUM) |

**Siren_2.wav 테스트 결과 (분리 후):**

```
NORMAL → ATTENTION (ts=2.4s, agg=1.33)  siren:ONSET + alarm:ONSET
ATTENTION → WARNING (ts=2.88s, agg=2.80) siren:ACTIVE(1.59) + alarm:ACTIVE(1.21)
WARNING → EMERGENCY (ts=20.16s, agg=3.11) repeat 확정 후 siren(1.76) + alarm(1.35)
최종: severity=EMERGENCY
```

### 검증

```bash
# YAML 파싱 확인
python -c "
from acu_sed.event_detection_config import load_config_from_yaml
cfg = load_config_from_yaml('configs/event_detection.yaml')
for cat in cfg.categories:
    print(f'{cat.name}: weight={cat.severity_weight}, classes={len(cat.classes)}')
"
# → 6 categories: gunshot_explosion(7), glass_break_hard(5),
#   human_scream_crying_vocal(6), human_distress_pain(7), siren(6), alarm(5)

# 사이렌 파일 테스트
python scripts/smoke_phase3_file_sed_onnx.py \
  --backend onnx --frontend-model models/model.onnx \
  --labels models/yamnet_class_map.csv \
  --enable-events --event-config configs/event_detection.yaml \
  --log-level INFO --wav ~/repo/Sounds/SED/6_Alarm/Siren_2.wav
```
