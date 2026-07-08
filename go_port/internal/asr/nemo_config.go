package asr

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// nemo_config.go — OnnxNemoAsrModel 설정 + 라벨 로딩(tag-free, CGO 없음).
// 대응: Python acu_sed/asr_model.OnnxNemoAsrConfig + OnnxNemoAsrModel._load_labels.
// 순수 부분(config·sidecar 경로·JSON 로딩)은 tag onnx 없이 컴파일/테스트되게 분리(GD-061·GD-063).

// OnnxNemoConfig는 NeMo KWS ONNX 모델 설정이다. 대응: OnnxNemoAsrConfig.
// 모델·ORT dylib은 미커밋/로컬(GD-021, env ORT_DYLIB_PATH). 라벨 sidecar는 소형 텍스트라 추적 유지.
type OnnxNemoConfig struct {
	ModelPath  string   `json:"model_path"`  // ONNX 모델 경로(gitignore 아티팩트)
	LabelsPath string   `json:"labels_path"` // ""면 sidecar <stem>.labels.json 자동 탐색
	Providers  []string `json:"providers"`   // ONNX Runtime execution providers

	ExpectedSampleRateHz int     `json:"expected_sample_rate_hz"`
	Language             string  `json:"language"`             // 모델 언어 코드
	TopK                 int     `json:"top_k"`                // 상위 K개(텍스트/로깅용)
	ConfidenceThreshold  float64 `json:"confidence_threshold"` // 미만이면 "unknown"
}

// DefaultOnnxNemoConfig는 Python OnnxNemoAsrConfig 기본값을 반환한다.
func DefaultOnnxNemoConfig() OnnxNemoConfig {
	return OnnxNemoConfig{
		ModelPath:            "models/iitp_model.onnx",
		LabelsPath:           "",
		Providers:            []string{"CPUExecutionProvider"},
		ExpectedSampleRateHz: 16000,
		Language:             "ko",
		TopK:                 3,
		ConfidenceThreshold:  0.0,
	}
}

// sidecarLabelsPath는 model_path 옆의 <stem>.labels.json 경로를 만든다.
// 대응: Python model_path.with_suffix("").with_suffix(".labels.json").
//
//	"models/iitp_model.onnx" → "models/iitp_model.labels.json".
func sidecarLabelsPath(modelPath string) string {
	ext := filepath.Ext(modelPath) // ".onnx"
	return strings.TrimSuffix(modelPath, ext) + ".labels.json"
}

// loadLabels는 라벨 JSON({"labels":[...]})을 로드한다. 대응: OnnxNemoAsrModel._load_labels.
// labelsPath가 비면 sidecar 자동 탐색. 파일 없으면 에러(Python FileNotFoundError 대응).
func loadLabels(modelPath, labelsPath string) ([]string, error) {
	if labelsPath == "" {
		labelsPath = sidecarLabelsPath(modelPath)
	}
	raw, err := os.ReadFile(labelsPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("asr: labels file not found: %s (provide LabelsPath in OnnxNemoConfig)", labelsPath)
		}
		return nil, fmt.Errorf("asr: read labels %s: %w", labelsPath, err)
	}
	var doc struct {
		Labels []string `json:"labels"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("asr: parse labels %s: %w", labelsPath, err)
	}
	return doc.Labels, nil
}
