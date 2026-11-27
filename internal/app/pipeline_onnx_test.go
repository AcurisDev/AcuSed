//go:build onnx

// ONNX end-to-end 배선 확인(선택 게이트). tag onnx + ORT 라이브러리 + 모델 필요, 없으면 skip.
// 수치 parity는 M3 detect 골든 + M6 onnx 골든이 담보하므로 여기선 FileSource→ONNX→detect 배선/시퀀스만 확인.
package app

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/acurisdev/acused/internal/audio"
	"github.com/acurisdev/acused/internal/config"
	"github.com/acurisdev/acused/internal/detect"
	sedonnx "github.com/acurisdev/acused/internal/sed/onnx"
)

func TestPipelineOnnxEndToEnd(t *testing.T) {
	if os.Getenv("ORT_DYLIB_PATH") == "" {
		t.Skip("ORT_DYLIB_PATH not set")
	}
	modelsDir := "../../Python/src/models"
	modelPath := filepath.Join(modelsDir, "model_fixed_b1_15360.onnx")
	if _, err := os.Stat(modelPath); err != nil {
		t.Skipf("model not found (gitignore local artifact): %s", modelPath)
	}

	s := config.Default() // 16kHz, window 0.96s(15360), hop 0.48s(7680)
	model, err := sedonnx.New(sedonnx.OnnxYamnetConfig{
		ModelPath: modelPath, ClassMapPath: filepath.Join(modelsDir, "yamnet_class_map.csv"),
		Providers: []string{"CPUExecutionProvider"}, ExpectedSampleRateHz: s.AudioSampleRateHz,
		ExpectedNumSamples: 15360, ForceBatchDim: true, Aggregation: "max",
	})
	if err != nil {
		t.Fatalf("sedonnx.New: %v", err)
	}

	// 2 window 확보용 합성 16k mono(15360 + 7680 = 23040), 진폭 톤.
	n := 24000
	samples := make([]float32, n)
	for i := 0; i < n; i++ {
		samples[i] = float32(0.2 * math.Sin(2*math.Pi*440.0*float64(i)/16000.0))
	}
	src := audio.NewFileSource(samples, s.AudioSampleRateHz, 1024)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	res := Run(ctx, Options{
		Settings: s, Src: src, Model: model, DetectCfg: detect.DefaultConfig(),
		MaxWindows: 2, PollSleep: 2 * time.Millisecond,
	})

	if res.SedScores != 2 {
		t.Fatalf("sed frames = %d, want 2", res.SedScores)
	}
	if res.YamnetScores != 2 {
		t.Fatalf("yamnet_scores = %d, want 2", res.YamnetScores)
	}
	if len(res.SystemEvents) != 0 {
		t.Fatalf("unexpected system events: %+v", res.SystemEvents)
	}
	t.Logf("onnx e2e: sed=%d yamnet=%d final=%s", res.SedScores, res.YamnetScores, res.FinalSeverity)
}
