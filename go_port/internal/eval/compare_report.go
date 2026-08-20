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
