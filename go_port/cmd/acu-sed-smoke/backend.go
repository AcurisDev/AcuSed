package main

import (
	"fmt"

	"github.com/acuris/pytogo/internal/sed"
)

// modelSpec은 backend factory 입력이다.
type modelSpec struct {
	Backend            string // "dummy"(기본, CGO-free) | "onnx" | "logmel-onnx"(-tags onnx 필요)
	ModelPath          string // waveform(onnx) 또는 CNN-only(logmel-onnx) 모델 경로
	ClassMapPath       string
	ExpectedNumSamples int
	ForceBatchDim      bool
	Aggregation        string
	HopSeconds         float64
	SampleRateHz       int
}

// captureSpec은 live source factory 입력이다.
type captureSpec struct {
	Device        string
	CaptureRateHz int
	Channels      int
	Dtype         string
	BlockSize     int
}

// newModel은 backend를 선택해 sed.Model을 만든다.
// onnx/logmel-onnx는 build tag `onnx`에서만 지원(newOnnxModel/newLogMelOnnxModel이 tag별로 분리).
func newModel(spec modelSpec) (sed.Model, error) {
	switch spec.Backend {
	case "", "dummy":
		return sed.DummyModel{ClassName: "sed_dummy"}, nil
	case "onnx":
		return newOnnxModel(spec)
	case "logmel-onnx":
		return newLogMelOnnxModel(spec)
	default:
		return nil, fmt.Errorf("unknown backend %q (want dummy|onnx|logmel-onnx)", spec.Backend)
	}
}
