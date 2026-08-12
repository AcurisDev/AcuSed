//go:build onnx

package onnx

// Scream 헤드 parity 골든(build tag onnx). GD-076.
//
// `tl_model/deploy/test_vectors/run_parity.py`의 Go 포팅: 골든 임베딩 10쌍을 헤드에 넣어
// logit이 expected_logit과 `logit_abs` 허용오차 내인지 대조한다. **헤드 회귀**를 잠근다
// (모델 파일이 바뀌면 이 테스트가 잡는다). 단, 이 테스트는 "런타임 임베딩이 학습 분포와
// 같은지"까지는 잠그지 못한다 — 그건 New()의 sha256 feature-parity 가드가 맡는다.
//
// 헤드 모델 파일은 `*.onnx` gitignore 정책상 리포에 없다 → 없으면 **skip**(-tags onnx 패턴과 동일).
// 경로: env SCREAM_HEAD_PATH, 없으면 배포 패키지 기본 경로.

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
)

type parityFixture struct {
	Model     string  `json:"model"`
	Threshold float64 `json:"threshold"`
	Tolerance struct {
		LogitAbs float64 `json:"logit_abs"`
	} `json:"tolerance"`
	Vectors []struct {
		ID            string    `json:"id"`
		Kind          string    `json:"kind"`
		Embedding     []float32 `json:"embedding"`
		ExpectedLogit float64   `json:"expected_logit"`
		ExpectedProb  float64   `json:"expected_prob"`
	} `json:"vectors"`
}

func screamHeadPath() string {
	if p := os.Getenv("SCREAM_HEAD_PATH"); p != "" {
		return p
	}
	// 배포 패키지 기본 경로(테스트 CWD = 이 패키지 디렉토리 기준 repo 루트로 올라간다).
	return filepath.Join("..", "..", "..", "..", "tl_model", "deploy", "models", "scream_head_v1.onnx")
}

func TestScreamHeadParity(t *testing.T) {
	if err := ensureEnv(); err != nil {
		t.Skipf("ORT 미초기화(ORT_DYLIB_PATH 필요): %v", err)
	}
	modelPath := screamHeadPath()
	if _, err := os.Stat(modelPath); err != nil {
		t.Skipf("scream head 모델 없음(%s) — gitignore 자산이라 정상. SCREAM_HEAD_PATH로 지정 가능", modelPath)
	}

	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "scream_head", "parity_vectors.json"))
	if err != nil {
		t.Fatalf("parity 벡터 읽기: %v", err)
	}
	var fx parityFixture
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatalf("parity 벡터 파싱: %v", err)
	}
	if len(fx.Vectors) == 0 {
		t.Fatal("parity 벡터가 비었다")
	}
	tol := fx.Tolerance.LogitAbs
	if tol <= 0 {
		tol = 1e-4
	}

	head, err := NewScreamHead(modelPath, 1024)
	if err != nil {
		t.Fatalf("헤드 세션: %v", err)
	}
	defer head.Close()

	var maxDiff float64
	for _, v := range fx.Vectors {
		if len(v.Embedding) != 1024 {
			t.Fatalf("%s: 임베딩 길이 %d != 1024", v.ID, len(v.Embedding))
		}
		got, err := head.Logit(v.Embedding)
		if err != nil {
			t.Fatalf("%s: 추론: %v", v.ID, err)
		}
		d := math.Abs(got - v.ExpectedLogit)
		if d > maxDiff {
			maxDiff = d
		}
		if d > tol {
			t.Errorf("%s(%s): logit %.6f, 기대 %.6f, |Δ|=%.2e > 허용 %.1e",
				v.ID, v.Kind, got, v.ExpectedLogit, d, tol)
		}
		// prob·임계 판정도 뒤집히지 않는지 확인(양자화 회귀 대비 선제).
		if gotProb := sigmoid(got); math.Abs(gotProb-v.ExpectedProb) > 1e-3 {
			t.Errorf("%s: prob %.5f, 기대 %.5f", v.ID, gotProb, v.ExpectedProb)
		}
	}
	t.Logf("scream head parity: %d 벡터, max|Δlogit|=%.2e (허용 %.1e)", len(fx.Vectors), maxDiff, tol)
}
