//go:build onnx

package main

import (
	"github.com/acuris/pytogo/internal/sed"
	"github.com/acuris/pytogo/internal/sed/onnx"
)

// newOnnxModel(tag onnx): waveform-input ONNX 백엔드를 만든다.
func newOnnxModel(spec modelSpec) (sed.Model, error) {
	return onnx.New(onnx.OnnxYamnetConfig{
		ModelPath:            spec.ModelPath,
		ClassMapPath:         spec.ClassMapPath,
		Providers:            []string{"CPUExecutionProvider"},
		ExpectedSampleRateHz: spec.SampleRateHz,
		ExpectedNumSamples:   spec.ExpectedNumSamples,
		ForceBatchDim:        spec.ForceBatchDim,
		Aggregation:          spec.Aggregation,
	})
}
