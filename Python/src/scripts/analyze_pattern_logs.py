from __future__ import annotations

import argparse
import math
import re
from dataclasses import dataclass
from pathlib import Path
from typing import Dict, Iterable, List, Optional, Tuple

import yaml


@dataclass(frozen=True)
class PatchRow:
    idx: int
    t0_s: float
    t1_s: float
    peak: float
    rms: float
    peak_dbfs: float
    rms_dbfs: float
    scores: Dict[str, float]  # label -> score (top-k only)


_PATCH_RE = re.compile(
    r"^(?P<idx>\d{4})\s+\[\s*(?P<t0>[0-9.]+)s\.\.\s*(?P<t1>[0-9.]+)s\]\s+"
    r"pk=(?P<pk>[0-9.]+)\s+rms=(?P<rms>[0-9.]+)\s+pk_db=\s*(?P<pkdb>-?[0-9.]+)\s+rms_db=\s*(?P<rmsdb>-?[0-9.]+)\s+"
    r"(?P<rest>.*)$"
)


def _parse_label_scores(rest: str) -> Dict[str, float]:
    # Robust against labels containing commas: match "<anything_not_equal>=<float>".
    # Example:
    #   "Explosion=0.4475, Burst, pop=0.2898, Sound effect=0.2705"
    out: Dict[str, float] = {}
    for m in re.finditer(r"([^=]+)=([0-9]*\.?[0-9]+)", rest):
        label = m.group(1).strip().lstrip(",").strip()
        try:
            score = float(m.group(2))
        except ValueError:
            continue
        out[label] = score
    return out


def parse_pattern_log(path: Path) -> List[PatchRow]:
    rows: List[PatchRow] = []
    for line in path.read_text(encoding="utf-8", errors="replace").splitlines():
        line = line.strip("\n")
        m = _PATCH_RE.match(line)
        if not m:
            continue
        idx = int(m.group("idx"))
        t0 = float(m.group("t0"))
        t1 = float(m.group("t1"))
        pk = float(m.group("pk"))
        rms = float(m.group("rms"))
        pkdb = float(m.group("pkdb"))
        rmsdb = float(m.group("rmsdb"))
        scores = _parse_label_scores(m.group("rest"))
        rows.append(
            PatchRow(
                idx=idx,
                t0_s=t0,
                t1_s=t1,
                peak=pk,
                rms=rms,
                peak_dbfs=pkdb,
                rms_dbfs=rmsdb,
                scores=scores,
            )
        )
    return rows


def clamp(x: float, lo: float, hi: float) -> float:
    return float(max(lo, min(hi, x)))


@dataclass
class SimpleClassFsm:
    label: str
    ema_alpha: float
    peak_hold_gamma: float
    onset_th: float
    active_th: float
    decay_th: float
    idle_th: float
    onset_hold_steps: int
    decay_hold_steps: int
    recent_latch_steps: int

    # state
    state: str = "IDLE"  # IDLE/ONSET/ACTIVE/DECAY
    steps_in_state: int = 0
    latch_remaining: int = 0
    ema: float = 0.0
    ema_init: bool = False
    peak_hold: float = 0.0

    def update(self, x: float, *, onset_allowed: bool, decay_hold_scale: float) -> Optional[Tuple[str, str]]:
        # returns (prev, new) on transition
        if not self.ema_init:
            self.ema = float(x)
            self.ema_init = True
        else:
            a = float(self.ema_alpha)
            self.ema = a * float(x) + (1.0 - a) * float(self.ema)

        g = float(self.peak_hold_gamma)
        if g <= 0.0 or g >= 1.0:
            g = 0.85
        self.peak_hold = max(float(x), float(self.peak_hold) * g)

        signal = max(self.ema, self.peak_hold)

        prev = self.state
        self.steps_in_state += 1

        if self.latch_remaining > 0:
            self.latch_remaining -= 1

        if self.state == "IDLE":
            if onset_allowed and signal >= self.onset_th:
                self.state = "ONSET"
                self.steps_in_state = 0
                self.latch_remaining = int(self.recent_latch_steps)

        elif self.state == "ONSET":
            if signal < self.idle_th and self.latch_remaining <= 0:
                self.state = "IDLE"
                self.steps_in_state = 0
            elif signal >= self.active_th and self.steps_in_state >= int(self.onset_hold_steps):
                self.state = "ACTIVE"
                self.steps_in_state = 0

        elif self.state == "ACTIVE":
            if signal < self.decay_th:
                self.state = "DECAY"
                self.steps_in_state = 0

        elif self.state == "DECAY":
            if signal >= self.active_th:
                self.state = "ACTIVE"
                self.steps_in_state = 0
            else:
                hold = max(1, int(round(int(self.decay_hold_steps) * float(decay_hold_scale))))
                if signal < self.idle_th and self.steps_in_state >= hold and self.latch_remaining <= 0:
                    self.state = "IDLE"
                    self.steps_in_state = 0

        if self.state != prev:
            return prev, self.state
        return None


@dataclass(frozen=True)
class LevelGate:
    min_rms_db_for_onset: float = -55.0
    silence_rms_db: float = -60.0
    weight_lmin_db: float = -55.0
    weight_lmax_db: float = -18.0
    silence_decay_hold_scale: float = 0.5

    def weight(self, rms_dbfs: float) -> float:
        denom = float(self.weight_lmax_db) - float(self.weight_lmin_db)
        if denom <= 1e-9:
            return 1.0
        return clamp((float(rms_dbfs) - float(self.weight_lmin_db)) / denom, 0.0, 1.0)


@dataclass(frozen=True)
class CategoryCfg:
    name: str
    severity_weight: float
    labels: List[str]


def _load_yaml_config(path: Path) -> Tuple[LevelGate, Dict[str, SimpleClassFsm], Dict[str, CategoryCfg]]:
    data = yaml.safe_load(path.read_text(encoding="utf-8")) or {}

    lg = data.get("level_gate", {}) or {}
    level_gate = LevelGate(
        min_rms_db_for_onset=float(lg.get("min_rms_db_for_onset", -55.0)),
        silence_rms_db=float(lg.get("silence_rms_db", -60.0)),
        weight_lmin_db=float(lg.get("weight_lmin_db", -55.0)),
        weight_lmax_db=float(lg.get("weight_lmax_db", -18.0)),
        silence_decay_hold_scale=float(lg.get("silence_decay_hold_scale", 0.5)),
    )

    defaults = data.get("defaults", {}) or {}

    fsms: Dict[str, SimpleClassFsm] = {}
    categories: Dict[str, CategoryCfg] = {}

    for cat in (data.get("categories", []) or []):
        name = str(cat.get("name"))
        sev_w = float(cat.get("severity_weight", 1.0))
        labels: List[str] = []
        for cls in (cat.get("classes", []) or []):
            merged = dict(defaults)
            merged.update(cls or {})
            label = str(merged["label"])
            labels.append(label)
            fsms[label] = SimpleClassFsm(
                label=label,
                ema_alpha=float(merged.get("ema_alpha", 0.30)),
                peak_hold_gamma=float(merged.get("peak_hold_gamma", 0.85)),
                onset_th=float(merged.get("onset_threshold", 0.40)),
                active_th=float(merged.get("active_threshold", 0.55)),
                decay_th=float(merged.get("decay_threshold", 0.30)),
                idle_th=float(merged.get("idle_threshold", 0.20)),
                onset_hold_steps=int(merged.get("onset_hold_steps", 1)),
                decay_hold_steps=int(merged.get("decay_hold_steps", 2)),
                recent_latch_steps=int(merged.get("recent_latch_steps", 10)),
            )
        categories[name] = CategoryCfg(name=name, severity_weight=sev_w, labels=labels)

    return level_gate, fsms, categories


@dataclass(frozen=True)
class SimResult:
    file: str
    n_patches: int
    category_active_frames: Dict[str, int]
    category_onset_count: Dict[str, int]
    class_transitions: int


def simulate_file(
    rows: List[PatchRow],
    *,
    level_gate: LevelGate,
    base_fsms: Dict[str, SimpleClassFsm],
    categories: Dict[str, CategoryCfg],
    cooccur_decay_scale: float = 1.0,
    cooccur_min_active: int = 2,
    cooccur_latch_steps: int = 0,
    cooccur_extend_class_latch: bool = False,
) -> SimResult:
    # copy FSMs
    fsms = {k: SimpleClassFsm(**{**v.__dict__}) for k, v in base_fsms.items()}

    cat_active_frames = {c: 0 for c in categories}
    cat_onset_cnt = {c: 0 for c in categories}
    transitions = 0

    cat_evidence_latch = {c: 0 for c in categories}

    for r in rows:
        w = level_gate.weight(r.rms_dbfs)
        onset_allowed = r.rms_dbfs >= level_gate.min_rms_db_for_onset
        silence = r.rms_dbfs <= level_gate.silence_rms_db
        decay_scale_base = level_gate.silence_decay_hold_scale if silence else 1.0

        # Determine per-category co-occurrence (based on raw top-k scores only)
        labels_nonzero = {lbl for lbl, sc in r.scores.items() if sc > 0.0}
        cooccur_cats = set()
        for cat_name, cat in categories.items():
            hits = sum(1 for lbl in cat.labels if lbl in labels_nonzero)
            if hits >= int(cooccur_min_active):
                cooccur_cats.add(cat_name)

        # Update category evidence latch.
        for cat_name in categories:
            if cat_evidence_latch[cat_name] > 0:
                cat_evidence_latch[cat_name] -= 1
        if int(cooccur_latch_steps) > 0:
            for cat_name in cooccur_cats:
                cat_evidence_latch[cat_name] = max(
                    cat_evidence_latch[cat_name],
                    int(cooccur_latch_steps),
                )

        for cat_name, cat in categories.items():
            # For configured labels absent from top-k we assume 0.
            decay_scale = decay_scale_base
            if cat_evidence_latch.get(cat_name, 0) > 0 and cooccur_decay_scale != 1.0:
                decay_scale *= float(cooccur_decay_scale)

            # Step each class FSM in this category.
            for lbl in cat.labels:
                if cooccur_extend_class_latch and cat_evidence_latch.get(cat_name, 0) > 0:
                    fsms[lbl].latch_remaining = max(
                        int(fsms[lbl].latch_remaining),
                        int(cat_evidence_latch[cat_name]),
                    )
                raw = float(r.scores.get(lbl, 0.0))
                eff = raw * float(w)
                tr = fsms[lbl].update(eff, onset_allowed=onset_allowed, decay_hold_scale=decay_scale)
                if tr is not None:
                    transitions += 1
                    if tr[0] == "IDLE" and tr[1] == "ONSET":
                        cat_onset_cnt[cat_name] += 1

            # Category active frame count (any non-IDLE)
            if any(fsms[lbl].state != "IDLE" for lbl in cat.labels):
                cat_active_frames[cat_name] += 1

    return SimResult(
        file="(unknown)",
        n_patches=len(rows),
        category_active_frames=cat_active_frames,
        category_onset_count=cat_onset_cnt,
        class_transitions=transitions,
    )


def main() -> int:
    ap = argparse.ArgumentParser(description="Analyze pattern_logs/*.log and simulate event FSM variants")
    ap.add_argument("--logs", type=str, default="pattern_logs", help="Directory containing *.log files")
    ap.add_argument("--config", type=str, default="configs/event_detection.yaml", help="Event detection YAML")
    ap.add_argument("--cooccur-decay-scale", type=float, default=1.0, help="If >=2 labels co-occur in a category, multiply decay_hold_scale")
    ap.add_argument("--cooccur-min", type=int, default=2, help="Number of labels in same category appearing in top-k to trigger co-occur rule")
    ap.add_argument(
        "--cooccur-latch-steps",
        type=int,
        default=0,
        help="When co-occur triggers, keep a per-category evidence latch for K steps (affects subsequent decay)",
    )
    ap.add_argument(
        "--cooccur-extend-class-latch",
        action="store_true",
        help="If set, apply the category evidence latch by extending each class FSM's latch_remaining",
    )
    args = ap.parse_args()

    logs_dir = Path(args.logs)
    cfg_path = Path(args.config)

    level_gate, fsms, categories = _load_yaml_config(cfg_path)

    files = sorted(p for p in logs_dir.glob("*.log") if p.is_file())
    if not files:
        raise SystemExit(f"no .log files under: {logs_dir}")

    # Aggregate summary
    total_patches = 0
    total_transitions = 0
    cat_active_total = {c: 0 for c in categories}
    cat_onset_total = {c: 0 for c in categories}

    for p in files:
        rows = parse_pattern_log(p)
        if not rows:
            continue
        res = simulate_file(
            rows,
            level_gate=level_gate,
            base_fsms=fsms,
            categories=categories,
            cooccur_decay_scale=float(args.cooccur_decay_scale),
            cooccur_min_active=int(args.cooccur_min),
            cooccur_latch_steps=int(args.cooccur_latch_steps),
            cooccur_extend_class_latch=bool(args.cooccur_extend_class_latch),
        )
        total_patches += res.n_patches
        total_transitions += res.class_transitions
        for c in categories:
            cat_active_total[c] += res.category_active_frames.get(c, 0)
            cat_onset_total[c] += res.category_onset_count.get(c, 0)

    print(f"files={len(files)} parsed_config_categories={list(categories)}")
    print(f"total_patches={total_patches} total_class_transitions={total_transitions}")
    for c in categories:
        print(
            f"  {c}: active_frames={cat_active_total[c]} onset_transitions={cat_onset_total[c]}"
        )

    return 0


if __name__ == "__main__":
    raise SystemExit(main())
