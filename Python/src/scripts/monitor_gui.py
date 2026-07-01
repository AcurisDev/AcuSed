"""Real-time matplotlib GUI monitor for SED event detection.

Displays audio levels as bar graphs and event/severity info as text
in a live-updating matplotlib window.

Usage from smoke scripts::

    from monitor_gui import MonitorGui

    gui = MonitorGui()
    gui.set_update_callback(my_data_fn)
    gui.run()  # blocks main thread until window closed
"""

from __future__ import annotations

import math
import threading
from typing import Any, Callable, Optional

import matplotlib
matplotlib.use("TkAgg")  # noqa: E402

import matplotlib.pyplot as plt
from matplotlib.animation import FuncAnimation
from matplotlib import font_manager as fm

# 한글 폰트 설정 -- macOS / Linux 에서 사용 가능한 폰트를 순서대로 탐색
_KO_FONT_CANDIDATES = [
    "Apple SD Gothic Neo",   # macOS
    "AppleGothic",           # macOS (fallback)
    "NanumGothic",           # Linux (apt install fonts-nanum)
    "Malgun Gothic",         # Windows
]

def _find_korean_font() -> str | None:
    available = {f.name for f in fm.fontManager.ttflist}
    for name in _KO_FONT_CANDIDATES:
        if name in available:
            return name
    return None

_KO_FONT = _find_korean_font()
if _KO_FONT:
    matplotlib.rcParams["font.family"] = _KO_FONT
    matplotlib.rcParams["axes.unicode_minus"] = False


_SEVERITY_COLORS = {
    "NORMAL": "#4CAF50",
    "ATTENTION": "#FFC107",
    "WARNING": "#FF9800",
    "EMERGENCY": "#F44336",
}

_DB_MIN = -60.0
_DB_MAX = 0.0


def _db_ratio(db: float | None) -> float:
    if db is None or math.isnan(db) or math.isinf(db):
        return 0.0
    return max(0.0, min(1.0, (float(db) - _DB_MIN) / (_DB_MAX - _DB_MIN)))


class MonitorGui:
    """matplotlib-based real-time monitor window.

    Layout:
      - Top: Audio level bars (Peak + RMS) -- graph
      - Middle: Severity status -- colored text
      - Bottom: Active classes info -- text list
    """

    def __init__(self, *, interval_ms: int = 200) -> None:
        self._interval_ms = interval_ms
        self._callback: Optional[Callable[[], dict[str, Any]]] = None
        self._stop_event: Optional[threading.Event] = None
        self._anim: Optional[FuncAnimation] = None

        self._fig, self._axes = plt.subplots(
            5, 1,
            figsize=(7, 9),
            gridspec_kw={"height_ratios": [1.0, 0.8, 2.0, 2.0, 1.5]},
        )
        self._fig.canvas.manager.set_window_title("SED Monitor")
        self._fig.set_facecolor("#1E1E1E")
        self._fig.subplots_adjust(hspace=0.35, left=0.10, right=0.82, top=0.95, bottom=0.03)

        self._ax_audio = self._axes[0]
        self._ax_severity = self._axes[1]
        self._ax_info = self._axes[2]
        self._ax_yamnet = self._axes[3]
        self._ax_asr = self._axes[4]

        for ax in self._axes:
            ax.set_facecolor("#2D2D2D")
            ax.tick_params(colors="#CCCCCC", labelsize=8)
            for spine in ax.spines.values():
                spine.set_color("#555555")

        self._setup_audio_panel()
        self._setup_severity_panel()
        self._setup_info_panel()
        self._setup_yamnet_panel()
        self._setup_asr_panel()

        self._fig.canvas.mpl_connect("close_event", self._on_close)

    def set_update_callback(self, fn: Callable[[], dict[str, Any]]) -> None:
        self._callback = fn

    def set_stop_event(self, evt: threading.Event) -> None:
        self._stop_event = evt

    def run(self) -> None:
        self._anim = FuncAnimation(
            self._fig,
            self._animate,
            interval=self._interval_ms,
            cache_frame_data=False,
        )
        plt.show(block=True)

    def request_stop(self) -> None:
        try:
            plt.close(self._fig)
        except Exception:
            pass

    # -- Panel setup --

    def _setup_audio_panel(self) -> None:
        ax = self._ax_audio
        ax.set_xlim(0, 1)
        ax.set_ylim(-0.5, 1.5)
        ax.set_yticks([0, 1])
        ax.set_yticklabels(["RMS", "Peak"], fontsize=9, color="#CCCCCC")
        ax.set_xticks([])
        ax.set_title("Audio Levels (dBFS)", fontsize=10, color="#EEEEEE", loc="left", pad=4)

        self._audio_bars = ax.barh(
            [0, 1], [0, 0],
            height=0.6,
            color=["#2196F3", "#03A9F4"],
            edgecolor="#555555",
        )
        self._audio_texts = [
            ax.text(1.03, 0, "---dB", va="center", ha="left", fontsize=8, color="#CCCCCC",
                    transform=ax.get_yaxis_transform(), clip_on=False),
            ax.text(1.03, 1, "---dB", va="center", ha="left", fontsize=8, color="#CCCCCC",
                    transform=ax.get_yaxis_transform(), clip_on=False),
        ]

    def _setup_severity_panel(self) -> None:
        ax = self._ax_severity
        ax.set_xlim(0, 1)
        ax.set_ylim(0, 1)
        ax.set_xticks([])
        ax.set_yticks([])
        self._severity_bg = ax.axhspan(0, 1, color=_SEVERITY_COLORS["NORMAL"], alpha=0.3)
        self._severity_text = ax.text(
            0.5, 0.75, "NORMAL  agg=0.00",
            ha="center", va="center",
            fontsize=14, fontweight="bold", color="#EEEEEE",
        )
        self._severity_detail = ax.text(
            0.5, 0.25, "",
            ha="center", va="center",
            fontsize=7, color="#CCCCCC",
            family="monospace",
        )

    def _setup_info_panel(self) -> None:
        ax = self._ax_info
        ax.set_xlim(0, 1)
        ax.set_ylim(0, 1)
        ax.set_xticks([])
        ax.set_yticks([])
        ax.set_title("Active Classes", fontsize=10, color="#EEEEEE", loc="left", pad=4)

        self._info_text = ax.text(
            0.02, 0.95, "(no active classes)",
            va="top", ha="left",
            fontsize=9, color="#9E9E9E",
            family="monospace",
            transform=ax.transAxes,
        )

    def _setup_yamnet_panel(self) -> None:
        ax = self._ax_yamnet
        ax.set_xlim(0, 1)
        ax.set_ylim(0, 1)
        ax.set_xticks([])
        ax.set_yticks([])
        self._yamnet_text = ax.text(
            0.02, 0.95, "(waiting for YAMNet scores)",
            va="top", ha="left",
            fontsize=9, color="#9E9E9E",
            family="monospace",
            transform=ax.transAxes,
        )

    def _setup_asr_panel(self) -> None:
        ax = self._ax_asr
        ax.set_xlim(0, 1)
        ax.set_ylim(0, 1)
        ax.set_xticks([])
        ax.set_yticks([])
        ax.set_title(
            "ASR Results", fontsize=10, color="#64B5F6",
            loc="left", pad=4,
        )

        self._asr_text = ax.text(
            0.02, 0.95, "(waiting for ASR...)",
            va="top", ha="left",
            fontsize=9, color="#9E9E9E",
            transform=ax.transAxes,
        )

    # -- Animation --

    def _animate(self, _frame: int) -> None:
        if self._callback is None:
            return

        try:
            data = self._callback()
            if data is None:
                return

            self._update_audio(data.get("peak_dbfs"), data.get("rms_dbfs"))
            self._update_severity(
                data.get("severity", "NORMAL"),
                data.get("agg_score", 0.0),
                class_states=data.get("class_states", {}),
                tick=_frame,
            )
            self._update_info(data.get("class_states", {}))
            self._update_yamnet(data.get("yamnet_top", []))
            self._update_asr(data.get("asr_results", []))
        except Exception:
            import traceback
            traceback.print_exc()

        if self._stop_event is not None and self._stop_event.is_set():
            self.request_stop()

    def _update_audio(self, peak_dbfs: float | None, rms_dbfs: float | None) -> None:
        rms_r = _db_ratio(rms_dbfs)
        peak_r = _db_ratio(peak_dbfs)
        self._audio_bars[0].set_width(rms_r)
        self._audio_bars[1].set_width(peak_r)

        if rms_dbfs is not None and not math.isnan(rms_dbfs):
            self._audio_texts[0].set_text(f"{rms_dbfs:.1f} dBFS")
        else:
            self._audio_texts[0].set_text("---dB")

        if peak_dbfs is not None and not math.isnan(peak_dbfs):
            self._audio_texts[1].set_text(f"{peak_dbfs:.1f} dBFS")
        else:
            self._audio_texts[1].set_text("---dB")

        # Color based on level
        peak_color = "#F44336" if (peak_dbfs or -99) > -6 else "#03A9F4"
        self._audio_bars[1].set_color(peak_color)

    def _update_severity(
        self, severity: str, agg_score: float, *,
        class_states: dict[str, dict] | None = None, tick: int = 0,
    ) -> None:
        color = _SEVERITY_COLORS.get(severity, _SEVERITY_COLORS["NORMAL"])
        self._severity_bg.set_facecolor(color)
        self._severity_bg.set_alpha(0.3)
        self._severity_text.set_text(f"{severity}   agg={agg_score:.2f}   [tick {tick}]")

        if class_states:
            parts = []
            for label, info in class_states.items():
                if info.get("state") == "ACTIVE":
                    cat = info.get("category", "")
                    parts.append(f"{label}({cat})")
            parts.sort()
            self._severity_detail.set_text("  |  ".join(parts) if parts else "")
        else:
            self._severity_detail.set_text("")

    def _update_info(self, class_states: dict[str, dict]) -> None:
        if not class_states:
            self._info_text.set_text("(no active classes)")
            self._info_text.set_color("#9E9E9E")
            return

        # Sort: ACTIVE > DECAY > ONSET > IDLE, then by score desc
        rank = {"IDLE": 0, "ONSET": 1, "DECAY": 2, "ACTIVE": 3}
        items = []
        for label, info in class_states.items():
            cat = info.get("category", "?")
            st = info.get("state", "IDLE")
            score = float(info.get("score", 0.0))
            items.append((rank.get(st, 0), score, label, cat, st))
        items.sort(key=lambda x: (-x[0], -x[1]))

        lines = []
        for _, score, label, cat, st in items[:10]:
            lines.append(f"  [{st:6s}] {score:.3f}  {label} ({cat})")

        self._info_text.set_text("\n".join(lines))
        self._info_text.set_color("#EEEEEE")

    def _update_yamnet(self, top_scores: list) -> None:
        if not top_scores:
            self._yamnet_text.set_text("(waiting for YAMNet scores)")
            self._yamnet_text.set_color("#9E9E9E")
            return

        lines = []
        for item in top_scores[:8]:
            if isinstance(item, (list, tuple)) and len(item) >= 2:
                label, score = str(item[0]), float(item[1])
                lines.append(f"  {score:.4f}  {label}")
        self._yamnet_text.set_text("\n".join(lines) if lines else "(no scores)")
        self._yamnet_text.set_color("#AADDFF")

    def _update_asr(self, asr_results: list) -> None:
        if not asr_results:
            self._asr_text.set_text("(waiting for ASR...)")
            self._asr_text.set_color("#9E9E9E")
            return

        lines = []
        for r in asr_results[-5:]:  # show last 5
            text = r.get("text", "")
            conf = r.get("confidence", -1.0)
            seg_s = r.get("segment_start_ts", 0.0)
            seg_e = r.get("segment_end_ts", 0.0)
            lang = r.get("language", "?")
            lines.append(
                f"  [{seg_s:6.1f}-{seg_e:.1f}s]"
                f"  conf={conf:.2f}  {lang}"
                f"  \"{text[:60]}\""
            )

        self._asr_text.set_text("\n".join(lines))
        self._asr_text.set_color("#64B5F6")

    def _on_close(self, _event: Any) -> None:
        if self._stop_event is not None:
            self._stop_event.set()
