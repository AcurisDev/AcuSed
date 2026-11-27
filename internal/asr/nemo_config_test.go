package asr

import (
	"os"
	"path/filepath"
	"testing"
)

// nemo_config_test.go — tag-free 설정/라벨 로딩 테스트(GD-063). ONNX 세션 없이 검증 가능.

func TestSidecarLabelsPath(t *testing.T) {
	cases := map[string]string{
		"models/iitp_model.onnx": "models/iitp_model.labels.json",
		"iitp_model.onnx":        "iitp_model.labels.json",
		"/abs/dir/m.onnx":        "/abs/dir/m.labels.json",
	}
	for in, want := range cases {
		if got := sidecarLabelsPath(in); got != want {
			t.Fatalf("sidecar(%q)=%q want %q", in, got, want)
		}
	}
}

func TestLoadLabelsSidecar(t *testing.T) {
	dir := t.TempDir()
	model := filepath.Join(dir, "m.onnx")
	labels := filepath.Join(dir, "m.labels.json")
	if err := os.WriteFile(labels, []byte(`{"labels":["a","b","c"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	// labelsPath="" → sidecar 자동 탐색
	got, err := loadLabels(model, "")
	if err != nil {
		t.Fatalf("loadLabels: %v", err)
	}
	if len(got) != 3 || got[0] != "a" || got[2] != "c" {
		t.Fatalf("labels=%v", got)
	}
}

func TestLoadLabelsExplicitPath(t *testing.T) {
	dir := t.TempDir()
	explicit := filepath.Join(dir, "custom.json")
	if err := os.WriteFile(explicit, []byte(`{"labels":["x"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := loadLabels(filepath.Join(dir, "m.onnx"), explicit)
	if err != nil {
		t.Fatalf("loadLabels: %v", err)
	}
	if len(got) != 1 || got[0] != "x" {
		t.Fatalf("labels=%v", got)
	}
}

func TestLoadLabelsNotFound(t *testing.T) {
	dir := t.TempDir()
	if _, err := loadLabels(filepath.Join(dir, "m.onnx"), ""); err == nil {
		t.Fatal("expected error for missing labels file")
	}
}

func TestDefaultOnnxNemoConfig(t *testing.T) {
	c := DefaultOnnxNemoConfig()
	if c.ModelPath != "models/iitp_model.onnx" || c.Language != "ko" || c.TopK != 3 {
		t.Fatalf("defaults wrong: %+v", c)
	}
	if c.ExpectedSampleRateHz != 16000 || c.ConfidenceThreshold != 0.0 {
		t.Fatalf("defaults wrong: %+v", c)
	}
}
