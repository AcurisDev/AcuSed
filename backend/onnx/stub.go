//go:build !onnx

package onnx

import (
	"errors"

	"github.com/acurisdev/acused"
)

// Available은 이 빌드에 ONNX 백엔드가 들어 있는지다.
const Available = false

var errNoOnnx = errors.New("onnx: ONNX 백엔드는 -tags onnx로 빌드해야 한다(CGO + libonnxruntime)")

// NewSED(태그 없음): 오류.
func NewSED(SEDConfig) (acused.Model, error) { return nil, errNoOnnx }

// NewASR(태그 없음): 오류.
func NewASR(ASRConfig) (acused.AsrModel, error) { return nil, errNoOnnx }

// Shutdown(태그 없음): 할 일 없음.
func Shutdown() error { return nil }
