//go:build live

package app

import "github.com/milesgo/acused/internal/audio"

// NewLiveSource(tag live): miniaudio 캡처 소스를 만든다(디바이스 포맷 → 16k mono float32 적응).
func NewLiveSource(spec CaptureSpec) (audio.Source, error) {
	return audio.NewLiveSource(audio.CaptureConfig{
		Device:        spec.Device,
		CaptureRateHz: spec.CaptureRateHz,
		Channels:      spec.Channels,
		Dtype:         spec.Dtype,
		BlockSize:     spec.BlockSize,
		Backend:       spec.Backend,
		Gain:          spec.Gain,
	}), nil // 중간 디바이스 분리는 LiveSource.Err()를 통해 RunInput retry/reopen이 흡수(GD-027)
}
