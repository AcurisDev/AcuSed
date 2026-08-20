package eval

import (
	"fmt"
	"math"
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

// FormatGateComparison은 결합 4종을 게이트 off/on 나란히 비교한다(023 핵심 산출물).
func FormatGateComparison(obs []FrameObs, thr, alpha, gateDb float64) string {
	var b strings.Builder
	gate := LevelGate{MinRmsDbForOnset: gateDb, Enabled: true}
	fmt.Fprintf(&b, "\n레벨 게이트 off vs on(%.0fdB) — thr=%.2f α=%.2f (recall↑ · fa↓, _proxy)\n", gateDb, thr, alpha)
	fmt.Fprintf(&b, "%-10s %20s %20s\n", "mode", "게이트 off", "게이트 on")
	fmt.Fprintf(&b, "%-10s %10s %8s %10s %8s\n", "", "recall", "fa", "recall", "fa")
	fmt.Fprintf(&b, "%s\n", strings.Repeat("-", 52))
	for _, mode := range AllCombineModes {
		off := Evaluate(obs, mode, alpha, thr)
		on := EvaluateGated(obs, mode, alpha, thr, gate)
		fmt.Fprintf(&b, "%-10s %9.1f%% %7.1f%% %9.1f%% %7.1f%%\n",
			mode, off.RecallProxy()*100, off.FAProxy()*100, on.RecallProxy()*100, on.FAProxy()*100)
	}
	return b.String()
}

// FormatGateSweep은 게이트 dB를 훑어 (gate_db, recall, fa)를 낸다 — 침묵 오탐이 언제 사라지고
// 언제부터 진짜 비명을 깎기 시작하는지 본다(023).
func FormatGateSweep(obs []FrameObs, mode CombineMode, thr, alpha float64, dbs []float64) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n게이트 dB 스윕: %s (thr=%.2f α=%.2f)\n", mode, thr, alpha)
	fmt.Fprintf(&b, "%8s %12s %10s\n", "gate_db", "recall_proxy", "fa_proxy")
	fmt.Fprintf(&b, "%s\n", strings.Repeat("-", 32))
	// off 기준선.
	off := Evaluate(obs, mode, alpha, thr)
	fmt.Fprintf(&b, "%8s %11.1f%% %9.1f%%\n", "off", off.RecallProxy()*100, off.FAProxy()*100)
	for _, db := range dbs {
		m := EvaluateGated(obs, mode, alpha, thr, LevelGate{MinRmsDbForOnset: db, Enabled: true})
		fmt.Fprintf(&b, "%8.0f %11.1f%% %9.1f%%\n", db, m.RecallProxy()*100, m.FAProxy()*100)
	}
	return b.String()
}

// FormatCombineHoldTable은 결합 방식(and_gate 포함)을 **클립 단위** 검출/오탐으로 hold별 비교한다(025).
// 프레임 proxy(FormatCombineTable)와 달리 "클립이 발화하는가"를 본다 — 결합 방식 선택에 직관적.
func FormatCombineHoldTable(obs []FrameObs, p CombineParams, holds []int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n결합 방식 × hold — 클립 단위 검출(pos)/오탐(neg) (headThr=%.3f yamnetThr=%.3f α=%.2f)\n",
		p.HeadThr, p.YamnetThr, p.Alpha)
	fmt.Fprintf(&b, "%-10s", "mode")
	for _, h := range holds {
		fmt.Fprintf(&b, "   hold=%d(검출/오탐)", h)
	}
	fmt.Fprintln(&b)
	fmt.Fprintf(&b, "%s\n", strings.Repeat("-", 10+len(holds)*20))
	for _, mode := range AllCombineModesWithAnd {
		fmt.Fprintf(&b, "%-10s", mode)
		for _, h := range holds {
			pf, pt, nf, nt := ClipCounts(obs, mode, p, h)
			fmt.Fprintf(&b, "        %d/%d / %d/%d", pf, pt, nf, nt)
		}
		fmt.Fprintln(&b)
	}
	fmt.Fprintf(&b, "\n해석: 검출 %d/%d 완전 + 오탐 0/%d 이 목표. 단일점수 모드는 YamnetThr 무시(=Combined≥HeadThr).\n",
		posClips(obs), posClips(obs), negClips(obs))
	return b.String()
}

// FormatYamnetSweep은 and_gate의 YAMNet 임계를 훑어 (ythr, 검출, 오탐)을 낸다(025).
// 평탄 구간(결과 불변 범위)이 넓을수록 튜닝 민감도가 낮아 안전하다.
func FormatYamnetSweep(obs []FrameObs, headThr float64, holdSteps int, ythrs []float64) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\nand_gate YAMNet 임계 스윕 (headThr=%.3f hold=%d) — 클립 단위\n", headThr, holdSteps)
	fmt.Fprintf(&b, "%10s %14s %12s\n", "yamnet_thr", "검출(pos)", "오탐(neg)")
	fmt.Fprintf(&b, "%s\n", strings.Repeat("-", 38))
	for _, yt := range ythrs {
		pf, pt, nf, nt := ClipCounts(obs, CombineAndGate, CombineParams{HeadThr: headThr, YamnetThr: yt}, holdSteps)
		fmt.Fprintf(&b, "%10.3f %11d/%d %10d/%d\n", yt, pf, pt, nf, nt)
	}
	return b.String()
}

// FormatSafetyMargin은 클립별 "head≥headThr 프레임의 yamnet_scream 최대"를 POS/NEG로 나눠 낸다(025).
// and_gate 분리의 신뢰 근거 — 최저 POS와 최고 NEG의 격차가 곧 임계 여유다.
func FormatSafetyMargin(obs []FrameObs, headThr float64) string {
	var b strings.Builder
	sms := SafetyMargins(obs, headThr)
	fmt.Fprintf(&b, "\n안전 마진 — head≥%.3f 프레임에서의 yamnet_scream 최대 (POS는 높을수록·NEG는 낮을수록 좋음)\n", headThr)
	fmt.Fprintf(&b, "%-26s %-9s %10s %16s\n", "클립", "truth", "head발화", "yamnet_scream_max")
	fmt.Fprintf(&b, "%s\n", strings.Repeat("-", 64))
	minPos, maxNeg := math.Inf(1), math.Inf(-1)
	for _, sm := range sms {
		val := "—(head 발화 없음)"
		if sm.HeadFiredFrames > 0 {
			val = fmt.Sprintf("%.3f", sm.MaxYamnetScream)
			if sm.Truth == TruthPositive && sm.MaxYamnetScream < minPos {
				minPos = sm.MaxYamnetScream
			}
			if sm.Truth == TruthNegative && sm.MaxYamnetScream > maxNeg {
				maxNeg = sm.MaxYamnetScream
			}
		}
		fmt.Fprintf(&b, "%-26s %-9s %10d %16s\n", filepath.Base(sm.Clip), sm.Truth, sm.HeadFiredFrames, val)
	}
	if !math.IsInf(minPos, 1) && !math.IsInf(maxNeg, -1) {
		ratio := math.Inf(1)
		if maxNeg > 0 {
			ratio = minPos / maxNeg
		}
		fmt.Fprintf(&b, "\n분리 마진: 최저 POS %.3f vs 최고 NEG %.3f", minPos, maxNeg)
		if math.IsInf(ratio, 1) {
			fmt.Fprintf(&b, " (NEG=0 → 완전 분리)\n")
		} else {
			fmt.Fprintf(&b, " (%.1f배). 이 사이 어느 YamnetThr도 두 부류를 가른다.\n", ratio)
		}
	}
	return b.String()
}

func posClips(obs []FrameObs) int {
	n := 0
	for _, cf := range GroupByClip(obs) {
		if cf.Truth == TruthPositive {
			n++
		}
	}
	return n
}

func negClips(obs []FrameObs) int {
	n := 0
	for _, cf := range GroupByClip(obs) {
		if cf.Truth == TruthNegative {
			n++
		}
	}
	return n
}

// TimelineOpts는 타임라인 출력 옵션이다(022).
type TimelineOpts struct {
	MaxRows     int       // 클립당 최대 행(0=전부)
	OnlyFlagged bool      // 플래그 있는 행만
	ShowTop     bool      // YamnetTop 동반 표시
	Gate        LevelGate // Enabled면 rms<임계 프레임을 ⊘GATED로 표시(발화 억제)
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
		fmt.Fprintf(&b, "  %6s %8s %8s %8s %8s   %s\n", "ts", "rms_db", "yamnet", "head", string(mode), "flag")
		rows := 0
		for _, o := range cf.Frames {
			flag := FrameFlag(o, mode, alpha, yThr, hThr, thr)
			gated := opts.Gate.Enabled && !opts.Gate.Passes(o.RmsDbfs)
			// 게이트가 발화(FA/RECOVER)를 억제하면 ⊘GATED로 보인다(억제 후 flag는 무의미).
			marker := flagSymbol(flag, mode)
			if gated && flag != FlagNone {
				marker = "⊘GATED(was " + flag + ")"
			} else if gated {
				marker = "⊘GATED"
			}
			if opts.OnlyFlagged && flag == FlagNone && !gated {
				continue
			}
			if opts.MaxRows > 0 && rows >= opts.MaxRows {
				fmt.Fprintf(&b, "  … (%d행 생략, --timeline-max-rows)\n", remainingRows(cf.Frames, o.Frame))
				break
			}
			fmt.Fprintf(&b, "  %6.2f %8.1f %8.3f %8.3f %8.3f   %s\n",
				o.StreamTs, o.RmsDbfs, o.YamnetScream, o.headScream(), o.Combined(mode, alpha), marker)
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
