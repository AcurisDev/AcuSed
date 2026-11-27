// Package onnx — waveform-input YAMNet ONNX CPU 백엔드(GD-011). 대응: Python acu_sed/sed_model_onnx.py OnnxYamnetSedModel.
//
// CGO 격리(GD-012/021): 실제 추론(onnxruntime_go)은 build tag `onnx` 뒤의 파일에만 있다.
// tag 없이 빌드하면 순수 Go 부분(config/prepare/aggregate/classmap/scores)만 컴파일되어
// detect/RingBuffer/sed 루프 등 순수 Go 경로가 CGO에 오염되지 않는다.
// log-mel-input 모델·RKNN·ASR은 범위 밖(유예).
package onnx

// OnnxYamnetConfig는 waveform-input 모델 설정이다. 대응: sed_model_onnx.py OnnxYamnetConfig.
type OnnxYamnetConfig struct {
	ModelPath            string   `json:"model_path"`
	ClassMapPath         string   `json:"class_map_path"`
	Providers            []string `json:"providers"`
	ExpectedSampleRateHz int      `json:"expected_sample_rate_hz"`
	// ExpectedNumSamples>0이면 mono를 정확히 이 길이로 pad(뒤)/trim(최근 유지). 0=미설정(Python None).
	ExpectedNumSamples int    `json:"expected_num_samples"`
	ForceBatchDim      bool   `json:"force_batch_dim"`
	Aggregation        string `json:"aggregation"` // "max"(기본) | "mean"

	// --- Scream 헤드(GD-076). 비우면 헤드 비활성 → 오늘과 바이트 동일. ---
	// ScreamHeadPath는 YAMNet output_1(1024 임베딩)을 받는 얕은 MLP 헤드 ONNX 경로다.
	// 지정되면 Predict가 class_scores["__scream_head__"] = sigmoid(headLogit)을 **가산** 주입한다.
	ScreamHeadPath string `json:"scream_head_path"`
	// ExpectedModelSha256이 비어 있지 않고 헤드가 활성이면, ModelPath의 sha256이 이와 다를 때
	// New가 **에러**를 낸다(feature-parity 가드). YAMNet이 교체되면 헤드 분포가 어긋나기 때문.
	ExpectedModelSha256 string `json:"expected_model_sha256"`
	// EmbeddingDim은 헤드에 넣을 임베딩 텐서를 출력들 중에서 고를 크기다(기본 1024).
	// YAMNet 출력: output_0[521]·output_1[1024]·output_2[6144] — 크기가 유일해 이름 없이 식별 가능.
	EmbeddingDim int `json:"embedding_dim"`
	// HeadClasses는 멀티라벨 헤드의 클래스명(logits 순서)이다. 비우면 **binary**(logit 1개 →
	// __scream_head__). 지정하면 각 클래스를 `__head_<class>__`로, scream은 `__scream_head__`로도
	// class_scores에 주입한다(019 detect 배선 호환). **eval 전용** — app/cmd 런타임은 설정하지 않는다.
	HeadClasses []string `json:"head_classes"`
}

// DefaultOnnxYamnetConfig는 Python 기본값을 반환한다.
func DefaultOnnxYamnetConfig() OnnxYamnetConfig {
	return OnnxYamnetConfig{
		Providers:            []string{"CPUExecutionProvider"},
		ExpectedSampleRateHz: 16000,
		Aggregation:          "max",
	}
}
