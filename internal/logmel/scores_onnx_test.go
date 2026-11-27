//go:build onnx

// tolerance 최종 근거(GD-024): Go fft log-mel을 CNN-only 모델(model_logmel_in_96x64)에 넣은 class_scores가
// Python fft log-mel → 동일 CNN class_scores와 ±1e-4 이내인지 검증. 이것이 log-mel tolerance의 정본 기준.
// tag onnx + ORT + 모델 필요, 없으면 skip.
package logmel

import (
	"bufio"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"sync"
	"testing"

	ort "github.com/yalue/onnxruntime_go"
)

var envOnce sync.Once

func ensureORT() {
	envOnce.Do(func() {
		if p := os.Getenv("ORT_DYLIB_PATH"); p != "" {
			ort.SetSharedLibraryPath(p)
		}
		_ = ort.InitializeEnvironment()
	})
}

type expScores struct {
	Frame       int       `json:"frame"`
	ClassScores []float64 `json:"class_scores"`
}

func TestLogMelToClassScoresParity(t *testing.T) {
	if os.Getenv("ORT_DYLIB_PATH") == "" {
		t.Skip("ORT_DYLIB_PATH not set")
	}
	cnnPath := "../../../Python/src/models/model_logmel_in_96x64.onnx"
	if _, err := os.Stat(cnnPath); err != nil {
		t.Skipf("CNN model not found (gitignore local artifact): %s", cnnPath)
	}
	ensureORT()

	inputs, outputs, err := ort.GetInputOutputInfo(cnnPath)
	if err != nil {
		t.Fatalf("io info: %v", err)
	}
	sess, err := ort.NewDynamicAdvancedSession(cnnPath, []string{inputs[0].Name}, []string{outputs[0].Name}, nil)
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	defer sess.Destroy()

	f, err := New(BackendFFT)
	if err != nil {
		t.Fatal(err)
	}

	var worst float64
	for _, sc := range scenarios(t) {
		dir := filepath.Join(goldenDir, sc)
		in := readOne[lmInput](t, filepath.Join(dir, "input.jsonl"))
		exp := readExpScores(t, filepath.Join(dir, "expected_scores_fft.jsonl"))

		lm := f.Compute(in.Pcm, 1) // 96*64 flat (row-major)
		inT, err := ort.NewTensor(ort.NewShape(NumFrames, MelBins), lm)
		if err != nil {
			t.Fatal(err)
		}
		outs := make([]ort.Value, 1)
		if err := sess.Run([]ort.Value{inT}, outs); err != nil {
			inT.Destroy()
			t.Fatalf("run: %v", err)
		}
		ot := outs[0].(*ort.Tensor[float32])
		got := ot.GetData() // 521
		if len(got) != len(exp.ClassScores) {
			t.Fatalf("%s: scores len got=%d want=%d", sc, len(got), len(exp.ClassScores))
		}
		var d float64
		for i := range got {
			e := math.Abs(float64(got[i]) - exp.ClassScores[i])
			if e > d {
				d = e
			}
		}
		if d > worst {
			worst = d
		}
		t.Logf("%s: class_scores max|Δ| = %.3e", sc, d)
		if d > 1e-4 {
			t.Fatalf("%s: class_scores diff %.3e > 1e-4 (log-mel tolerance 근거 실패)", sc, d)
		}
		inT.Destroy()
		outs[0].Destroy()
	}
	t.Logf("Go fft log-mel → CNN class_scores worst max|Δ| = %.3e (tol 1e-4)", worst)
}

func readExpScores(t *testing.T, path string) expScores {
	t.Helper()
	fp, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer fp.Close()
	s := bufio.NewScanner(fp)
	s.Buffer(make([]byte, 0, 1<<20), 16<<20)
	s.Scan()
	var v expScores
	if err := json.Unmarshal(s.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v
}
