package config

import "testing"

// Default 값이 Python config.py Settings 기본값과 일치하는지 검증(parity).
func TestDefaultMatchesPython(t *testing.T) {
	s := Default()
	checks := []struct {
		name string
		got  any
		want any
	}{
		{"SedScoreQueueMaxsize", s.SedScoreQueueMaxsize, 64},
		{"EventOutputQueueMaxsize", s.EventOutputQueueMaxsize, 256},
		{"SystemEventQueueMaxsize", s.SystemEventQueueMaxsize, 256},
		{"SegmentCmdQueueMaxsize", s.SegmentCmdQueueMaxsize, 512},
		{"AsrTriggerQueueMaxsize", s.AsrTriggerQueueMaxsize, 16},
		{"AsrOutputQueueMaxsize", s.AsrOutputQueueMaxsize, 64},
		{"ThreadNamePrefix", s.ThreadNamePrefix, "acu_sed"},
		{"AudioSampleRateHz", s.AudioSampleRateHz, 16000},
		{"AudioChannels", s.AudioChannels, 1},
		{"RingBufferSeconds", s.RingBufferSeconds, 10.0},
		{"SedWindowSeconds", s.SedWindowSeconds, 0.96},
		{"SedHopSeconds", s.SedHopSeconds, 0.48},
		{"SedScoreTimestamp", s.SedScoreTimestamp, "window_end"},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %v, want %v", c.name, c.got, c.want)
		}
	}
}
