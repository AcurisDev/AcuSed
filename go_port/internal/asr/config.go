// Package asr는 음성 트리거 → 오디오 수집 → 전처리 → 음성인식(ASR) 스테이지다.
// Python acu_sed/threads/asr_thread.py + asr_config.py + asr_model.py의 포팅(신규설계 아님).
// 상태기계(IDLE/COLLECTING/PREPROCESSING/PROCESSING)·구간 경계·cooldown·트리거 계약을 동등하게 옮긴다.
//
// 이 슬라이스(1/3)는 orchestration 골격까지: AsrModel 인터페이스 + DummyAsrModel + 상태기계 + 배선.
// 전처리 exact 이식(preprocess_for_asr)은 006, OnnxNemoAsrModel(mel+ONNX)은 007로 유예(인터페이스 뒤 분리).
package asr

// Config는 ASR 스테이지 동작 설정이다. 대응: Python AsrConfig.
type Config struct {
	Enabled               bool    // ASR 기능 활성화 여부(app 배선에서 사용).
	TriggerCategory       string  // 트리거 대상 EventDetection 카테고리(기본 human_speech).
	MaxAudioSeconds       float64 // ASR에 넘길 최대 오디오 길이(초).
	LookbackSeconds       float64 // ONSET 시점 이전 lookback(hop 지연 보상).
	TailMarginSeconds     float64 // 마지막 이벤트 이후 추가 읽기 마진(hop 지연 보상).
	MinSegmentSeconds     float64 // 이보다 짧은 구간은 스킵.
	CollectTimeoutSeconds float64 // COLLECTING 상태 최대 대기 시간.
	CooldownSeconds       float64 // 연속 ASR 실행 방지 쿨다운.
	PollTimeoutS          float64 // 큐 폴링 타임아웃.
	DebugWavDir           string  // 비어 있지 않으면 raw/processed WAV를 이 디렉터리에 저장(옵션, 기본 off).
}

// DefaultConfig는 Python AsrConfig 기본값을 반환한다.
func DefaultConfig() Config {
	return Config{
		Enabled:               false,
		TriggerCategory:       "human_speech",
		MaxAudioSeconds:       2.5,
		LookbackSeconds:       1.5, // window(0.96) + onset_hold(0.48) + margin
		TailMarginSeconds:     0.5, // hop(0.48s) 1회분
		MinSegmentSeconds:     0.5,
		CollectTimeoutSeconds: 2.5,
		CooldownSeconds:       1.0,
		PollTimeoutS:          0.1,
		DebugWavDir:           "",
	}
}

// PreprocessConfig는 ASR 전처리 파이프라인 설정이다. 대응: Python AsrPreprocessConfig.
// 이 슬라이스는 IdentityPreprocessor만 사용하므로 이 필드들은 006(exact 전처리 이식)에서 소비된다.
type PreprocessConfig struct {
	NormalizePeak        bool
	NoiseGateEnabled     bool
	NoiseGateThresholdDb float64
	TrimSilence          bool
	TrimThresholdDb      float64
	TrimMarginS          float64
	TrimFrameLength      int
}

// DefaultPreprocessConfig는 Python AsrPreprocessConfig 기본값을 반환한다(006에서 실사용).
func DefaultPreprocessConfig() PreprocessConfig {
	return PreprocessConfig{
		NormalizePeak:        false,
		NoiseGateEnabled:     false,
		NoiseGateThresholdDb: -30.0,
		TrimSilence:          true,
		TrimThresholdDb:      -45.0,
		TrimMarginS:          0.3,
		TrimFrameLength:      512,
	}
}
