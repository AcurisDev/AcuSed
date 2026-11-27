package app

import (
	"fmt"

	"github.com/milesgo/acused/internal/sed"
)

// ModelSpec은 backend factory 입력이다.
type ModelSpec struct {
	Backend            string // "dummy"(기본, CGO-free) | "onnx" | "logmel-onnx"(-tags onnx 필요)
	ModelPath          string // waveform(onnx) 또는 CNN-only(logmel-onnx) 모델 경로
	ClassMapPath       string
	ExpectedNumSamples int
	ForceBatchDim      bool
	Aggregation        string
	HopSeconds         float64
	SampleRateHz       int
	// ScreamHeadPath(GD-076): 지정 시 waveform 백엔드가 YAMNet 임베딩 → 헤드 → __scream_head__
	// 합성 스코어를 가산 주입한다. 비우면 헤드 비활성(오늘과 바이트 동일). backend=onnx에서만 유효.
	ScreamHeadPath string
}

// CaptureSpec은 live source factory 입력이다.
type CaptureSpec struct {
	Device        string
	CaptureRateHz int
	Channels      int
	Dtype         string
	BlockSize     int
	Backend       string  // ""|alsa|pulseaudio|coreaudio (audio.CaptureConfig.Backend)
	Gain          float64 // 소프트웨어 게인 배율(0/1 = 그대로)
}

// NewModel은 backend를 선택해 sed.Model을 만든다.
// onnx/logmel-onnx는 build tag `onnx`에서만 지원(newOnnxModel/newLogMelOnnxModel이 tag별로 분리).
func NewModel(spec ModelSpec) (sed.Model, error) {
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
