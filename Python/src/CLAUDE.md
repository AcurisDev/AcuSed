# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project Overview

**acu_sed** is a real-time Audio Sound Event Detection (SED) system built around YAMNet, targeting both CPU (ONNX) and NPU (Rockchip RKNN) backends. The system uses a thread-based architecture with a ring buffer for efficient audio streaming and supports both live microphone input and file playback.

**Primary use case:** Real-time classification of audio events with configurable sliding windows (default: 0.96s windows with 0.48s hop at 16kHz).

## Architecture

### Core Components

**RingBuffer ([acu_sed/ring_buffer.py](acu_sed/ring_buffer.py)):**
- Single-writer/multi-reader circular buffer for PCM audio
- All timestamps are `stream_ts`: seconds since stream start (DEC-001 convention)
- Audio data is NEVER passed through queues; only the RingBuffer is used for audio sharing
- Readers request time ranges; buffer automatically handles wraparound and overwrite logic

**Message System ([acu_sed/messages.py](acu_sed/messages.py)):**
- All messages are dicts (JSON-serializable) with common fields: `type`, `schema_version`, `stream_ts`
- Message types: `sed_score`, `segment_cmd`, `event`, `system_event`, `class_event`, `severity_change`
- `SedScoreMessage` includes: window timestamps, audio levels (peak/RMS in linear and dBFS), class scores, and lag

**RuntimeWiring ([acu_sed/runtime_wiring.py](acu_sed/runtime_wiring.py)):**
- Central wiring object that holds all shared runtime state: RingBuffer, queues, metrics, system bus, stop_event
- Built via `build_runtime(settings)` which sets up all components with consistent configuration
- Uses `BoundedDropQueue` with configurable drop policies (DROP_OLD vs DROP_NEW) for backpressure handling

**Threading Model:**
- Audio Input Thread: Feeds RingBuffer with PCM chunks from mic/file source
- SED Thread ([acu_sed/threads/sed_thread.py](acu_sed/threads/sed_thread.py)): Reads sliding windows from RingBuffer, runs inference, publishes `sed_score` messages
- Event Detection Thread ([acu_sed/threads/event_detection_thread.py](acu_sed/threads/event_detection_thread.py)): Consumes `sed_score` messages, applies EMA + per-class FSM + aggregate FSM, publishes `class_event` and `severity_change` messages
- Each thread receives a `ThreadContext` with stop_event for graceful shutdown
- If SED falls behind (window already overwritten), it resyncs to oldest available timestamp

### Model Backends

**SedModel Protocol ([acu_sed/sed_model.py](acu_sed/sed_model.py)):**
- Simple interface: `predict(pcm: ndarray, sample_rate_hz: int) -> dict[str, float]`
- Input: float32 PCM shaped `(frames, channels)`
- Output: class label → score mapping

**ONNX Backend ([acu_sed/sed_model_onnx.py](acu_sed/sed_model_onnx.py)):**
- `OnnxYamnetSedModel`: Full waveform-input model (includes log-mel frontend in graph)
- `OnnxYamnetLogMelSedModel`: Log-mel-input model (DSP preprocessing split out to Python)
- Both support fixed-shape and dynamic-shape models

**RKNN Backend ([acu_sed/sed_model_rknn.py](acu_sed/sed_model_rknn.py)):**
- `RknnYamnetLogMelSedModel`: INT8-quantized model for Rockchip NPU
- Requires log-mel input (preprocessing done in Python via [acu_sed/logmel_frontend.py](acu_sed/logmel_frontend.py))
- Uses `rknn-toolkit-lite2` runtime (requires `/dev/rknpu*` device node on target hardware)

### Log-Mel Frontend

**LogMelFrontend ([acu_sed/logmel_frontend.py](acu_sed/logmel_frontend.py)):**
- Extracts exact window/RFFT/mel constants from a reference waveform ONNX model
- Two compute backends: `fft` (default, uses numpy FFT) and `matmul` (legacy, uses exported constant matmuls)
- Selectable via `ACU_LOGMEL_BACKEND` environment variable
- Output shape: `(96, 64)` log-mel features from most recent 15600 samples (~0.975s @ 16kHz)

### Event Detection (Phase 4)

**Pipeline:**

```text
Audio Thread → RingBuffer → SED Thread → sed_score_queue
                                              │
                                   EventDetection Thread
                                   ├── Class Filter (521 → ~30 classes)
                                   ├── Per-class EMA smoothing
                                   ├── Per-class FSM (IDLE → ONSET → ACTIVE → DECAY)
                                   ├── Aggregate FSM (NORMAL → ATTENTION → WARNING → EMERGENCY)
                                   └──→ event_output_queue
```

**Core Logic ([acu_sed/event_detection.py](acu_sed/event_detection.py)):**

- `EmaTracker`: Exponential Moving Average per class score. α=0.25 for sustained sounds (siren), α=0.5 for impulsive sounds (gunshot).
- `ClassFsm`: Per-class finite state machine with hysteresis thresholds and hold-step debouncing.
- `AggregateFsm`: Severity FSM with immediate escalation and held de-escalation. Category-internal MAX (prevent duplicate counting of correlated classes), cross-category SUM (independent events compound).
- `EventDetector`: Orchestrator. Pure logic, no threading dependency. Testable standalone.

**Configuration ([acu_sed/event_detection_config.py](acu_sed/event_detection_config.py)):**

- `ClassSpec`: Per-class EMA alpha, onset/active/decay/idle thresholds, hold steps
- `CategorySpec`: Group of related classes with severity weight
- `AggregateFsmConfig`: Aggregate FSM escalation/de-escalation thresholds
- `EventDetectionConfig`: Top-level config combining categories + aggregate
- `default_emergency_categories()`: Built-in preset with 7 categories (~30 classes)
- `load_config_from_yaml(path)` / `save_config_to_yaml(config, path)`: YAML serialization (requires `pyyaml`)

**YAML Configuration ([configs/event_detection.yaml](configs/event_detection.yaml)):**

- External config file for tuning without code changes
- Defines categories, per-class parameters, and aggregate FSM thresholds
- `label` must match `models/yamnet_class_map.csv` display_name exactly (commas included)
- Omitted fields fall back to dataclass defaults

**New Message Types ([acu_sed/messages.py](acu_sed/messages.py)):**

- `class_event`: Per-class FSM state transition (label, category, prev/new state, smoothed/raw score)
- `severity_change`: Aggregate severity level transition (prev/new level, aggregate score, active categories)

## Development Commands

**Python version:** 3.10

### Running Smoke Tests

All smoke scripts are run from the repository root.

**Basic SED thread smoke (deterministic fake audio):**
```bash
python scripts/smoke_phase3_sed_thread.py
```

**Live microphone + ONNX inference:**
```bash
pip install sounddevice onnxruntime
python scripts/smoke_phase3_live_sed_onnx.py \
    --duration 10 \
    --model models/model.onnx \
    --labels models/yamnet_class_map.csv
```

**Live microphone + RKNN (NPU) inference:**
```bash
pip install sounddevice rknn-toolkit-lite2 onnx
python scripts/smoke_phase3_live_sed_onnx.py \
    --backend rknn \
    --rknn-model models/model_logmel_in_96x64.rknn \
    --frontend-model models/model.onnx \
    --labels models/yamnet_class_map.csv \
    --duration 10
```

**File playback (WAV streaming):**
```bash
pip install soundfile scipy onnx onnxruntime
python scripts/smoke_phase3_file_sed_onnx.py \
    --wav /path/to/audio.wav \
    --backend onnx \
    --logmel-model models/model_logmel_in_96x64.onnx \
    --frontend-model models/model.onnx \
    --labels models/yamnet_class_map.csv
```

**Event detection smoke (deterministic, no model required):**
```bash
python scripts/smoke_phase4_event_detection.py
```

**Live microphone + event detection (built-in preset):**
```bash
python scripts/smoke_phase3_live_sed_onnx.py \
    --enable-events \
    --duration 30 \
    --model models/model.onnx \
    --labels models/yamnet_class_map.csv
```

**Live microphone + event detection (custom YAML config):**
```bash
pip install pyyaml
python scripts/smoke_phase3_live_sed_onnx.py \
    --enable-events \
    --event-config configs/event_detection.yaml \
    --duration 30 \
    --model models/model.onnx \
    --labels models/yamnet_class_map.csv
```

**File playback + event detection:**
```bash
python scripts/smoke_phase3_file_sed_onnx.py \
    --wav /path/to/audio.wav \
    --enable-events \
    --event-config configs/event_detection.yaml \
    --logmel-model models/model_logmel_in_96x64.onnx \
    --frontend-model models/model.onnx \
    --labels models/yamnet_class_map.csv
```

### Profiling and Debugging

**Enable runtime profiling (shows log-mel vs inference timing):**
```bash
ACU_PROFILE_EVERY=10 python scripts/smoke_phase3_live_sed_onnx.py --backend rknn --duration 30
```

**Show log-mel statistics:**
```bash
ACU_LOGMEL_STATS_EVERY=10 python scripts/smoke_phase3_live_sed_onnx.py --duration 30
```

**Compare ONNX vs RKNN performance:**
```bash
# Run both backends with profiling, redirect to log files
ACU_PROFILE_EVERY=10 python scripts/smoke_phase3_live_sed_onnx.py \
    --logmel-model models/model_logmel_in_96x64.onnx \
    --frontend-model models/model.onnx \
    --labels models/yamnet_class_map.csv \
    --duration 600 2>&1 | tee logs/profile_onnx.log

ACU_PROFILE_EVERY=10 python scripts/smoke_phase3_live_sed_onnx.py \
    --backend rknn \
    --rknn-model models/model_logmel_in_96x64.rknn \
    --labels models/yamnet_class_map.csv \
    --duration 600 2>&1 | tee logs/profile_rknn.log

# Compare
python scripts/compare_profile_logs.py --onnx-log logs/profile_onnx.log --rknn-log logs/profile_rknn.log
```

**Verify RKNN input pipeline correctness:**
```bash
python scripts/check_rknn_input_pipeline.py --verify-onnx-frontend --compare-to-onnx --iters 5
```

**Benchmark log-mel frontend:**
```bash
python scripts/bench_logmel_frontend.py --model models/model.onnx --iters 200
```

### Model Generation Scripts

**Generate fixed-shape waveform ONNX (for NPU toolchains):**
```bash
pip install onnx
python scripts/make_fixed_yamnet_onnx.py \
    --input models/model.onnx \
    --output models/model_fixed_15360.onnx \
    --num-samples 15360 \
    --freeze-outputs
```

**Generate log-mel-input ONNX (split out DSP ops):**
```bash
python scripts/make_logmel_input_yamnet_onnx.py \
    --input models/model_fixed_15360.onnx \
    --output models/model_logmel_in_96x64.onnx \
    --freeze-outputs
```

**Generate RKNN INT8 quantized model (requires x86_64 Linux + rknn-toolkit2):**
```bash
python scripts/make_fixed_yamnet_rknn_int8.py \
    --onnx models/model_fixed_15360.onnx \
    --dataset rknn_dataset.txt \
    --target rk3588 \
    --output models/model_fixed_15360_rk3588_int8.rknn
```

### Standalone Log-Mel Generator

The repo includes a single-file, portable log-mel generator for creating calibration datasets:

**Location:** [scripts/yamnet_logmel_standalone.py](scripts/yamnet_logmel_standalone.py)
**Constants bundle:** [models/yamnet_frontend_constants_16k_15600_96x64.npz](models/yamnet_frontend_constants_16k_15600_96x64.npz)

This module can be copied to other projects (only requires NumPy at runtime; no ONNX dependency).

## Key Conventions

### DEC-001: Timestamp Convention
All timestamps in the system are `stream_ts`: **seconds since stream start**. This applies to:
- RingBuffer time ranges
- Message timestamps
- Window start/end times

### DEC-002: Queue Backpressure Policies
- `sed_score_queue`: DROP_OLD (keep latest scores)
- `segment_cmd_queue`: DROP_NEW (prioritize oldest commands; emit system event on full)
- All queues are bounded; use `BoundedDropQueue` with explicit drop policies

### DEC-003: Message Normalization
All inter-thread messages are normalized via `normalize_message()` to guarantee presence of:
- `type`: message type string
- `schema_version`: currently 1
- `stream_ts`: stream timestamp

### Audio Format Assumptions
- Default: 16kHz mono float32 (YAMNet standard)
- RingBuffer enforces shape `(frames, channels)` for PCM arrays
- Model wrappers may pad/trim/resample to expected input length (15360 or 15600 samples)

### Thread Safety
- RingBuffer uses a short lock for metadata access and copies
- Queues use `put_nowait()` with drop policies; never block
- All threads should check `ThreadContext.stop_event` for graceful shutdown

## Environment Variables

**Performance Tuning:**
- `ACU_BLAS_THREADS`: Set BLAS/OpenMP thread count (default: 1 for real-time to reduce jitter)
- `ACU_LOGMEL_BACKEND`: Choose log-mel backend (`fft` or `matmul`; default: `fft`)

**Debugging/Profiling:**
- `ACU_PROFILE_EVERY`: Print timing stats every N inference calls
- `ACU_LOGMEL_STATS_EVERY`: Print log-mel feature stats every N calls

## Models Directory

Pre-built models in [models/](models/):
- `model.onnx`: Base YAMNet with dynamic waveform input
- `model_fixed_15360.onnx`: Fixed 15360-sample waveform input
- `model_logmel_in_96x64.onnx`: Log-mel input (96x64), unbatched
- `model_logmel_in_b1_96x64.onnx`: Log-mel input (1x96x64), batched
- `model_logmel_in_96x64.rknn`: INT8 quantized RKNN model for RK3588
- `model_logmel_in_96x64_fp16.rknn`: FP16 RKNN model
- `yamnet_class_map.csv`: Class label mapping (521 classes)
- `yamnet_frontend_constants_16k_15600_96x64.npz`: Exported frontend constants

## Important Patterns

### Adding a New SED Backend

1. Implement the `SedModel` protocol in a new module (e.g., `sed_model_xyz.py`)
2. Ensure `predict()` accepts float32 `(frames, channels)` PCM and returns `dict[str, float]`
3. Add configuration dataclass (frozen, similar to `OnnxYamnetConfig`)
4. Update smoke scripts to accept the new backend via CLI flags
5. Consider whether the backend needs Python log-mel preprocessing or includes it internally

### Extending Message Types

1. Add TypedDict definition to [acu_sed/messages.py](acu_sed/messages.py)
2. Use `Literal["new_type"]` for the `type` field
3. Always normalize via `normalize_message()` before publishing
4. Document any new message fields in the TypedDict

### Adding a New Thread

1. Create thread function in [acu_sed/threads/](acu_sed/threads/)
2. Accept `ThreadContext` as first parameter (provides `stop_event`)
3. Use `RuntimeWiring` to access shared state (RingBuffer, queues, metrics)
4. Always check `ctx.stop_event.is_set()` in main loop for graceful shutdown
5. Catch exceptions and emit `SystemEvent` with `kind=THREAD_DIED` instead of crashing

## Testing Notes

- Smoke tests use deterministic settings (fixed buffer capacities, `max_windows` limits) to ensure termination
- For live tests, add `--min-peak` and `--min-rms` flags if testing in quiet environments
- File playback tests support `--no-realtime` for fast batch processing
- RKNN tests require hardware with `/dev/rknpu*` device nodes; will fail gracefully if unavailable
