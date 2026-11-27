package detect

// 진단 프로브(env 없으면 skip): YAML을 로드해 해석된 ClassSpec 전 필드를 JSON으로 덤프.
// Python 쪽 동일 덤프와 diff해 기본값 폴백이 일치하는지 확인한다.

import (
	"encoding/json"
	"os"
	"testing"
)

func TestConfigDumpProbe(t *testing.T) {
	in := os.Getenv("CFG_IN")
	out := os.Getenv("CFG_OUT")
	if in == "" || out == "" {
		t.Skip("CFG_IN/CFG_OUT unset")
	}
	cfg, err := LoadConfigFromYAML(in)
	if err != nil {
		t.Fatal(err)
	}
	type cls struct {
		Category         string  `json:"category"`
		Label            string  `json:"label"`
		EmaAlpha         float64 `json:"ema_alpha"`
		PeakHoldGamma    float64 `json:"peak_hold_gamma"`
		OnsetThreshold   float64 `json:"onset_threshold"`
		ActiveThreshold  float64 `json:"active_threshold"`
		DecayThreshold   float64 `json:"decay_threshold"`
		IdleThreshold    float64 `json:"idle_threshold"`
		OnsetHoldSteps   int     `json:"onset_hold_steps"`
		DecayHoldSteps   int     `json:"decay_hold_steps"`
		RecentLatchSteps int     `json:"recent_latch_steps"`
	}
	var all []cls
	for _, c := range cfg.Categories {
		for _, k := range c.Classes {
			all = append(all, cls{
				Category: c.Name, Label: k.Label,
				EmaAlpha: k.EmaAlpha, PeakHoldGamma: k.PeakHoldGamma,
				OnsetThreshold: k.OnsetThreshold, ActiveThreshold: k.ActiveThreshold,
				DecayThreshold: k.DecayThreshold, IdleThreshold: k.IdleThreshold,
				OnsetHoldSteps: k.OnsetHoldSteps, DecayHoldSteps: k.DecayHoldSteps,
				RecentLatchSteps: k.RecentLatchSteps,
			})
		}
	}
	b, _ := json.MarshalIndent(all, "", " ")
	if err := os.WriteFile(out, b, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("dumped %d classes", len(all))
}
