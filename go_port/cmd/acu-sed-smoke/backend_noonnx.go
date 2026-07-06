//go:build !onnx

package main

import (
	"errors"

	"github.com/acuris/pytogo/internal/sed"
)

// newOnnxModel(tag 없음): onnx 백엔드는 CGO 빌드가 필요하다.
func newOnnxModel(modelSpec) (sed.Model, error) {
	return nil, errors.New("onnx backend requires building with -tags onnx (CGO + libonnxruntime)")
}

// newLogMelOnnxModel(tag 없음): logmel-onnx 백엔드는 CGO 빌드가 필요하다.
func newLogMelOnnxModel(modelSpec) (sed.Model, error) {
	return nil, errors.New("logmel-onnx backend requires building with -tags onnx (CGO + libonnxruntime)")
}
