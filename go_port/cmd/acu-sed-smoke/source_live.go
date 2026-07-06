//go:build live

package main

import "github.com/acuris/pytogo/internal/audio"

// newLiveSource(tag live): miniaudio 캡처 소스를 만든다(디바이스 포맷 → 16k mono float32 적응).
func newLiveSource(spec captureSpec) (audio.Source, error) {
	return audio.NewLiveSource(audio.CaptureConfig{
		Device:        spec.Device,
		CaptureRateHz: spec.CaptureRateHz,
		Channels:      spec.Channels,
		Dtype:         spec.Dtype,
		BlockSize:     spec.BlockSize,
	}), nil // 중간 디바이스 분리는 LiveSource.Err()를 통해 RunInput retry/reopen이 흡수(GD-027)
}
