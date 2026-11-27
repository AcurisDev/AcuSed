//go:build onnx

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

// nemo_onnx_test.go — end-to-end 골든 대조(tag onnx, 로컬 모델/ORT 필요). 대응: gen_asr_onnx_golden.py.
// 고정 합성 PCM → OnnxNemoAsrModel → logits/probs/top1을 Python 골든과 대조(GD-065):
//   - top1 인덱스·라벨: 정확일치.  - probs 벡터: ±1e-3(mel ±1e-3이 softmax로 대체로 saturate).
//   - confidence(=top1_prob): ±1e-3.  - logits: 정보성(mel 차 증폭이라 관대한 상한, gross-error 가드).
// 모델(gitignore)·ORT(ORT_DYLIB_PATH)가 없으면 skip.

const (
	asrGoldenDir   = "../../testdata/asr_onnx"
	asrProbsEps    = 1e-3
	asrConfEps     = 1e-3
	asrLogitsGuard = 2.0 // logits 절대차 상한(gross-error 가드; 정상은 훨씬 작음)
)

// asrModelPath는 로컬 모델 경로다. env ASR_ONNX_MODEL 우선, 없으면 리포의 Python 모델(gitignore).
func asrModelPath() string {
	if p := os.Getenv("ASR_ONNX_MODEL"); p != "" {
		return p
	}
	return "../../../Python/src/models/iitp_model.onnx"
}

type asrConfigJSON struct {
	ModelFile    string `json:"model_file"`
	ModelSha256  string `json:"model_sha256"`
	NumLabels    int    `json:"num_labels"`
	SampleRateHz int    `json:"sample_rate_hz"`
	TopK         int    `json:"top_k"`
}

type asrManifestEntry struct {
	Scenario  string `json:"scenario"`
	NumFrames int    `json:"num_frames"`
}

type asrInputJSON struct {
	NumSamples int    `json:"num_samples"`
	PcmB64     string `json:"pcm_b64"`
}

type asrExpectedJSON struct {
	NumClasses int     `json:"num_classes"`
	NumFrames  int     `json:"num_frames"`
	LogitsB64  string  `json:"logits_b64"`
	ProbsB64   string  `json:"probs_b64"`
	TopKIdx    []int   `json:"topk_idx"`
	Top1Idx    int     `json:"top1_idx"`
	Top1Label  string  `json:"top1_label"`
	Top1Prob   float64 `json:"top1_prob"`
	Confidence float64 `json:"confidence"`
	Language   string  `json:"language"`
}

func asrDecodeF32(t *testing.T, b64 string, wantN int) []float32 {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		t.Fatalf("base64 decode: %v", err)
	}
	if len(raw) != wantN*4 {
		t.Fatalf("byte len=%d want %d", len(raw), wantN*4)
	}
	out := make([]float32, wantN)
	for i := 0; i < wantN; i++ {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(raw[i*4:]))
	}
	return out
}

func asrReadJSON[T any](t *testing.T, path string) T {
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

func sha256Hex(t *testing.T, path string) string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer f.Close()
	h := sha256.New()
	buf := make([]byte, 1<<20)
	for {
		n, err := f.Read(buf)
		if n > 0 {
			h.Write(buf[:n])
		}
		if err != nil {
			break
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

func TestOnnxNemoAsrGolden(t *testing.T) {
	modelPath := asrModelPath()
	if _, err := os.Stat(modelPath); err != nil {
		t.Skipf("asr onnx model not found (%s) — set ASR_ONNX_MODEL or place local model; skipping", modelPath)
	}
	cfgJSON := asrReadJSON[asrConfigJSON](t, filepath.Join(asrGoldenDir, "config.json"))
	// 골든이 만들어진 모델과 동일 파일인지 sha256로 확인(다르면 대조 무의미 → skip).
	if got := sha256Hex(t, modelPath); got != cfgJSON.ModelSha256 {
		t.Skipf("model sha256 mismatch (got %s… want %s…) — regenerate golden or point ASR_ONNX_MODEL to the golden model; skipping",
			got[:12], cfgJSON.ModelSha256[:12])
	}

	cfg := DefaultOnnxNemoConfig()
	cfg.ModelPath = modelPath
	cfg.LabelsPath = "" // sidecar 자동 탐색
	cfg.TopK = cfgJSON.TopK
	model, err := NewOnnxNemoAsrModel(cfg)
	if err != nil {
		// ORT dylib(ORT_DYLIB_PATH) 미설정 등 → skip(게이트에서 로컬 실행 시에만 켜짐).
		t.Skipf("NewOnnxNemoAsrModel failed (ORT_DYLIB_PATH set?): %v", err)
	}
	defer model.Close()
	if len(model.labels) != cfgJSON.NumLabels {
		t.Fatalf("labels=%d want %d", len(model.labels), cfgJSON.NumLabels)
	}

	manifest := asrReadJSON[[]asrManifestEntry](t, filepath.Join(asrGoldenDir, "manifest.json"))
	if len(manifest) == 0 {
		t.Fatal("manifest empty")
	}
	var worstProbs, worstLogits, worstConf float64
	for _, entry := range manifest {
		entry := entry
		t.Run(entry.Scenario, func(t *testing.T) {
			dir := filepath.Join(asrGoldenDir, entry.Scenario)
			in := asrReadJSON[asrInputJSON](t, filepath.Join(dir, "input.json"))
			exp := asrReadJSON[asrExpectedJSON](t, filepath.Join(dir, "expected.json"))
			pcm := asrDecodeF32(t, in.PcmB64, in.NumSamples)
			wantLogits := asrDecodeF32(t, exp.LogitsB64, exp.NumClasses)
			wantProbs := asrDecodeF32(t, exp.ProbsB64, exp.NumClasses)

			// raw logits 대조(정보성 + gross-error 가드).
			logits, err := model.inferLogits(pcm, cfgJSON.SampleRateHz)
			if err != nil {
				t.Fatalf("inferLogits: %v", err)
			}
			if len(logits) != exp.NumClasses {
				t.Fatalf("logits len=%d want %d", len(logits), exp.NumClasses)
			}
			var lmax float64
			for i := range logits {
				d := math.Abs(float64(logits[i]) - float64(wantLogits[i]))
				if d > lmax {
					lmax = d
				}
			}
			if lmax > worstLogits {
				worstLogits = lmax
			}
			if lmax > asrLogitsGuard {
				t.Fatalf("%s: logits max abs diff=%.4g > %.1f (gross error)", entry.Scenario, lmax, asrLogitsGuard)
			}

			// softmax → probs 벡터 tolerance.
			probs := softmaxF32(logits)
			var pmax float64
			for i := range probs {
				d := math.Abs(float64(probs[i]) - float64(wantProbs[i]))
				if d > pmax {
					pmax = d
				}
			}
			if pmax > worstProbs {
				worstProbs = pmax
			}
			if pmax > asrProbsEps {
				t.Fatalf("%s: probs max abs diff=%.4g > %.0e", entry.Scenario, pmax, asrProbsEps)
			}

			// top1 인덱스 정확일치.
			idx := topK(probs, cfgJSON.TopK)
			if len(idx) == 0 || idx[0] != exp.Top1Idx {
				t.Fatalf("%s: top1 idx=%v want %d", entry.Scenario, idx, exp.Top1Idx)
			}

			// Transcribe: 라벨·confidence 대조.
			res, err := model.Transcribe(pcm, cfgJSON.SampleRateHz)
			if err != nil {
				t.Fatalf("Transcribe: %v", err)
			}
			gotLabel := res.Text
			if i := strings.Index(gotLabel, " | "); i >= 0 {
				gotLabel = gotLabel[:i]
			}
			if gotLabel != exp.Top1Label {
				t.Fatalf("%s: top1 label=%q want %q", entry.Scenario, gotLabel, exp.Top1Label)
			}
			cd := math.Abs(res.Confidence - exp.Confidence)
			if cd > worstConf {
				worstConf = cd
			}
			if cd > asrConfEps {
				t.Fatalf("%s: confidence=%.6f want %.6f (diff %.3g > %.0e)", entry.Scenario, res.Confidence, exp.Confidence, cd, asrConfEps)
			}
			if res.Language != exp.Language {
				t.Fatalf("%s: language=%q want %q", entry.Scenario, res.Language, exp.Language)
			}
			t.Logf("%s: T=%d top1=%d(%q) probs_diff=%.3g logits_diff=%.3g conf_diff=%.3g",
				entry.Scenario, exp.NumFrames, exp.Top1Idx, exp.Top1Label, pmax, lmax, cd)
		})
	}
	t.Logf("worst across scenarios: probs=%.3g logits=%.3g conf=%.3g", worstProbs, worstLogits, worstConf)
}
