package acused_test

import (
	"context"
	"testing"
	"time"

	"github.com/acurisdev/acused"
	"github.com/acurisdev/acused/internal/sed"
	"github.com/acurisdev/acused/source"
)

// SEIREN이 쓰는 형태 그대로: 규칙 → 입력 → 모델 → Run → OnEvent.
func TestRunPublicAPI(t *testing.T) {
	rules, err := acused.LoadRules("configs/engine")
	if err != nil {
		t.Fatal(err)
	}
	samples := make([]float32, 3*acused.SampleRate)
	for i := range samples {
		samples[i] = 0.3
	}
	src, err := fileFromSamples(t, samples)
	if err != nil {
		t.Fatal(err)
	}
	got := 0
	res, err := acused.Run(context.Background(), acused.Options{
		Rules: rules, Features: acused.Features{Normalize: true, SirenDSP: true, GunImpulse: true, Composite: true},
		Source: src, Model: sed.DummyModel{ClassName: "x"}, MaxWindows: 3,
		OnEvent: func(acused.Message) { got++ },
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.SedScores != 3 || res.YamnetScores != 3 || got < 3 {
		t.Fatalf("frames=%d yamnet=%d events=%d", res.SedScores, res.YamnetScores, got)
	}
}

func TestRunOptionErrors(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := acused.Run(ctx, acused.Options{Model: sed.DummyModel{}}); err == nil {
		t.Fatal("Source 없음인데 오류 없음")
	}
	src, _ := fileFromSamples(t, make([]float32, acused.SampleRate))
	if _, err := acused.Run(ctx, acused.Options{Source: src}); err == nil {
		t.Fatal("Model 없음인데 오류 없음")
	}
	// 복합 사건은 규칙에 composite_events가 있어야 한다.
	if _, err := acused.Run(ctx, acused.Options{Source: src, Model: sed.DummyModel{}, Rules: acused.DefaultRules(),
		Features: acused.Features{Composite: true}}); err == nil {
		t.Fatal("composite 규칙 없이 Composite인데 오류 없음")
	}
}

func fileFromSamples(t *testing.T, s []float32) (acused.Source, error) {
	t.Helper()
	p := t.TempDir() + "/in.wav"
	if err := writeWAV(p, s); err != nil {
		return nil, err
	}
	return source.File(p, 1024)
}
