package onnx

// LogMelOnnxConfig는 CNN-only(log-mel 입력) ONNX 백엔드 설정이다.
// 대응: sed_model_onnx.py OnnxYamnetLogMelConfig(waveform 상수는 Go logmel embed 자산 사용 → frontend_model_path 불필요).
type LogMelOnnxConfig struct {
	CnnModelPath         string   `json:"cnn_model_path"` // model_logmel_in_96x64(.onnx) — log-mel 입력 CNN
	ClassMapPath         string   `json:"class_map_path"`
	Providers            []string `json:"providers"`
	ExpectedSampleRateHz int      `json:"expected_sample_rate_hz"`
	ForceBatchDim        bool     `json:"force_batch_dim"` // true면 (1,96,64), 아니면 input rank 따름
	HopSeconds           float64  `json:"hop_seconds"`     // 스트리머 재사용 정렬(SED hop=0.48s)
}

// DefaultLogMelOnnxConfig는 기본값을 반환한다.
func DefaultLogMelOnnxConfig() LogMelOnnxConfig {
	return LogMelOnnxConfig{
		Providers:            []string{"CPUExecutionProvider"},
		ExpectedSampleRateHz: 16000,
		HopSeconds:           0.48,
	}
}

// vectorizeScores는 CNN 출력 텐서를 클래스 벡터로 평탄화한다(aggregation 없음).
// 대응: OnnxYamnetLogMelSedModel.predict 후처리.
//   - (1,C): row 0. - (C,): 그대로. - 그 외: flat(reshape(-1)).
func vectorizeScores(data []float32, shape []int) []float32 {
	if len(shape) == 2 && shape[0] == 1 {
		c := shape[1]
		if c >= 0 && c <= len(data) {
			return data[:c]
		}
	}
	return data
}
