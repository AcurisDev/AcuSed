//go:build live

// LiveSource: 실시간 mic 캡처(malgo/miniaudio, CGO). build tag `live`에서만 컴파일.
// 빌드: CGO_ENABLED=1 go build -tags live ./...  (mac=CoreAudio, Linux=ALSA/PulseAudio)
// 디바이스 포맷을 captureCore(순수 Go 적응)로 16k mono float32로 흡수해 onBlock으로 넘긴다.
package audio

import (
	"fmt"
	"sync"
	"unsafe"

	"github.com/gen2brain/malgo"
)

// LiveSource는 miniaudio 캡처 소스다(sed.Source 구현).
type LiveSource struct {
	cfg  CaptureConfig
	sink EventSink // 중간 디바이스 오류(언플러그 등) 승격용(nil 허용, GD-018 중립 이벤트)

	mu      sync.Mutex
	ctx     *malgo.AllocatedContext
	device  *malgo.Device
	core    *captureCore
	started bool
}

var _ Source = (*LiveSource)(nil)

// NewLiveSource는 캡처 설정으로 LiveSource를 만든다. sink는 중간 오류(AUDIO_ERROR) 승격용(선택).
func NewLiveSource(cfg CaptureConfig, sink EventSink) *LiveSource {
	if cfg.CaptureRateHz <= 0 {
		cfg.CaptureRateHz = 48000
	}
	if cfg.Channels <= 0 {
		cfg.Channels = 1
	}
	if cfg.Dtype == "" {
		cfg.Dtype = "int16"
	}
	if cfg.BlockSize <= 0 {
		cfg.BlockSize = 1024
	}
	return &LiveSource{cfg: cfg}
}

// Start는 디바이스를 열고 캡처를 시작한다(비차단). 실패는 error(RunInput retry/backoff/AUDIO_FATAL이 흡수).
func (s *LiveSource) Start(onBlock func(pcm []float32, ts float64)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started {
		return fmt.Errorf("audio: LiveSource already started")
	}

	ctx, err := malgo.InitContext(nil, malgo.ContextConfig{}, nil)
	if err != nil {
		return fmt.Errorf("audio: capture InitContext: %w", err)
	}

	dc := malgo.DefaultDeviceConfig(malgo.Capture)
	dc.SampleRate = uint32(s.cfg.CaptureRateHz)
	dc.Capture.Channels = uint32(s.cfg.Channels)
	if s.cfg.Dtype == "float32" {
		dc.Capture.Format = malgo.FormatF32
	} else {
		dc.Capture.Format = malgo.FormatS16
	}
	dc.PeriodSizeInFrames = uint32(s.cfg.BlockSize)

	s.core = newCaptureCore(s.cfg)
	channels := s.cfg.Channels
	isF32 := s.cfg.Dtype == "float32"

	onData := func(_, in []byte, frameCount uint32) {
		// 캡처 콜백: non-blocking. 적응 후 onBlock(RingBuffer.Append; 복사·논블록).
		n := int(frameCount) * channels
		if n == 0 || len(in) == 0 {
			return
		}
		if isF32 {
			block := unsafe.Slice((*float32)(unsafe.Pointer(&in[0])), n)
			s.core.feedFloat32(block, onBlock)
		} else {
			block := unsafe.Slice((*int16)(unsafe.Pointer(&in[0])), n)
			s.core.feedInt16(block, onBlock)
		}
	}

	dev, err := malgo.InitDevice(ctx.Context, dc, malgo.DeviceCallbacks{Data: onData})
	if err != nil {
		ctx.Uninit()
		ctx.Free()
		return fmt.Errorf("audio: InitDevice: %w", err)
	}
	if err := dev.Start(); err != nil {
		dev.Uninit()
		ctx.Uninit()
		ctx.Free()
		return fmt.Errorf("audio: device Start: %w", err)
	}

	s.ctx = ctx
	s.device = dev
	s.started = true
	return nil
}

// Stop은 캡처를 멈추고 디바이스를 해제한다.
func (s *LiveSource) Stop() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.started {
		return nil
	}
	if s.device != nil {
		_ = s.device.Stop()
		s.device.Uninit()
		s.device = nil
	}
	if s.ctx != nil {
		s.ctx.Uninit()
		s.ctx.Free()
		s.ctx = nil
	}
	s.started = false
	return nil
}
