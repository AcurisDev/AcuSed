//go:build onnx

// Scream 헤드 ORT 세션(build tag onnx). GD-076.
// YAMNet 임베딩 [1,1024] → logit [1,1]. YAMNet과 별개의 작은 MLP(Gemm/BatchNorm/Relu, opset17).
package onnx

import (
	"fmt"

	ort "github.com/yalue/onnxruntime_go"
)

// ScreamHead는 임베딩 → logit 헤드 세션이다.
type ScreamHead struct {
	session    *ort.DynamicAdvancedSession
	inputName  string
	outputName string
	inputDim   int
}

// NewScreamHead는 헤드 ONNX 세션을 연다(ORT 환경은 호출 전 ensureEnv로 초기화돼 있어야 한다).
func NewScreamHead(path string, inputDim int) (*ScreamHead, error) {
	if inputDim <= 0 {
		inputDim = 1024
	}
	inputs, outputs, err := ort.GetInputOutputInfo(path)
	if err != nil {
		return nil, fmt.Errorf("onnx: scream head read io: %w", err)
	}
	if len(inputs) != 1 || len(outputs) != 1 {
		return nil, fmt.Errorf("onnx: scream head expects 1 input/1 output, got %d/%d", len(inputs), len(outputs))
	}
	sess, err := ort.NewDynamicAdvancedSession(path, []string{inputs[0].Name}, []string{outputs[0].Name}, nil)
	if err != nil {
		return nil, fmt.Errorf("onnx: scream head session: %w", err)
	}
	return &ScreamHead{session: sess, inputName: inputs[0].Name, outputName: outputs[0].Name, inputDim: inputDim}, nil
}

// Logit은 임베딩(len=inputDim)으로 헤드를 추론해 raw logit(sigmoid 전)을 반환한다.
// 정규화는 헤드 첫 Linear에 folding 돼 있어 **런타임 전처리 금지**(raw 임베딩 그대로 투입).
func (h *ScreamHead) Logit(emb []float32) (float64, error) {
	if len(emb) != h.inputDim {
		return 0, fmt.Errorf("onnx: scream head input dim %d != expected %d", len(emb), h.inputDim)
	}
	inT, err := ort.NewTensor(ort.NewShape(1, int64(h.inputDim)), emb)
	if err != nil {
		return 0, err
	}
	defer inT.Destroy()

	outs := make([]ort.Value, 1)
	if err := h.session.Run([]ort.Value{inT}, outs); err != nil {
		if outs[0] != nil {
			outs[0].Destroy()
		}
		return 0, err
	}
	defer outs[0].Destroy()

	ft, ok := outs[0].(*ort.Tensor[float32])
	if !ok {
		return 0, fmt.Errorf("onnx: scream head output not float32")
	}
	data := ft.GetData()
	if len(data) < 1 {
		return 0, fmt.Errorf("onnx: scream head output empty")
	}
	return float64(data[0]), nil
}

// Logits는 임베딩으로 헤드를 추론해 **모든 출력 logit**을 반환한다(멀티라벨용).
// binary 헤드면 길이 1, 멀티라벨이면 클래스 수(예: 6). sigmoid는 호출측에서.
func (h *ScreamHead) Logits(emb []float32) ([]float32, error) {
	if len(emb) != h.inputDim {
		return nil, fmt.Errorf("onnx: scream head input dim %d != expected %d", len(emb), h.inputDim)
	}
	inT, err := ort.NewTensor(ort.NewShape(1, int64(h.inputDim)), emb)
	if err != nil {
		return nil, err
	}
	defer inT.Destroy()

	outs := make([]ort.Value, 1)
	if err := h.session.Run([]ort.Value{inT}, outs); err != nil {
		if outs[0] != nil {
			outs[0].Destroy()
		}
		return nil, err
	}
	defer outs[0].Destroy()

	ft, ok := outs[0].(*ort.Tensor[float32])
	if !ok {
		return nil, fmt.Errorf("onnx: scream head output not float32")
	}
	src := ft.GetData()
	out := make([]float32, len(src))
	copy(out, src)
	return out, nil
}

// Close는 헤드 세션을 해제한다.
func (h *ScreamHead) Close() error {
	if h.session != nil {
		return h.session.Destroy()
	}
	return nil
}
