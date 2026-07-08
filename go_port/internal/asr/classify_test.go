package asr

import (
	"math"
	"testing"
)

// classify_test.go — 순수 분류 로직(softmax/topK/mapLabel/formatTopText) 단위 테스트(tag-free, -race).
// Python `_softmax` + transcribe 라벨/텍스트 로직과의 계산·순서·경계 동등성 검증(GD-061·GD-065).

func TestSoftmaxSumsToOne(t *testing.T) {
	cases := [][]float32{
		{0, 0, 0, 0},
		{1, 2, 3},
		{-5, -1, -100, 3.5},
		{1000, 1001, 999}, // 큰 값: max 빼기로 오버플로 방지(수치 안정성)
		{-1e9, -1e9 + 1},
	}
	for _, logits := range cases {
		p := softmaxF32(logits)
		if len(p) != len(logits) {
			t.Fatalf("len=%d want %d", len(p), len(logits))
		}
		var sum float64
		for _, v := range p {
			if v < 0 || v > 1 || math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
				t.Fatalf("prob out of range/NaN: %v in %v", v, p)
			}
			sum += float64(v)
		}
		if math.Abs(sum-1.0) > 1e-5 {
			t.Fatalf("softmax sum=%.8f, want 1.0 (logits=%v)", sum, logits)
		}
	}
}

func TestSoftmaxMonotonic(t *testing.T) {
	// 큰 logit → 큰 확률. argmax 보존.
	logits := []float32{0.1, 5.0, 0.2, -3.0}
	p := softmaxF32(logits)
	if p[1] <= p[0] || p[1] <= p[2] || p[1] <= p[3] {
		t.Fatalf("argmax not preserved: %v", p)
	}
}

func TestSoftmaxEmpty(t *testing.T) {
	if got := softmaxF32(nil); len(got) != 0 {
		t.Fatalf("empty softmax len=%d", len(got))
	}
}

func TestTopKOrderAndClamp(t *testing.T) {
	probs := []float32{0.1, 0.5, 0.2, 0.15, 0.05}
	// 내림차순 상위 3: idx 1(0.5), 2(0.2), 3(0.15)
	got := topK(probs, 3)
	want := []int{1, 2, 3}
	if len(got) != len(want) {
		t.Fatalf("len=%d want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("topK=%v want %v", got, want)
		}
	}
	// k > C 클램프
	if got := topK(probs, 100); len(got) != len(probs) {
		t.Fatalf("k>C: len=%d want %d", len(got), len(probs))
	}
	// k <= 0
	if got := topK(probs, 0); len(got) != 0 {
		t.Fatalf("k=0: len=%d want 0", len(got))
	}
	if got := topK(probs, -1); len(got) != 0 {
		t.Fatalf("k<0: len=%d want 0", len(got))
	}
}

func TestTopKTieBreakIndexAsc(t *testing.T) {
	// 동점 확률 → 인덱스 오름차순(안정 tie-break, GD-061). numpy argsort는 미정이나
	// 재현성을 위해 이 규칙으로 확정하고 골든과 대조한다.
	probs := []float32{0.25, 0.25, 0.25, 0.25}
	got := topK(probs, 4)
	for i := range got {
		if got[i] != i {
			t.Fatalf("tie-break not index-asc: %v", got)
		}
	}
	// 부분 동점: 0.5, 0.5, 0.3 → idx 0,1,2
	probs2 := []float32{0.5, 0.5, 0.3}
	got2 := topK(probs2, 2)
	if got2[0] != 0 || got2[1] != 1 {
		t.Fatalf("partial tie: %v want [0 1]", got2)
	}
}

func TestMapLabelBoundaries(t *testing.T) {
	labels := []string{"a", "b", "c"}
	// threshold 미만 → unknown
	if got := mapLabel(1, 0.4, labels, 0.5); got != "unknown" {
		t.Fatalf("below-thr got %q want unknown", got)
	}
	// 정상 라벨
	if got := mapLabel(2, 0.9, labels, 0.5); got != "c" {
		t.Fatalf("in-range got %q want c", got)
	}
	// 라벨 범위 밖 → class_N
	if got := mapLabel(5, 0.9, labels, 0.0); got != "class_5" {
		t.Fatalf("out-of-range got %q want class_5", got)
	}
	// threshold=0.0(기본): prob==0.0은 0.0<0.0 거짓 → unknown 아님
	if got := mapLabel(0, 0.0, labels, 0.0); got != "a" {
		t.Fatalf("prob==thr got %q want a", got)
	}
}

func TestFormatTopText(t *testing.T) {
	labels := []string{"siren", "gunshot"}
	probs := []float32{0.7, 0.25, 0.05}
	idx := []int{0, 1, 2} // 2는 라벨 밖 → class_2
	got := formatTopText("siren", idx, probs, labels)
	want := "siren | top3: siren(0.700), gunshot(0.250), class_2(0.050)"
	if got != want {
		t.Fatalf("text mismatch:\n got=%q\nwant=%q", got, want)
	}
}

func TestClassifyEndToEndPure(t *testing.T) {
	labels := []string{"c0", "c1", "c2"}
	logits := []float32{0.0, 3.0, 1.0} // argmax=1
	probs, idxSorted, top1Idx, top1Prob, label, text := classify(logits, 3, labels, 0.0)
	if top1Idx != 1 || label != "c1" {
		t.Fatalf("top1 idx=%d label=%q want 1/c1", top1Idx, label)
	}
	if idxSorted[0] != 1 {
		t.Fatalf("idxSorted[0]=%d want 1", idxSorted[0])
	}
	if math.Abs(top1Prob-float64(probs[1])) > 1e-9 {
		t.Fatalf("top1Prob=%v != probs[1]=%v", top1Prob, probs[1])
	}
	if text == "" {
		t.Fatalf("empty text")
	}
	// k=min(top_k, C): top_k=5, C=3 → 3 항목
	_, idx5, _, _, _, _ := classify(logits, 5, labels, 0.0)
	if len(idx5) != 3 {
		t.Fatalf("k clamp: len=%d want 3", len(idx5))
	}
}

func TestClassifySingleClass(t *testing.T) {
	labels := []string{"only"}
	probs, idxSorted, top1Idx, top1Prob, label, _ := classify([]float32{2.5}, 3, labels, 0.0)
	if len(probs) != 1 || len(idxSorted) != 1 || top1Idx != 0 || label != "only" {
		t.Fatalf("single class: probs=%v idx=%v top1=%d label=%q", probs, idxSorted, top1Idx, label)
	}
	if math.Abs(top1Prob-1.0) > 1e-6 {
		t.Fatalf("single class prob=%v want 1.0", top1Prob)
	}
}

func TestClassifyConfidenceThresholdUnknown(t *testing.T) {
	labels := []string{"a", "b", "c"}
	// 균등 → top1 prob ≈ 0.333 < 0.5 → unknown, 텍스트는 실제 라벨 이름 포함
	_, _, _, _, label, text := classify([]float32{0, 0, 0}, 3, labels, 0.5)
	if label != "unknown" {
		t.Fatalf("label=%q want unknown", label)
	}
	if text[:7] != "unknown" {
		t.Fatalf("text prefix=%q", text[:7])
	}
}
