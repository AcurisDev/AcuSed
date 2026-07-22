//go:build onnx

// 이 파일은 build tag `onnx`에서만 컴파일된다(CGO + onnxruntime_go).
// 빌드/실행: CGO_ENABLED=1 go build -tags onnx ./...
// ORT 공유 라이브러리 경로는 env ORT_DYLIB_PATH로 지정한다.
package onnx

import (
	"fmt"
	"os"
	"sync"

	ort "github.com/yalue/onnxruntime_go"

	"github.com/acuris/pytogo/internal/sed"
)

var (
	envOnce sync.Once
	envErr  error
)

// ensureEnv는 ORT 환경을 1회 초기화한다(ORT_DYLIB_PATH로 공유 라이브러리 지정).
func ensureEnv() error {
	envOnce.Do(func() {
		if p := os.Getenv("ORT_DYLIB_PATH"); p != "" {
			ort.SetSharedLibraryPath(p)
		}
		envErr = ort.InitializeEnvironment()
	})
	return envErr
}

// Model은 waveform-input YAMNet ONNX 백엔드다(sed.Model 구현).
type Model struct {
	cfg         OnnxYamnetConfig
	session     *ort.DynamicAdvancedSession
	inputName   string
	outputNames []string
	classNames  []string
}

var _ sed.Model = (*Model)(nil)

// New는 config로 ONNX 세션을 연다. ORT 라이브러리/모델이 없으면 에러.
func New(cfg OnnxYamnetConfig) (*Model, error) {
	if err := ensureEnv(); err != nil {
		return nil, fmt.Errorf("onnx: init env: %w", err)
	}
	inputs, outputs, err := ort.GetInputOutputInfo(cfg.ModelPath)
	if err != nil {
		return nil, fmt.Errorf("onnx: read io info: %w", err)
	}
	if len(inputs) == 0 || len(outputs) == 0 {
		return nil, fmt.Errorf("onnx: model has no inputs/outputs")
	}
	inputName := inputs[0].Name
	outputNames := make([]string, len(outputs))
	for i, o := range outputs {
		outputNames[i] = o.Name
	}

	sess, err := ort.NewDynamicAdvancedSession(cfg.ModelPath, []string{inputName}, outputNames, nil)
	if err != nil {
		return nil, fmt.Errorf("onnx: create session: %w", err)
	}

	names, err := LoadClassMap(cfg.ClassMapPath)
	if err != nil {
		sess.Destroy()
		return nil, fmt.Errorf("onnx: load class map: %w", err)
	}

	return &Model{cfg: cfg, session: sess, inputName: inputName, outputNames: outputNames, classNames: names}, nil
}

// Close는 세션을 해제한다.
func (m *Model) Close() error {
	if m.session != nil {
		return m.session.Destroy()
	}
	return nil
}

// Predict는 mono float32 pcm으로 추론한다(sed.Model). 대응: OnnxYamnetSedModel.predict.
func (m *Model) Predict(pcm []float32, sampleRate int) (map[string]float64, error) {
	if sampleRate != m.cfg.ExpectedSampleRateHz {
		return nil, fmt.Errorf("onnx: sample_rate_hz=%d not supported; expected %d", sampleRate, m.cfg.ExpectedSampleRateHz)
	}
	wave := prepareWaveform(pcm, m.cfg.ExpectedNumSamples)

	var tensors []outTensor
	var err error
	if m.cfg.ForceBatchDim {
		tensors, err = m.run(wave, true)
	} else {
		// (N,) 먼저, 실패 시 (1,N) 재시도(Python 동작).
		tensors, err = m.run(wave, false)
		if err != nil {
			tensors, err = m.run(wave, true)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("onnx inference failed: %w", err)
	}

	sel, err := selectScores(tensors)
	if err != nil {
		return nil, err
	}
	agg, err := aggregate(sel, m.cfg.Aggregation)
	if err != nil {
		return nil, err
	}
	return buildScores(m.classNames, agg), nil
}

// run은 1회 추론이다. batch=true면 (1,N), false면 (N,)로 feed한다.
// 반환 텐서 data는 Go 소유 복사본(내부 C 버퍼 해제 전에 복사).
func (m *Model) run(wave []float32, batch bool) ([]outTensor, error) {
	var shape ort.Shape
	if batch {
		shape = ort.NewShape(1, int64(len(wave)))
	} else {
		shape = ort.NewShape(int64(len(wave)))
	}
	inT, err := ort.NewTensor(shape, wave)
	if err != nil {
		return nil, err
	}
	defer inT.Destroy()

	outs := make([]ort.Value, len(m.outputNames))
	if err := m.session.Run([]ort.Value{inT}, outs); err != nil {
		for _, v := range outs {
			if v != nil {
				v.Destroy()
			}
		}
		return nil, err
	}

	var tensors []outTensor
	for _, v := range outs {
		if v == nil {
			continue
		}
		if ft, ok := v.(*ort.Tensor[float32]); ok {
			src := ft.GetData()
			data := make([]float32, len(src))
			copy(data, src)
			tensors = append(tensors, outTensor{data: data, shape: shapeToInts(v.GetShape())})
		}
		v.Destroy()
	}
	return tensors, nil
}

func shapeToInts(s ort.Shape) []int {
	out := make([]int, len(s))
	for i, d := range s {
		out[i] = int(d)
	}
	return out
}

// DestroyEnv는 ORT 환경을 파괴한다(프로세스 종료 직전 1회).
//
// **왜 필요한가**: 환경을 살려둔 채 os.Exit하면 ORT의 C++ **정적 소멸자**가 이미 정리된
// 런타임 위에서 돌아 `mutex lock failed: Invalid argument`로 abort한다 — 파이프라인이
// 정상 완료했는데도 exit code가 0이 아니라 SIGABRT가 되어 GD-044 계약이 깨진다(GD-074).
// 모든 세션을 닫은 **뒤에** 호출해야 한다. 초기화된 적이 없으면 no-op.
func DestroyEnv() error {
	if !ort.IsInitialized() {
		return nil
	}
	return ort.DestroyEnvironment()
}
