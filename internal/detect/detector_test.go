package detect

import (
	"encoding/json"
	"math"
	"os"
	"testing"
)

func TestClassStateString(t *testing.T) {
	cases := map[ClassState]string{
		StateIdle: "IDLE", StateOnset: "ONSET", StateActive: "ACTIVE", StateDecay: "DECAY",
	}
	for s, want := range cases {
		if s.String() != want {
			t.Fatalf("%d.String()=%q want %q", s, s.String(), want)
		}
	}
	// rank/mult 값(Python _STATE_RANK / _STATE_MULTIPLIER).
	if stateRank[StateIdle] != 0 || stateRank[StateOnset] != 1 || stateRank[StateDecay] != 2 || stateRank[StateActive] != 3 {
		t.Fatalf("stateRank wrong: %v", stateRank)
	}
	if stateMultiplier[StateIdle] != 0.0 || stateMultiplier[StateOnset] != 0.5 || stateMultiplier[StateActive] != 1.0 || stateMultiplier[StateDecay] != 0.25 {
		t.Fatalf("stateMultiplier wrong: %v", stateMultiplier)
	}
}

func TestSeverityLevelString(t *testing.T) {
	cases := map[SeverityLevel]string{
		SevNormal: "NORMAL", SevAttention: "ATTENTION", SevWarning: "WARNING", SevEmergency: "EMERGENCY",
	}
	for l, want := range cases {
		if l.String() != want {
			t.Fatalf("%d.String()=%q want %q", l, l.String(), want)
		}
	}
}

// 골든 config.json(=asdict)을 그대로 Unmarshal → NewDetector 동작.
func TestConfigJSONUnmarshal(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/detect/emergency_confirm/config.json")
	if err != nil {
		t.Fatal(err)
	}
	var cfg EventDetectionConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(cfg.Categories) != 2 {
		t.Fatalf("categories = %d, want 2", len(cfg.Categories))
	}
	if cfg.Aggregate.EmergencyConfirmSteps != 2 || cfg.Aggregate.HoldSteps != 2 {
		t.Fatalf("aggregate = %+v", cfg.Aggregate)
	}
	if cfg.Categories[0].Classes[0].Label != "Siren" || cfg.Categories[0].Classes[0].EmaAlpha != 1.0 {
		t.Fatalf("class0 = %+v", cfg.Categories[0].Classes[0])
	}
	d := NewDetector(cfg)
	if d.SeverityLevel() != SevNormal {
		t.Fatalf("initial level = %v, want NORMAL", d.SeverityLevel())
	}
}

func TestLevelGateScoreWeight(t *testing.T) {
	g := defaultLevelGate() // lmin -55, lmax -18
	// 중간값: (-30 - -55)/(-18 - -55) = 25/37.
	if w := g.scoreWeight(-30.0); math.Abs(w-25.0/37.0) > 1e-12 {
		t.Fatalf("weight(-30) = %v, want %v", w, 25.0/37.0)
	}
	// 하한 이하 → 0, 상한 이상 → 1 (clamp).
	if w := g.scoreWeight(-100.0); w != 0.0 {
		t.Fatalf("weight(-100) = %v, want 0", w)
	}
	if w := g.scoreWeight(0.0); w != 1.0 {
		t.Fatalf("weight(0) = %v, want 1", w)
	}
	// denom<=0 → 1.0.
	bad := LevelGateConfig{WeightLminDb: -18.0, WeightLmaxDb: -18.0}
	if w := bad.scoreWeight(-30.0); w != 1.0 {
		t.Fatalf("degenerate weight = %v, want 1", w)
	}
}

// rms=nil이면 레벨 게이트 미적용(weight 1.0, onset 허용). 간단 확인.
func TestProcessScoresNoRms(t *testing.T) {
	cfg := EventDetectionConfig{
		Categories: []CategorySpec{{
			Name: "c", SeverityWeight: 1.0,
			Classes: []ClassSpec{{
				Label: "X", EmaAlpha: 1.0, PeakHoldGamma: 0.85,
				OnsetThreshold: 0.3, ActiveThreshold: 0.3, DecayThreshold: 0.15, IdleThreshold: 0.1,
				OnsetHoldSteps: 1, DecayHoldSteps: 2, RecentLatchSteps: 10,
				SubpatternBonus: defaultSubpatternBonus(),
			}},
			Mode: "normal",
		}},
		Aggregate: defaultAggregate(),
		LevelGate: defaultLevelGate(),
	}
	d := NewDetector(cfg)
	cts, _ := d.ProcessScores(map[string]float64{"X": 0.5}, 0.48, nil)
	if len(cts) != 1 || cts[0].NewState != StateOnset {
		t.Fatalf("transitions = %+v, want one IDLE->ONSET", cts)
	}
	snap := d.Snapshot()
	if snap.ClassStates["X"].State != "ONSET" {
		t.Fatalf("snapshot X = %+v", snap.ClassStates["X"])
	}
}
