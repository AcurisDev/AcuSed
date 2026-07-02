package main

import (
	"fmt"

	"github.com/acuris/pytogo/internal/sed"
)

// modelSpec은 backend factory 입력이다.
type modelSpec struct {
	Backend            string // "dummy"(기본, CGO-free) | "onnx"(-tags onnx 필요)
	ModelPath          string
	ClassMapPath       string
	ExpectedNumSamples int
	ForceBatchDim      bool
	Aggregation        string
	SampleRateHz       int
}

// newModel은 backend를 선택해 sed.Model을 만든다.
// onnx는 build tag `onnx`에서만 지원(newOnnxModel이 tag별로 분리 정의됨).
func newModel(spec modelSpec) (sed.Model, error) {
	switch spec.Backend {
	case "", "dummy":
		return sed.DummyModel{ClassName: "sed_dummy"}, nil
	case "onnx":
		return newOnnxModel(spec)
	default:
		return nil, fmt.Errorf("unknown backend %q (want dummy|onnx)", spec.Backend)
	}
}
