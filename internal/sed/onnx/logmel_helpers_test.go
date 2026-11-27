package onnx

import "testing"

func TestVectorizeScores(t *testing.T) {
	data := []float32{0.1, 0.2, 0.3}
	// (1,3) → row 0 = 전체.
	if v := vectorizeScores(data, []int{1, 3}); len(v) != 3 || v[0] != 0.1 || v[2] != 0.3 {
		t.Fatalf("(1,3) = %v", v)
	}
	// (3,) → 그대로.
	if v := vectorizeScores(data, []int{3}); len(v) != 3 {
		t.Fatalf("(3,) = %v", v)
	}
	// (1,2) → 앞 2개.
	if v := vectorizeScores(data, []int{1, 2}); len(v) != 2 || v[1] != 0.2 {
		t.Fatalf("(1,2) = %v", v)
	}
	// 그 외(예: (2,3)) → flat.
	six := []float32{1, 2, 3, 4, 5, 6}
	if v := vectorizeScores(six, []int{2, 3}); len(v) != 6 {
		t.Fatalf("(2,3) flat = %v", v)
	}
}

func TestDefaultLogMelOnnxConfig(t *testing.T) {
	c := DefaultLogMelOnnxConfig()
	if c.ExpectedSampleRateHz != 16000 || c.HopSeconds != 0.48 || len(c.Providers) != 1 {
		t.Fatalf("defaults = %+v", c)
	}
}
