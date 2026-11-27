//go:build onnx

// 이 파일은 build tag `onnx`에서만 컴파일된다(CGO + onnxruntime_go).
// 빌드/실행: CGO_ENABLED=1 go build -tags onnx ./...
// ORT 공유 라이브러리 경로는 env ORT_DYLIB_PATH로 지정한다(GD-021).
package asr

import (
	"fmt"
	"os"
	"sync"

	ort "github.com/yalue/onnxruntime_go"

	"github.com/acurisdev/acused/internal/msg"
)

var (
	envOnce sync.Once
	envErr  error
)

// ensureEnv는 ORT 환경을 1회 초기화한다(ORT_DYLIB_PATH로 공유 라이브러리 지정).
// sed/onnx 패키지가 먼저 초기화했을 수 있으므로 IsInitialized로 협조적으로 가드한다
// (InitializeEnvironment는 재호출 시 에러 — 한 프로세스에서 SED onnx + ASR onnx 병용 대비).
func ensureEnv() error {
	envOnce.Do(func() {
		if p := os.Getenv("ORT_DYLIB_PATH"); p != "" {
			ort.SetSharedLibraryPath(p)
		}
		if ort.IsInitialized() {
			return
		}
		envErr = ort.InitializeEnvironment()
	})
	return envErr
}

// OnnxNemoAsrModel은 NeMo KWS ONNX 모델 래퍼다(AsrModel 구현). 대응: Python OnnxNemoAsrModel.
// 경로: mono float32 → ComputeMel([1,64,T]) → ONNX(processed_signal + processed_signal_length)
// → logits[1,C] → softmax → top-K → 라벨/텍스트(classify.go 순수 로직). 세션 부분만 tag onnx.
type OnnxNemoAsrModel struct {
	cfg     OnnxNemoConfig
	session *ort.DynamicAdvancedSession
	// 세션 생성 시 넘긴 입력 이름 순서. Run은 이 순서로 텐서를 받는다.
	inputNames []string
	// inputNames[i]가 processed_signal_length(int64) 입력이면 true, feats(float32)면 false.
	inputIsLen []int // 각 입력의 종류: 0=feats(float32), 1=length(int64)
	outputName string
	labels     []string
}

var _ AsrModel = (*OnnxNemoAsrModel)(nil)

const (
	inKindFeats = 0 // float32 [1,64,T]
	inKindLen   = 1 // int64  [1]
)

// NewOnnxNemoAsrModel은 config로 ONNX 세션을 열고 라벨을 로드한다(eager, sed/onnx New와 동형).
// ORT 라이브러리/모델/라벨이 없으면 에러. 입력/출력 이름은 GetInputOutputInfo로 발견(하드코딩 금지),
// int64/float32 DataType으로 length vs feats 입력을 판별한다(GD-062).
func NewOnnxNemoAsrModel(cfg OnnxNemoConfig) (*OnnxNemoAsrModel, error) {
	if err := ensureEnv(); err != nil {
		return nil, fmt.Errorf("asr onnx: init env: %w", err)
	}
	inputs, outputs, err := ort.GetInputOutputInfo(cfg.ModelPath)
	if err != nil {
		return nil, fmt.Errorf("asr onnx: read io info: %w", err)
	}
	if len(inputs) == 0 || len(outputs) == 0 {
		return nil, fmt.Errorf("asr onnx: model has no inputs/outputs")
	}

	inputNames := make([]string, len(inputs))
	inputIsLen := make([]int, len(inputs))
	var haveFeats, haveLen bool
	for i, in := range inputs {
		inputNames[i] = in.Name
		if in.DataType == ort.TensorElementDataTypeInt64 {
			inputIsLen[i] = inKindLen
			haveLen = true
		} else {
			inputIsLen[i] = inKindFeats
			haveFeats = true
		}
	}
	if !haveFeats {
		return nil, fmt.Errorf("asr onnx: no float32 feature input found (want processed_signal)")
	}
	if !haveLen {
		return nil, fmt.Errorf("asr onnx: no int64 length input found (want processed_signal_length)")
	}
	outputName := outputs[0].Name

	sess, err := ort.NewDynamicAdvancedSession(cfg.ModelPath, inputNames, []string{outputName}, nil)
	if err != nil {
		return nil, fmt.Errorf("asr onnx: create session: %w", err)
	}

	labels, err := loadLabels(cfg.ModelPath, cfg.LabelsPath)
	if err != nil {
		sess.Destroy()
		return nil, err
	}

	return &OnnxNemoAsrModel{
		cfg:        cfg,
		session:    sess,
		inputNames: inputNames,
		inputIsLen: inputIsLen,
		outputName: outputName,
		labels:     labels,
	}, nil
}

// Close는 세션을 해제한다.
func (m *OnnxNemoAsrModel) Close() error {
	if m.session != nil {
		return m.session.Destroy()
	}
	return nil
}

// Transcribe는 mono float32 pcm으로 키워드를 분류한다. 대응: OnnxNemoAsrModel.transcribe.
// pcm은 이미 16k mono(엔진 고정, GD-005). ComputeMel err(≤256 샘플 등)는 그대로 전파.
func (m *OnnxNemoAsrModel) Transcribe(pcm []float32, sampleRateHz int) (msg.AsrResult, error) {
	durSr := sampleRateHz
	if durSr < 1 {
		durSr = 1
	}
	durationS := float64(len(pcm)) / float64(durSr)

	logits, err := m.inferLogits(pcm, sampleRateHz)
	if err != nil {
		return msg.AsrResult{}, err
	}

	// softmax → top-K → 라벨/텍스트(순수 로직, classify.go).
	_, _, _, top1Prob, _, text := classify(logits, m.cfg.TopK, m.labels, m.cfg.ConfidenceThreshold)

	return msg.AsrResult{
		Text:       text,
		Language:   m.cfg.Language,
		Confidence: top1Prob,
		DurationS:  durationS,
	}, nil
}

// inferLogits는 mono pcm → ComputeMel → ONNX run → logits[C]를 반환한다(softmax 이전 raw).
// Transcribe와 골든 테스트가 공유(테스트는 logits/probs tolerance 대조).
func (m *OnnxNemoAsrModel) inferLogits(pcm []float32, sampleRateHz int) ([]float32, error) {
	// mel feature: feats=[1,64,T] row-major([mel*T+t]), T=1+n//160.
	feats, nMels, T, err := ComputeMel(pcm, sampleRateHz)
	if err != nil {
		return nil, fmt.Errorf("asr onnx: mel: %w", err)
	}

	// ONNX 입력 텐서: processed_signal[1,64,T] float32 + processed_signal_length[1] int64.
	// 세션 생성 시 넘긴 inputNames 순서대로 텐서를 구성한다(feats/length는 DataType로 판별).
	featShape := ort.NewShape(1, int64(nMels), int64(T))
	lenShape := ort.NewShape(1)

	inTensors := make([]ort.Value, len(m.inputNames))
	// 텐서 정리(성공/실패 무관 해제).
	defer func() {
		for _, v := range inTensors {
			if v != nil {
				v.Destroy()
			}
		}
	}()
	for i, kind := range m.inputIsLen {
		switch kind {
		case inKindFeats:
			ft, e := ort.NewTensor(featShape, feats)
			if e != nil {
				return nil, fmt.Errorf("asr onnx: feats tensor: %w", e)
			}
			inTensors[i] = ft
		case inKindLen:
			lt, e := ort.NewTensor(lenShape, []int64{int64(T)})
			if e != nil {
				return nil, fmt.Errorf("asr onnx: length tensor: %w", e)
			}
			inTensors[i] = lt
		}
	}

	outs := make([]ort.Value, 1)
	if err := m.session.Run(inTensors, outs); err != nil {
		return nil, fmt.Errorf("asr onnx: inference: %w", err)
	}
	ot, ok := outs[0].(*ort.Tensor[float32])
	if !ok {
		if outs[0] != nil {
			outs[0].Destroy()
		}
		return nil, fmt.Errorf("asr onnx: unexpected output tensor type")
	}
	src := ot.GetData() // [1, C] row-major → C values
	logits := make([]float32, len(src))
	copy(logits, src)
	ot.Destroy()
	return logits, nil
}
