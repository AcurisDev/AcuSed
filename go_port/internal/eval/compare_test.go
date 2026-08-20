package eval

import (
	"math"
	"testing"
)

func obs(clip string, truth string, y, h float64) FrameObs {
	return FrameObs{Clip: clip, Truth: truth, YamnetScream: y, HeadScores: map[string]float64{"scream": h}}
}

func TestCombinedModes(t *testing.T) {
	o := obs("c", TruthPositive, 0.4, 0.9)
	cases := map[CombineMode]float64{
		CombineAugment: 0.9, // max
		CombineReplace: 0.9, // h
		CombineGate:    0.4, // min
	}
	for mode, want := range cases {
		if got := o.Combined(mode, 0.5); math.Abs(got-want) > 1e-9 {
			t.Errorf("%s = %.3f, want %.3f", mode, got, want)
		}
	}
	// weighted α=0.5 → 0.5*0.4 + 0.5*0.9 = 0.65
	if got := o.Combined(CombineWeighted, 0.5); math.Abs(got-0.65) > 1e-9 {
		t.Errorf("weighted = %.3f, want 0.65", got)
	}
}

func TestBuildConfusion(t *testing.T) {
	data := []FrameObs{
		obs("p", TruthPositive, 0.9, 0.9), // both
		obs("p", TruthPositive, 0.1, 0.9), // headOnly (미탐 회복)
		obs("p", TruthPositive, 0.9, 0.1), // yamnetOnly (헤드 미탐)
		obs("p", TruthPositive, 0.1, 0.1), // neither
		obs("n", TruthNegative, 0.1, 0.9), // headOnly (신규 오탐)
		obs("n", TruthNegative, 0.9, 0.1), // yamnetOnly (헤드가 억제)
	}
	c := BuildConfusion(data, 0.5, 0.5)
	if c.Both[TruthPositive] != 1 || c.HeadOnly[TruthPositive] != 1 ||
		c.YamnetOnly[TruthPositive] != 1 || c.Neither[TruthPositive] != 1 {
		t.Fatalf("positive 분류 오류: %+v", c)
	}
	if c.HeadOnly[TruthNegative] != 1 || c.YamnetOnly[TruthNegative] != 1 {
		t.Fatalf("negative 분류 오류: %+v", c)
	}
	if c.Total[TruthPositive] != 4 || c.Total[TruthNegative] != 2 {
		t.Fatalf("total 오류: %+v", c.Total)
	}
	// Truth 없는 프레임은 집계 제외.
	c2 := BuildConfusion([]FrameObs{obs("x", "", 0.9, 0.9)}, 0.5, 0.5)
	if c2.Total[TruthPositive]+c2.Total[TruthNegative] != 0 {
		t.Fatal("빈 Truth는 집계에서 빠져야 한다")
	}
}

func TestEvaluateProxies(t *testing.T) {
	data := []FrameObs{
		obs("p", TruthPositive, 0.9, 0.9),
		obs("p", TruthPositive, 0.1, 0.1),
		obs("n", TruthNegative, 0.9, 0.9),
		obs("n", TruthNegative, 0.1, 0.1),
	}
	// augment, thr 0.5: positive 1/2 발화, negative 1/2 발화.
	m := Evaluate(data, CombineAugment, 0.5, 0.5)
	if m.PosFrames != 2 || m.NegFrames != 2 || m.PosFired != 1 || m.NegFired != 1 {
		t.Fatalf("카운트 오류: %+v", m)
	}
	if math.Abs(m.RecallProxy()-0.5) > 1e-9 || math.Abs(m.FAProxy()-0.5) > 1e-9 {
		t.Fatalf("proxy 오류: recall=%.3f fa=%.3f", m.RecallProxy(), m.FAProxy())
	}
}

// ★ 019의 구조적 사실 재현: augment는 오탐을 못 줄이고(gate는 줄인다) — 방식별 트레이드오프.
func TestGateReducesFAvsAugment(t *testing.T) {
	// negative 프레임: YAMNet 오점화(0.9)인데 헤드는 낮음(0.2) — 헤드가 "아니다"라고 함.
	data := []FrameObs{
		obs("n", TruthNegative, 0.9, 0.2), // YAMNet 오탐, 헤드 억제
		obs("p", TruthPositive, 0.9, 0.9), // 진짜 비명
	}
	thr := 0.5
	aug := Evaluate(data, CombineAugment, 0, thr)
	gate := Evaluate(data, CombineGate, 0, thr)
	// augment=max(0.9,0.2)=0.9 → negative 발화(오탐 유지). gate=min=0.2 → negative 억제(오탐 제거).
	if aug.FAProxy() <= gate.FAProxy() {
		t.Fatalf("gate가 augment보다 fa_proxy를 낮춰야 한다: aug=%.2f gate=%.2f", aug.FAProxy(), gate.FAProxy())
	}
	// 단, gate는 positive도 min이라 재현율 손실 위험 — 여기선 positive 둘 다 0.9라 유지.
	if gate.RecallProxy() < 1.0 {
		t.Fatalf("이 케이스 gate recall은 1.0이어야: %.2f", gate.RecallProxy())
	}
}

func TestSweepMonotonic(t *testing.T) {
	data := []FrameObs{
		obs("p", TruthPositive, 0.3, 0.7),
		obs("p", TruthPositive, 0.6, 0.9),
		obs("n", TruthNegative, 0.2, 0.4),
	}
	thrs := LinThresholds(0.0, 1.0, 11)
	sw := Sweep(data, CombineReplace, 0, thrs)
	// 임계가 오르면 발화 프레임 수는 단조 비증가 → recall/fa 단조 비증가.
	for i := 1; i < len(sw); i++ {
		if sw[i].RecallProxy() > sw[i-1].RecallProxy()+1e-9 {
			t.Fatalf("recall_proxy가 임계 증가에 단조 비증가여야: %.2f→%.2f", sw[i-1].RecallProxy(), sw[i].RecallProxy())
		}
		if sw[i].FAProxy() > sw[i-1].FAProxy()+1e-9 {
			t.Fatalf("fa_proxy가 단조 비증가여야: %.2f→%.2f", sw[i-1].FAProxy(), sw[i].FAProxy())
		}
	}
}

func TestClipTruth(t *testing.T) {
	pos := Expect{MustIncludeCategories: []string{"human_scream_shout", "loud_unknown"}}
	neg := Expect{MustNotTrigger: []string{"human_scream_shout"}}
	none := Expect{MustIncludeCategories: []string{"glass_break_hard"}}
	if ClipTruth(pos, "human_scream_shout") != TruthPositive {
		t.Error("positive 판정 실패")
	}
	if ClipTruth(neg, "human_scream_shout") != TruthNegative {
		t.Error("negative 판정 실패")
	}
	if ClipTruth(none, "human_scream_shout") != "" {
		t.Error("무관 클립은 skip('')이어야")
	}
}

func TestSummarizeByClip(t *testing.T) {
	data := []FrameObs{
		obs("a", TruthPositive, 0.3, 0.7),
		obs("a", TruthPositive, 0.6, 0.4),
		obs("b", TruthNegative, 0.9, 0.1),
	}
	cms := SummarizeByClip(data)
	if len(cms) != 2 || cms[0].Clip != "a" || cms[1].Clip != "b" {
		t.Fatalf("클립 요약/정렬 오류: %+v", cms)
	}
	if math.Abs(cms[0].YamnetScream-0.6) > 1e-9 || math.Abs(cms[0].HeadScream-0.7) > 1e-9 {
		t.Fatalf("a max 오류: %+v", cms[0])
	}
	if cms[0].Frames != 2 {
		t.Fatalf("a 프레임수 오류: %d", cms[0].Frames)
	}
}
