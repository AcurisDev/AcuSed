// Package detect — EMA + per-class FSM + aggregate severity FSM(순수 로직) + 설정/YAML.
// 대응: Python acu_sed/event_detection.py, event_detection_config.py, threads/event_detection_thread.py.
//
// 이 프로젝트 최엄격 parity 게이트(GD-009): FSM 상태전이 시퀀스·프레임이 원본과 정확히 일치하고,
// 수치는 ±1e-4 이내여야 한다. 그래서 부동소수 연산 순서와 map 순회 순서까지 원본을 복제한다.
// Go map 순회는 무작위이므로, 순회가 결과에 영향을 주는 곳(카테고리 SUM, class 전이 순서)은
// 반드시 config 정의 순서(=Python dict 삽입 순서)를 따르는 슬라이스로 순회한다.
package detect

// ClassState는 종류별 FSM 상태다(대응: event_detection.py ClassFsmState).
// String()은 Python enum value 문자열과 일치한다.
type ClassState int

const (
	StateIdle ClassState = iota
	StateOnset
	StateActive
	StateDecay
)

func (s ClassState) String() string {
	switch s {
	case StateIdle:
		return "IDLE"
	case StateOnset:
		return "ONSET"
	case StateActive:
		return "ACTIVE"
	case StateDecay:
		return "DECAY"
	default:
		return "UNKNOWN"
	}
}

// stateRank/stateMultiplier는 int(ClassState)로 인덱싱한다(순서: IDLE,ONSET,ACTIVE,DECAY = iota).
// 값은 Python _STATE_RANK / _STATE_MULTIPLIER 그대로.
//
//	rank:  IDLE 0, ONSET 1, DECAY 2, ACTIVE 3  → [0,1,3,2]
//	mult:  IDLE 0.0, ONSET 0.5, ACTIVE 1.0, DECAY 0.25 → [0,0.5,1.0,0.25]
var (
	stateRank       = [4]int{0, 1, 3, 2}
	stateMultiplier = [4]float64{0.0, 0.5, 1.0, 0.25}
)

// SeverityLevel은 종합 FSM 레벨이다(대응: event_detection.py SeverityLevel).
type SeverityLevel int

const (
	SevNormal SeverityLevel = iota
	SevAttention
	SevWarning
	SevEmergency
)

func (l SeverityLevel) String() string {
	switch l {
	case SevNormal:
		return "NORMAL"
	case SevAttention:
		return "ATTENTION"
	case SevWarning:
		return "WARNING"
	case SevEmergency:
		return "EMERGENCY"
	default:
		return "UNKNOWN"
	}
}

// ClassTransition은 종류별 FSM 상태 전이 기록이다(대응: ClassFsmTransition).
// RawScore는 bonus 적용 후 값(raw_effective).
type ClassTransition struct {
	Label         string
	Category      string
	PrevState     ClassState
	NewState      ClassState
	SmoothedScore float64
	RawScore      float64
	StreamTs      float64
}

// SeverityTransition은 종합 FSM 전이 기록이다(대응: SeverityTransition).
type SeverityTransition struct {
	PrevLevel        SeverityLevel
	NewLevel         SeverityLevel
	AggregateScore   float64
	ActiveCategories map[string]string // category_name → best ClassState.String()
	RepeatCategories map[string]bool
	StreamTs         float64
}

// ClassStateSnapshot은 Snapshot의 class_states 항목이다.
type ClassStateSnapshot struct {
	State          string
	SmoothedScore  float64
	PeakHoldScore  float64
	ActiveDuration int
	Category       string
}

// Snapshot은 detector 상태 스냅샷이다(대응: EventDetector.get_snapshot).
// 비-IDLE class만 ClassStates에 담긴다.
type Snapshot struct {
	SeverityLevel    string
	AggregateScore   float64
	RepeatCategories map[string]bool
	ClassStates      map[string]ClassStateSnapshot
}
