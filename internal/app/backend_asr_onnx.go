//go:build onnx

package app

import (
	"github.com/milesgo/acused/internal/asr"
)

// newOnnxAsrModel(tag onnx): OnnxNemoAsrModel(mel→ONNX→softmax→top-K 라벨)을 만든다(GD-064).
func newOnnxAsrModel(spec AsrModelSpec) (asr.AsrModel, error) {
	cfg := asr.DefaultOnnxNemoConfig()
	if spec.ModelPath != "" {
		cfg.ModelPath = spec.ModelPath
	}
	cfg.LabelsPath = spec.LabelsPath // "" → sidecar 자동 탐색
	if spec.Language != "" {
		cfg.Language = spec.Language
	}
	if spec.SampleRateHz > 0 {
		cfg.ExpectedSampleRateHz = spec.SampleRateHz
	}
	return asr.NewOnnxNemoAsrModel(cfg)
}
