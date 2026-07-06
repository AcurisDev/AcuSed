// Package speech — Speech FSM(신규 설계, 포팅 아님): sed_score의 speech evidence로
// 발화 구간 시작/종료를 판단해 segment_cmd를 발행한다(대응: PRD §6.4, GD-031).
// Python 원본이 없어(문서에만 존재) parity 대상이 아니다 — 합성 시나리오로 검증한다.
package speech

// Config는 Speech FSM 파라미터다(GD-031). 기본값은 운영 YAML human_speech 카테고리 근거.
type Config struct {
	// EvidenceLabels는 speech 신호로 쓸 class_scores 키 집합이다(max로 결합).
	EvidenceLabels []string

	// EmaAlpha는 evidence 신호 평활 계수다.
	EmaAlpha float64

	// EnterThreshold/ExitThreshold는 히스테리시스 임계값이다(Enter > Exit).
	EnterThreshold float64
	ExitThreshold  float64

	// CandidateHoldSteps는 SPEECH_CANDIDATE→SPEECH_ACTIVE 확정에 필요한 최소 연속 스텝이다.
	CandidateHoldSteps int
	// SilenceHangoverSteps는 SILENCE_CANDIDATE→IDLE(세그먼트 종료) 확정에 필요한 최소 연속 스텝이다.
	SilenceHangoverSteps int

	// LookbackSeconds는 세그먼트 시작 경계를 후보 진입 시점보다 얼마나 당길지다(EMA 지연 보정).
	LookbackSeconds float64
	// LookaheadSeconds는 세그먼트 종료 경계를 무음 후보 진입 시점보다 얼마나 늘릴지다.
	LookaheadSeconds float64
}

// DefaultConfig는 기본 Speech FSM 설정을 반환한다(GD-031 표 근거).
func DefaultConfig() Config {
	return Config{
		EvidenceLabels:       []string{"Speech", "Conversation", "Narration, monologue", "Babbling", "Whispering"},
		EmaAlpha:             0.25,
		EnterThreshold:       0.35,
		ExitThreshold:        0.20,
		CandidateHoldSteps:   2,
		SilenceHangoverSteps: 6,
		LookbackSeconds:      0.5,
		LookaheadSeconds:     0.2,
	}
}
