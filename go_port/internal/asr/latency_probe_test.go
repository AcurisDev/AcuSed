//go:build onnx

package asr

// 진단 프로브(env 없으면 skip): ASR 파이프라인 각 단계 실측 지연(ComputeMel / ONNX / 전체 Transcribe).
// "ASR로 넘어간 뒤 잠시 멈춘 느낌"이 추론 비용인지 설계상 대기인지 가르기 위함.
//   ASR_LATENCY=1 ORT_DYLIB_PATH=<lib> go test -tags onnx -run TestAsrLatencyProbe -v ./internal/asr/

import (
	"math"
	"os"
	"testing"
	"time"
)

func TestAsrLatencyProbe(t *testing.T) {
	if os.Getenv("ASR_LATENCY") == "" {
		t.Skip("ASR_LATENCY unset")
	}
	modelPath := asrModelPath()
	if _, err := os.Stat(modelPath); err != nil {
		t.Skipf("model not found: %v", err)
	}
	cfg := DefaultOnnxNemoConfig()
	cfg.ModelPath = modelPath
	model, err := NewOnnxNemoAsrModel(cfg)
	if err != nil {
		t.Skipf("session: %v", err)
	}
	defer model.Close()

	// 실사용 최대 구간: max_audio_seconds=2.5s @16k.
	n := 40000
	pcm := make([]float32, n)
	for i := range pcm {
		pcm[i] = float32(0.3 * math.Sin(2*math.Pi*440*float64(i)/16000))
	}

	// warmup(첫 호출은 ORT 할당 포함).
	if _, err := model.Transcribe(pcm, 16000); err != nil {
		t.Fatal(err)
	}

	const iters = 10
	var melTotal, fullTotal time.Duration
	for i := 0; i < iters; i++ {
		t0 := time.Now()
		if _, _, _, err := ComputeMel(pcm, 16000); err != nil {
			t.Fatal(err)
		}
		melTotal += time.Since(t0)

		t1 := time.Now()
		if _, err := model.Transcribe(pcm, 16000); err != nil {
			t.Fatal(err)
		}
		fullTotal += time.Since(t1)
	}
	mel := melTotal / iters
	full := fullTotal / iters
	t.Logf("2.5s 오디오 기준 (평균 %d회):", iters)
	t.Logf("  ComputeMel      = %v", mel)
	t.Logf("  Transcribe 전체 = %v  (그 중 ONNX ≈ %v)", full, full-mel)
	t.Logf("  → 실시간 대비 %.4fx (2.5s 오디오 처리에 %v)", full.Seconds()/2.5, full)
}
