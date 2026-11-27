package app

import (
	"fmt"

	"github.com/milesgo/acused/internal/asr"
)

// backend_asr.go — ASR 모델 tag 팩토리(sed backend와 동형, GD-064). 기본은 DummyAsrModel(CGO-free),
// "onnx"는 build tag `onnx`에서만 OnnxNemoAsrModel(newOnnxAsrModel이 tag별로 분리).

// AsrModelSpec은 ASR backend factory 입력이다.
type AsrModelSpec struct {
	Backend      string // ""|"dummy"(기본, CGO-free) | "onnx"(-tags onnx 필요)
	ModelPath    string // ONNX 모델 경로(backend=onnx)
	LabelsPath   string // 라벨 JSON 경로(빈 값이면 sidecar <stem>.labels.json)
	Language     string // 언어 코드(빈 값이면 config 기본 "ko")
	SampleRateHz int
}

// NewAsrModel은 backend를 선택해 asr.AsrModel을 만든다.
// onnx는 build tag `onnx`에서만 지원(newOnnxAsrModel이 tag별로 분리).
func NewAsrModel(spec AsrModelSpec) (asr.AsrModel, error) {
	switch spec.Backend {
	case "", "dummy":
		return asr.DummyAsrModel{}, nil
	case "onnx":
		return newOnnxAsrModel(spec)
	default:
		return nil, fmt.Errorf("unknown asr backend %q (want dummy|onnx)", spec.Backend)
	}
}
