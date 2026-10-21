#!/usr/bin/env python3
"""복합 사건 규칙을 녹음별·구간별로 미리 재 보는 오프라인 탐침 (027, history/027 §플레이북).

엔진이 낸 JSONL(--out, yamnet_scores 상위 8개)을 읽어, 설정 파일의 composite_events 정의로
"최근 창 안에 서로 다른 성분 N종 + required_any"를 프레임마다 판정하고 구간별 발화율을 낸다.
min_score / min_components / required 변형을 한 번에 비교해 설정값을 고르는 용도다.
(엔진은 521개 점수 전체를 보므로, 실제 값은 이 탐침과 같거나 약간 높게 나온다.)

예:
  python3 tools/eval/composite_probe.py --config go_port/configs/event_detection.yaml --event vehicle_crash \
    --seg 사고음=sample_data/crash_live_2026-10-21.jsonl \
    --seg 사고2=sample_data/confuser_live_2026-10-21.jsonl@0-45 \
    --seg 주방=sample_data/confuser_live_2026-10-21.jsonl@196-9999
"""
import argparse
import collections
import json

import yaml  # conda py310에 있음


def load_event(config, name):
    doc = yaml.safe_load(open(config))
    for e in doc.get("composite_events", []):
        if e["name"] == name:
            return e
    raise SystemExit(f"composite_events에 {name}이 없습니다")


def frames(path, a, b):
    out = []
    for line in open(path):
        m = json.loads(line)
        if m["type"] == "yamnet_scores" and a <= m["stream_ts"] < b:
            out.append(m)
    return out


def run(fs, l2c, thr, win, n, need):
    hist = collections.deque(maxlen=win)
    fired = 0
    for m in fs:
        hist.append({l2c[k] for k, v in m["top_scores"] if k in l2c and v >= thr})
        u = set().union(*hist)
        fired += len(u) >= n and (not need or bool(u & need))
    return fired / len(fs) if fs else 0.0


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--config", required=True)
    ap.add_argument("--event", required=True)
    ap.add_argument("--seg", action="append", required=True, help="이름=파일.jsonl[@시작-끝초]")
    ap.add_argument("--hop", type=float, default=0.48)
    args = ap.parse_args()

    ev = load_event(args.config, args.event)
    l2c = {lab: comp for comp, labs in ev["components"].items() for lab in labs}
    win = max(1, round(ev.get("window_seconds", 3.84) / args.hop))
    segs = []
    for s in args.seg:
        name, rest = s.split("=", 1)
        path, a, b = rest, 0.0, 1e9
        if "@" in rest:
            path, rng = rest.split("@")
            a, b = map(float, rng.split("-"))
        segs.append((name, frames(path, a, b)))

    print("성분 출현 비율(프레임, min_score 기준):")
    thr0 = ev.get("min_score", 0.15)
    for name, fs in segs:
        c = collections.Counter(x for m in fs for x in {l2c[k] for k, v in m["top_scores"] if k in l2c and v >= thr0})
        print(f"  {name:<10}", " ".join(f"{k}:{c[k] / max(1, len(fs)):.0%}" for k in ev["components"]))

    req = set(ev.get("required_any", []))
    variants = [
        (thr0, ev.get("min_components", 2), req, "설정값"),
        (thr0, ev.get("min_components", 2), set(), "required 없음"),
        (0.10, ev.get("min_components", 2), req, "min_score 0.10"),
        (thr0, ev.get("min_components", 2) + 1, req, "N+1"),
    ]
    print("\n변형별 발화율(프레임):", "  ".join(f"{n:>8}" for n, _ in segs))
    for thr, n, need, tag in variants:
        print(f"  {tag:<14}", "  ".join(f"{run(fs, l2c, thr, win, n, need):8.0%}" for _, fs in segs))


if __name__ == "__main__":
    main()
