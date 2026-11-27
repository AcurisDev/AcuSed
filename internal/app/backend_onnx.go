//go:build onnx

package app

import (
	"github.com/milesgo/acused/internal/sed"
	"github.com/milesgo/acused/internal/sed/onnx"
)

// newOnnxModel(tag onnx): waveform-input ONNX 백엔드를 만든다.
func newOnnxModel(spec ModelSpec) (sed.Model, error) {
	cfg := onnx.OnnxYamnetConfig{
		ModelPath:            spec.ModelPath,
		ClassMapPath:         spec.ClassMapPath,
		Providers:            []string{"CPUExecutionProvider"},
		ExpectedSampleRateHz: spec.SampleRateHz,
		ExpectedNumSamples:   spec.ExpectedNumSamples,
		ForceBatchDim:        spec.ForceBatchDim,
		Aggregation:          spec.Aggregation,
	}
	// Scream 헤드(GD-076): 경로 지정 시에만 활성. feature-parity 가드로 골든 YAMNet sha256을 건다.
	if spec.ScreamHeadPath != "" {
		cfg.ScreamHeadPath = spec.ScreamHeadPath
		cfg.ExpectedModelSha256 = onnx.ExpectedYamnetSha256
		cfg.EmbeddingDim = 1024
	}
	return onnx.New(cfg)
}

// newLogMelOnnxModel(tag onnx): CNN-only(log-mel 입력) 백엔드를 만든다(logmel CPU 전처리 → CNN).
// force-batch-dim은 waveform 모델용 플래그라 여기선 쓰지 않고, CNN 입력 rank로 자동 판별한다
// (rank 2 → (96,64) = model_logmel_in_96x64 / rank 3 → (1,96,64) = ..._b1_96x64).
func newLogMelOnnxModel(spec ModelSpec) (sed.Model, error) {
	hop := spec.HopSeconds
	if hop <= 0 {
		hop = 0.48
	}
	return onnx.NewLogMel(onnx.LogMelOnnxConfig{
		CnnModelPath:         spec.ModelPath,
		ClassMapPath:         spec.ClassMapPath,
		Providers:            []string{"CPUExecutionProvider"},
		ExpectedSampleRateHz: spec.SampleRateHz,
		ForceBatchDim:        false, // 입력 rank가 배치 여부를 결정
		HopSeconds:           hop,
	})
}

// ShutdownBackend(tag onnx)는 ORT 환경을 파괴한다 — 모든 세션을 닫은 **뒤** 프로세스 종료 직전 1회.
// 이걸 빠뜨리면 ORT 정적 소멸자가 abort한다(GD-074). 자세한 근거는 sed/onnx.DestroyEnv 주석.
func ShutdownBackend() error { return onnx.DestroyEnv() }
