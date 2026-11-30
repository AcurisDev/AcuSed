// Command acused(맥) — 개발용 플랫폼 main(GD-094 D).
//
// 입력: device(CoreAudio — 내장 마이크·USB 오디오·XMOS XVF3800 USB) | file(WAV 리플레이).
// 빌드:  cd platforms/mac && ./build.sh        (= go build -tags 'onnx live zmq' -o acused .)
// 실행:  ./acused --config config.yaml       (자세한 것은 README.md)
package main

import (
	"github.com/acurisdev/acused"
	"github.com/acurisdev/acused/internal/platform"
	"github.com/acurisdev/acused/source"
)

func main() { platform.Main("mac", newSource) }

func newSource(c platform.Config) (acused.Source, error) {
	switch c.Audio.Source {
	case "device":
		d := c.Audio.Device
		return source.Device(source.DeviceConfig{
			Name: d.Name, Backend: d.Backend, Rate: d.Rate, Channels: d.Channels, Dtype: d.Dtype, Block: d.Block, Gain: c.Audio.Gain,
			Highpass: c.Audio.HighpassHz, Limiter: c.Audio.Limiter,
		})
	case "file":
		return source.File(c.Path(c.Audio.File.Path), c.Audio.File.Block)
	default:
		return nil, platform.NoSource("mac", c.Audio.Source)
	}
}
