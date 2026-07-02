package onnx

import "strconv"

// buildScores는 집계 벡터를 {label: score} map으로 만든다.
// 대응: OnnxYamnetSedModel.predict 후반부.
//   - class_names가 있고 개수가 충분하면 names[:num], 아니면 "class_{i}".
func buildScores(names []string, agg []float32) map[string]float64 {
	n := len(agg)
	out := make(map[string]float64, n)
	if len(names) >= n {
		for i := 0; i < n; i++ {
			out[names[i]] = float64(agg[i])
		}
	} else {
		for i := 0; i < n; i++ {
			out["class_"+strconv.Itoa(i)] = float64(agg[i])
		}
	}
	return out
}
