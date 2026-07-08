package asr

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
)

// 골든 대조(GD-009): 전처리는 FFT 없이 RMS·dBFS·슬라이싱 → 출력 샘플 ±1e-6, 길이/인덱스 정확일치.
// 골든은 Python preprocess_for_asr를 import만 해 생성(tools/golden/gen_asr_preprocess_golden.py).
const preprocessEps = 1e-6

const preprocessGoldenDir = "../../testdata/asr_preprocess"

type preprocessManifestEntry struct {
	Scenario   string `json:"scenario"`
	InSamples  int    `json:"in_samples"`
	OutSamples int    `json:"out_samples"`
}

type preprocessGoldenConfig struct {
	SampleRateHz         int     `json:"sample_rate_hz"`
	NormalizePeak        bool    `json:"normalize_peak"`
	NoiseGateEnabled     bool    `json:"noise_gate_enabled"`
	NoiseGateThresholdDb float64 `json:"noise_gate_threshold_db"`
	TrimSilence          bool    `json:"trim_silence"`
	TrimThresholdDb      float64 `json:"trim_threshold_db"`
	TrimMarginS          float64 `json:"trim_margin_s"`
	TrimFrameLength      int     `json:"trim_frame_length"`
}

type preprocessGoldenPCM struct {
	NumSamples int    `json:"num_samples"`
	PcmB64     string `json:"pcm_b64"`
}

// decodePCM은 base64(float32 LE)를 []float32로 푼다.
func decodePCM(t *testing.T, b64 string, wantN int) []float32 {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		t.Fatalf("base64 decode: %v", err)
	}
	if len(raw) != wantN*4 {
		t.Fatalf("pcm byte len = %d, want %d (num_samples=%d)", len(raw), wantN*4, wantN)
	}
	out := make([]float32, wantN)
	for i := 0; i < wantN; i++ {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(raw[i*4 : i*4+4]))
	}
	return out
}

func readJSONFile[T any](t *testing.T, path string) T {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("unmarshal %s: %v", path, err)
	}
	return v
}

func TestStandardPreprocessorGolden(t *testing.T) {
	manifest := readJSONFile[[]preprocessManifestEntry](t, filepath.Join(preprocessGoldenDir, "manifest.json"))
	if len(manifest) == 0 {
		t.Fatal("manifest empty")
	}

	for _, entry := range manifest {
		entry := entry
		t.Run(entry.Scenario, func(t *testing.T) {
			dir := filepath.Join(preprocessGoldenDir, entry.Scenario)

			gc := readJSONFile[preprocessGoldenConfig](t, filepath.Join(dir, "config.json"))
			inWrap := readJSONFile[preprocessGoldenPCM](t, filepath.Join(dir, "input.json"))
			expWrap := readJSONFile[preprocessGoldenPCM](t, filepath.Join(dir, "expected.json"))

			in := decodePCM(t, inWrap.PcmB64, inWrap.NumSamples)
			exp := decodePCM(t, expWrap.PcmB64, expWrap.NumSamples)

			cfg := PreprocessConfig{
				NormalizePeak:        gc.NormalizePeak,
				NoiseGateEnabled:     gc.NoiseGateEnabled,
				NoiseGateThresholdDb: gc.NoiseGateThresholdDb,
				TrimSilence:          gc.TrimSilence,
				TrimThresholdDb:      gc.TrimThresholdDb,
				TrimMarginS:          gc.TrimMarginS,
				TrimFrameLength:      gc.TrimFrameLength,
			}

			// 입력 슬라이스는 변형되면 안 된다(Python은 시작에서 copy). 사본으로 검증.
			inCopy := make([]float32, len(in))
			copy(inCopy, in)

			got, err := StandardPreprocessor{}.Process(in, gc.SampleRateHz, cfg)
			if err != nil {
				t.Fatalf("Process err = %v", err)
			}

			// 길이 정확일치.
			if len(got) != len(exp) {
				t.Fatalf("%s: out len got=%d want=%d", entry.Scenario, len(got), len(exp))
			}
			if len(got) != entry.OutSamples {
				t.Fatalf("%s: out len got=%d but manifest out_samples=%d", entry.Scenario, len(got), entry.OutSamples)
			}
			// 샘플 ±1e-6.
			for i := range got {
				if d := math.Abs(float64(got[i]) - float64(exp[i])); d > preprocessEps {
					t.Fatalf("%s: sample[%d] got=%.9g want=%.9g diff=%.3g (>%.0e)",
						entry.Scenario, i, got[i], exp[i], d, preprocessEps)
				}
			}
			// 입력 불변 확인.
			for i := range in {
				if in[i] != inCopy[i] {
					t.Fatalf("%s: input mutated at [%d]: %g != %g", entry.Scenario, i, in[i], inCopy[i])
				}
			}
		})
	}
}
