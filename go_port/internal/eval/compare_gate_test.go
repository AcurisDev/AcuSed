package eval

import (
	"math"
	"strings"
	"testing"
)

func obsRms(clip, truth string, y, h, rms float64) FrameObs {
	return FrameObs{Clip: clip, Truth: truth, YamnetScream: y,
		HeadScores: map[string]float64{"scream": h}, RmsDbfs: rms}
}

func TestLevelGatePasses(t *testing.T) {
	g := LevelGate{MinRmsDbForOnset: -55.0, Enabled: true}
	if !g.Passes(-55.0) {
		t.Error("경계값 -55.0은 통과여야(≥)")
	}
	if !g.Passes(-54.9) {
		t.Error("-54.9(더 큰 소리)는 통과")
	}
	if g.Passes(-55.1) {
		t.Error("-55.1(더 조용)은 차단")
	}
	// 미사용이면 항상 통과.
	if !(LevelGate{Enabled: false}).Passes(-120.0) {
		t.Error("게이트 off면 무음도 통과")
	}
}

// 게이트가 침묵 오탐(negative, 조용)을 차단하되 큰 소리 비명(positive)은 안 깎는다.
func TestEvaluateGatedSuppressesSilentFA(t *testing.T) {
	data := []FrameObs{
		// 침묵 negative: 헤드 0.87인데 rms -100 → 게이트가 차단해야.
		obsRms("n", TruthNegative, 0.0, 0.87, -100.0),
		// 큰 소리 positive 비명: head 0.95, rms -20 → 게이트 통과, 발화 유지.
		obsRms("p", TruthPositive, 0.6, 0.95, -20.0),
	}
	gate := LevelGate{MinRmsDbForOnset: -55.0, Enabled: true}
	off := Evaluate(data, CombineAugment, 0, 0.5)
	on := EvaluateGated(data, CombineAugment, 0, 0.5, gate)
	// off: negative 발화(fa 100%), positive 발화(recall 100%).
	if math.Abs(off.FAProxy()-1.0) > 1e-9 || math.Abs(off.RecallProxy()-1.0) > 1e-9 {
		t.Fatalf("off: fa=%.2f recall=%.2f, want 1.0/1.0", off.FAProxy(), off.RecallProxy())
	}
	// on: 침묵 negative 차단 → fa 0%. 큰 소리 positive 유지 → recall 100%.
	if math.Abs(on.FAProxy()-0.0) > 1e-9 {
		t.Fatalf("on: fa=%.2f, want 0 (침묵 오탐 차단)", on.FAProxy())
	}
	if math.Abs(on.RecallProxy()-1.0) > 1e-9 {
		t.Fatalf("on: recall=%.2f, want 1.0 (큰 소리 비명은 안 깎임)", on.RecallProxy())
	}
}

// 게이트가 너무 높으면(진짜 비명 rms보다 높게) recall도 깎인다 — 스윕으로 확인.
func TestGateSweepCutsRecallWhenTooHigh(t *testing.T) {
	data := []FrameObs{
		obsRms("p", TruthPositive, 0.6, 0.95, -30.0), // 비명 rms -30
		obsRms("n", TruthNegative, 0.0, 0.87, -100.0),
	}
	// 게이트 -55: 비명 통과(recall 1.0). 게이트 -25(비명 rms -30보다 높음): 비명도 차단(recall 0).
	loose := EvaluateGated(data, CombineAugment, 0, 0.5, LevelGate{MinRmsDbForOnset: -55, Enabled: true})
	tight := EvaluateGated(data, CombineAugment, 0, 0.5, LevelGate{MinRmsDbForOnset: -25, Enabled: true})
	if loose.RecallProxy() != 1.0 {
		t.Fatalf("loose recall=%.2f, want 1.0", loose.RecallProxy())
	}
	if tight.RecallProxy() != 0.0 {
		t.Fatalf("tight recall=%.2f, want 0 (게이트가 비명보다 높으면 깎임)", tight.RecallProxy())
	}
}

func TestFormatGateComparison(t *testing.T) {
	data := []FrameObs{
		obsRms("n", TruthNegative, 0.0, 0.87, -100.0),
		obsRms("p", TruthPositive, 0.6, 0.95, -20.0),
	}
	out := FormatGateComparison(data, 0.5, 0.5, -55.0)
	if !strings.Contains(out, "게이트 off") || !strings.Contains(out, "게이트 on") {
		t.Fatalf("off/on 헤더 없음:\n%s", out)
	}
	// augment 행: off fa 100 → on fa 0.
	if !strings.Contains(out, "augment") {
		t.Fatalf("augment 행 없음:\n%s", out)
	}
}

// 타임라인 GATED 표시.
func TestTimelineGatedMarker(t *testing.T) {
	data := []FrameObs{obsRms("n", TruthNegative, 0.0, 0.9, -100.0)} // 침묵 FA
	out := FormatTimeline(data, CombineAugment, 0, 0.5, 0.5, 0.5,
		TimelineOpts{Gate: LevelGate{MinRmsDbForOnset: -55, Enabled: true}})
	if !strings.Contains(out, "⊘GATED") {
		t.Fatalf("GATED 표시 없음:\n%s", out)
	}
}
