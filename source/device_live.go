//go:build live

package source

import (
	"github.com/acurisdev/acused"
	"github.com/acurisdev/acused/internal/audio"
)

// Device는 OS 오디오 장치 입력이다(malgo/miniaudio, CGO). 실행 중 장치가 빠지면 Err()로 알리고 엔진이 다시 연다.
func Device(c DeviceConfig) (acused.Source, error) {
	return audio.NewLiveSource(audio.CaptureConfig{
		Device: c.Name, CaptureRateHz: c.Rate, Channels: c.Channels, Dtype: c.Dtype,
		BlockSize: c.Block, Backend: c.Backend, Gain: c.Gain, HighpassHz: c.Highpass, Limiter: c.Limiter,
	}), nil
}

// DeviceAvailable은 이 빌드에 오디오 장치 입력이 들어 있는지다.
const DeviceAvailable = true
