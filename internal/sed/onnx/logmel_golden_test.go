//go:build onnx

// CNN-only(logmel→CNN) parity(GD-009 ±1e-4). tag onnx + ORT + CNN 모델 필요, 없으면 skip.
// Go logmel(fft)와 Python logmel(fft)가 ~1e-6이고 동일 CNN이라 tight하게 맞아야 정상.
package onnx

import (
	"bufio"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
)

const logmelGoldenDir = "../../../testdata/sed_logmel"
const logmelModelsDir = "../../../../Python/src/models"

type lmManifest struct {
	Scenario string `json:"scenario"`
	Frames   int    `json:"frames"`
}
type lmGoldenConfig struct {
	CnnModel string `json:"cnn_model"`
	ClassMap string `json:"class_map"`
}
type lmFrameIn struct {
	Frame int       `json:"frame"`
	Pcm   []float32 `json:"pcm"`
}
type lmFrameExp struct {
	Frame       int                `json:"frame"`
	ClassScores map[string]float64 `json:"class_scores"`
}

func readJSONL[T any](t *testing.T, path string) []T {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	var out []T
	for sc.Scan() {
		if len(sc.Bytes()) == 0 {
			continue
		}
		var v T
		if err := json.Unmarshal(sc.Bytes(), &v); err != nil {
			t.Fatalf("unmarshal %s: %v", path, err)
		}
		out = append(out, v)
	}
	return out
}

func TestLogMelOnnxParity(t *testing.T) {
	if os.Getenv("ORT_DYLIB_PATH") == "" {
		t.Skip("ORT_DYLIB_PATH not set")
	}
	raw, err := os.ReadFile(filepath.Join(logmelGoldenDir, "manifest.json"))
	if err != nil {
		t.Skipf("no sed_logmel golden: %v", err)
	}
	var manifest []lmManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}

	for _, entry := range manifest {
		entry := entry
		t.Run(entry.Scenario, func(t *testing.T) {
			dir := filepath.Join(logmelGoldenDir, entry.Scenario)
			var cfgG lmGoldenConfig
			cr, err := os.ReadFile(filepath.Join(dir, "config.json"))
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(cr, &cfgG); err != nil {
				t.Fatal(err)
			}
			modelPath := filepath.Join(logmelModelsDir, cfgG.CnnModel)
			if _, err := os.Stat(modelPath); err != nil {
				t.Skipf("CNN model not found (local artifact): %s", modelPath)
			}

			m, err := NewLogMel(LogMelOnnxConfig{
				CnnModelPath:         modelPath,
				ClassMapPath:         filepath.Join(logmelModelsDir, cfgG.ClassMap),
				Providers:            []string{"CPUExecutionProvider"},
				ExpectedSampleRateHz: 16000,
				HopSeconds:           0.48,
			})
			if err != nil {
				t.Fatalf("NewLogMel: %v", err)
			}
			defer m.Close()

			ins := readJSONL[lmFrameIn](t, filepath.Join(dir, "input.jsonl"))
			exps := readJSONL[lmFrameExp](t, filepath.Join(dir, "expected.jsonl"))
			if len(ins) != len(exps) {
				t.Fatalf("frame count in=%d exp=%d", len(ins), len(exps))
			}

			var worst float64
			for i := range ins {
				got, err := m.Predict(ins[i].Pcm, 16000)
				if err != nil {
					t.Fatalf("frame %d predict: %v", i, err)
				}
				exp := exps[i].ClassScores
				if len(got) != len(exp) {
					t.Fatalf("frame %d: class count got=%d want=%d", i, len(got), len(exp))
				}
				for label, want := range exp {
					g, ok := got[label]
					if !ok {
						t.Fatalf("frame %d: missing label %q", i, label)
					}
					if d := math.Abs(g - want); d > worst {
						worst = d
					}
				}
			}
			if worst > 1e-4 {
				t.Fatalf("%s: class_scores max|Δ| %.3e > 1e-4", entry.Scenario, worst)
			}
			t.Logf("%s: %d windows, max|Δ|=%.3e, streamer=%+v", entry.Scenario, len(ins), worst, m.StreamerStats())
		})
	}
}
