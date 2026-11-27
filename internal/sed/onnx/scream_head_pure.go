package onnx

// Scream 헤드(전이학습) — 순수 로직(build tag 무관, ORT 없이 단위 테스트 가능). GD-076.
//
// YAMNet 521-class 분류기(output_0)는 **건드리지 않는다**. YAMNet의 1024-d 임베딩(output_1)을
// 별도 얕은 MLP 헤드에 통과시켜 P(scream)을 얻고, 그 값을 **`__scream_head__` 2차 합성 클래스**로
// detect의 class_scores 맵에 주입한다(`__loud_unknown__`과 동일 메커니즘). 018 슬라이스는 스코어
// **생성**까지만 — detect config 연결·FSM·임계 튜닝은 019.

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"math"
	"os"
)

// ScreamHeadLabel은 헤드 prob가 주입되는 합성 클래스 라벨이다.
// (`__loud_unknown__`처럼 이중 밑줄 관례로 "YAMNet 원본 라벨 아님"을 표시.)
const ScreamHeadLabel = "__scream_head__"

// ExpectedYamnetSha256은 헤드가 **학습에 사용한** 골든 YAMNet(model_fixed_b1_15360.onnx)의
// sha256이다. 헤드 활성 시 로드된 YAMNet이 이와 다르면 헤드는 학습하지 않은 임베딩 분포를 보게
// 되어 **조용히 정확도가 샌다**. parity_vectors는 "헤드 회귀"만 잠그고 "런타임 임베딩이 학습 분포와
// 같은지"는 잠그지 못하므로, 이 sha256 대조가 그 공백을 메운다(feature-parity 가드).
const ExpectedYamnetSha256 = "134b15677f76f231ab0a4e92476f4e6712a2ef29968a2396c06a51b04777462c"

// sigmoid는 헤드 logit → P(scream)이다. 헤드는 sigmoid **전** logit을 낸다(meta.json).
func sigmoid(logit float64) float64 {
	return 1.0 / (1.0 + math.Exp(-logit))
}

// fileSha256은 파일의 sha256을 소문자 hex로 반환한다(feature-parity 가드용).
func fileSha256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
