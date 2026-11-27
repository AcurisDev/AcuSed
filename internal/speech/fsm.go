package speech

import "math"

// State는 Speech FSM 상태다(PRD §6.4 고정: IDLE/SPEECH_CANDIDATE/SPEECH_ACTIVE/SILENCE_CANDIDATE).
type State int

const (
	StateIdle State = iota
	StateCandidate
	StateActive
	StateSilenceCandidate
)

func (s State) String() string {
	switch s {
	case StateIdle:
		return "IDLE"
	case StateCandidate:
		return "SPEECH_CANDIDATE"
	case StateActive:
		return "SPEECH_ACTIVE"
	case StateSilenceCandidate:
		return "SILENCE_CANDIDATE"
	default:
		return "UNKNOWN"
	}
}

// Segment는 확정된 speech 구간 경계다(stream_ts 단일 timebase, 초).
type Segment struct {
	StartTs float64
	EndTs   float64
}

// FSM은 순수 로직 Speech FSM이다(부작용 없음, 스레딩 의존 없음, 단위 테스트 용이). 대응: GD-031.
type FSM struct {
	cfg Config

	emaInit  bool
	emaValue float64

	state        State
	stepsInState int

	candidateTs float64 // SPEECH_CANDIDATE 진입 시각(IDLE→CANDIDATE 프레임의 stream_ts)
	segStart    float64 // SPEECH_ACTIVE 확정 시 산출된 세그먼트 시작 경계
	silenceTs   float64 // SILENCE_CANDIDATE 진입 시각(ACTIVE→SILENCE_CANDIDATE 프레임의 stream_ts)
}

// New는 cfg로 FSM을 만든다(초기 상태 IDLE).
func New(cfg Config) *FSM {
	return &FSM{cfg: cfg, state: StateIdle}
}

// State는 현재 상태다.
func (f *FSM) State() State { return f.state }

// evidence는 evidence 라벨 중 최댓값이다(없는 라벨은 map zero value=0으로 취급).
func (f *FSM) evidence(scores map[string]float64) float64 {
	max := 0.0
	for _, label := range f.cfg.EvidenceLabels {
		if v := scores[label]; v > max {
			max = v
		}
	}
	return max
}

// Step은 한 프레임(sed_score)을 처리한다. 세그먼트가 확정되면 non-nil Segment를 반환한다.
// 연산/전이 순서는 GD-031 전이표 그대로다.
func (f *FSM) Step(scores map[string]float64, streamTs float64) *Segment {
	raw := f.evidence(scores)

	if !f.emaInit {
		f.emaValue = raw
		f.emaInit = true
	} else {
		f.emaValue = f.cfg.EmaAlpha*raw + (1.0-f.cfg.EmaAlpha)*f.emaValue
	}
	signal := f.emaValue

	f.stepsInState++

	var out *Segment
	switch f.state {
	case StateIdle:
		if signal >= f.cfg.EnterThreshold {
			f.state = StateCandidate
			f.stepsInState = 0
			f.candidateTs = streamTs
		}

	case StateCandidate:
		if signal < f.cfg.ExitThreshold {
			f.state = StateIdle
			f.stepsInState = 0
		} else if signal >= f.cfg.EnterThreshold && f.stepsInState >= f.cfg.CandidateHoldSteps {
			f.state = StateActive
			f.stepsInState = 0
			f.segStart = math.Max(0.0, f.candidateTs-f.cfg.LookbackSeconds)
		}
		// else: Exit<=signal<Enter(애매 구간) 또는 hold 미충족 → CANDIDATE 유지

	case StateActive:
		if signal < f.cfg.ExitThreshold {
			f.state = StateSilenceCandidate
			f.stepsInState = 0
			f.silenceTs = streamTs
		}

	case StateSilenceCandidate:
		if signal >= f.cfg.EnterThreshold {
			f.state = StateActive
			f.stepsInState = 0
			// segStart 유지(세그먼트 분할 방지) — 짧은 끊김 후 재개.
		} else if signal < f.cfg.ExitThreshold && f.stepsInState >= f.cfg.SilenceHangoverSteps {
			f.state = StateIdle
			f.stepsInState = 0
			out = &Segment{StartTs: f.segStart, EndTs: f.silenceTs + f.cfg.LookaheadSeconds}
		}
		// else: Exit<=signal<Enter 또는 hangover 미충족 → SILENCE_CANDIDATE 유지
	}

	return out
}
