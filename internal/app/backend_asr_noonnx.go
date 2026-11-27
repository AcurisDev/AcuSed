//go:build !onnx

package app

import (
	"errors"

	"github.com/milesgo/acused/internal/asr"
)

// newOnnxAsrModel(tag 없음): onnx ASR 백엔드는 CGO 빌드가 필요하다.
func newOnnxAsrModel(AsrModelSpec) (asr.AsrModel, error) {
	return nil, errors.New("onnx asr backend requires building with -tags onnx (CGO + libonnxruntime)")
}
