//go:build onnx

package onnx

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// per-window ONNX 추론 지연 측정(정보성). ORT/모델 없으면 skip.
// RTF ≈ 추론지연 / hop(0.48s). RTF<1이면 실시간 여유.
func TestOnnxInferenceLatency(t *testing.T) {
	if os.Getenv("ORT_DYLIB_PATH") == "" {
		t.Skip("ORT_DYLIB_PATH not set")
	}
	modelsDir := "../../../../Python/src/models"
	modelPath := filepath.Join(modelsDir, "model_fixed_b1_15360.onnx")
	if _, err := os.Stat(modelPath); err != nil {
		t.Skipf("model not found: %s", modelPath)
	}
	m, err := New(OnnxYamnetConfig{
		ModelPath: modelPath, ClassMapPath: filepath.Join(modelsDir, "yamnet_class_map.csv"),
		Providers: []string{"CPUExecutionProvider"}, ExpectedSampleRateHz: 16000,
		ExpectedNumSamples: 15360, ForceBatchDim: true, Aggregation: "max",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer m.Close()

	win := make([]float32, 15360)
	for i := range win {
		win[i] = float32(0.2 * math.Sin(2*math.Pi*440.0*float64(i)/16000.0))
	}

	const warm, iters = 3, 30
	for i := 0; i < warm; i++ {
		if _, err := m.Predict(win, 16000); err != nil {
			t.Fatal(err)
		}
	}
	start := time.Now()
	for i := 0; i < iters; i++ {
		if _, err := m.Predict(win, 16000); err != nil {
			t.Fatal(err)
		}
	}
	per := time.Since(start) / iters
	hop := 480 * time.Millisecond
	rtf := float64(per) / float64(hop)
	t.Logf("ONNX per-window predict: %v (%.2f ms), hop=480ms → RTF=%.4f (<1 = 실시간 여유)", per, float64(per.Microseconds())/1000.0, rtf)
	if rtf >= 1.0 {
		t.Logf("WARNING: RTF>=1 — 이 CPU에서 실시간 미달")
	}
}
