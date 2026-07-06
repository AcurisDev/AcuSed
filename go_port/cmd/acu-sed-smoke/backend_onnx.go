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

// newLogMelOnnxModel(tag onnx): CNN-only(log-mel 입력) 백엔드를 만든다(logmel CPU 전처리 → CNN).
// force-batch-dim은 waveform 모델용 플래그라 여기선 쓰지 않고, CNN 입력 rank로 자동 판별한다
// (rank 2 → (96,64) = model_logmel_in_96x64 / rank 3 → (1,96,64) = ..._b1_96x64).
func newLogMelOnnxModel(spec modelSpec) (sed.Model, error) {
	hop := spec.HopSeconds
	if hop <= 0 {
		hop = 0.48
	}
	return onnx.NewLogMel(onnx.LogMelOnnxConfig{
		CnnModelPath:         spec.ModelPath,
		ClassMapPath:         spec.ClassMapPath,
		Providers:            []string{"CPUExecutionProvider"},
		ExpectedSampleRateHz: spec.SampleRateHz,
		ForceBatchDim:        false, // 입력 rank가 배치 여부를 결정
		HopSeconds:           hop,
	})
}
