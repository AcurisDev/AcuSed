// Package onnx — waveform-input YAMNet ONNX CPU 백엔드(GD-011). 대응: Python acu_sed/sed_model_onnx.py OnnxYamnetSedModel.
//
// CGO 격리(GD-012/021): 실제 추론(onnxruntime_go)은 build tag `onnx` 뒤의 파일에만 있다.
// tag 없이 빌드하면 순수 Go 부분(config/prepare/aggregate/classmap/scores)만 컴파일되어
// detect/RingBuffer/sed 루프 등 순수 Go 경로가 CGO에 오염되지 않는다.
// log-mel-input 모델·RKNN·ASR은 범위 밖(유예).
package onnx

// OnnxYamnetConfig는 waveform-input 모델 설정이다. 대응: sed_model_onnx.py OnnxYamnetConfig.
type OnnxYamnetConfig struct {
	ModelPath            string   `json:"model_path"`
	ClassMapPath         string   `json:"class_map_path"`
	Providers            []string `json:"providers"`
	ExpectedSampleRateHz int      `json:"expected_sample_rate_hz"`
	// ExpectedNumSamples>0이면 mono를 정확히 이 길이로 pad(뒤)/trim(최근 유지). 0=미설정(Python None).
	ExpectedNumSamples int    `json:"expected_num_samples"`
	ForceBatchDim      bool   `json:"force_batch_dim"`
	Aggregation        string `json:"aggregation"` // "max"(기본) | "mean"
}

// DefaultOnnxYamnetConfig는 Python 기본값을 반환한다.
func DefaultOnnxYamnetConfig() OnnxYamnetConfig {
	return OnnxYamnetConfig{
		Providers:            []string{"CPUExecutionProvider"},
		ExpectedSampleRateHz: 16000,
		Aggregation:          "max",
	}
}
