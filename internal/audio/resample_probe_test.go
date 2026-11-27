package audio

// 진단 프로브(env 없으면 skip): 48k int16 raw → captureCore 적응 → 16k mono float32 raw 덤프.
// 라이브 캡처 경로(리샘플러)를 오프라인으로 재현해 Python 기준 리샘플과 대조하기 위함.

import (
	"encoding/binary"
	"math"
	"os"
	"testing"
)

func TestResampleProbe(t *testing.T) {
	inPath := os.Getenv("PROBE_IN")   // int16 LE, 48k mono
	outPath := os.Getenv("PROBE_OUT") // float32 LE, 16k mono
	if inPath == "" || outPath == "" {
		t.Skip("PROBE_IN/PROBE_OUT unset")
	}
	raw, err := os.ReadFile(inPath)
	if err != nil {
		t.Fatal(err)
	}
	n := len(raw) / 2
	in := make([]int16, n)
	for i := 0; i < n; i++ {
		in[i] = int16(binary.LittleEndian.Uint16(raw[i*2:]))
	}

	core := newCaptureCore(CaptureConfig{
		CaptureRateHz: 48000, Channels: 1, Dtype: "int16", BlockSize: 1024,
	})

	var out []float32
	// 실제 캡처처럼 블록 단위로 밀어넣는다(블록 경계 상태 유지 검증 포함).
	const block = 1024
	for i := 0; i < len(in); i += block {
		j := i + block
		if j > len(in) {
			j = len(in)
		}
		core.feedInt16(in[i:j], func(pcm []float32, ts float64) {
			out = append(out, pcm...)
		})
	}

	buf := make([]byte, len(out)*4)
	for i, v := range out {
		binary.LittleEndian.PutUint32(buf[i*4:], math.Float32bits(v))
	}
	if err := os.WriteFile(outPath, buf, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("in=%d samples @48k → out=%d samples @16k", len(in), len(out))
}
