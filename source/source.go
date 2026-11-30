// Package source는 엔진 오디오 입력 구현을 모은 곳이다(GD-094 E). 어느 입력을 쓸지는 플랫폼이 고른다.
//
//   - File:   WAV 파일 리플레이(시험·평가)
//   - Device: OS 오디오 장치(맥 CoreAudio, 리눅스 ALSA/PulseAudio — XVF3800 USB/I2S 포함). -tags live(CGO, malgo)
//   - Ipnc:   CCTV(CPRO) 카메라 앱의 플러그인 오디오 포트(TCP, G.711 µ-law 8 kHz). 순수 Go
//   - WithDump: 엔진이 실제로 받은 16k mono를 WAV로 함께 남긴다(진단)
//
// 모든 입력은 경계에서 16 kHz mono float32로 바꿔 넘긴다.
package source

import (
	"io"

	"github.com/acurisdev/acused"
	"github.com/acurisdev/acused/internal/audio"
)

// File은 WAV 파일을 읽어 블록 단위로 넘기는 입력이다(속도 조절 없이 즉시). 16k가 아니면 16k로 바꾼다.
// 파일 전체를 끊김 없이 처리하려면 엔진 링 버퍼(RingBufferSeconds)를 파일 길이 이상으로 둔다.
func File(path string, blockSize int) (acused.Source, error) {
	if blockSize <= 0 {
		blockSize = 1024
	}
	return audio.NewFileSourceFromWAV(path, acused.SampleRate, blockSize)
}

// IpncConfig는 CCTV 플러그인 오디오 포트 설정이다.
type IpncConfig = audio.IpncConfig

// IpncDefaultAddr는 플러그인 오디오 포트 기본 주소다(/tmp/plugin/port.conf AUDIO=60001).
const IpncDefaultAddr = audio.IpncDefaultAddr

// Ipnc는 CCTV 카메라 앱(ipnc)이 플러그인에 주는 오디오를 받는 입력이다(history 034, GD-093).
func Ipnc(cfg IpncConfig) acused.Source { return audio.NewIpncSource(cfg) }

// WithDump는 src가 넘기는 16k mono를 path에 WAV로도 쓴다. 반환한 Closer를 실행이 끝난 뒤 닫는다.
func WithDump(src acused.Source, path string) (acused.Source, io.Closer, error) {
	w, err := audio.NewStreamWAVWriter(path, acused.SampleRate)
	if err != nil {
		return nil, nil, err
	}
	return audio.NewDumpSource(src, w), dumpCloser{w}, nil
}

type dumpCloser struct{ w *audio.StreamWAVWriter }

func (d dumpCloser) Close() error { return d.w.Close() }

// DeviceConfig는 OS 오디오 장치 입력 설정이다.
type DeviceConfig struct {
	Name     string  // 장치 이름(정확히 일치 우선, 없으면 부분 일치). 빈 값이면 기본 장치
	Backend  string  // "" 자동 | "alsa" | "pulseaudio" | "coreaudio"
	Rate     int     // 장치 캡처 속도(예: 48000). 16k로 바꿔 넘긴다
	Channels int     // 장치 채널 수(다운믹스해 mono로)
	Dtype    string  // "int16"(기본) | "float32"
	Block    int     // 캡처 블록 프레임 수(기본 1024)
	Gain     float64 // 소프트웨어 게인 배율(0/1 = 그대로)
	Highpass float64 // 게인 전 고역통과 Hz(0 = 끔, GD-102)
	Limiter  bool    // 하드 클리핑 대신 피크 리미터(GD-102)
}
