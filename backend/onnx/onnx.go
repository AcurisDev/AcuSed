//go:build onnx

package onnx

import (
	"fmt"
	"os"

	"github.com/acurisdev/acused"
	"github.com/acurisdev/acused/internal/asr"
	sedonnx "github.com/acurisdev/acused/internal/sed/onnx"
)

// Available은 이 빌드에 ONNX 백엔드가 들어 있는지다.
const Available = true

// setLibrary는 ORT 라이브러리 경로를 정한다. 첫 모델을 만들기 전에만 효과가 있다(환경은 1회 초기화).
func setLibrary(p string) {
	if p != "" {
		_ = os.Setenv("ORT_DYLIB_PATH", p)
	}
}

// NewSED는 SED 모델을 만든다. 닫는 것은 호출자 몫이다(io.Closer).
func NewSED(c SEDConfig) (acused.Model, error) {
	setLibrary(c.LibraryPath)
	switch c.Kind {
	case "", "waveform":
		cfg := sedonnx.OnnxYamnetConfig{
			ModelPath: c.ModelPath, ClassMapPath: c.ClassMapPath, Providers: []string{"CPUExecutionProvider"},
			ExpectedSampleRateHz: acused.SampleRate, ExpectedNumSamples: c.ExpectedNumSamples,
			ForceBatchDim: c.ForceBatchDim, Aggregation: c.Aggregation,
		}
		if cfg.ExpectedNumSamples == 0 {
			cfg.ExpectedNumSamples = 15360
		}
		if cfg.Aggregation == "" {
			cfg.Aggregation = "max"
		}
		// 비명 헤드(GD-076): feature-parity 가드로 골든 YAMNet sha256을 건다.
		if c.ScreamHeadPath != "" {
			cfg.ScreamHeadPath = c.ScreamHeadPath
			cfg.ExpectedModelSha256 = sedonnx.ExpectedYamnetSha256
			cfg.EmbeddingDim = 1024
		}
		return sedonnx.New(cfg)
	case "logmel":
		return sedonnx.NewLogMel(sedonnx.LogMelOnnxConfig{
			CnnModelPath: c.ModelPath, ClassMapPath: c.ClassMapPath, Providers: []string{"CPUExecutionProvider"},
			ExpectedSampleRateHz: acused.SampleRate, ForceBatchDim: false, HopSeconds: 0.48,
		})
	default:
		return nil, fmt.Errorf("onnx: 모르는 Kind %q (waveform | logmel)", c.Kind)
	}
}

// NewASR는 음성 키워드 인식 모델을 만든다. 닫는 것은 호출자 몫이다(io.Closer).
func NewASR(c ASRConfig) (acused.AsrModel, error) {
	setLibrary(c.LibraryPath)
	cfg := asr.DefaultOnnxNemoConfig()
	if c.ModelPath != "" {
		cfg.ModelPath = c.ModelPath
	}
	cfg.LabelsPath = c.LabelsPath
	if c.Language != "" {
		cfg.Language = c.Language
	}
	cfg.ExpectedSampleRateHz = acused.SampleRate
	return asr.NewOnnxNemoAsrModel(cfg)
}

// Shutdown은 ORT 환경을 정리한다 — 모든 모델을 닫은 **뒤**, 프로세스 종료 직전에 한 번(GD-074).
func Shutdown() error { return sedonnx.DestroyEnv() }
