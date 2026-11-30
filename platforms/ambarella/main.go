// Command acused(Ambarella CV72) — CCTV SED 플러그인 플랫폼 main(GD-094 D, GD-093).
//
// 입력:
//   - compass: CCTV 제품 보드 — CPRO 플러그인 SDK(Compass, libcompass 1.3)의 compass_audio로 마이크 PCM 16 kHz를
//     받는다(GD-099). -tags compass(cgo) 빌드에서만. 구현은 platforms/ambarella/compass.
//   - ipnc:   CCTV 제품 보드(이전 방식) — 카메라 앱(ipnc)의 플러그인 오디오 포트(TCP, G.711 µ-law 8 kHz, GD-093).
//   - device: 개발보드 — ALSA dmic_gain(48 kHz 2ch). -tags live 빌드에서만.
//   - file:   WAV 리플레이(시험).
//
// 빌드: Ubuntu에서 Ambarella SDK 툴체인으로(GD-096) — build.sh 참고. 설치·실행은 README.md.
package main

import (
	"bufio"
	"os"
	"strings"

	"github.com/acurisdev/acused"
	"github.com/acurisdev/acused/internal/platform"
	"github.com/acurisdev/acused/platforms/ambarella/compass"
	"github.com/acurisdev/acused/source"
)

func main() { platform.Main("ambarella", newSource) }

func newSource(c platform.Config) (acused.Source, error) {
	switch c.Audio.Source {
	case "compass":
		k := c.Audio.Compass
		return compass.New(compass.Config{Name: pluginName(), Rate: k.Rate, Mono: k.Mono, Queue: k.Queue, Gain: c.Audio.Gain,
			HighpassHz: c.Audio.HighpassHz, Limiter: c.Audio.Limiter})
	case "ipnc":
		return source.Ipnc(source.IpncConfig{Addr: ipncAddr(c.Audio.Ipnc.Addr), Gain: c.Audio.Gain,
			HighpassHz: c.Audio.HighpassHz, Limiter: c.Audio.Limiter}), nil
	case "device":
		d := c.Audio.Device
		return source.Device(source.DeviceConfig{
			Name: d.Name, Backend: d.Backend, Rate: d.Rate, Channels: d.Channels, Dtype: d.Dtype, Block: d.Block, Gain: c.Audio.Gain,
			Highpass: c.Audio.HighpassHz, Limiter: c.Audio.Limiter,
		})
	case "file":
		return source.File(c.Path(c.Audio.File.Path), c.Audio.File.Block)
	default:
		return nil, platform.NoSource("ambarella", c.Audio.Source)
	}
}

// pluginName은 카메라 플러그인 이름이다 — 플러그인 시작 스크립트(startapp.sh)가 PLUGIN_NAME을 넘긴다.
func pluginName() string {
	if n := os.Getenv("PLUGIN_NAME"); n != "" {
		return n
	}
	return "acused"
}

// ipncAddr는 설정값이 없으면 카메라의 플러그인 포트 표(/tmp/plugin/port.conf의 AUDIO=)를 읽는다.
func ipncAddr(addr string) string {
	if addr != "" {
		return addr
	}
	if f, err := os.Open("/tmp/plugin/port.conf"); err == nil {
		defer f.Close()
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			if p, ok := strings.CutPrefix(strings.TrimSpace(sc.Text()), "AUDIO="); ok && p != "" {
				return "127.0.0.1:" + p
			}
		}
	}
	return source.IpncDefaultAddr
}
