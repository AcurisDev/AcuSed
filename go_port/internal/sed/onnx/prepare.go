package onnx

// prepareWaveform는 mono float32 웨이브폼을 모델 입력용으로 준비한다.
// 대응: sed_model_onnx.py OnnxYamnetSedModel._prepare_waveform (mono 부분은 캡처 경계에서 이미 처리).
//   - expectedNumSamples<=0: 원본 복사본 그대로.
//   - 짧으면 뒤에 0 padding, 길면 최근 expectedNumSamples 유지(streaming-friendly).
//
// 항상 새 슬라이스(호출자 소유)를 반환한다.
func prepareWaveform(mono []float32, expectedNumSamples int) []float32 {
	if expectedNumSamples <= 0 {
		out := make([]float32, len(mono))
		copy(out, mono)
		return out
	}
	n := expectedNumSamples
	out := make([]float32, n)
	if len(mono) >= n {
		// 최근 n개 유지(뒤에서 n개).
		copy(out, mono[len(mono)-n:])
	} else {
		// 앞에서 채우고 나머지는 0(뒤쪽 padding).
		copy(out, mono)
	}
	return out
}
