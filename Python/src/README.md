# acu_sed

Real-time Audio SED + FSM 기반 Segment Pipeline (WIP).

## Quickstart

### Python environment

This repo is currently developed/tested against Python 3.10.

### Running smoke tests (CLI)

All smoke scripts live under `scripts/` and are intended to be run from the repo root.

0) Phase 2 — Live audio input -> RingBuffer (requires mic + sounddevice)

Install dependency:

```bash
pip install sounddevice
```

Run:

```bash
cd /path/to/acu_sed
python scripts/smoke_phase2_live_audio_input.py --duration 3
```

This smoke test also checks the captured audio is not completely silent.
If you're in a quiet environment (or your input gain is low), you can relax thresholds:

```bash
cd /path/to/acu_sed
python scripts/smoke_phase2_live_audio_input.py --duration 3 --min-peak 1e-4 --min-rms 1e-5
```

1) Phase 3 — SED thread smoke

Runs the SED thread loop against deterministic fake audio, asserts it produces a fixed number of `sed_score` messages, and exits.

```bash
cd /path/to/acu_sed
python scripts/smoke_phase3_sed_thread.py
```

Expected output:

- `phase3 sed_thread smoke ok [1.0, 1.5, 2.0, 2.5]`

2) Phase 3 — SED thread using YAMNet ONNX (requires onnxruntime + models)

Install dependency:

```bash
pip install onnxruntime
```

Run:

```bash
cd /path/to/acu_sed
python scripts/smoke_phase3_sed_thread_onnx.py --model models/model.onnx --labels models/yamnet_class_map.csv
```

3) Phase 3 — Live SED using YAMNet ONNX (mic) (requires sounddevice + onnxruntime + models)

Install dependencies:

```bash
pip install sounddevice onnxruntime
```

Run (mic -> RingBuffer -> ONNX inference):

```bash
cd /path/to/acu_sed
python scripts/smoke_phase3_live_sed_onnx.py --duration 6 --model models/model.onnx --labels models/yamnet_class_map.csv
```

4) Phase 4 — Event Detection (EMA + FSM) deterministic smoke

모델/오디오 없이 합성 `sed_score` 메시지로 EventDetector FSM 로직만 단독 검증:

```bash
python scripts/smoke_phase4_event_detection.py
```

5) Phase 3+4 — Live microphone + Event Detection (실시간 이벤트 감지)

마이크 입력 → RingBuffer → SED Thread → EventDetection Thread 풀 파이프라인.

Install dependencies:

```bash
pip install sounddevice onnxruntime onnx pyyaml
```

기본 실행 (built-in preset 사용):

```bash
python scripts/smoke_phase3_live_sed_onnx.py \
	--enable-events \
	--duration 30 \
	--logmel-model models/model_logmel_in_96x64.onnx \
	--frontend-model models/model.onnx \
	--labels models/yamnet_class_map.csv
```

YAML config 사용 + FSM 상세 로그:

```bash
python scripts/smoke_phase3_live_sed_onnx.py \
	--enable-events \
	--event-config configs/event_detection.yaml \
	--log-level INFO \
	--duration 60 \
	--logmel-model models/model_logmel_in_96x64.onnx \
	--frontend-model models/model.onnx \
	--labels models/yamnet_class_map.csv
```

Subpattern bonus 비활성화:

```bash
python scripts/smoke_phase3_live_sed_onnx.py \
	--enable-events \
	--event-config configs/event_detection.yaml \
	--no-subpattern-bonus \
	--duration 30 \
	--logmel-model models/model_logmel_in_96x64.onnx \
	--frontend-model models/model.onnx \
	--labels models/yamnet_class_map.csv
```

RKNN (NPU) 백엔드 사용:

```bash
python scripts/smoke_phase3_live_sed_onnx.py \
	--enable-events \
	--event-config configs/event_detection.yaml \
	--backend rknn \
	--rknn-model models/model_logmel_in_96x64.rknn \
	--frontend-model models/model.onnx \
	--labels models/yamnet_class_map.csv \
	--duration 60
```

출력 예시:

```text
[ACU] cpu_allowed=0-7 ACU_LOGMEL_BACKEND=fft ACU_BLAS_THREADS=- ...
Loaded 521 class labels from models/yamnet_class_map.csv
Loaded event config from configs/event_detection.yaml (7 categories)
Subpattern bonus: ON
EventDetection thread started (EMA + FSM → severity)
Running for 30.0s (window=0.96s, hop=0.48s)...
[F00012] [CLASS] Siren (emergency_vehicle) IDLE → ONSET  score=0.452  ts=5.760
[F00014] [CLASS] Siren (emergency_vehicle) ONSET → ACTIVE  score=0.531  ts=6.720
[F00014] [SEVERITY] NORMAL → ATTENTION  agg=0.80  cats={'emergency_vehicle': 0.80}  ts=6.720
```

주요 CLI 옵션:

| 옵션                     | 설명                                              |
| ------------------------ | ------------------------------------------------- |
| `--enable-events`        | EventDetection 스레드 활성화                      |
| `--event-config <path>`  | YAML 설정 파일 경로 (미지정 시 built-in preset)   |
| `--no-subpattern-bonus`  | Subpattern bonus 비활성화                         |
| `--log-level <LEVEL>`    | 로그 레벨 (DEBUG/INFO/WARNING/ERROR/CRITICAL)     |
| `--duration <sec>`       | 실행 시간 (초)                                    |
| `--backend onnx\|rknn`   | 추론 백엔드 선택                                  |
| `--device <id>`          | 오디오 입력 장치 ID                               |

6) Phase 3+4 — File playback + Event Detection (파일 기반 이벤트 감지)

WAV 파일 → RingBuffer → SED Thread → EventDetection Thread. 재현 가능한 테스트에 적합.

Install dependencies:

```bash
pip install soundfile scipy onnx onnxruntime pyyaml
```

기본 실행:

```bash
python scripts/smoke_phase3_file_sed_onnx.py \
	--wav /path/to/audio.wav \
	--enable-events \
	--event-config configs/event_detection.yaml \
	--logmel-model models/model_logmel_in_96x64.onnx \
	--frontend-model models/model.onnx \
	--labels models/yamnet_class_map.csv
```

빠른 배치 처리 (실시간 페이싱 없이):

```bash
python scripts/smoke_phase3_file_sed_onnx.py \
	--wav /path/to/audio.wav \
	--no-realtime \
	--enable-events \
	--event-config configs/event_detection.yaml \
	--log-level INFO \
	--logmel-model models/model_logmel_in_96x64.onnx \
	--frontend-model models/model.onnx \
	--labels models/yamnet_class_map.csv
```

구간 지정 + 속도 조절:

```bash
python scripts/smoke_phase3_file_sed_onnx.py \
	--wav /path/to/audio.wav \
	--start-offset 10.0 \
	--duration 30 \
	--speed 2.0 \
	--enable-events \
	--event-config configs/event_detection.yaml \
	--logmel-model models/model_logmel_in_96x64.onnx \
	--frontend-model models/model.onnx \
	--labels models/yamnet_class_map.csv
```

File playback 추가 CLI 옵션:

| 옵션                     | 설명                                    |
| ------------------------ | --------------------------------------- |
| `--wav <path>`           | 입력 WAV 파일 경로 (필수)               |
| `--start-offset <sec>`   | 시작 위치 (초)                          |
| `--duration <sec>`       | 최대 재생 시간                          |
| `--no-realtime`          | 실시간 페이싱 없이 최대 속도 처리       |
| `--speed <factor>`       | 재생 속도 배수 (1.0 = 실시간)           |

7) Phase 5 — ASR (음성인식) 결정적 smoke test

모델/오디오 없이 합성 `sed_score` 메시지로 EventDetection → ASR 트리거 → DummyAsrModel 파이프라인 검증:

```bash
python scripts/smoke_phase5_asr.py
```

8) Phase 5 — Live microphone + ASR (실시간 음성인식)

마이크 입력 → SED → EventDetection → Speech 감지 시 ASR 자동 실행.

ASR 모델은 NeMo KWS(Keyword Spotting) 기반 ONNX 분류 모델로, 503개 한국어 키워드를 인식합니다.

**필요 파일:**
- `models/iitp_model.onnx` — NeMo KWS ONNX 모델
- `models/iitp_model.labels.json` — 503개 한국어 라벨 (sidecar 파일, 모델과 같은 디렉토리)

Install dependencies:

```bash
pip install sounddevice onnxruntime onnx pyyaml torch torchaudio
```

> **Note:** `torch`/`torchaudio`는 mel-spectrogram 전처리에 사용됩니다. 없으면 자동으로 `librosa`로 fallback합니다.
> librosa fallback 사용 시: `pip install librosa` 필요.

기본 실행:

```bash
python scripts/smoke_phase3_live_sed_onnx.py \
	--enable-events \
	--enable-asr \
	--asr-model models/iitp_model.onnx \
	--duration 60 \
	--logmel-model models/model_logmel_in_96x64.onnx \
	--frontend-model models/model.onnx \
	--labels models/yamnet_class_map.csv
```

YAML config + ASR:

```bash
python scripts/smoke_phase3_live_sed_onnx.py \
	--enable-events \
	--event-config configs/event_detection.yaml \
	--enable-asr \
	--asr-model models/iitp_model.onnx \
	--log-level INFO \
	--duration 60 \
	--logmel-model models/model_logmel_in_96x64.onnx \
	--frontend-model models/model.onnx \
	--labels models/yamnet_class_map.csv
```

9) Phase 5 — File playback + ASR (파일 기반 음성인식)

```bash
python scripts/smoke_phase3_file_sed_onnx.py \
	--wav /path/to/speech.wav \
	--enable-events \
	--event-config configs/event_detection.yaml \
	--enable-asr \
	--asr-model models/iitp_model.onnx \
	--logmel-model models/model_logmel_in_96x64.onnx \
	--frontend-model models/model.onnx \
	--labels models/yamnet_class_map.csv
```

ASR 관련 CLI 옵션:

| 옵션                     | 설명                                              |
| ------------------------ | ------------------------------------------------- |
| `--enable-asr`           | ASR 스레드 활성화 (`--enable-events` 필수)         |
| `--asr-model <path>`     | NeMo ONNX ASR 모델 경로 (기본: `models/iitp_model.onnx`) |

ASR 출력 예시:

```text
[ASR] [1.4-3.9s] "살려주세요 | top3: 살려주세요(0.823), 도와주세요(0.045), 살려줘(0.032)" (conf=0.82)
```

> **Note:** `--enable-asr`는 `--enable-events`가 활성화된 상태에서만 동작합니다.
> ASR 모델 미지정 시 DummyAsrModel이 사용됩니다 (테스트 용도).

### ASR 모델 설정 상세

**모델 구조:** NeMo KWS (Keyword Spotting) — 503개 한국어 키워드 분류 모델

**추론 파이프라인:**

```text
PCM float32 mono 16kHz
    ↓
Pre-emphasis (α=0.97)
    ↓
Mel-spectrogram (64 mel bins, win=320, hop=160, Hann window)
    ↓
Log scaling (guard=2^-24)
    ↓
Per-frequency z-score normalization
    ↓
ONNX Inference
  Input: processed_signal [1, 64, T], processed_signal_length [1]
  Output: logits [1, 503]
    ↓
Softmax → Top-K selection → Label mapping
```

**`OnnxNemoAsrConfig` 설정 필드:**

| 필드 | 타입 | 기본값 | 설명 |
|------|------|--------|------|
| `model_path` | `Path` | `models/iitp_model.onnx` | ONNX 모델 파일 경로 |
| `labels_path` | `Path \| None` | `None` (sidecar 자동 탐색) | 라벨 JSON 경로. `None`이면 `<model_stem>.labels.json` 탐색 |
| `expected_sample_rate_hz` | `int` | `16000` | 기대 샘플레이트 |
| `providers` | `Sequence[str]` | `("CPUExecutionProvider",)` | ONNX Runtime execution providers |
| `language` | `str` | `"ko"` | 모델 언어 코드 |
| `top_k` | `int` | `3` | 상위 K개 결과 (로깅용) |
| `confidence_threshold` | `float` | `0.0` | 이 값 미만이면 `"unknown"` 반환 |

**라벨 파일 형식** (`iitp_model.labels.json`):

```json
{
  "labels": ["112신고해", "112에신고해주세요", ..., "화재발생"]
}
```

503개 라벨은 긴급 신고, 인터컴 제어, 장비 상태, 공정 관리, 의료 용어 등 산업/비상 도메인을 포함합니다.

**프로그래밍 방식 사용:**

```python
from pathlib import Path
from acu_sed.asr_model import OnnxNemoAsrConfig, OnnxNemoAsrModel
import numpy as np

config = OnnxNemoAsrConfig(
    model_path=Path("models/iitp_model.onnx"),
    # labels_path 미지정 → models/iitp_model.labels.json 자동 탐색
    confidence_threshold=0.3,  # 30% 미만이면 "unknown"
    top_k=5,
)
model = OnnxNemoAsrModel(config)

# 16kHz mono float32 PCM
pcm = np.zeros(16000, dtype=np.float32)  # 1초 무음
result = model.transcribe(pcm, sample_rate_hz=16000)
print(result.text)        # "호출ON | top5: 호출ON(0.009), ..."
print(result.confidence)  # 0.009
print(result.language)    # "ko"
```

### Generate per-patch feature labels from a WAV file

Use `make_feature_label.py` to run waveform-input YAMNet ONNX on a WAV file and dump
per-patch top-k predictions (plus window audio levels) to both stdout and a log file.

Install required dependencies:

```bash
pip install numpy onnxruntime
```

Optional (recommended):

```bash
pip install soundfile scipy
```

- `soundfile`: broader WAV decoding support
- `scipy`: higher-quality polyphase resampling when source sample rate is not 16kHz

Run:

```bash
cd /path/to/acu_sed
python make_feature_label.py /path/to/input.wav
```

Example with explicit options:

```bash
cd /path/to/acu_sed
python make_feature_label.py /path/to/input.wav \
	--model models/model.onnx \
	--labels models/yamnet_class_map.csv \
	--top-k 5 \
	--hop-seconds 0.48 \
	--window-seconds 0.96 \
	--providers CPUExecutionProvider
```

Output:

- Log file: `pattern_logs/<input_stem>.log`
- Header includes WAV/model/provider metadata and inference time.
- Per row: patch index, `[t0..t1]`, `peak/rms` (linear + dBFS), and top-k `label=score`.

### Model converting (make_* scripts)

This repo keeps several derived ONNX artifacts under `models/`. They are generated by the `scripts/make_*.py`
utilities to adapt the base YAMNet export for different runtimes/toolchains.

Base model:

- `models/model.onnx`: waveform-input YAMNet. Often uses a dynamic 1-D waveform length.

Fixed-shape waveform ONNX (static input) — `scripts/make_fixed_yamnet_onnx.py`:

- `models/model_fixed_15360.onnx`: waveform input fixed to `[15360]` (0.96s @ 16kHz).
- `models/model_fixed_b1_15360.onnx`: waveform input fixed to `[1, 15360]` (explicit batch dim).
- `models/model_fixed_b1_15360_outb1.onnx`: input `[1, 15360]` and outputs wrapped to also include a
	leading batch dim when needed.

Log-mel-input (CNN-only) ONNX — `scripts/make_logmel_input_yamnet_onnx.py`:

- `models/model_logmel_in_96x64.onnx`: input is log-mel features shaped `[96, 64]`.
- `models/model_logmel_in_b1_96x64.onnx`: input is log-mel features shaped `[1, 96, 64]`.

RKNN export (INT8 quantization) — `scripts/make_fixed_yamnet_rknn_int8.py`:

- Produces a `.rknn` from a fixed-shape ONNX using `rknn-toolkit2` and a calibration dataset.
	(This can be applied to either waveform-input or log-mel-input ONNX, as long as input shape is static.)

Runtime usage:

- Waveform-input ONNX: use `--model models/<...>.onnx`.
- CNN-only (log-mel-input) ONNX: use `--logmel-model models/<...>.onnx` and set `--frontend-model` to a
	waveform model used only to load the exact frontend constants.

### Fixed-shape ONNX (static input) for NPU/toolchains

Some runtimes/toolchains (e.g. NPU compilers) require static input shapes. The default
`models/model.onnx` uses a dynamic-length 1-D waveform input. This repo includes a small
utility to generate fixed-shape variants.

Install dependency (for the generator only):

```bash
pip install onnx
```

Generate a fixed-length waveform model (0.96s @ 16kHz = 15360 samples):

```bash
cd /path/to/acu_sed
python scripts/make_fixed_yamnet_onnx.py \
	--input models/model.onnx \
	--output models/model_fixed_15360.onnx \
	--num-samples 15360 \
	--freeze-outputs
```

Smoke-test the fixed-length model:

```bash
cd /path/to/acu_sed
python scripts/smoke_phase3_sed_thread_onnx.py \
	--model models/model_fixed_15360.onnx \
	--labels models/yamnet_class_map.csv \
	--expected-num-samples 15360
```

Live-test the fixed-length model (mic):

```bash
cd /path/to/acu_sed
ACU_PROFILE_EVERY=10 python scripts/smoke_phase3_live_sed_onnx.py \
	--duration 600 \
	--model models/model_fixed_15360.onnx \
	--labels models/yamnet_class_map.csv \
	--expected-num-samples 15360
```

Generate a fixed-length model with an explicit batch dimension on input, and also force
batched outputs (useful for compilers that expect NCHW-like ranks):

```bash
cd /path/to/acu_sed
python scripts/make_fixed_yamnet_onnx.py \
	--input models/model.onnx \
	--output models/model_fixed_b1_15360_outb1.onnx \
	--num-samples 15360 \
	--batch \
	--batch-outputs \
	--freeze-outputs
```

Smoke-test the batched model:

```bash
cd /path/to/acu_sed
python scripts/smoke_phase3_sed_thread_onnx.py \
	--model models/model_fixed_b1_15360_outb1.onnx \
	--labels models/yamnet_class_map.csv \
	--expected-num-samples 15360 \
	--force-batch-dim
```

Live-test the batched model (mic):

```bash
cd /path/to/acu_sed
python scripts/smoke_phase3_live_sed_onnx.py \
	--duration 6 \
	--model models/model_fixed_b1_15360_outb1.onnx \
	--labels models/yamnet_class_map.csv \
	--expected-num-samples 15360 \
	--force-batch-dim

```

### RKNN (INT8 quantization) export

If you're targeting Rockchip NPUs, you can convert the fixed-shape ONNX into an INT8-quantized
`.rknn` using `rknn-toolkit2`.

Notes:

- `rknn-toolkit2` is typically available on x86_64 Linux (not macOS). Run this step on a Linux
  machine / container that has the toolkit installed.
- INT8 quantization requires a representative calibration dataset.

Dataset format (`--dataset`): a text file where each line is a path to a sample input file.
For these waveform-input YAMNet models, the simplest option is `.npy` files containing a
`float32` array shaped like the model input, e.g. `(15360,)` or `(1, 15360)`.

Example (RK3588, fixed waveform model):

```bash
cd /path/to/acu_sed
python scripts/make_fixed_yamnet_rknn_int8.py \
	--onnx models/model_fixed_15360.onnx \
	--dataset rknn_dataset.txt \
	--target rk3588 \
	--output models/model_fixed_15360_rk3588_int8.rknn

```

### Standalone log-mel generator (copy to other projects)

If you need to build an INT8 calibration dataset for the *log-mel-input* YAMNet models
(`models/model_logmel_in_96x64.onnx` or `models/model_logmel_in_b1_96x64.onnx`), you must
generate log-mel features that *exactly* match this repo's frontend.

This repo provides a single-file, copyable standalone module:

- `scripts/yamnet_logmel_standalone.py`

This repo also includes a pre-exported frontend-constants bundle you can copy alongside the
script (so you do NOT need to ship any ONNX model):

- `models/yamnet_frontend_constants_16k_15600_96x64.npz`

It reproduces the exact preprocessing in `acu_sed/logmel_frontend.py` by loading the window,
RFFT constant, and mel weight matrix directly from a waveform-input YAMNet ONNX.

#### Copy/paste into another project

1) Copy the file `scripts/yamnet_logmel_standalone.py` into your other repo (any folder is fine).

Also copy the frontend-constants bundle (this is what lets you run without shipping any ONNX model):

- `models/yamnet_frontend_constants_16k_15600_96x64.npz`

You can place the `.npz` anywhere in your other repo; just set `constants_npz` (or `--constants-npz`)
to the correct path.

2) Install runtime dependency in that project (ONNX is NOT required):

```bash
pip install numpy
```

If you ever need to regenerate the `.npz` from a waveform-input YAMNet ONNX, do a one-time export.
This step requires `onnx` (export-time only):

```bash
pip install numpy onnx
```

```bash
python yamnet_logmel_standalone.py \
	--export-constants-npz yamnet_frontend_constants.npz \
	--model /path/to/waveform_input_yamnet.onnx
```

Optional (recommended for robust WAV decoding):

```bash
pip install soundfile
```

3) Use it either as an imported module (recommended) or as a CLI to generate `.npy` log-mel tensors.

#### Import and call from code (recommended)

If you want to use this as a module (no file I/O required), import the class and call it:

```python
import numpy as np
from yamnet_logmel_standalone import YamnetLogMelFrontend

# Recommended: load constants from a pre-exported .npz (no ONNX model / no `onnx` dependency)
fe = YamnetLogMelFrontend.from_npz(
    constants_npz="yamnet_frontend_constants_16k_15600_96x64.npz",
    sample_rate_hz=16000,
)

# waveform: float32 mono 16kHz, shape (N,) or (N, channels)
waveform = np.zeros((16000,), dtype=np.float32)
logmel = fe.compute(waveform)          # (96, 64)
logmel_b1 = fe.compute_batched(waveform)  # (1, 96, 64)

fe.save_npy(logmel, "/tmp/sample_logmel.npy", overwrite=True)
```

#### Example: generate calibration inputs (96x64)

```bash
python yamnet_logmel_standalone.py \
	--input /path/to/wavs \
	--glob "*.wav" \
	--out-dir /tmp/logmel_npy \
	--constants-npz yamnet_frontend_constants_16k_15600_96x64.npz \
	--sample-rate 16000 \
	--dataset-txt /tmp/rknn_logmel_dataset.txt
```

- Output files are float32 `.npy` shaped `(96, 64)`.
- `--dataset-txt` writes a text manifest where each line is a `.npy` path (handy for toolchains).

#### Example: generate batched calibration inputs (1x96x64)

Some toolchains expect a batch dimension. Use `--batch`:

```bash
python yamnet_logmel_standalone.py \
	--input /path/to/wavs \
	--out-dir /tmp/logmel_npy_b1 \
	--constants-npz yamnet_frontend_constants_16k_15600_96x64.npz \
	--sample-rate 16000 \
	--batch \
	--dataset-txt /tmp/rknn_logmel_b1_dataset.txt
```

Notes:

- The frontend expects 16kHz audio and uses the most recent 15600 samples (~0.975s).
	(If you think in 0.96s windows: 15360 samples will be zero-padded to 15600.)
- If your WAV is shorter, it is zero-padded; if longer, it is truncated from the end.

If input inference fails (e.g. unusual input name), override explicitly:

```bash
python scripts/make_fixed_yamnet_rknn_int8.py \
	--onnx models/model_fixed_15360.onnx \
	--dataset rknn_dataset.txt \
	--target rk3588 \
	--input-name <your_input_tensor_name> \
	--input-shape 15360
```

### Optional: split out log-mel (feature-input ONNX)

Some NPU toolchains may fall back to CPU for DSP-heavy ops inside the graph (RFFT/mel/log).
If that prevents running on the NPU, you can split the model so the ONNX accepts precomputed
log-mel features and contains only the CNN/classifier part.

Generate a log-mel-input ONNX (input: `[96, 64]`, outputs: `output_0`, `output_1`):

```bash
cd /path/to/acu_sed
python scripts/make_logmel_input_yamnet_onnx.py \
	--input models/model_fixed_15360.onnx \
	--output models/model_logmel_in_96x64.onnx \
	--freeze-outputs
```

Generate a batched log-mel-input ONNX (input: `[1, 96, 64]`):

```bash
cd /path/to/acu_sed
python scripts/make_logmel_input_yamnet_onnx.py \
	--input models/model_fixed_15360.onnx \
	--output models/model_logmel_in_b1_96x64.onnx \
	--batch \
	--freeze-outputs
```

Validate the extracted model matches the original CNN/classifier (feeds the original model's
internal log-mel output into the extracted model and compares outputs):

```bash
cd /path/to/acu_sed
python scripts/smoke_logmel_input_onnx.py --waveform-model models/model_fixed_15360.onnx --logmel-model models/model_logmel_in_96x64.onnx
```

#### Using the log-mel-input model at runtime (live or thread)

This repo includes a wrapper that computes the same log-mel features as the original YAMNet
waveform ONNX (using the constants embedded in that model), then feeds a log-mel-input
(CNN-only) ONNX model.

Notes:

- The frontend operates on the most-recent 15600 samples (0.975s @ 16kHz). If the provided PCM
  window is shorter, it zero-pads; if longer, it keeps the most recent samples.
- This runtime path requires `onnx` (to read the frontend constants) in addition to `onnxruntime`.

Install dependencies:

```bash
pip install onnx onnxruntime
```

Run the Phase 3 SED-thread smoke using the CNN-only model:

```bash
cd /path/to/acu_sed
python scripts/smoke_phase3_sed_thread_onnx.py \
	--logmel-model models/model_logmel_in_b1_96x64.onnx \
	--frontend-model models/model.onnx \
	--labels models/yamnet_class_map.csv
```

Run the Phase 3 live mic smoke using the CNN-only model:

```bash
pip install sounddevice

cd /path/to/acu_sed
ACU_PROFILE_EVERY=10 ACU_LOGMEL_STATS_EVERY=10 python scripts/smoke_phase3_live_sed_onnx.py \
	--duration 600 \
	--logmel-model models/model_logmel_in_b1_96x64.onnx \
	--frontend-model models/model.onnx \
	--labels models/yamnet_class_map.csv
```

If your log-mel-input model expects an unbatched input `[96, 64]`, use
`models/model_logmel_in_96x64.onnx` instead. If needed, you can also force batching of the
log-mel input via `--force-logmel-batch-dim`.

## Notes

- `sounddevice` is an optional dependency used only if you instantiate `SoundDeviceSource`.
- Smoke scripts may use “smoke-only” settings (e.g., ring buffer capacity) so they terminate deterministically.
