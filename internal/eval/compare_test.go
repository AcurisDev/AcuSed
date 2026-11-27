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

// 기존 4종이 Fires 경유로도 Combined≥HeadThr과 동일 판정인지(리팩터 무해 증명).
func TestFiresLegacyEqualsCombined(t *testing.T) {
	cases := []FrameObs{
		obs("c", TruthPositive, 0.4, 0.9),
		obs("c", TruthNegative, 0.05, 0.98),
		obs("c", TruthPositive, 0.84, 0.38),
	}
	for _, o := range cases {
		for _, mode := range AllCombineModes {
			p := CombineParams{Alpha: 0.5, HeadThr: 0.6}
			want := o.Combined(mode, p.Alpha) >= p.HeadThr
			if got := Fires(o, mode, p); got != want {
				t.Errorf("%s Fires=%v, Combined≥thr=%v (y=%.2f h=%.2f)", mode, got, want, o.YamnetScream, o.headScream())
			}
		}
	}
}

// and_gate 경계값: head·yamnet 각각 임계 경계에서 AND 판정.
func TestFiresAndGate(t *testing.T) {
	p := CombineParams{HeadThr: 0.824, YamnetThr: 0.15}
	// 진짜 비명: head 0.98, yamnet 0.38 → 둘 다 통과.
	if !Fires(obs("p", TruthPositive, 0.38, 0.98), CombineAndGate, p) {
		t.Error("진짜 비명(head 0.98/yam 0.38)은 발화해야")
	}
	// loud-speech 오탐: head 0.95인데 yamnet 0.05 → AND 미충족(YAMNet 미달).
	if Fires(obs("n", TruthNegative, 0.05, 0.95), CombineAndGate, p) {
		t.Error("loud-speech(head 0.95/yam 0.05)는 AND에서 걸러져야")
	}
	// 경계: head=0.824(≥), yamnet=0.15(≥) → 발화.
	if !Fires(obs("b", TruthPositive, 0.15, 0.824), CombineAndGate, p) {
		t.Error("경계값(head=0.824, yam=0.15)은 발화(≥)")
	}
	// 경계 아래: yamnet 0.149 → 미발화.
	if Fires(obs("b", TruthPositive, 0.149, 0.824), CombineAndGate, p) {
		t.Error("yamnet 0.149(<0.15)는 미발화")
	}
}

// ClipFires hold: 연속 holdSteps 프레임 충족 시에만 true.
func TestClipFiresHold(t *testing.T) {
	p := CombineParams{HeadThr: 0.824, YamnetThr: 0.15}
	fire := obs("c", TruthPositive, 0.4, 0.9)  // and_gate 발화
	quiet := obs("c", TruthPositive, 0.4, 0.1) // 미발화
	// 발화 1, 미발화 1, 발화 2연속.
	rows := []FrameObs{fire, quiet, fire, fire}
	if !ClipFires(rows, CombineAndGate, p, 1) {
		t.Error("hold=1: 발화 프레임 있으면 true")
	}
	if !ClipFires(rows, CombineAndGate, p, 2) {
		t.Error("hold=2: 끝의 2연속으로 true")
	}
	if ClipFires(rows, CombineAndGate, p, 3) {
		t.Error("hold=3: 3연속 없으므로 false")
	}
	if ClipFires([]FrameObs{quiet, quiet}, CombineAndGate, p, 1) {
		t.Error("발화 프레임 없으면 false")
	}
}

// ClipCounts / SafetyMargins: 클립 단위 검출·오탐과 분리 마진.
func TestClipCountsAndSafetyMargin(t *testing.T) {
	p := CombineParams{HeadThr: 0.824, YamnetThr: 0.15}
	data := []FrameObs{
		// positive 클립: head 0.98 · yamnet 0.38(진짜 비명) → and_gate 발화.
		obs("pos", TruthPositive, 0.38, 0.98),
		// negative 클립: head 0.95 · yamnet 0.05(loud-speech) → and_gate 미발화(오탐 아님).
		obs("neg", TruthNegative, 0.05, 0.95),
	}
	pf, pt, nf, nt := ClipCounts(data, CombineAndGate, p, 1)
	if pf != 1 || pt != 1 || nf != 0 || nt != 1 {
		t.Fatalf("ClipCounts=%d/%d %d/%d, want 1/1 0/1 (and_gate가 loud-speech 걸러야)", pf, pt, nf, nt)
	}
	// augment(단일점수, MAX)는 loud-speech도 발화 → 오탐.
	pfA, _, nfA, _ := ClipCounts(data, CombineAugment, p, 1)
	if pfA != 1 || nfA != 1 {
		t.Fatalf("augment ClipCounts pos=%d neg=%d, want 1 1 (MAX는 loud-speech 오탐)", pfA, nfA)
	}
	// 안전 마진: head≥0.824 프레임의 yamnet_scream 최대. POS 0.38 vs NEG 0.05.
	sms := SafetyMargins(data, 0.824)
	var posMax, negMax float64 = -1, -1
	for _, sm := range sms {
		if sm.Truth == TruthPositive {
			posMax = sm.MaxYamnetScream
		}
		if sm.Truth == TruthNegative {
			negMax = sm.MaxYamnetScream
		}
	}
	if math.Abs(posMax-0.38) > 1e-9 || math.Abs(negMax-0.05) > 1e-9 {
		t.Fatalf("안전마진 posMax=%.3f negMax=%.3f, want 0.38 0.05", posMax, negMax)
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
