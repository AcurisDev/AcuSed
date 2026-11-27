package onnx

import (
	"errors"
	"fmt"
)

// outTensor는 ONNX 출력 하나(row-major flat data + shape)다.
type outTensor struct {
	data  []float32
	shape []int
}

func shapeSize(shape []int) int {
	n := 1
	for _, d := range shape {
		n *= d
	}
	return n
}

// selectScores는 class score로 보이는 첫 출력을 고른다(ndim 1/2/3, size>0).
// 대응: OnnxYamnetSedModel._select_scores (출력 순서 유지 → 첫 usable).
func selectScores(outs []outTensor) (outTensor, error) {
	for _, t := range outs {
		nd := len(t.shape)
		if nd >= 1 && nd <= 3 && shapeSize(t.shape) > 0 {
			return t, nil
		}
	}
	return outTensor{}, errors.New("onnx: could not find a usable output tensor")
}

// aggregate는 텐서를 (T,C)로 정규화한 뒤 axis=0으로 집계한다("max" 기본 | "mean").
// 대응: OnnxYamnetSedModel._aggregate_scores.
//   - 1D (C,)            → (1,C)
//   - 2D (T,C)           → 그대로
//   - 3D (1,T,C)         → (T,C);  (B,T,C) B!=1 → reshape(-1, C)
//
// data는 row-major라 원소 (r,c) = data[r*cols+c].
func aggregate(t outTensor, mode string) ([]float32, error) {
	var rows, cols int
	switch len(t.shape) {
	case 1:
		rows, cols = 1, t.shape[0]
	case 2:
		rows, cols = t.shape[0], t.shape[1]
	case 3:
		cols = t.shape[2]
		if t.shape[0] == 1 {
			rows = t.shape[1]
		} else {
			if cols == 0 {
				return nil, errors.New("onnx: zero class dimension")
			}
			rows = shapeSize(t.shape) / cols
		}
	default:
		return nil, fmt.Errorf("onnx: unexpected scores ndim=%d", len(t.shape))
	}
	if cols <= 0 || rows <= 0 {
		return nil, fmt.Errorf("onnx: invalid aggregate dims rows=%d cols=%d", rows, cols)
	}
	if len(t.data) < rows*cols {
		return nil, fmt.Errorf("onnx: data len %d < rows*cols %d", len(t.data), rows*cols)
	}

	agg := make([]float32, cols)
	if mode == "mean" {
		for c := 0; c < cols; c++ {
			var sum float32
			for r := 0; r < rows; r++ {
				sum += t.data[r*cols+c]
			}
			agg[c] = sum / float32(rows)
		}
	} else { // max(기본)
		for c := 0; c < cols; c++ {
			m := t.data[c] // r=0
			for r := 1; r < rows; r++ {
				v := t.data[r*cols+c]
				if v > m {
					m = v
				}
			}
			agg[c] = m
		}
	}
	return agg, nil
}
