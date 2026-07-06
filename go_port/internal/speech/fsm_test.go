package speech

import (
	"math"
	"testing"
)

const hop = 0.48 // sed hop seconds(대응: Settings.SedHopSeconds), 테스트 프레임 간격.

// runSequence는 raws(각 프레임의 evidence raw score)를 hop 간격 stream_ts로 흘려보내고,
// 관측한 상태 전이 시각과 발생한 세그먼트들을 반환한다.
type transitionLog struct {
	// candidateTs는 IDLE→SPEECH_CANDIDATE로 전이한 프레임들의 stream_ts(발생 순서대로).
	candidateTs []float64
	// silenceTs는 SPEECH_ACTIVE→SILENCE_CANDIDATE로 전이한 프레임들의 stream_ts(발생 순서대로).
	silenceTs []float64
	segments  []Segment
	states    []State // 매 프레임 처리 후 상태(디버깅용)
}

func runSequence(f *FSM, raws []float64) transitionLog {
	var log transitionLog
	prev := f.State()
	for i, raw := range raws {
		ts := float64(i) * hop
		seg := f.Step(map[string]float64{"Speech": raw}, ts)
		cur := f.State()
		if prev == StateIdle && cur == StateCandidate {
			log.candidateTs = append(log.candidateTs, ts)
		}
		if prev == StateActive && cur == StateSilenceCandidate {
			log.silenceTs = append(log.silenceTs, ts)
		}
		if seg != nil {
			log.segments = append(log.segments, *seg)
		}
		log.states = append(log.states, cur)
		prev = cur
	}
	return log
}

func approxEqual(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// TestNormalSpeechLifecycle: IDLE→CANDIDATE→ACTIVE(정상 발화)→SILENCE_CANDIDATE→종료(세그먼트 1건),
// 경계 ts(lookback/lookahead)가 관측된 후보/무음 진입 시각으로부터 정확히 산출되는지 검증.
func TestNormalSpeechLifecycle(t *testing.T) {
	cfg := DefaultConfig()
	f := New(cfg)

	var raws []float64
	for i := 0; i < 10; i++ {
		raws = append(raws, 0.0) // 초반 무음(silence)으로 ts를 충분히 벌려 lookback 클램프를 피함
	}
	for i := 0; i < 15; i++ {
		raws = append(raws, 1.0) // 지속 발화
	}
	for i := 0; i < 15; i++ {
		raws = append(raws, 0.0) // 발화 종료(지속 무음)
	}

	log := runSequence(f, raws)

	if len(log.candidateTs) != 1 {
		t.Fatalf("candidate transitions = %v, want exactly 1", log.candidateTs)
	}
	if len(log.silenceTs) != 1 {
		t.Fatalf("silence transitions = %v, want exactly 1", log.silenceTs)
	}
	if len(log.segments) != 1 {
		t.Fatalf("segments = %v, want exactly 1", log.segments)
	}

	wantStart := math.Max(0.0, log.candidateTs[0]-cfg.LookbackSeconds)
	wantEnd := log.silenceTs[0] + cfg.LookaheadSeconds
	seg := log.segments[0]
	if !approxEqual(seg.StartTs, wantStart) {
		t.Errorf("segment.StartTs = %v, want %v (candidateTs=%v - lookback=%v)", seg.StartTs, wantStart, log.candidateTs[0], cfg.LookbackSeconds)
	}
	if !approxEqual(seg.EndTs, wantEnd) {
		t.Errorf("segment.EndTs = %v, want %v (silenceTs=%v + lookahead=%v)", seg.EndTs, wantEnd, log.silenceTs[0], cfg.LookaheadSeconds)
	}
	if seg.StartTs >= seg.EndTs {
		t.Errorf("segment.StartTs(%v) >= segment.EndTs(%v)", seg.StartTs, seg.EndTs)
	}
	if f.State() != StateIdle {
		t.Errorf("final state = %v, want IDLE", f.State())
	}
}

// TestCandidateFalseTrigger: SPEECH_CANDIDATE에서 CandidateHoldSteps 충족 전 신호가 Exit 아래로
// 떨어지면 IDLE로 조기 복귀하고, 세그먼트는 한 건도 발행되지 않아야 한다.
func TestCandidateFalseTrigger(t *testing.T) {
	cfg := DefaultConfig()
	f := New(cfg)

	// 짧은 burst(hold 미충족) 후 즉시 무음 지속 — CANDIDATE 진입은 하되 ACTIVE 도달 전에 탈락해야 함.
	raws := []float64{0.0, 0.9, 0.9}
	for i := 0; i < 20; i++ {
		raws = append(raws, 0.0)
	}

	log := runSequence(f, raws)

	if len(log.candidateTs) == 0 {
		t.Fatal("expected at least one IDLE→CANDIDATE transition to set up the false-trigger scenario")
	}
	for _, s := range log.states {
		if s == StateActive || s == StateSilenceCandidate {
			t.Fatalf("false-trigger sequence must never reach ACTIVE/SILENCE_CANDIDATE, got states=%v", log.states)
		}
	}
	if len(log.segments) != 0 {
		t.Fatalf("segments = %v, want none (candidate never confirmed)", log.segments)
	}
	if f.State() != StateIdle {
		t.Errorf("final state = %v, want IDLE", f.State())
	}
}

// TestSilenceHangoverResumesWithoutSplit: ACTIVE 중 짧은 끊김(hangover 미충족)은 세그먼트를 분할하지
// 않고 같은 세그먼트로 재활성해야 한다 — 전체 시퀀스에서 세그먼트는 정확히 1건만, 그리고 그 StartTs는
// 최초 CANDIDATE 진입 기준이어야 한다(짧은 끊김에 의해 재계산되지 않음).
func TestSilenceHangoverResumesWithoutSplit(t *testing.T) {
	cfg := DefaultConfig()
	f := New(cfg)

	var raws []float64
	for i := 0; i < 10; i++ {
		raws = append(raws, 0.0) // 초반 무음
	}
	for i := 0; i < 15; i++ {
		raws = append(raws, 1.0) // 발화 시작 → ACTIVE 확정
	}
	// 짧은 끊김: hangover(SilenceHangoverSteps)보다 짧게만 무음을 유지한 뒤 다시 발화 재개.
	dipFrames := cfg.SilenceHangoverSteps - 1
	if dipFrames < 1 {
		dipFrames = 1
	}
	for i := 0; i < dipFrames; i++ {
		raws = append(raws, 0.0)
	}
	for i := 0; i < 15; i++ {
		raws = append(raws, 1.0) // 재개(같은 세그먼트여야 함)
	}
	for i := 0; i < 20; i++ {
		raws = append(raws, 0.0) // 진짜 종료
	}

	log := runSequence(f, raws)

	if len(log.candidateTs) != 1 {
		t.Fatalf("candidate transitions = %v, want exactly 1 (no re-trigger via ACTIVE resume)", log.candidateTs)
	}
	if len(log.segments) != 1 {
		t.Fatalf("segments = %v, want exactly 1 (short dip must not split the segment)", log.segments)
	}

	wantStart := math.Max(0.0, log.candidateTs[0]-cfg.LookbackSeconds)
	if !approxEqual(log.segments[0].StartTs, wantStart) {
		t.Errorf("segment.StartTs = %v, want %v (preserved from first candidate entry)", log.segments[0].StartTs, wantStart)
	}
	// 마지막(진짜 종료) silence 진입 시각 기준으로 EndTs가 산출되어야 한다.
	if len(log.silenceTs) < 1 {
		t.Fatal("expected at least one ACTIVE→SILENCE_CANDIDATE transition")
	}
	lastSilenceTs := log.silenceTs[len(log.silenceTs)-1]
	wantEnd := lastSilenceTs + cfg.LookaheadSeconds
	if !approxEqual(log.segments[0].EndTs, wantEnd) {
		t.Errorf("segment.EndTs = %v, want %v (from final silence entry ts=%v)", log.segments[0].EndTs, wantEnd, lastSilenceTs)
	}
	if f.State() != StateIdle {
		t.Errorf("final state = %v, want IDLE", f.State())
	}
}

// TestEvidenceUsesMaxAcrossLabels: evidence 신호는 EvidenceLabels 중 최댓값이어야 한다(다른 라벨의
// 낮은 점수가 신호를 끌어내리지 않음).
func TestEvidenceUsesMaxAcrossLabels(t *testing.T) {
	cfg := DefaultConfig()
	f := New(cfg)
	scores := map[string]float64{
		"Speech":       0.1,
		"Conversation": 0.9,
		"Unrelated":    0.99,
	}
	got := f.evidence(scores)
	if !approxEqual(got, 0.9) {
		t.Errorf("evidence = %v, want 0.9 (max across evidence labels, ignoring non-evidence label)", got)
	}
}
