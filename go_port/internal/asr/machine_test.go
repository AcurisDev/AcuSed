package asr

import "testing"

type fakeClock struct{ t float64 }

func (c *fakeClock) now() float64 { return c.t }

// 작은 결정적 config(테스트용).
func testConfig() Config {
	return Config{
		TriggerCategory:       "human_speech",
		MaxAudioSeconds:       2.5,
		LookbackSeconds:       1.5,
		TailMarginSeconds:     0.0,
		MinSegmentSeconds:     0.5,
		CollectTimeoutSeconds: 2.5,
		CooldownSeconds:       1.0,
		PollTimeoutS:          0.01,
	}
}

// IDLE 트리거: ONSET/ACTIVE → COLLECTING(구간 시작 = onset - lookback, 0 clamp), 그 외 → 무시.
func TestMachineIdleTrigger(t *testing.T) {
	clk := &fakeClock{}
	m := NewMachine(testConfig(), clk.now)

	// ONSET onset=3.0, lookback=1.5 → start=1.5, latest=3.0, COLLECTING.
	if got := m.HandleIdleTrigger("ONSET", 3.0); got != IdleCollecting {
		t.Fatalf("ONSET outcome = %v, want IdleCollecting", got)
	}
	if m.State() != Collecting {
		t.Fatalf("state = %v, want Collecting", m.State())
	}
	start, latest := m.Segment()
	if start != 1.5 || latest != 3.0 {
		t.Fatalf("segment = [%.3f, %.3f], want [1.5, 3.0]", start, latest)
	}

	// onset < lookback → start clamp 0.
	m2 := NewMachine(testConfig(), clk.now)
	m2.HandleIdleTrigger("ACTIVE", 1.0)
	if s, _ := m2.Segment(); s != 0.0 {
		t.Fatalf("clamp start = %.3f, want 0.0", s)
	}

	// non-ONSET/ACTIVE → 무시, IDLE 유지.
	m3 := NewMachine(testConfig(), clk.now)
	if got := m3.HandleIdleTrigger("DECAY", 5.0); got != IdleIgnore {
		t.Fatalf("DECAY outcome = %v, want IdleIgnore", got)
	}
	if m3.State() != Idle {
		t.Fatalf("state after ignored = %v, want Idle", m3.State())
	}
}

// 쿨다운: RecordDone 후 cooldown_seconds 동안 트리거 무시, 경과 후 수용.
func TestMachineCooldown(t *testing.T) {
	clk := &fakeClock{t: 10.0}
	m := NewMachine(testConfig(), clk.now)
	m.RecordDone(0) // lastAsrEnd=10.0, pendingReentry=true, IDLE
	if !m.PendingReentry() {
		t.Fatal("pendingReentry should be true after RecordDone")
	}

	// 0.5s 경과: 남은 0.5 > 0 → 쿨다운 무시.
	clk.t = 10.5
	if rem := m.CooldownRemaining(); rem <= 0 {
		t.Fatalf("cooldown remaining = %.3f, want >0", rem)
	}
	if got := m.HandleIdleTrigger("ONSET", 11.0); got != IdleCooldown {
		t.Fatalf("outcome during cooldown = %v, want IdleCooldown", got)
	}
	if m.State() != Idle {
		t.Fatalf("state during cooldown = %v, want Idle", m.State())
	}

	// 1.0s 경과: 남은 0 → 수용, COLLECTING.
	clk.t = 11.0
	if got := m.HandleIdleTrigger("ONSET", 12.0); got != IdleCollecting {
		t.Fatalf("outcome after cooldown = %v, want IdleCollecting", got)
	}
}

// COLLECTING: ACTIVE는 구간 연장, DECAY/IDLE은 PREPROCESSING 전환.
func TestMachineCollectingEvents(t *testing.T) {
	clk := &fakeClock{}
	m := NewMachine(testConfig(), clk.now)
	m.HandleIdleTrigger("ONSET", 2.0) // start=0.5, latest=2.0

	m.HandleCollectingEvent("ACTIVE", 3.0)
	if _, latest := m.Segment(); latest != 3.0 {
		t.Fatalf("ACTIVE extend latest = %.3f, want 3.0", latest)
	}
	if m.State() != Collecting {
		t.Fatalf("state after ACTIVE = %v, want Collecting", m.State())
	}
	// 역행 ts는 latest를 줄이지 않음(max).
	m.HandleCollectingEvent("ACTIVE", 2.5)
	if _, latest := m.Segment(); latest != 3.0 {
		t.Fatalf("latest regressed to %.3f, want 3.0", latest)
	}

	m.HandleCollectingEvent("DECAY", 3.2)
	if m.State() != Preprocessing {
		t.Fatalf("state after DECAY = %v, want Preprocessing", m.State())
	}
	if _, latest := m.Segment(); latest != 3.2 {
		t.Fatalf("DECAY latest = %.3f, want 3.2", latest)
	}
}

// collect_timeout 경과 → PREPROCESSING.
func TestMachineCollectTimeout(t *testing.T) {
	clk := &fakeClock{t: 100.0}
	m := NewMachine(testConfig(), clk.now)
	m.HandleIdleTrigger("ONSET", 1.0) // collectStart=100.0

	// 아직 타임아웃 전.
	clk.t = 102.0
	if m.CheckCollectingTimeouts() {
		t.Fatal("timed out too early")
	}
	// collect_timeout(2.5s) 경과.
	clk.t = 102.5
	if !m.CheckCollectingTimeouts() {
		t.Fatal("should have timed out at 2.5s")
	}
	if m.State() != Preprocessing {
		t.Fatalf("state = %v, want Preprocessing", m.State())
	}
}

// max_audio 도달 → PREPROCESSING(타임아웃 전이라도).
func TestMachineMaxAudio(t *testing.T) {
	clk := &fakeClock{}
	m := NewMachine(testConfig(), clk.now)
	m.HandleIdleTrigger("ONSET", 0.0)      // start=0.0
	m.HandleCollectingEvent("ACTIVE", 2.5) // seg_dur=2.5 >= max_audio
	if !m.CheckCollectingTimeouts() {
		t.Fatal("should transition on max_audio reached")
	}
	if m.State() != Preprocessing {
		t.Fatalf("state = %v, want Preprocessing", m.State())
	}
}

// min_segment 스킵 판정 + segment_end 계산.
func TestMachineBoundaries(t *testing.T) {
	clk := &fakeClock{}
	m := NewMachine(testConfig(), clk.now)
	m.HandleIdleTrigger("ONSET", 2.0) // start=0.5, latest=2.0 → actual=1.5 >= 0.5

	if !m.MinSegmentOK() {
		t.Fatal("MinSegmentOK false, want true (1.5 >= 0.5)")
	}
	// segment_end = min(buffer_newest, start + max_audio). start=0.5, max=2.5 → cap=3.0.
	if got := m.SegmentEnd(2.2); got != 2.2 {
		t.Fatalf("SegmentEnd(2.2) = %.3f, want 2.2 (newest wins)", got)
	}
	if got := m.SegmentEnd(10.0); got != 3.0 {
		t.Fatalf("SegmentEnd(10.0) = %.3f, want 3.0 (max_audio cap)", got)
	}

	// 짧은 구간 스킵 — actual_speech = latest - start(=max(0, onset-lookback)). onset<lookback이면 start=0이라
	// 스트림 시작 근처에서만 짧아질 수 있다(Python 동일). onset=0.3 → start=0, latest=0.3 → actual=0.3 < 0.5.
	m2 := NewMachine(testConfig(), clk.now)
	m2.HandleIdleTrigger("ONSET", 0.3)
	if m2.MinSegmentOK() {
		t.Fatal("MinSegmentOK true, want false (0.3 < 0.5)")
	}
}
