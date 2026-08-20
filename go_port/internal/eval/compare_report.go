package eval

import (
	"fmt"
	"path/filepath"
	"strings"
)

// FormatConfusion은 2×2 혼동표를 문자열로 만든다(positive/negative 각각).
func FormatConfusion(c Confusion, yThr, hThr float64) string {
	var b strings.Builder
	fmt.Fprintf(&b, "2×2 프레임 혼동표 (yThr=%.3f, hThr=%.3f) — Truth는 클립 GT\n", yThr, hThr)
	fmt.Fprintf(&b, "%-10s %8s %8s %8s %8s %8s\n", "truth", "both", "headOnly", "yamOnly", "neither", "total")
	fmt.Fprintf(&b, "%s\n", strings.Repeat("-", 56))
	for _, t := range []string{TruthPositive, TruthNegative} {
		fmt.Fprintf(&b, "%-10s %8d %8d %8d %8d %8d\n",
			t, c.Both[t], c.HeadOnly[t], c.YamnetOnly[t], c.Neither[t], c.Total[t])
	}
	fmt.Fprintf(&b, "\n해석: positive의 headOnly=미탐 회복 · yamOnly=헤드 미탐 | "+
		"negative의 headOnly=신규 오탐 · yamOnly=헤드가 억제한 오탐\n")
	return b.String()
}

// FormatCombineTable은 4개 결합 방식을 같은 임계에서 비교한다.
func FormatCombineTable(obs []FrameObs, thr, alpha float64) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n결합 방식 비교 (thr=%.3f, α=%.2f)\n", thr, alpha)
	fmt.Fprintf(&b, "%-10s %12s %10s   (recall↑ 좋음 · fa↓ 좋음, 둘 다 _proxy)\n", "mode", "recall_proxy", "fa_proxy")
	fmt.Fprintf(&b, "%s\n", strings.Repeat("-", 44))
	for _, mode := range AllCombineModes {
		m := Evaluate(obs, mode, alpha, thr)
		fmt.Fprintf(&b, "%-10s %11.1f%% %9.1f%%\n", mode, m.RecallProxy()*100, m.FAProxy()*100)
	}
	return b.String()
}

// FormatSweep은 한 방식의 임계 스윕을 (thr, recall, fa) 표로 만든다.
func FormatSweep(obs []FrameObs, mode CombineMode, alpha float64, thrs []float64) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n스윕: %s (α=%.2f)\n", mode, alpha)
	fmt.Fprintf(&b, "%8s %12s %10s\n", "thr", "recall_proxy", "fa_proxy")
	fmt.Fprintf(&b, "%s\n", strings.Repeat("-", 32))
	for _, m := range Sweep(obs, mode, alpha, thrs) {
		fmt.Fprintf(&b, "%8.3f %11.1f%% %9.1f%%\n", m.Threshold, m.RecallProxy()*100, m.FAProxy()*100)
	}
	return b.String()
}

// TimelineOpts는 타임라인 출력 옵션이다(022).
type TimelineOpts struct {
	MaxRows     int  // 클립당 최대 행(0=전부)
	OnlyFlagged bool // 플래그 있는 행만
	ShowTop     bool // YamnetTop 동반 표시
}

// flagSymbol은 플래그를 기호+방식으로 렌더한다.
func flagSymbol(flag string, mode CombineMode) string {
	switch flag {
	case FlagFA:
		return "⚠FA(" + string(mode) + ")"
	case FlagMiss:
		return "✗MISS(" + string(mode) + ")"
	case FlagRecover:
		return "+RECOVER"
	default:
		return "·"
	}
}

// FormatTimeline은 클립별 프레임 궤적을 출력한다(산식 불변 — FrameFlag/Combined 재사용).
func FormatTimeline(obs []FrameObs, mode CombineMode, alpha, yThr, hThr, thr float64, opts TimelineOpts) string {
	var b strings.Builder
	for _, cf := range GroupByClip(obs) {
		fmt.Fprintf(&b, "\n=== %s (%s) — %d frames | flag=%s thr=%.2f α=%.2f ===\n",
			filepath.Base(cf.Clip), truthOrSkip(cf.Truth), len(cf.Frames), mode, thr, alpha)
		fmt.Fprintf(&b, "  %6s %8s %8s %8s   %s\n", "ts", "yamnet", "head", string(mode), "flag")
		rows := 0
		for _, o := range cf.Frames {
			flag := FrameFlag(o, mode, alpha, yThr, hThr, thr)
			if opts.OnlyFlagged && flag == FlagNone {
				continue
			}
			if opts.MaxRows > 0 && rows >= opts.MaxRows {
				fmt.Fprintf(&b, "  … (%d행 생략, --timeline-max-rows)\n", remainingRows(cf.Frames, o.Frame))
				break
			}
			fmt.Fprintf(&b, "  %6.2f %8.3f %8.3f %8.3f   %s\n",
				o.StreamTs, o.YamnetScream, o.headScream(), o.Combined(mode, alpha), flagSymbol(flag, mode))
			if opts.ShowTop && len(o.YamnetTop) > 0 {
				fmt.Fprintf(&b, "       └ yamnet top: %s\n", formatTop(o.YamnetTop))
			}
			rows++
		}
		// 클립 요약: FA/MISS 프레임 수 + 최장 연속 구간(FSM latch 판단용).
		fmt.Fprint(&b, timelineClipSummary(cf, mode, alpha, yThr, hThr, thr))
	}
	return b.String()
}

func truthOrSkip(t string) string {
	if t == "" {
		return "skip"
	}
	return t
}

func remainingRows(frames []FrameObs, fromFrame int) int {
	n := 0
	for _, o := range frames {
		if o.Frame >= fromFrame {
			n++
		}
	}
	return n
}

func formatTop(top []ScoredLabel) string {
	parts := make([]string, 0, len(top))
	for _, s := range top {
		parts = append(parts, fmt.Sprintf("%s %.3f", s.Label, s.Score))
	}
	return strings.Join(parts, " / ")
}

// timelineClipSummary는 클립 한 줄 요약(오탐/미탐 프레임 수 + 최장 연속)이다.
func timelineClipSummary(cf ClipFrames, mode CombineMode, alpha, yThr, hThr, thr float64) string {
	target := FlagFA
	if cf.Truth == TruthPositive {
		target = FlagMiss
	}
	if cf.Truth == "" {
		return ""
	}
	var flagged int
	for _, o := range cf.Frames {
		if FrameFlag(o, mode, alpha, yThr, hThr, thr) == target {
			flagged++
		}
	}
	n := len(cf.Frames)
	pct := 0.0
	if n > 0 {
		pct = 100 * float64(flagged) / float64(n)
	}
	run, lo, hi := LongestFlaggedRun(cf.Frames, target, mode, alpha, yThr, hThr, thr)
	label := "FA"
	if target == FlagMiss {
		label = "MISS"
	}
	if run > 0 {
		return fmt.Sprintf("  요약: %s %d/%d frames (%.0f%%), 최장 연속 %d프레임(%.2f~%.2fs)\n",
			label, flagged, n, pct, run, lo, hi)
	}
	return fmt.Sprintf("  요약: %s %d/%d frames (%.0f%%)\n", label, flagged, n, pct)
}

// FormatClipMax는 클립별 max(YAMNet, 헤드) 요약이다.
func FormatClipMax(cms []ClipMax) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n클립별 max 스코어\n")
	fmt.Fprintf(&b, "%-24s %-9s %6s %12s %10s\n", "클립", "truth", "프레임", "yamnet_max", "head_max")
	fmt.Fprintf(&b, "%s\n", strings.Repeat("-", 66))
	for _, cm := range cms {
		t := cm.Truth
		if t == "" {
			t = "skip"
		}
		fmt.Fprintf(&b, "%-24s %-9s %6d %12.3f %10.3f\n",
			filepath.Base(cm.Clip), t, cm.Frames, cm.YamnetScream, cm.HeadScream)
	}
	return b.String()
}
