package logmel

import (
	"bufio"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
)

const goldenDir = "../../testdata/logmel"

// fft backend log-mel과 Python fft 참조의 허용오차. 실측 max|Δ|≈1.2e-6(radix-2 float64 FFT vs pocketfft
// + mel 누적 순서차) → 여유 두고 1e-4(GD-009 정신). class_scores ±1e-4(scores_onnx_test.go)로 최종 담보(GD-024).
const fftLogMelTol = 1e-4

// matmul backend는 ONNX 그래프 float32 경로와 tight. 실측 max|Δ|≈2.4e-7 → 1e-5.
const matmulLogMelTol = 1e-5

type lmInput struct {
	Frame int       `json:"frame"`
	Pcm   []float32 `json:"pcm"`
}
type lmExpected struct {
	Frame  int       `json:"frame"`
	LogMel []float32 `json:"log_mel"`
}

func readOne[T any](t *testing.T, path string) T {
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

func scenarios(t *testing.T) []string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(goldenDir, "manifest.json"))
	if err != nil {
		t.Fatalf("manifest: %v", err)
	}
	var m []struct {
		Scenario string `json:"scenario"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range m {
		out = append(out, e.Scenario)
	}
	return out
}

func maxAbsDiff(a, b []float32) float64 {
	m := 0.0
	for i := range a {
		d := math.Abs(float64(a[i] - b[i]))
		if d > m {
			m = d
		}
	}
	return m
}

func TestComputeVsGoldenFFT(t *testing.T) {
	f, err := New(BackendFFT)
	if err != nil {
		t.Fatal(err)
	}
	var worst float64
	for _, sc := range scenarios(t) {
		dir := filepath.Join(goldenDir, sc)
		in := readOne[lmInput](t, filepath.Join(dir, "input.jsonl"))
		exp := readOne[lmExpected](t, filepath.Join(dir, "expected_fft.jsonl"))
		got := f.Compute(in.Pcm, 1)
		if len(got) != len(exp.LogMel) {
			t.Fatalf("%s: len got=%d want=%d", sc, len(got), len(exp.LogMel))
		}
		d := maxAbsDiff(got, exp.LogMel)
		if d > worst {
			worst = d
		}
		t.Logf("%s: fft log-mel max|Δ| = %.3e", sc, d)
		if d > fftLogMelTol {
			t.Fatalf("%s: fft log-mel diff %.3e > tol %.0e", sc, d, fftLogMelTol)
		}
	}
	t.Logf("fft worst max|Δ| across scenarios = %.3e (tol %.0e)", worst, fftLogMelTol)
}

func TestComputeVsGoldenMatmul(t *testing.T) {
	binPath := os.Getenv("LOGMEL_RFFT_BIN")
	if binPath == "" {
		t.Skip("LOGMEL_RFFT_BIN not set (rfft_const_t는 미커밋 — 로컬 생성 필요)")
	}
	raw, err := os.ReadFile(binPath)
	if err != nil {
		t.Skipf("rfft bin: %v", err)
	}
	rfft, err := loadF32(raw, 2*FFTLength*RFFTBins)
	if err != nil {
		t.Fatalf("rfft load: %v", err)
	}
	f, err := New(BackendMatmul, WithRFFTConstT(rfft))
	if err != nil {
		t.Fatal(err)
	}
	for _, sc := range scenarios(t) {
		dir := filepath.Join(goldenDir, sc)
		in := readOne[lmInput](t, filepath.Join(dir, "input.jsonl"))
		exp := readOne[lmExpected](t, filepath.Join(dir, "expected_matmul.jsonl"))
		got := f.Compute(in.Pcm, 1)
		d := maxAbsDiff(got, exp.LogMel)
		t.Logf("%s: matmul log-mel max|Δ| = %.3e", sc, d)
		if d > matmulLogMelTol {
			t.Fatalf("%s: matmul log-mel diff %.3e > tol %.0e", sc, d, matmulLogMelTol)
		}
	}
}
