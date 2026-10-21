//go:build live

// LiveSource: 실시간 mic 캡처(malgo/miniaudio, CGO). build tag `live`에서만 컴파일.
// 빌드: CGO_ENABLED=1 go build -tags live ./...  (mac=CoreAudio, Linux=ALSA/PulseAudio)
// 디바이스 포맷을 captureCore(순수 Go 적응)로 16k mono float32로 흡수해 onBlock으로 넘긴다.
package audio

import (
	"fmt"
	"strings"
	"sync"
	"unsafe"

	"github.com/gen2brain/malgo"
)

// LiveSource는 miniaudio 캡처 소스다(sed.Source + audio.ErrSource 구현).
type LiveSource struct {
	cfg CaptureConfig

	mu       sync.Mutex
	ctx      *malgo.AllocatedContext
	device   *malgo.Device
	core     *captureCore // Start() 호출 간 유지 → stream_ts가 reopen 넘어 단조 증가(GD-028)
	started  bool
	stopping bool       // Stop()이 의도적으로 해제 중임을 표시 → onStop이 errCh로 오발행하지 않게
	errCh    chan error // 현재 세션 전용, 예기치 않은 디바이스 중단 시 최대 1회 전달(GD-027)
}

var _ Source = (*LiveSource)(nil)
var _ ErrSource = (*LiveSource)(nil)

// NewLiveSource는 캡처 설정으로 LiveSource를 만든다.
func NewLiveSource(cfg CaptureConfig) *LiveSource {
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
// 재호출(reopen)이면 리샘플러 상태만 새로 만들고 stream_ts 누적 카운터는 이어간다(GD-028).
func (s *LiveSource) Start(onBlock func(pcm []float32, ts float64)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started {
		return fmt.Errorf("audio: LiveSource already started")
	}

	backends, err := parseBackend(s.cfg.Backend)
	if err != nil {
		return err
	}
	ctx, err := malgo.InitContext(backends, malgo.ContextConfig{}, nil)
	if err != nil {
		return fmt.Errorf("audio: capture InitContext: %w", err)
	}

	dc := malgo.DefaultDeviceConfig(malgo.Capture)
	// --device: 이름으로 캡처 장치를 고른다(정확히 일치 우선, 없으면 대소문자 무시 부분 일치).
	// 비우면 백엔드 기본 장치. 못 찾으면 사용 가능한 이름 목록과 함께 실패(조용히 기본 장치로 가지 않는다).
	if s.cfg.Device != "" {
		id, derr := findCaptureDevice(ctx, s.cfg.Device)
		if derr != nil {
			ctx.Uninit()
			ctx.Free()
			return derr
		}
		dc.Capture.DeviceID = id
	}
	dc.SampleRate = uint32(s.cfg.CaptureRateHz)
	dc.Capture.Channels = uint32(s.cfg.Channels)
	if s.cfg.Dtype == "float32" {
		dc.Capture.Format = malgo.FormatF32
	} else {
		dc.Capture.Format = malgo.FormatS16
	}
	dc.PeriodSizeInFrames = uint32(s.cfg.BlockSize)

	if s.core == nil {
		s.core = newCaptureCore(s.cfg)
	} else {
		s.core.resetAdapter(s.cfg)
	}
	core := s.core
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
			core.feedFloat32(block, onBlock)
		} else {
			block := unsafe.Slice((*int16)(unsafe.Pointer(&in[0])), n)
			core.feedInt16(block, onBlock)
		}
	}

	errCh := make(chan error, 1)
	// onStop: malgo가 디바이스 중단 시 호출(의도적 Stop()과 디바이스 상실 모두 포함).
	// s.stopping이 true면 우리 Stop()이 부른 것이니 무시, 아니면 예기치 않은 상실로 승격.
	onStop := func() {
		s.mu.Lock()
		unexpected := !s.stopping
		s.mu.Unlock()
		if unexpected {
			device := s.cfg.Device
			select {
			case errCh <- fmt.Errorf("audio: device stopped unexpectedly (device=%q)", device):
			default:
			}
		}
	}

	dev, err := malgo.InitDevice(ctx.Context, dc, malgo.DeviceCallbacks{Data: onData, Stop: onStop})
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
	s.errCh = errCh
	s.stopping = false
	s.started = true
	return nil
}

// Err는 audio.ErrSource를 구현한다: 현재 세션에서 예기치 않은 디바이스 중단(언플러그 등)을
// RunInput의 재시도 루프로 전달한다(GD-027).
func (s *LiveSource) Err() <-chan error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.errCh
}

// Stop은 캡처를 멈추고 디바이스를 해제한다.
func (s *LiveSource) Stop() error {
	s.mu.Lock()
	if !s.started {
		s.mu.Unlock()
		return nil
	}
	s.stopping = true // onStop이 이 해제를 예기치 않은 중단으로 오인하지 않게
	dev := s.device
	ctx := s.ctx
	s.device = nil
	s.ctx = nil
	s.started = false
	s.mu.Unlock()

	if dev != nil {
		_ = dev.Stop()
		dev.Uninit()
	}
	if ctx != nil {
		ctx.Uninit()
		ctx.Free()
	}
	return nil
}

// parseBackend는 CaptureConfig.Backend를 miniaudio 백엔드 목록으로 바꾼다(""이면 nil = 자동).
func parseBackend(name string) ([]malgo.Backend, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", "auto":
		return nil, nil
	case "alsa":
		return []malgo.Backend{malgo.BackendAlsa}, nil
	case "pulse", "pulseaudio":
		return []malgo.Backend{malgo.BackendPulseaudio}, nil
	case "coreaudio":
		return []malgo.Backend{malgo.BackendCoreaudio}, nil
	}
	return nil, fmt.Errorf("audio: unknown capture backend %q (auto|alsa|pulseaudio|coreaudio)", name)
}

// findCaptureDevice는 이름으로 캡처 장치 ID를 찾는다.
func findCaptureDevice(ctx *malgo.AllocatedContext, want string) (unsafe.Pointer, error) {
	infos, err := ctx.Devices(malgo.Capture)
	if err != nil {
		return nil, fmt.Errorf("audio: list capture devices: %w", err)
	}
	var names []string
	pick := -1
	for i := range infos {
		n := infos[i].Name()
		names = append(names, n)
		if n == want {
			pick = i
			break
		}
		if pick < 0 && strings.Contains(strings.ToLower(n), strings.ToLower(want)) {
			pick = i
		}
	}
	if pick < 0 {
		return nil, fmt.Errorf("audio: capture device %q not found; available: %q", want, names)
	}
	return infos[pick].ID.Pointer(), nil
}
