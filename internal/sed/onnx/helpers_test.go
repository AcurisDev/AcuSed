package onnx

import (
	"os"
	"path/filepath"
	"testing"
)

func eqF32(a, b []float32) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestPrepareWaveform(t *testing.T) {
	// unset(0) → 복사본 그대로.
	in := []float32{1, 2, 3}
	got := prepareWaveform(in, 0)
	if !eqF32(got, []float32{1, 2, 3}) {
		t.Fatalf("unset = %v", got)
	}
	// 반환은 복사본이어야(원본 변경 무영향).
	got[0] = 99
	if in[0] != 1 {
		t.Fatal("prepareWaveform must return a copy")
	}

	// 짧으면 뒤에 0 padding(앞 보존).
	if g := prepareWaveform([]float32{1, 2, 3}, 5); !eqF32(g, []float32{1, 2, 3, 0, 0}) {
		t.Fatalf("pad = %v, want [1 2 3 0 0]", g)
	}
	// 길면 최근 n 유지(뒤 n개).
	if g := prepareWaveform([]float32{1, 2, 3, 4, 5}, 3); !eqF32(g, []float32{3, 4, 5}) {
		t.Fatalf("trim = %v, want [3 4 5] (recent)", g)
	}
	// 정확히 n.
	if g := prepareWaveform([]float32{1, 2, 3}, 3); !eqF32(g, []float32{1, 2, 3}) {
		t.Fatalf("exact = %v", g)
	}
}

func TestAggregate(t *testing.T) {
	// 1D → 그대로.
	if g, _ := aggregate(outTensor{[]float32{0.1, 0.9, 0.5}, []int{3}}, "max"); !eqF32(g, []float32{0.1, 0.9, 0.5}) {
		t.Fatalf("1d = %v", g)
	}
	// 2D (2,3) max/mean.
	d2 := outTensor{[]float32{1, 5, 2, 4, 0, 9}, []int{2, 3}}
	if g, _ := aggregate(d2, "max"); !eqF32(g, []float32{4, 5, 9}) {
		t.Fatalf("2d max = %v, want [4 5 9]", g)
	}
	if g, _ := aggregate(d2, "mean"); !eqF32(g, []float32{2.5, 2.5, 5.5}) {
		t.Fatalf("2d mean = %v, want [2.5 2.5 5.5]", g)
	}
	// 3D (1,2,3) → (2,3) max.
	if g, _ := aggregate(outTensor{[]float32{1, 5, 2, 4, 0, 9}, []int{1, 2, 3}}, "max"); !eqF32(g, []float32{4, 5, 9}) {
		t.Fatalf("3d(1,T,C) = %v", g)
	}
	// 3D (2,1,3), B!=1 → reshape(-1,3) → (2,3) max.
	if g, _ := aggregate(outTensor{[]float32{1, 5, 2, 4, 0, 9}, []int{2, 1, 3}}, "max"); !eqF32(g, []float32{4, 5, 9}) {
		t.Fatalf("3d(B,T,C) = %v", g)
	}
	// ndim 4 → 에러.
	if _, err := aggregate(outTensor{[]float32{1}, []int{1, 1, 1, 1}}, "max"); err == nil {
		t.Fatal("ndim4 should error")
	}
}

func TestSelectScores(t *testing.T) {
	// 첫 usable(ndim 1/2/3, size>0)을 순서대로 고른다.
	outs := []outTensor{
		{[]float32{}, []int{0}},        // size 0 → skip
		{[]float32{1}, []int{}},        // ndim 0 → skip
		{[]float32{1, 2}, []int{1, 2}}, // usable → pick
		{[]float32{9}, []int{1}},
	}
	got, err := selectScores(outs)
	if err != nil || !eqF32(got.data, []float32{1, 2}) {
		t.Fatalf("select = %v err=%v", got, err)
	}
	if _, err := selectScores(nil); err == nil {
		t.Fatal("empty should error")
	}
}

func TestBuildScores(t *testing.T) {
	// 이름 충분 → 라벨 사용.
	m := buildScores([]string{"A", "B", "C"}, []float32{0.1, 0.2})
	if m["A"] != float64(float32(0.1)) || m["B"] != float64(float32(0.2)) || len(m) != 2 {
		t.Fatalf("named = %v", m)
	}
	// 이름 부족 → class_{i}.
	m = buildScores([]string{"A"}, []float32{0.1, 0.2})
	if m["class_0"] != float64(float32(0.1)) || m["class_1"] != float64(float32(0.2)) {
		t.Fatalf("fallback = %v", m)
	}
}

func TestLoadClassMap(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "map.csv")
	content := "index,mid,display_name\n0,/m/a,Speech\n1,/m/b,\"Dog, bark\"\n2\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	names, err := LoadClassMap(path)
	if err != nil {
		t.Fatal(err)
	}
	// 헤더 skip, 3열이면 display_name, 1열이면 col0("2").
	want := []string{"Speech", "Dog, bark", "2"}
	if len(names) != 3 || names[0] != want[0] || names[1] != want[1] || names[2] != want[2] {
		t.Fatalf("names = %v, want %v", names, want)
	}

	// 빈 경로 / 없는 파일 → 관용적으로 nil.
	if n, err := LoadClassMap(""); err != nil || n != nil {
		t.Fatalf("empty path = %v err=%v", n, err)
	}
	if n, err := LoadClassMap(filepath.Join(dir, "nope.csv")); err != nil || n != nil {
		t.Fatalf("missing = %v err=%v", n, err)
	}
}
