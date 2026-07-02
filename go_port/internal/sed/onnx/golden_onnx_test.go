//go:build onnx

// ONNX parity 테스트(GD-009: ±1e-4). build tag `onnx` + CGO + ORT 라이브러리 필요.
// 실행: ORT_DYLIB_PATH=/path/to/libonnxruntime.dylib CGO_ENABLED=1 go test -tags onnx ./internal/sed/onnx/
// ORT 라이브러리(env) 또는 모델 파일(gitignore 로컬 아티팩트)이 없으면 t.Skip.
package onnx

import (
	"bufio"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
)

const (
	goldenDir = "../../../testdata/sed_onnx"
	modelsDir = "../../../../Python/src/models"
	parityEps = 1e-4
)

type sedManifestEntry struct {
	Scenario string `json:"scenario"`
	Frames   int    `json:"frames"`
	Dir      string `json:"dir"`
}

type sedGoldenConfig struct {
	ModelFile            string `json:"model_file"`
	ClassMapFile         string `json:"class_map_file"`
	ExpectedSampleRateHz int    `json:"expected_sample_rate_hz"`
	ExpectedNumSamples   int    `json:"expected_num_samples"`
	ForceBatchDim        bool   `json:"force_batch_dim"`
	Aggregation          string `json:"aggregation"`
}

type sedInput struct {
	Frame        int       `json:"frame"`
	SampleRateHz int       `json:"sample_rate_hz"`
	Pcm          []float32 `json:"pcm"`
}

type sedExpected struct {
	Frame       int                `json:"frame"`
	ClassScores map[string]float64 `json:"class_scores"`
}

func readOneJSON[T any](t *testing.T, path string) T {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	if !sc.Scan() {
		t.Fatalf("empty %s", path)
	}
	var v T
	if err := json.Unmarshal(sc.Bytes(), &v); err != nil {
		t.Fatalf("unmarshal %s: %v", path, err)
	}
	return v
}

func TestSedOnnxParity(t *testing.T) {
	if os.Getenv("ORT_DYLIB_PATH") == "" {
		t.Skip("ORT_DYLIB_PATH not set — skipping ONNX parity (set to libonnxruntime path)")
	}

	raw, err := os.ReadFile(filepath.Join(goldenDir, "manifest.json"))
	if err != nil {
		t.Skipf("no sed_onnx golden manifest: %v", err)
	}
	var manifest []sedManifestEntry
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("manifest: %v", err)
	}

	for _, entry := range manifest {
		entry := entry
		t.Run(entry.Scenario, func(t *testing.T) {
			dir := filepath.Join(goldenDir, entry.Scenario)
			var cfgG sedGoldenConfig
			cfgRaw, err := os.ReadFile(filepath.Join(dir, "config.json"))
			if err != nil {
				t.Fatalf("read config: %v", err)
			}
			if err := json.Unmarshal(cfgRaw, &cfgG); err != nil {
				t.Fatalf("config: %v", err)
			}

			modelPath := filepath.Join(modelsDir, cfgG.ModelFile)
			if _, err := os.Stat(modelPath); err != nil {
				t.Skipf("model not found (gitignore local artifact): %s", modelPath)
			}
			classMapPath := filepath.Join(modelsDir, cfgG.ClassMapFile)

			m, err := New(OnnxYamnetConfig{
				ModelPath:            modelPath,
				ClassMapPath:         classMapPath,
				Providers:            []string{"CPUExecutionProvider"},
				ExpectedSampleRateHz: cfgG.ExpectedSampleRateHz,
				ExpectedNumSamples:   cfgG.ExpectedNumSamples,
				ForceBatchDim:        cfgG.ForceBatchDim,
				Aggregation:          cfgG.Aggregation,
			})
			if err != nil {
				t.Fatalf("New model: %v", err)
			}
			defer m.Close()

			in := readOneJSON[sedInput](t, filepath.Join(dir, "input.jsonl"))
			exp := readOneJSON[sedExpected](t, filepath.Join(dir, "expected.jsonl"))

			got, err := m.Predict(in.Pcm, in.SampleRateHz)
			if err != nil {
				t.Fatalf("Predict: %v", err)
			}
			if len(got) != len(exp.ClassScores) {
				t.Fatalf("class count got=%d want=%d", len(got), len(exp.ClassScores))
			}
			var maxDiff float64
			var worst string
			for label, want := range exp.ClassScores {
				g, ok := got[label]
				if !ok {
					t.Fatalf("missing label %q in Go output", label)
				}
				if d := math.Abs(g - want); d > maxDiff {
					maxDiff, worst = d, label
				}
			}
			if maxDiff > parityEps {
				t.Fatalf("max class_score diff %.3g at %q (>%.0e)", maxDiff, worst, parityEps)
			}
			t.Logf("%s: %d classes, max diff %.3g", entry.Scenario, len(got), maxDiff)
		})
	}
}
