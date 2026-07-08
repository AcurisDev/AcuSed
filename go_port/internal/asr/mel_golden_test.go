package asr

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// mel 골든 대조(GD-009·GD-057): 기준 구현=torchaudio. FFT parity 고위험이라 log-mel(1e-6)보다 느슨한
// tolerance. torch.stft vs 순수 Go rfft 차(power ~1.8e-5)가 log·z-score로 증폭 → 목표 ±1e-3(실측 확정).
const melGoldenEps = 1e-3

const melGoldenDir = "../../testdata/asr_mel"

type melManifestEntry struct {
	Scenario   string `json:"scenario"`
	NumSamples int    `json:"num_samples"`
	NumFrames  int    `json:"num_frames"`
}

type melInputJSON struct {
	NumSamples int    `json:"num_samples"`
	PcmB64     string `json:"pcm_b64"`
}

type melExpectedJSON struct {
	NMels     int    `json:"n_mels"`
	NumFrames int    `json:"num_frames"`
	FeatsB64  string `json:"feats_b64"`
}

func decodeF32(t *testing.T, b64 string, wantN int) []float32 {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		t.Fatalf("base64 decode: %v", err)
	}
	if len(raw) != wantN*4 {
		t.Fatalf("byte len = %d, want %d", len(raw), wantN*4)
	}
	out := make([]float32, wantN)
	for i := 0; i < wantN; i++ {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(raw[i*4:]))
	}
	return out
}

func readMelJSON[T any](t *testing.T, path string) T {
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

func TestComputeMelGolden(t *testing.T) {
	manifest := readMelJSON[[]melManifestEntry](t, filepath.Join(melGoldenDir, "manifest.json"))
	if len(manifest) == 0 {
		t.Fatal("manifest empty")
	}
	var worst float64
	for _, entry := range manifest {
		entry := entry
		t.Run(entry.Scenario, func(t *testing.T) {
			dir := filepath.Join(melGoldenDir, entry.Scenario)
			in := readMelJSON[melInputJSON](t, filepath.Join(dir, "input.json"))
			exp := readMelJSON[melExpectedJSON](t, filepath.Join(dir, "expected.json"))

			wav := decodeF32(t, in.PcmB64, in.NumSamples)
			want := decodeF32(t, exp.FeatsB64, exp.NMels*exp.NumFrames)

			feats, nMels, T, err := ComputeMel(wav, 16000)
			if err != nil {
				t.Fatalf("ComputeMel err = %v", err)
			}
			// shape 정확일치.
			if nMels != exp.NMels || T != exp.NumFrames {
				t.Fatalf("shape got=(%d,%d) want=(%d,%d)", nMels, T, exp.NMels, exp.NumFrames)
			}
			if T != entry.NumFrames {
				t.Fatalf("T got=%d but manifest num_frames=%d", T, entry.NumFrames)
			}
			if len(feats) != len(want) {
				t.Fatalf("feats len got=%d want=%d", len(feats), len(want))
			}
			// 값 tolerance.
			var mx float64
			var argi int
			for i := range feats {
				d := math.Abs(float64(feats[i]) - float64(want[i]))
				if d > mx {
					mx, argi = d, i
				}
			}
			if mx > worst {
				worst = mx
			}
			if mx > melGoldenEps {
				m, tt := argi/T, argi%T
				t.Fatalf("%s: max abs diff=%.3g at mel=%d t=%d (got=%.6f want=%.6f) > %.0e",
					entry.Scenario, mx, m, tt, feats[argi], want[argi], melGoldenEps)
			}
			t.Logf("%s: T=%d max_abs_diff=%.3g", entry.Scenario, T, mx)
		})
	}
	t.Logf("worst max_abs_diff across scenarios = %.3g (eps=%.0e)", worst, melGoldenEps)
}

// 상수 자산 sha256이 PROVENANCE.txt와 일치하는지 검증(자산 무결성·재현성).
func TestMelAssetProvenance(t *testing.T) {
	prov, err := os.ReadFile("assets/PROVENANCE.txt")
	if err != nil {
		t.Fatalf("read PROVENANCE: %v", err)
	}
	text := string(prov)
	for _, tc := range []struct {
		file string
		data []byte
	}{
		{"asr_hann_320.bin", melHannBin},
		{"asr_mel_fb_257x64.bin", melFbBin},
	} {
		sum := sha256.Sum256(tc.data)
		hexsum := hex.EncodeToString(sum[:])
		if !strings.Contains(text, hexsum) {
			t.Fatalf("%s sha256 %s not found in PROVENANCE.txt", tc.file, hexsum)
		}
	}
}
