package detect

// aggregate_groups(GD-070) 단위 테스트 — 그룹 on/off 각각.
// 골든(12종)이 "그룹 미선언 = 기존 경로 불변"의 1차 증명이고, 여기서는 억제 규칙 자체와
// soft_policy 상호작용(가장 놓치기 쉬운 지점)을 고정한다.

import (
	"math"
	"testing"
)

// catWith는 단일 클래스 카테고리를 만든다(임계값은 즉시 ACTIVE로 가도록 낮게).
func catWith(name string, weight float64, label string) CategorySpec {
	return CategorySpec{
		Name:           name,
		SeverityWeight: weight,
		Classes: []ClassSpec{{
			Label: label, EmaAlpha: 1.0, PeakHoldGamma: 0.85,
			OnsetThreshold: 0.2, ActiveThreshold: 0.3, DecayThreshold: 0.15, IdleThreshold: 0.1,
			OnsetHoldSteps: 0, DecayHoldSteps: 1, RecentLatchSteps: 0,
		}},
	}
}

func baseCfg(cats ...CategorySpec) EventDetectionConfig {
	return EventDetectionConfig{
		Categories: cats,
		Aggregate: AggregateFsmConfig{
			AttentionThreshold: 1.0, WarningThreshold: 2.0, EmergencyThreshold: 3.0,
			NormalThreshold: 0.5, AttentionDownThreshold: 1.5, WarningDownThreshold: 2.5,
			HoldSteps: 6, EmergencyConfirmSteps: 0, ScoreInfluence: 0.0,
		},
		LevelGate: LevelGateConfig{
			MinRmsDbForOnset: -200, SilenceRmsDb: -300,
			WeightLminDb: -300, WeightLmaxDb: -200, SilenceDecayHoldScale: 1.0,
		},
	}
}

// aggAfter는 주어진 점수로 n스텝 돌린 뒤 aggregate 점수를 반환한다.
func aggAfter(t *testing.T, cfg EventDetectionConfig, scores map[string]float64, n int) float64 {
	t.Helper()
	d := NewDetector(cfg)
	rms := -20.0
	for i := 0; i < n; i++ {
		d.ProcessScores(scores, float64(i)*0.48, &rms)
	}
	return d.Snapshot().AggregateScore
}

// 그룹 off: 상관 카테고리 3개가 그대로 SUM된다(현행 동작).
// 그룹 on: 그룹 최대만 남는다.
func TestAggregateGroupMaxSuppressesCorrelated(t *testing.T) {
	cfg := baseCfg(
		catWith("scream", 2.8, "Screaming"),
		catWith("crying", 2.8, "Wail"),
		catWith("groan", 2.5, "Groan"),
	)
	scores := map[string]float64{"Screaming": 0.9, "Wail": 0.9, "Groan": 0.9}

	off := aggAfter(t, cfg, scores, 4)
	if math.Abs(off-(2.8+2.8+2.5)) > 1e-9 {
		t.Fatalf("그룹 off = %.4f, want 8.1 (기존 SUM)", off)
	}

	cfg.AggregateGroups = []AggregateGroupSpec{{
		Name: "human_distress", Mode: GroupModeMax,
		Categories: []string{"scream", "crying", "groan"},
	}}
	on := aggAfter(t, cfg, scores, 4)
	if math.Abs(on-2.8) > 1e-9 {
		t.Fatalf("그룹 on = %.4f, want 2.8 (그룹 최대만)", on)
	}
}

// 그룹 밖 카테고리는 그대로 합산된다.
func TestAggregateGroupLeavesOutsidersAlone(t *testing.T) {
	cfg := baseCfg(
		catWith("scream", 2.8, "Screaming"),
		catWith("crying", 2.8, "Wail"),
		catWith("glass", 2.0, "Glass"),
	)
	cfg.AggregateGroups = []AggregateGroupSpec{{
		Name: "human_distress", Mode: GroupModeMax, Categories: []string{"scream", "crying"},
	}}
	got := aggAfter(t, cfg, map[string]float64{"Screaming": 0.9, "Wail": 0.9, "Glass": 0.9}, 4)
	if math.Abs(got-(2.8+2.0)) > 1e-9 {
		t.Fatalf("= %.4f, want 4.8 (그룹 max 2.8 + 그룹 밖 2.0)", got)
	}
}

// ★ 함정: 그룹 MAX가 비-soft 카테고리를 0으로 눌러도 **soft cap이 걸리면 안 된다**.
// soft/nonsoft 판정은 억제 **이전** 기여로 한다(GD-070).
func TestAggregateGroupDoesNotFlipSoftPolicyCap(t *testing.T) {
	soft := catWith("soft_cat", 2.8, "SoftLabel")
	soft.SoftPolicy = SoftPolicyConfig{NoConfirmAlone: true}
	nonsoft := catWith("hard_cat", 1.0, "HardLabel") // 같은 그룹이지만 기여가 작아 억제된다
	cfg := baseCfg(soft, nonsoft)
	cfg.AggregateGroups = []AggregateGroupSpec{{
		Name: "g", Mode: GroupModeMax, Categories: []string{"soft_cat", "hard_cat"},
	}}
	got := aggAfter(t, cfg, map[string]float64{"SoftLabel": 0.9, "HardLabel": 0.9}, 4)
	// 비-soft(hard_cat)가 억제됐지만 "점화됐다"로 세므로 캡이 걸리지 않는다 → 2.8 그대로.
	if math.Abs(got-2.8) > 1e-9 {
		t.Fatalf("= %.4f, want 2.8 (억제된 비-soft도 anyNonsoft로 센다 — 캡 금지)", got)
	}

	// 대조: 진짜로 soft만 점화되면 캡(WarningThreshold-1e-6)이 걸린다.
	cfg2 := baseCfg(soft)
	got2 := aggAfter(t, cfg2, map[string]float64{"SoftLabel": 0.9}, 4)
	if math.Abs(got2-(2.0-1e-6)) > 1e-9 {
		t.Fatalf("= %.6f, want ~2.0 (soft 단독은 캡)", got2)
	}
}

// residual_max: 그룹 밖 최대를 넘지 못하면 0.
func TestResidualMaxSuppressedWhenExplained(t *testing.T) {
	cfg := baseCfg(
		catWith("scream", 2.8, "Screaming"),
		catWith("loud_unknown", 2.3, "__loud_unknown__"),
	)
	scores := map[string]float64{"Screaming": 0.9, "__loud_unknown__": 0.9}

	off := aggAfter(t, cfg, scores, 4)
	if math.Abs(off-(2.8+2.3)) > 1e-9 {
		t.Fatalf("off = %.4f, want 5.1", off)
	}

	cfg.AggregateGroups = []AggregateGroupSpec{{
		Name: "unexplained", Mode: GroupModeResidualMax, Categories: []string{"loud_unknown"},
	}}
	on := aggAfter(t, cfg, scores, 4)
	if math.Abs(on-2.8) > 1e-9 {
		t.Fatalf("on = %.4f, want 2.8 (잔차는 이미 설명됨 → 억제)", on)
	}
}

// residual_max: 아무것도 설명하지 못하면 **잔차가 살아남는다**(과교정 방지).
func TestResidualMaxSurvivesWhenUnexplained(t *testing.T) {
	cfg := baseCfg(
		catWith("scream", 2.8, "Screaming"),
		catWith("loud_unknown", 2.3, "__loud_unknown__"),
	)
	cfg.AggregateGroups = []AggregateGroupSpec{{
		Name: "unexplained", Mode: GroupModeResidualMax, Categories: []string{"loud_unknown"},
	}}
	// scream 무점화 → 그룹 밖 최대 0 → 잔차 유지.
	got := aggAfter(t, cfg, map[string]float64{"Screaming": 0.0, "__loud_unknown__": 0.9}, 4)
	if math.Abs(got-2.3) > 1e-9 {
		t.Fatalf("= %.4f, want 2.3 (설명되지 않은 큰 소리는 살아남아야 한다)", got)
	}
}

// max 그룹이 먼저 적용된 **뒤** residual_max가 비교된다(적용 순서 고정).
func TestGroupOrderMaxThenResidual(t *testing.T) {
	cfg := baseCfg(
		catWith("scream", 2.8, "Screaming"),
		catWith("crying", 2.8, "Wail"),
		catWith("loud_unknown", 2.3, "__loud_unknown__"),
	)
	cfg.AggregateGroups = []AggregateGroupSpec{
		{Name: "distress", Mode: GroupModeMax, Categories: []string{"scream", "crying"}},
		{Name: "unexplained", Mode: GroupModeResidualMax, Categories: []string{"loud_unknown"}},
	}
	got := aggAfter(t, cfg, map[string]float64{"Screaming": 0.9, "Wail": 0.9, "__loud_unknown__": 0.9}, 4)
	// distress max = 2.8, 잔차 2.3 ≤ 2.8 → 억제 → 2.8.
	if math.Abs(got-2.8) > 1e-9 {
		t.Fatalf("= %.4f, want 2.8", got)
	}
}

// Step 경로와 Snapshot 경로가 같은 aggregate를 봐야 한다(호출 지점이 둘이다).
func TestGroupAppliesToBothStepAndSnapshot(t *testing.T) {
	cfg := baseCfg(
		catWith("scream", 2.8, "Screaming"),
		catWith("crying", 2.8, "Wail"),
	)
	cfg.AggregateGroups = []AggregateGroupSpec{{
		Name: "d", Mode: GroupModeMax, Categories: []string{"scream", "crying"},
	}}
	d := NewDetector(cfg)
	rms := -20.0
	scores := map[string]float64{"Screaming": 0.9, "Wail": 0.9}
	var lastFromStep float64
	for i := 0; i < 4; i++ {
		_, sev := d.ProcessScores(scores, float64(i)*0.48, &rms)
		if sev != nil {
			lastFromStep = sev.AggregateScore
		}
	}
	snap := d.Snapshot().AggregateScore
	if math.Abs(snap-2.8) > 1e-9 {
		t.Fatalf("Snapshot = %.4f, want 2.8", snap)
	}
	if lastFromStep > 0 && math.Abs(lastFromStep-snap) > 1e-9 {
		t.Fatalf("Step 경로(%.4f) != Snapshot(%.4f)", lastFromStep, snap)
	}
}

// 알 수 없는 카테고리는 조용히 무시(패닉 금지) — 코드로 직접 구성한 config 방어.
func TestUnknownCategoryInGroupIgnored(t *testing.T) {
	cfg := baseCfg(catWith("scream", 2.8, "Screaming"))
	cfg.AggregateGroups = []AggregateGroupSpec{{
		Name: "g", Mode: GroupModeMax, Categories: []string{"nope", "alsonope"},
	}}
	got := aggAfter(t, cfg, map[string]float64{"Screaming": 0.9}, 4)
	if math.Abs(got-2.8) > 1e-9 {
		t.Fatalf("= %.4f, want 2.8 (빈 그룹은 무시)", got)
	}
}

// ---- 로더 검증 ----

func TestParseAggregateGroups(t *testing.T) {
	cfg, err := ParseConfigYAML([]byte(`
categories:
  - name: scream
    severity_weight: 2.8
    classes: [{label: "Screaming"}]
  - name: crying
    severity_weight: 2.8
    classes: [{label: "Wail"}]
aggregate_groups:
  - name: human_distress
    mode: max
    categories: [scream, crying]
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.AggregateGroups) != 1 {
		t.Fatalf("groups = %d", len(cfg.AggregateGroups))
	}
	g := cfg.AggregateGroups[0]
	if g.Name != "human_distress" || g.Mode != GroupModeMax || len(g.Categories) != 2 {
		t.Fatalf("파싱 결과 = %+v", g)
	}
}

// 키가 없으면 nil — 기존 YAML 하위호환(그룹 미선언 경로).
func TestParseWithoutAggregateGroups(t *testing.T) {
	cfg, err := ParseConfigYAML([]byte(`
categories:
  - name: scream
    severity_weight: 2.8
    classes: [{label: "Screaming"}]
`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AggregateGroups != nil {
		t.Fatalf("미선언이면 nil이어야 한다: %+v", cfg.AggregateGroups)
	}
}

// 잘못 선언된 그룹은 **조용히 점수를 억제**하므로 로드 시점에 거부한다.
func TestParseAggregateGroupsValidation(t *testing.T) {
	base := `
categories:
  - name: scream
    severity_weight: 2.8
    classes: [{label: "Screaming"}]
  - name: crying
    severity_weight: 2.8
    classes: [{label: "Wail"}]
aggregate_groups:
`
	cases := map[string]string{
		"이름 없음":       "  - {mode: max, categories: [scream]}\n",
		"알 수 없는 mode": "  - {name: g, mode: sum, categories: [scream]}\n",
		"카테고리 없음":     "  - {name: g, mode: max, categories: []}\n",
		"없는 카테고리":     "  - {name: g, mode: max, categories: [nope]}\n",
		"중복 선언": "  - {name: a, mode: max, categories: [scream]}\n" +
			"  - {name: b, mode: max, categories: [scream]}\n",
	}
	for name, tail := range cases {
		if _, err := ParseConfigYAML([]byte(base + tail)); err == nil {
			t.Errorf("%s: 에러여야 한다", name)
		}
	}
	// mode 생략은 max 기본값.
	cfg, err := ParseConfigYAML([]byte(base + "  - {name: g, categories: [scream]}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AggregateGroups[0].Mode != GroupModeMax {
		t.Fatalf("mode 기본값 = %q, want max", cfg.AggregateGroups[0].Mode)
	}
}
