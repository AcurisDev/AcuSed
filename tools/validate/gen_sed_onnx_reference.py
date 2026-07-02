"""Phase 1 실환경 검증 — Python 레퍼런스 이벤트 시퀀스 생성(import-only, 원본 불변).

Go 러너(cmd/acu-sed-smoke, -tags onnx)와 apples-to-apples 대조용.
- **waveform 경로 강제**: OnnxYamnetSedModel(FFT 그래프 내부). log-mel 아님.
- Go sed.Run과 동일한 슬라이딩 윈도우(W=round(window*sr), H=round(hop*sr), window k = x[kH:kH+W]).
- 발행은 **실제 run_event_detection_thread**(SSoT)로 수행 → class_event/severity_change/severity_status/yamnet_scores.
- 레벨은 실제 compute_audio_levels(SSoT). 메시지는 실제 normalize_message(SSoT).

출력: <out-dir>/events.jsonl (event_output 순서 그대로), <out-dir>/summary.json.
모델/wav는 리포 미포함(GD-021) — 경로로 주입.

실행:
    conda activate py310 && python3 tools/validate/gen_sed_onnx_reference.py \
      --wav <16k mono wav> --model Python/src/models/model_fixed_b1_15360.onnx \
      --class-map Python/src/models/yamnet_class_map.csv \
      --config Python/src/configs/event_detection.yaml \
      --out-dir <scratch>/ref
"""

from __future__ import annotations

import argparse
import json
import sys
import threading
from pathlib import Path

import numpy as np
import soundfile as sf

_REPO = Path(__file__).resolve().parents[2]
_PY_SRC = _REPO / "Python" / "src"
if str(_PY_SRC) not in sys.path:
    sys.path.insert(0, str(_PY_SRC))

from acu_sed.audio_levels import compute_audio_levels  # noqa: E402
from acu_sed.event_detection_config import load_config_from_yaml  # noqa: E402
from acu_sed.messages import normalize_message  # noqa: E402
from acu_sed.queues import BoundedDropQueue, DropPolicy, QueueSpec  # noqa: E402
from acu_sed.sed_model_onnx import OnnxYamnetConfig, OnnxYamnetSedModel  # noqa: E402
from acu_sed.threading_runtime import ThreadContext  # noqa: E402
from acu_sed.threads.event_detection_thread import run_event_detection_thread  # noqa: E402


def main() -> None:
    ap = argparse.ArgumentParser()
    ap.add_argument("--wav", required=True)
    ap.add_argument("--model", required=True)
    ap.add_argument("--class-map", required=True)
    ap.add_argument("--config", required=True)
    ap.add_argument("--window", type=float, default=0.96)
    ap.add_argument("--hop", type=float, default=0.48)
    ap.add_argument("--sr", type=int, default=16000)
    ap.add_argument("--out-dir", required=True)
    args = ap.parse_args()

    data, sr = sf.read(args.wav)
    if sr != args.sr:
        raise SystemExit(f"wav sr {sr} != {args.sr} (16k mono 필요; ffmpeg로 오프라인 변환)")
    x = np.asarray(data, dtype=np.float32)
    if x.ndim == 2:  # 안전: 다채널이면 mono 평균(엔진 밖 적응)
        x = np.mean(x, axis=1, dtype=np.float32)

    W = int(round(args.window * sr))
    H = int(round(args.hop * sr))

    model = OnnxYamnetSedModel(OnnxYamnetConfig(
        model_path=Path(args.model),
        class_map_path=Path(args.class_map),
        expected_sample_rate_hz=sr,
        expected_num_samples=W,
        force_batch_dim=True,
        aggregation="max",
    ))
    config = load_config_from_yaml(args.config)

    metrics = None
    sed_q = BoundedDropQueue[dict](QueueSpec(name="sed_score_queue", maxsize=100000, drop_policy=DropPolicy.DROP_OLD))
    evt_q = BoundedDropQueue[dict](QueueSpec(name="event_output_queue", maxsize=100000, drop_policy=DropPolicy.DROP_OLD))

    # --- sed_score 생성(Go sed.Run 윈도잉 복제) ---
    total_ts = len(x) / sr
    n_windows = 0
    k = 0
    while k * H + W <= len(x):
        start = k * H
        win = x[start:start + W]
        scores = model.predict(win.reshape(-1, 1), sample_rate_hz=sr)
        levels = compute_audio_levels(win.reshape(-1, 1))
        msg_ts = (start + W) / sr  # window_end_ts (Go score_ts=window_end)
        lag_s = max(0.0, float(total_ts) - float(msg_ts))
        msg = normalize_message(
            {
                "window_start_ts": float(start / sr),
                "window_end_ts": float(msg_ts),
                "peak": float(levels.peak),
                "rms": float(levels.rms),
                "peak_dbfs": float(levels.peak_dbfs),
                "rms_dbfs": float(levels.rms_dbfs),
                "class_scores": dict(scores),
                "lag_s": float(lag_s),
            },
            msg_type="sed_score",
            stream_ts=float(msg_ts),
        )
        sed_q.put_nowait(msg, stream_ts=float(msg_ts))
        n_windows += 1
        k += 1

    # --- 실제 event_detection_thread(SSoT)로 발행 ---
    sysevents: list = []
    ctx = ThreadContext(stop_event=threading.Event())
    run_event_detection_thread(
        ctx,
        sed_score_queue=sed_q,
        event_output_queue=evt_q,
        on_system_event=lambda e: sysevents.append({"kind": e.kind.value, "stream_ts": e.stream_ts, "detail": e.detail}),
        config=config,
        thread_name="event_detection",
        max_steps=n_windows,
    )

    out_dir = Path(args.out_dir)
    out_dir.mkdir(parents=True, exist_ok=True)
    events = []
    while True:
        try:
            events.append(evt_q.get_nowait())
        except Exception:
            break

    with (out_dir / "events.jsonl").open("w", encoding="utf-8") as f:
        for e in events:
            f.write(json.dumps(e, ensure_ascii=False) + "\n")

    counts: dict = {}
    final_sev = "NORMAL"
    for e in events:
        t = e.get("type", "?")
        counts[t] = counts.get(t, 0) + 1
        if t == "severity_change":
            final_sev = e.get("new_level", final_sev)
    (out_dir / "summary.json").write_text(json.dumps({
        "wav": args.wav, "windows": n_windows, "counts": counts,
        "final_severity": final_sev, "system_events": sysevents,
    }, indent=2), encoding="utf-8")

    print(f"reference: windows={n_windows} counts={counts} final={final_sev} sys={len(sysevents)} → {out_dir}")


if __name__ == "__main__":
    main()
