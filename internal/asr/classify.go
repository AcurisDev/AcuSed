package asr

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// classify.go — ASR 분류 순수 로직(tag-free, CGO 없음). 대응: Python acu_sed/asr_model.py
// `_softmax` + `OnnxNemoAsrModel.transcribe`의 softmax→top-K→라벨 매핑→텍스트 포맷 부분(GD-061).
// ONNX 세션(nemo.go, //go:build onnx)이 logits[1,C]를 얻은 뒤 이 함수들만 호출한다. 세션과
// 분리해 -race 단위 테스트로 검증 가능(순수 계산·순서·라벨 매핑 동등성).

// softmaxF32는 logits(길이 C)에 softmax를 적용한다. 대응: Python `_softmax`(axis=1, 1행).
//
//	x = x - max(x); exp(x); x /= sum(x)  (float32 누산, numpy와 동일 순서)
//
// 반환은 새 슬라이스(입력 불변). C==0이면 빈 슬라이스.
func softmaxF32(logits []float32) []float32 {
	c := len(logits)
	out := make([]float32, c)
	if c == 0 {
		return out
	}
	mx := logits[0]
	for _, v := range logits[1:] {
		if v > mx {
			mx = v
		}
	}
	var sum float32
	for i, v := range logits {
		e := float32(math.Exp(float64(v - mx)))
		out[i] = e
		sum += e
	}
	// numpy는 sum==0 방지를 하지 않는다(max 빼기 후 최소 한 항이 exp(0)=1이라 sum>0). 동등 유지.
	for i := range out {
		out[i] /= sum
	}
	return out
}

// topK는 probs에서 상위 k개 인덱스를 확률 내림차순으로 반환한다. 대응: Python `np.argsort(-probs)[:k]`.
//
// k는 호출부에서 min(top_k, C)로 잘라 넘긴다(음수/과대는 [0,C]로 클램프). tie-break: numpy
// argsort(-probs)는 불안정(quicksort)이라 동점 확률의 순서가 미정이나, 실제 501-클래스 float
// 확률은 정확 동점이 사실상 없다. 재현성을 위해 **확률 desc, 동점 시 index asc**(안정 규칙)로
// 확정하고 골든의 top-K 인덱스와 정확일치로 검증한다(GD-061).
func topK(probs []float32, k int) []int {
	c := len(probs)
	if k < 0 {
		k = 0
	}
	if k > c {
		k = c
	}
	idx := make([]int, c)
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool {
		pa, pb := probs[idx[a]], probs[idx[b]]
		if pa != pb {
			return pa > pb // 확률 내림차순
		}
		return idx[a] < idx[b] // 동점 → 인덱스 오름차순(안정 tie-break)
	})
	return idx[:k]
}

// mapLabel은 top1 인덱스/확률을 라벨로 매핑한다. 대응: Python transcribe의 라벨 매핑.
//
//	top1_prob < confidence_threshold → "unknown"
//	top1_idx < len(labels)           → labels[top1_idx]
//	else                             → "class_{top1_idx}"
func mapLabel(top1Idx int, top1Prob float64, labels []string, confidenceThreshold float64) string {
	switch {
	case top1Prob < confidenceThreshold:
		return "unknown"
	case top1Idx < len(labels):
		return labels[top1Idx]
	default:
		return fmt.Sprintf("class_%d", top1Idx)
	}
}

// className은 인덱스의 표시 이름을 반환한다(라벨 범위 밖이면 class_{i}). transcribe의 top-K 항목용.
func className(i int, labels []string) string {
	if i < len(labels) {
		return labels[i]
	}
	return fmt.Sprintf("class_%d", i)
}

// formatTopText는 결과 텍스트를 만든다. 대응: Python `f"{label} | top{k}: {', '.join(top_items)}"`,
// 각 항목은 `name(prob:.3f)`. idxSorted는 topK가 반환한 상위 인덱스(확률 desc).
func formatTopText(label string, idxSorted []int, probs []float32, labels []string) string {
	items := make([]string, len(idxSorted))
	for n, i := range idxSorted {
		items[n] = fmt.Sprintf("%s(%.3f)", className(i, labels), probs[i])
	}
	return fmt.Sprintf("%s | top%d: %s", label, len(idxSorted), strings.Join(items, ", "))
}

// classify는 logits[C]로부터 (probs, idxSorted, top1Idx, top1Prob, label, text)를 계산한다.
// nemo.go(tag onnx)와 단위 테스트가 공유하는 순수 진입점(softmax→topK→mapLabel→formatTopText).
func classify(logits []float32, topKN int, labels []string, confidenceThreshold float64) (
	probs []float32, idxSorted []int, top1Idx int, top1Prob float64, label, text string,
) {
	probs = softmaxF32(logits)
	k := topKN
	if k > len(probs) {
		k = len(probs)
	}
	idxSorted = topK(probs, k)
	if len(idxSorted) == 0 {
		// 클래스 0개(빈 logits) 방어 — Python은 이 경로에서 IndexError지만 Go는 안전한 빈 결과.
		return probs, idxSorted, -1, 0, "unknown", "unknown | top0: "
	}
	top1Idx = idxSorted[0]
	top1Prob = float64(probs[top1Idx])
	label = mapLabel(top1Idx, top1Prob, labels, confidenceThreshold)
	text = formatTopText(label, idxSorted, probs, labels)
	return probs, idxSorted, top1Idx, top1Prob, label, text
}
