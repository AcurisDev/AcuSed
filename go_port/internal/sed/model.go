// Package sed — SED sliding-window 루프 + Model 인터페이스(소비자 정의) + DummyModel.
// 대응: Python acu_sed/threads/sed_thread.py, sed_model.py.
package sed

// Model은 SED 모델 인터페이스다(소비자=sed에 정의; C7 계약).
// pcm은 interleaved float32(frames*channels), sampleRate는 Hz.
// 반환은 class label → score([0,1] 관례) map. 대응: sed_model.py SedModel.predict.
type Model interface {
	Predict(pcm []float32, sampleRate int) (map[string]float64, error)
}

// DummyModel은 항상 {ClassName: 0.0}을 반환하는 결정적 스텁이다(배선/테스트용).
// 대응: sed_model.py DummySedModel.
type DummyModel struct {
	ClassName string
}

// Predict는 입력과 무관하게 {ClassName: 0.0}을 반환한다(ClassName 미설정 시 "sed_dummy").
func (m DummyModel) Predict(pcm []float32, sampleRate int) (map[string]float64, error) {
	name := m.ClassName
	if name == "" {
		name = "sed_dummy"
	}
	return map[string]float64{name: 0.0}, nil
}
