// Package config — 런타임 설정값 컨테이너(Settings). 대응: Python acu_sed/config.py.
package config

// Settings는 런타임 기본 설정이다(대응: config.py Settings). 기본값은 Python과 동일.
// dtype는 float32 고정(GD-005)이라 필드로 두지 않는다.
type Settings struct {
	// 큐 크기(bounded).
	SedScoreQueueMaxsize    int
	EventOutputQueueMaxsize int
	SystemEventQueueMaxsize int
	SegmentCmdQueueMaxsize  int // DEC-002: 더 높은 가치
	AsrTriggerQueueMaxsize  int
	AsrOutputQueueMaxsize   int

	ThreadNamePrefix string

	// 오디오 포맷(엔진 고정).
	AudioSampleRateHz int
	AudioChannels     int

	// 링버퍼 용량(초).
	RingBufferSeconds float64

	// SED 스트리밍(YAMNet: 0.96s window, 0.48s hop @16kHz).
	SedWindowSeconds  float64
	SedHopSeconds     float64
	SedScoreTimestamp string // "window_end" | "window_mid"
}

// Default는 Python config.py Settings의 기본값을 반환한다.
func Default() Settings {
	return Settings{
		SedScoreQueueMaxsize:    64,
		EventOutputQueueMaxsize: 256,
		SystemEventQueueMaxsize: 256,
		SegmentCmdQueueMaxsize:  512,
		AsrTriggerQueueMaxsize:  16,
		AsrOutputQueueMaxsize:   64,
		ThreadNamePrefix:        "acu_sed",
		AudioSampleRateHz:       16000,
		AudioChannels:           1,
		RingBufferSeconds:       10.0,
		SedWindowSeconds:        0.96,
		SedHopSeconds:           0.48,
		SedScoreTimestamp:       "window_end",
	}
}
