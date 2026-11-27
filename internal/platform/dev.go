package platform

import (
	"fmt"

	"github.com/acurisdev/acused"
	"github.com/acurisdev/acused/backend/onnx"
	"github.com/acurisdev/acused/internal/asr"
	"github.com/acurisdev/acused/internal/sed"
)

// DevModel은 개발 도구(acused-eval·acused-smoke)의 --backend 플래그 값으로 SED 모델을 만든다.
// "dummy" | "onnx"(파형 입력) | "logmel-onnx"(log-mel 입력 CNN).
func DevModel(backend, model, classMap, screamHead string, numSamples int, forceBatch bool, aggregation string) (acused.Model, error) {
	switch backend {
	case "", "dummy":
		return sed.DummyModel{ClassName: "sed_dummy"}, nil
	case "onnx":
		return onnx.NewSED(onnx.SEDConfig{Kind: "waveform", ModelPath: model, ClassMapPath: classMap, ScreamHeadPath: screamHead,
			ExpectedNumSamples: numSamples, ForceBatchDim: forceBatch, Aggregation: aggregation})
	case "logmel-onnx":
		return onnx.NewSED(onnx.SEDConfig{Kind: "logmel", ModelPath: model, ClassMapPath: classMap})
	default:
		return nil, fmt.Errorf("모르는 backend %q (dummy | onnx | logmel-onnx)", backend)
	}
}

// DevAsrModel은 개발 도구의 --asr-backend 값으로 ASR 모델을 만든다("dummy" | "onnx").
func DevAsrModel(backend, model, labels string) (acused.AsrModel, error) {
	switch backend {
	case "", "dummy":
		return asr.DummyAsrModel{}, nil
	case "onnx":
		return onnx.NewASR(onnx.ASRConfig{ModelPath: model, LabelsPath: labels})
	default:
		return nil, fmt.Errorf("모르는 asr backend %q (dummy | onnx)", backend)
	}
}
