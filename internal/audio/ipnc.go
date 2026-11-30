package audio

// IpncSource: CCTV 제품 보드(CV72, CPRO 펌웨어)의 카메라 앱 ipnc가 플러그인에 나눠 주는 오디오를 받는 소스.
//
// 왜 필요한가(history 034): 제품 보드에서는 ipnc가 마이크(hw:0,2)를 혼자 열고, 스피커와 snd_pcm_link로
// 묶어 쓴다 → 엔진이 ALSA로 같은 장치를 열 수 없고, dsnoop 공유도 link 미지원(ENOSYS)으로 ipnc가 실패한다.
// 대신 ipnc는 플러그인용 TCP 포트(/tmp/plugin/port.conf의 AUDIO=60001, 127.0.0.1)로 인코딩된 오디오를 흘린다.
//
// 와이어 형식(2026-11-04 실측, 문서 없음 — 리틀엔디언 u32 16개 = 64바이트 헤더):
//
//	w0  패킷 전체 길이(헤더 포함). 접속 직후 64바이트짜리 안내 패킷 1개(소리 없음) → 이후 소리 패킷.
//	w7  소리 바이트 수      w8  샘플 수      w9  샘플레이트      w11 샘플당 비트(G.711=8, AAC=32)
//	w12 초(보드 가동 시간)  w14 나노초
//	소리 = 헤더 바로 뒤 w7 바이트. 나머지는 0으로 채움(고정 크기 버퍼, G.711 8k에서 3664바이트/100ms).
//
// 지원 형식: 웹 설정 Codec=G.711 ulaw, Sample rate=8,000Hz(제품 기본값). AAC(w11=32)는 거부한다 —
// ipnc의 ALSA 캡처가 어차피 8kHz 고정이라 AAC 16k도 8k를 늘린 것뿐이다(실측). µ-law와 A-law는
// 헤더로 구별되지 않아(둘 다 8비트) µ-law로 가정한다.
//
// stream_ts는 LiveSource와 같은 captureCore(출력 샘플 카운트 기반, GD-026)로 만든다. 재접속해도
// 카운터는 이어진다(GD-028). 연결 끊김·멈춤(ReadTimeout 동안 소리 없음)·형식 불일치는 Err()로 알려
// RunInput의 재시도 경로(AUDIO_ERROR·backoff·Start 재호출)로 흡수된다.

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"
)

// IpncDefaultAddr는 ipnc 플러그인 오디오 포트 기본 주소다(port.conf AUDIO=60001, 루프백 전용).
const IpncDefaultAddr = "127.0.0.1:60001"

const (
	ipncHeaderSize = 64
	ipncMaxPacket  = 64 * 1024 // 실측 3664. 이보다 크면 형식을 잘못 읽은 것으로 본다.
)

// IpncConfig는 IpncSource 설정이다.
type IpncConfig struct {
	Addr        string        // 기본 IpncDefaultAddr
	DialTimeout time.Duration // 기본 3초
	ReadTimeout time.Duration // 이 시간 동안 소리 패킷이 없으면 멈춘 것으로 보고 Err() (기본 3초 — 정상은 100ms 간격)
	Gain        float64       // 적응 후 소프트웨어 게인(CaptureConfig.Gain과 같은 뜻)
	HighpassHz  float64       // 게인 전 고역통과(CaptureConfig.HighpassHz, 0 = 끔)
	Limiter     bool          // 하드 클리핑 대신 피크 리미터(CaptureConfig.Limiter)
}

// IpncSource는 ipnc 플러그인 오디오 포트에서 G.711 µ-law를 받아 16k mono float32로 넘긴다
// (Source + ErrSource 구현). 순수 Go — 빌드 태그·CGO 불필요.
type IpncSource struct {
	cfg IpncConfig

	mu       sync.Mutex
	conn     net.Conn
	core     *captureCore // Start 간 유지 → stream_ts 단조 증가(GD-028)
	coreRate int          // core를 만든 샘플레이트(바뀌면 적응기 재생성)
	started  bool
	stopping bool
	errCh    chan error
	done     chan struct{}
}

var _ Source = (*IpncSource)(nil)
var _ ErrSource = (*IpncSource)(nil)

// NewIpncSource는 IpncSource를 만든다.
func NewIpncSource(cfg IpncConfig) *IpncSource {
	if cfg.Addr == "" {
		cfg.Addr = IpncDefaultAddr
	}
	if cfg.DialTimeout <= 0 {
		cfg.DialTimeout = 3 * time.Second
	}
	if cfg.ReadTimeout <= 0 {
		cfg.ReadTimeout = 3 * time.Second
	}
	return &IpncSource{cfg: cfg}
}

// Start는 포트에 접속하고 읽기 goroutine을 띄운 뒤 바로 반환한다(비차단). 접속 실패는 error.
func (s *IpncSource) Start(onBlock func(pcm []float32, ts float64)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started {
		return fmt.Errorf("audio: IpncSource already started")
	}
	conn, err := net.DialTimeout("tcp", s.cfg.Addr, s.cfg.DialTimeout)
	if err != nil {
		return fmt.Errorf("audio: ipnc dial %s: %w", s.cfg.Addr, err)
	}
	s.conn = conn
	s.errCh = make(chan error, 1)
	s.done = make(chan struct{})
	s.stopping = false
	s.started = true
	go s.readLoop(conn, onBlock, s.errCh, s.done)
	return nil
}

// Err는 현재 세션에서 예기치 않은 중단(끊김·멈춤·형식 불일치)을 최대 1회 전달한다.
func (s *IpncSource) Err() <-chan error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.errCh
}

// Stop은 연결을 닫고 읽기 goroutine이 끝나기를 기다린다.
func (s *IpncSource) Stop() error {
	s.mu.Lock()
	if !s.started {
		s.mu.Unlock()
		return nil
	}
	s.stopping = true
	conn, done := s.conn, s.done
	s.conn = nil
	s.started = false
	s.mu.Unlock()

	_ = conn.Close() // 막힌 Read를 깨운다
	<-done
	return nil
}

func (s *IpncSource) readLoop(conn net.Conn, onBlock func(pcm []float32, ts float64), errCh chan error, done chan struct{}) {
	defer close(done)
	err := s.pump(conn, onBlock)
	s.mu.Lock()
	unexpected := !s.stopping
	s.mu.Unlock()
	if unexpected {
		select {
		case errCh <- err:
		default:
		}
		_ = conn.Close()
	}
}

// pump는 패킷을 읽어 소리를 onBlock으로 넘긴다. 반환은 항상 non-nil(끝난 이유).
func (s *IpncSource) pump(conn net.Conn, onBlock func(pcm []float32, ts float64)) error {
	hdr := make([]byte, ipncHeaderSize)
	body := make([]byte, 0, 4096)
	pcm := make([]int16, 0, 1024)
	for {
		if err := conn.SetReadDeadline(time.Now().Add(s.cfg.ReadTimeout)); err != nil {
			return fmt.Errorf("audio: ipnc set deadline: %w", err)
		}
		if _, err := io.ReadFull(conn, hdr); err != nil {
			return ipncReadErr(err, s.cfg.ReadTimeout)
		}
		h, err := parseIpncHeader(hdr)
		if err != nil {
			return err
		}
		rest := int(h.length) - ipncHeaderSize
		if cap(body) < rest {
			body = make([]byte, 0, rest)
		}
		body = body[:rest]
		if _, err := io.ReadFull(conn, body); err != nil {
			return ipncReadErr(err, s.cfg.ReadTimeout)
		}
		if h.payload == 0 { // 접속 직후 안내 패킷
			continue
		}
		if h.bits != 8 {
			return fmt.Errorf("audio: ipnc 오디오가 G.711이 아님(bits=%d rate=%d) — 카메라 웹 설정 Codec=G.711 ulaw · 8,000Hz로", h.bits, h.rate)
		}
		if int(h.payload) > rest || h.rate == 0 {
			return fmt.Errorf("audio: ipnc 패킷 형식 이상(len=%d payload=%d rate=%d)", h.length, h.payload, h.rate)
		}
		s.ensureCore(int(h.rate))
		pcm = pcm[:0]
		for _, u := range body[:h.payload] {
			pcm = append(pcm, ulawTable[u])
		}
		s.core.feedInt16(pcm, onBlock)
	}
}

// ensureCore는 첫 소리 패킷(또는 샘플레이트 변경) 때 적응기를 만든다. readLoop goroutine 전용.
func (s *IpncSource) ensureCore(rate int) {
	if s.core != nil && s.coreRate == rate {
		return
	}
	cc := CaptureConfig{CaptureRateHz: rate, Channels: 1, Dtype: "int16", Gain: s.cfg.Gain, HighpassHz: s.cfg.HighpassHz, Limiter: s.cfg.Limiter}
	if s.core == nil {
		s.core = newCaptureCore(cc)
	} else {
		s.core.resetAdapter(cc) // stream_ts 카운터는 유지
	}
	s.coreRate = rate
}

func ipncReadErr(err error, timeout time.Duration) error {
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return fmt.Errorf("audio: ipnc %v 동안 오디오 없음(카메라 오디오 꺼짐/코덱 변경?): %w", timeout, err)
	}
	return fmt.Errorf("audio: ipnc 연결 끊김: %w", err)
}

type ipncHeader struct {
	length, payload, samples, rate, bits uint32
}

func parseIpncHeader(b []byte) (ipncHeader, error) {
	w := func(i int) uint32 { return binary.LittleEndian.Uint32(b[i*4:]) }
	h := ipncHeader{length: w(0), payload: w(7), samples: w(8), rate: w(9), bits: w(11)}
	if h.length < ipncHeaderSize || h.length > ipncMaxPacket {
		return h, fmt.Errorf("audio: ipnc 패킷 길이 이상(%d) — 형식이 바뀌었거나 다른 포트", h.length)
	}
	return h, nil
}

// ulawTable은 G.711 µ-law → 선형 PCM16 표다(ITU-T G.711, Sun g711.c ulaw2linear와 같은 식).
var ulawTable = func() (t [256]int16) {
	for i := range t {
		u := ^byte(i)
		v := (int(u&0x0f) << 3) + 0x84
		v <<= (u & 0x70) >> 4
		if u&0x80 != 0 {
			t[i] = int16(0x84 - v)
		} else {
			t[i] = int16(v - 0x84)
		}
	}
	return
}()
