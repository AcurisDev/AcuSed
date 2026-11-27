//go:build !onnx

package app

import (
	"errors"

	"github.com/milesgo/acused/internal/sed"
)

// newOnnxModel(tag 없음): onnx 백엔드는 CGO 빌드가 필요하다.
func newOnnxModel(ModelSpec) (sed.Model, error) {
	return nil, errors.New("onnx backend requires building with -tags onnx (CGO + libonnxruntime)")
}

// newLogMelOnnxModel(tag 없음): logmel-onnx 백엔드는 CGO 빌드가 필요하다.
func newLogMelOnnxModel(ModelSpec) (sed.Model, error) {
	return nil, errors.New("logmel-onnx backend requires building with -tags onnx (CGO + libonnxruntime)")
}

// ShutdownBackend(tag 없음): ORT를 링크하지 않으므로 no-op.
func ShutdownBackend() error { return nil }
