package asr

// Preprocessor는 RingBuffer 원시 PCM → ASR 모델 입력용 전처리 인터페이스다.
// 대응: Python preprocess_for_asr. 이 슬라이스(1/3)는 IdentityPreprocessor만 제공하고,
// exact 파이프라인(noise gate/trim silence/peak norm)은 006에서 이 인터페이스 뒤로 이식한다.
type Preprocessor interface {
	Process(pcm []float32, sampleRateHz int, cfg PreprocessConfig) ([]float32, error)
}

// IdentityPreprocessor는 입력을 그대로 반환한다(무변환). 골격 슬라이스 기본 구현.
// DummyAsrModel이 길이 기반이라 identity로 충분하며, 006에서 실제 전처리로 교체/추가한다.
type IdentityPreprocessor struct{}

// Process는 pcm을 변형 없이 반환한다.
func (IdentityPreprocessor) Process(pcm []float32, sampleRateHz int, cfg PreprocessConfig) ([]float32, error) {
	return pcm, nil
}
