"""Phase 1 검증 — Go 러너 이벤트 vs Python 레퍼런스 이벤트 대조(GD-009).

- class_event / severity_change / severity_status: 식별자(type/label/category/prev·new state·level) **정확 일치**,
  수치(smoothed/raw/aggregate) **±1e-4**, map 필드(active/repeat_categories)는 순서 무관 비교.
- yamnet_scores: 정보성(§6 비-parity, 동점 정렬이 Go=label / Python=classmap 순서로 다름) →
  {label: score} 멀티셋을 ±1e-4로만 비교(순서 무시).
- 발행 순서(프레임/타입)는 일치해야 하되, yamnet 내부 순서는 예외.

사용: python3 tools/validate/compare_events.py <go_events.jsonl> <ref_events.jsonl>
종료코드 0=일치, 1=불일치(불일치 지점 출력).
"""

from __future__ import annotations

import json
import sys

EPS = 1e-4


def load(path):
    out = []
    with open(path, encoding="utf-8") as f:
        for line in f:
            line = line.strip()
            if line:
                out.append(json.loads(line))
    return out


def approx(a, b):
    return abs(float(a) - float(b)) <= EPS


def cmp_map(a, b):
    a = a or {}
    b = b or {}
    return dict(a) == dict(b)


def key(ev):
    """비교 정렬/그룹용 키(프레임 stream_ts + type + 식별자)."""
    t = ev.get("type")
    ts = round(float(ev.get("stream_ts", 0.0)), 6)
    if t == "class_event":
        return (ts, t, ev.get("label"), ev.get("category"))
    return (ts, t)


def main():
    go = load(sys.argv[1])
    ref = load(sys.argv[2])
    problems = []
    maxdiff = 0.0

    # yamnet은 멀티셋 비교, 나머지는 순서(프레임/타입) 일치 가정 + 개별 대조.
    go_nonyam = [e for e in go if e.get("type") != "yamnet_scores"]
    ref_nonyam = [e for e in ref if e.get("type") != "yamnet_scores"]

    if len(go_nonyam) != len(ref_nonyam):
        problems.append(f"event count (non-yamnet): go={len(go_nonyam)} ref={len(ref_nonyam)}")

    for i, (g, r) in enumerate(zip(go_nonyam, ref_nonyam)):
        if g.get("type") != r.get("type") or not approx(g.get("stream_ts", 0), r.get("stream_ts", 0)):
            problems.append(f"[{i}] type/ts mismatch: go={key(g)} ref={key(r)}")
            continue
        t = g["type"]
        if t == "class_event":
            for fld in ("label", "category", "prev_state", "new_state"):
                if g.get(fld) != r.get(fld):
                    problems.append(f"[{i}] class_event {fld}: go={g.get(fld)} ref={r.get(fld)}")
            for fld in ("smoothed_score", "raw_score"):
                d = abs(float(g.get(fld, 0)) - float(r.get(fld, 0)))
                maxdiff = max(maxdiff, d)
                if d > EPS:
                    problems.append(f"[{i}] class_event {fld}: go={g.get(fld)} ref={r.get(fld)} d={d:.3g}")
        elif t == "severity_change":
            for fld in ("prev_level", "new_level"):
                if g.get(fld) != r.get(fld):
                    problems.append(f"[{i}] severity_change {fld}: go={g.get(fld)} ref={r.get(fld)}")
            d = abs(float(g.get("aggregate_score", 0)) - float(r.get("aggregate_score", 0)))
            maxdiff = max(maxdiff, d)
            if d > EPS:
                problems.append(f"[{i}] severity_change aggregate: d={d:.3g}")
            if not cmp_map(g.get("active_categories"), r.get("active_categories")):
                problems.append(f"[{i}] active_categories: go={g.get('active_categories')} ref={r.get('active_categories')}")
            if not cmp_map(g.get("repeat_categories"), r.get("repeat_categories")):
                problems.append(f"[{i}] repeat_categories mismatch")
        elif t == "severity_status":
            if g.get("level") != r.get("level"):
                problems.append(f"[{i}] severity_status level: go={g.get('level')} ref={r.get('level')}")
            d = abs(float(g.get("aggregate_score", 0)) - float(r.get("aggregate_score", 0)))
            maxdiff = max(maxdiff, d)
            if d > EPS:
                problems.append(f"[{i}] severity_status aggregate: d={d:.3g}")
            if not cmp_map(g.get("active_categories"), r.get("active_categories")):
                problems.append(f"[{i}] status active_categories: go={g.get('active_categories')} ref={r.get('active_categories')}")

    # yamnet: 프레임별 {label:score} 멀티셋 ±1e-4 (순서 무시).
    go_yam = {round(float(e["stream_ts"]), 6): e["top_scores"] for e in go if e.get("type") == "yamnet_scores"}
    ref_yam = {round(float(e["stream_ts"]), 6): e["top_scores"] for e in ref if e.get("type") == "yamnet_scores"}
    if set(go_yam) != set(ref_yam):
        problems.append(f"yamnet frames differ: go={len(go_yam)} ref={len(ref_yam)}")
    for ts in sorted(set(go_yam) & set(ref_yam)):
        gd = {lbl: sc for lbl, sc in go_yam[ts]}
        rd = {lbl: sc for lbl, sc in ref_yam[ts]}
        # 동점으로 top-8 구성 라벨이 다를 수 있음 → 공통 라벨만 수치 비교(교집합), 그리고 최상위 라벨 일치 확인.
        if go_yam[ts] and ref_yam[ts]:
            if go_yam[ts][0][0] != ref_yam[ts][0][0] and not approx(go_yam[ts][0][1], ref_yam[ts][0][1]):
                problems.append(f"yamnet[{ts}] top label/score differ: go={go_yam[ts][0]} ref={ref_yam[ts][0]}")
        for lbl in set(gd) & set(rd):
            d = abs(float(gd[lbl]) - float(rd[lbl]))
            maxdiff = max(maxdiff, d)
            if d > EPS:
                problems.append(f"yamnet[{ts}] {lbl}: d={d:.3g}")

    print(f"max numeric diff = {maxdiff:.3e} (tol {EPS:.0e})")
    if problems:
        print(f"MISMATCH ({len(problems)}):")
        for p in problems[:40]:
            print("  " + p)
        sys.exit(1)
    print(f"PARITY OK: {len(go_nonyam)} non-yamnet events + {len(go_yam)} yamnet frames match within ±{EPS:.0e}")


if __name__ == "__main__":
    main()
