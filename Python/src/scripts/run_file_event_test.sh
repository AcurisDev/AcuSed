#!/usr/bin/env bash
set -euo pipefail

# File-based SED/Event smoke runner
# Usage:
#   scripts/run_file_event_test.sh /absolute/path/to/input.wav
# Optional env:
#   BACKEND=onnx|rknn (default: onnx)
#   REALTIME=true|false (default: false)
#   SPEED=1.0 (default: 1.0)
#   EVENT_CONFIG=configs/event_detection.yaml
#   TOP_K=5
#   DURATION=seconds (optional)
#   LOG_LEVEL=CRITICAL|ERROR|WARNING|INFO|DEBUG (default: INFO)
#   SUBPATTERN_BONUS=true|false (default: true)

if [[ $# -lt 1 ]]; then
  echo "Usage: $0 /path/to/input.wav" >&2
  exit 2
fi

WAV_PATH="$1"
if [[ ! -f "$WAV_PATH" ]]; then
  echo "Input wav not found: $WAV_PATH" >&2
  exit 2
fi

BACKEND="${BACKEND:-onnx}"
REALTIME="${REALTIME:-false}"
SPEED="${SPEED:-1.0}"
EVENT_CONFIG="${EVENT_CONFIG:-configs/event_detection.yaml}"
TOP_K="${TOP_K:-5}"
LOG_LEVEL="${LOG_LEVEL:-INFO}"
DURATION="${DURATION:-}"
SUBPATTERN_BONUS="${SUBPATTERN_BONUS:-true}"

BASE_ARGS=(
  scripts/smoke_phase3_file_sed_onnx.py
  --wav "$WAV_PATH"
  --backend "$BACKEND"
  --labels models/yamnet_class_map.csv
  --enable-events
  --event-config "$EVENT_CONFIG"
  --log-level "$LOG_LEVEL"
  --top-k "$TOP_K"
  --realtime "$REALTIME"
  --speed "$SPEED"
)

if [[ "$BACKEND" == "onnx" ]]; then
  BASE_ARGS+=(
    --logmel-model models/model_logmel_in_96x64.onnx
    --frontend-model models/model.onnx
  )
elif [[ "$BACKEND" == "rknn" ]]; then
  BASE_ARGS+=(
    --rknn-model models/model_logmel_in_96x64.rknn
    --frontend-model models/model.onnx
  )
else
  echo "Unsupported BACKEND: $BACKEND (use onnx or rknn)" >&2
  exit 2
fi

if [[ -n "$DURATION" ]]; then
  BASE_ARGS+=(--duration "$DURATION")
fi

if [[ "${SUBPATTERN_BONUS,,}" == "false" ]]; then
  BASE_ARGS+=(--no-subpattern-bonus)
fi

python "${BASE_ARGS[@]}"
