//go:build onnx

package onnx

import (
	"fmt"

	ort "github.com/yalue/onnxruntime_go"

	"github.com/acurisdev/acused/internal/logmel"
	"github.com/acurisdev/acused/internal/sed"
)

// LogMelOnnxModel은 CNN-only(log-mel 입력) ONNX 백엔드다(sed.Model 구현).
// 경로: pcm → logmel.Streamer(CPU, 순수 Go) → (96,64) → CNN ONNX → class_scores.
// 대응: sed_model_onnx.py OnnxYamnetLogMelSedModel.
type LogMelOnnxModel struct {
	cfg        LogMelOnnxConfig
	session    *ort.DynamicAdvancedSession
	inputName  string
	outputName string
	wantBatch  bool // 입력 (1,96,64) 여부
	classNames []string
	streamer   *logmel.Streamer
}

var _ sed.Model = (*LogMelOnnxModel)(nil)

// NewLogMel은 config로 CNN-only 세션 + log-mel 스트리머를 연다.
func NewLogMel(cfg LogMelOnnxConfig) (*LogMelOnnxModel, error) {
	if err := ensureEnv(); err != nil {
		return nil, fmt.Errorf("logmel-onnx: init env: %w", err)
	}
	inputs, outputs, err := ort.GetInputOutputInfo(cfg.CnnModelPath)
	if err != nil {
		return nil, fmt.Errorf("logmel-onnx: read io info: %w", err)
	}
	if len(inputs) == 0 || len(outputs) == 0 {
		return nil, fmt.Errorf("logmel-onnx: model has no inputs/outputs")
	}
	inputName := inputs[0].Name
	inputRank := len(inputs[0].Dimensions)
	// output_0(클래스 스코어)만 요청 — CNN은 aggregation 없이 클래스 벡터를 직접 낸다.
	outputName := outputs[0].Name

	sess, err := ort.NewDynamicAdvancedSession(cfg.CnnModelPath, []string{inputName}, []string{outputName}, nil)
	if err != nil {
		return nil, fmt.Errorf("logmel-onnx: create session: %w", err)
	}

	names, err := LoadClassMap(cfg.ClassMapPath)
	if err != nil {
		sess.Destroy()
		return nil, fmt.Errorf("logmel-onnx: load class map: %w", err)
	}

	fe, err := logmel.New(logmel.BackendFFT)
	if err != nil {
		sess.Destroy()
		return nil, fmt.Errorf("logmel-onnx: frontend: %w", err)
	}
	hop := cfg.HopSeconds
	if hop <= 0 {
		hop = 0.48
	}

	return &LogMelOnnxModel{
		cfg:        cfg,
		session:    sess,
		inputName:  inputName,
		outputName: outputName,
		wantBatch:  cfg.ForceBatchDim || inputRank == 3,
		classNames: names,
		streamer:   fe.NewStreamer(hop),
	}, nil
}

// Close는 세션을 해제한다.
func (m *LogMelOnnxModel) Close() error {
	if m.session != nil {
		return m.session.Destroy()
	}
	return nil
}

// StreamerStats는 프론트엔드 재사용 통계다(fast_rate 등, 성능 로그용).
func (m *LogMelOnnxModel) StreamerStats() logmel.StreamerStats { return m.streamer.Stats() }

// Predict는 pcm → log-mel → CNN → class_scores. 대응: OnnxYamnetLogMelSedModel.predict.
func (m *LogMelOnnxModel) Predict(pcm []float32, sampleRate int) (map[string]float64, error) {
	if sampleRate != m.cfg.ExpectedSampleRateHz {
		return nil, fmt.Errorf("logmel-onnx: sample_rate_hz=%d not supported; expected %d", sampleRate, m.cfg.ExpectedSampleRateHz)
	}

	// log-mel (96*64 flat). 스트리머 버퍼는 이 Predict 동안만 사용(Run 후 텐서 해제).
	lm := m.streamer.Compute(pcm, 1)

	var shape ort.Shape
	if m.wantBatch {
		shape = ort.NewShape(1, logmel.NumFrames, logmel.MelBins)
	} else {
		shape = ort.NewShape(logmel.NumFrames, logmel.MelBins)
	}
	inT, err := ort.NewTensor(shape, lm)
	if err != nil {
		return nil, fmt.Errorf("logmel-onnx: input tensor: %w", err)
	}
	defer inT.Destroy()

	outs := make([]ort.Value, 1)
	if err := m.session.Run([]ort.Value{inT}, outs); err != nil {
		return nil, fmt.Errorf("logmel-onnx inference failed: %w", err)
	}
	ot, ok := outs[0].(*ort.Tensor[float32])
	if !ok {
		outs[0].Destroy()
		return nil, fmt.Errorf("logmel-onnx: unexpected output tensor type")
	}
	src := ot.GetData()
	data := make([]float32, len(src))
	copy(data, src)
	shapeInts := shapeToInts(ot.GetShape())
	ot.Destroy()

	vec := vectorizeScores(data, shapeInts)
	return buildScores(m.classNames, vec), nil
}
