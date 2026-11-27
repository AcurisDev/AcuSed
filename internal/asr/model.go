package asr

import (
	"fmt"

	"github.com/acurisdev/acused/internal/msg"
)

// AsrModel은 ASR 모델 인터페이스다. 대응: Python AsrModel Protocol.
// 입력 pcm은 16k mono float32(엔진 고정, GD-005). 반환은 인식 결과.
// OnnxNemoAsrModel(mel+ONNX)은 007에서 tag 격리 구현으로 추가한다(GD-021 관용구).
type AsrModel interface {
	Transcribe(pcm []float32, sampleRateHz int) (msg.AsrResult, error)
}

// DummyAsrModel은 결정적 더미 모델이다 — 입력 길이를 텍스트로 반환. 대응: Python DummyAsrModel.
// 스모크/파이프라인 검증용.
type DummyAsrModel struct {
	Language string // 기본 "dummy"
}

// Transcribe는 입력 샘플 수/길이를 텍스트로 담아 반환한다(confidence=1.0).
func (m DummyAsrModel) Transcribe(pcm []float32, sampleRateHz int) (msg.AsrResult, error) {
	lang := m.Language
	if lang == "" {
		lang = "dummy"
	}
	sr := sampleRateHz
	if sr < 1 {
		sr = 1
	}
	duration := float64(len(pcm)) / float64(sr)
	return msg.AsrResult{
		Text:       fmt.Sprintf("[dummy] %d samples (%.2fs)", len(pcm), duration),
		Language:   lang,
		Confidence: 1.0,
		DurationS:  duration,
	}, nil
}
