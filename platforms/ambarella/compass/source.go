package compass

import (
	"fmt"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"github.com/acurisdev/acused/internal/audio"
)

// Config는 compass_audio 입력 설정이다.
type Config struct {
	Name  string  // ipnc 로그에 보이는 플러그인 이름(빈 값이면 "acused")
	Rate  int     // PCM 속도: 16000(엔진과 같아 리샘플 없음 — 플랫폼 설정 기본값) | 8000 | 48000 | 0(카메라 캡처 속도, SDK와 같은 뜻)
	Mono  string  // "mix"(기본) | "left" | "off"
	Queue int     // 라이브러리가 쥐는 청크 수(0 = SDK 기본 32, 최대 256)
	Gain  float64 // 16k 변환 뒤 소프트웨어 게인(audio.CaptureConfig.Gain과 같은 뜻)
	// 게인 전 고역통과 Hz(0 = 끔)와 피크 리미터 — audio.CaptureConfig.HighpassHz·Limiter와 같은 뜻(GD-102).
	HighpassHz float64
	Limiter    bool

	// FirstChunkTimeout: 열고 나서 이 시간 안에 첫 청크가 없으면 Err()(기본 5초 — SDK 예제와 같음).
	FirstChunkTimeout time.Duration
	// StallTimeout: 청크가 오다가 이 시간 동안 끊기면 Err()(기본 3초 — 정상은 100 ms 간격).
	// 카메라 오디오 설정 저장 중의 짧은 SUSPENDED는 이보다 짧다.
	StallTimeout time.Duration
	// MaxGapFill: 빠진 청크를 무음으로 채우는 최대 길이(기본 3초 = SDK 기본 큐 길이).
	MaxGapFill time.Duration
}

const pollMs = 200 // acquire 대기 — 종료 신호를 이 간격으로 본다

// Source는 compass_audio에서 PCM을 받아 16k mono float32로 엔진에 넘긴다(audio.Source + audio.ErrSource).
//
// 핸들은 루프 goroutine이 열고 닫는다(SDK: close한 핸들을 다시 부르면 안 된다 → Stop은 신호만 주고 루프가
// pollMs 안에 스스로 닫는다). 연결·재연결은 라이브러리가 뒤에서 하므로 NOT_CONNECTED·SUSPENDED·TIMEOUT은
// 기다린다. 첫 청크가 FirstChunkTimeout 안에 안 오거나 StallTimeout 동안 끊기면 Err()로 알려 RunInput의
// 재시도 경로(AUDIO_ERROR·backoff·Start 재호출)로 넘긴다.
type Source struct {
	cfg  Config
	open opener

	mu       sync.Mutex
	st       *stream // Start 간 유지 → stream_ts 단조(GD-028)
	started  bool
	stop     chan struct{}
	done     chan struct{}
	errCh    chan error
	fallback atomic.Bool                          // REFUSED로 rate 0(카메라 속도)으로 바꿨다 — 이후 Start에도 유지
	tap      atomic.Pointer[func(audio.RawChunk)] // 변환 전 원음 엿보기(웹 원음 듣기 등) — nil이면 끔
}

var _ audio.Source = (*Source)(nil)
var _ audio.ErrSource = (*Source)(nil)
var _ audio.RawTapper = (*Source)(nil)

// SetRawTap은 SDK가 준 청크를 **받은 그대로**(게인·변환 전 S16LE) tap으로도 넘긴다. nil이면 끈다.
// tap은 받기 goroutine에서 불리므로 빨리 돌아와야 한다(웹 모니터는 복사 후 DROP_OLD 큐에 넣는다).
func (s *Source) SetRawTap(tap func(audio.RawChunk)) {
	if tap == nil {
		s.tap.Store(nil)
		return
	}
	s.tap.Store(&tap)
}

// New는 compass_audio 입력을 만든다. -tags compass 없이 빌드했으면 Start가 오류를 낸다.
func New(cfg Config) (*Source, error) {
	return newSource(cfg, openClient)
}

func newSource(cfg Config, open opener) (*Source, error) {
	if cfg.Name == "" {
		cfg.Name = "acused"
	}
	switch cfg.Rate {
	case 0, 8000, 16000, 48000:
	default:
		return nil, fmt.Errorf("compass: rate %d (0 | 8000 | 16000 | 48000)", cfg.Rate)
	}
	if cfg.Mono == "" {
		cfg.Mono = "mix"
	}
	if _, err := monoMode(cfg.Mono); err != nil {
		return nil, err
	}
	if cfg.Queue < 0 || cfg.Queue > queueMax {
		return nil, fmt.Errorf("compass: queue %d (0..%d)", cfg.Queue, queueMax)
	}
	if cfg.FirstChunkTimeout <= 0 {
		cfg.FirstChunkTimeout = 5 * time.Second
	}
	if cfg.StallTimeout <= 0 {
		cfg.StallTimeout = 3 * time.Second
	}
	if cfg.MaxGapFill <= 0 {
		cfg.MaxGapFill = 3 * time.Second
	}
	return &Source{cfg: cfg, open: open, st: newStream(audio.CaptureConfig{Gain: cfg.Gain, HighpassHz: cfg.HighpassHz, Limiter: cfg.Limiter}, int(cfg.MaxGapFill/(100*time.Millisecond)))}, nil
}

func monoMode(s string) (int, error) {
	switch s {
	case "mix":
		return monoMix, nil
	case "left":
		return monoLeft, nil
	case "off":
		return monoOff, nil
	}
	return 0, fmt.Errorf("compass: mono %q (mix | left | off)", s)
}

func (s *Source) opts() openOpts {
	m, _ := monoMode(s.cfg.Mono)
	rate := s.cfg.Rate
	if s.fallback.Load() {
		rate = 0
	}
	return openOpts{name: s.cfg.Name, rate: rate, mono: m, queue: s.cfg.Queue}
}

// Start는 핸들을 열고 받기 goroutine을 띄운 뒤 바로 반환한다(비차단 — 연결은 라이브러리가 뒤에서 한다).
func (s *Source) Start(onBlock func(pcm []float32, ts float64)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started {
		return fmt.Errorf("compass: source already started")
	}
	cl, err := s.open(s.opts())
	if err != nil {
		return fmt.Errorf("compass: audio open: %w", err)
	}
	s.st.newHandle()
	s.stop = make(chan struct{})
	s.done = make(chan struct{})
	s.errCh = make(chan error, 1)
	s.started = true
	go s.loop(cl, onBlock, s.stop, s.done, s.errCh)
	return nil
}

// Err는 현재 세션의 예기치 않은 중단(첫 청크 없음·끊김·치명 오류)을 최대 1회 전달한다.
func (s *Source) Err() <-chan error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.errCh
}

// Stop은 받기를 멈추고 핸들이 닫히기를 기다린다(최대 약 pollMs).
func (s *Source) Stop() error {
	s.mu.Lock()
	if !s.started {
		s.mu.Unlock()
		return nil
	}
	s.started = false
	stop, done := s.stop, s.done
	s.mu.Unlock()
	close(stop)
	<-done
	return nil
}

func (s *Source) loop(cl client, onBlock func(pcm []float32, ts float64), stop, done chan struct{}, errCh chan error) {
	defer close(done)
	report := func(err error) {
		select {
		case errCh <- err:
		default:
		}
	}
	var buf []int16
	streaming := false
	deadline := time.Now().Add(s.cfg.FirstChunkTimeout)
	lastLog := time.Now()
	for {
		select {
		case <-stop:
			cl.close()
			s.logStats("stopped")
			return
		default:
		}
		c, err := cl.acquire(pollMs, buf)
		if err != nil {
			code := errCode(err)
			switch {
			case code == codeRefused && s.opts().rate != 0:
				// 카메라가 요청 속도를 주지 않는다(캡처 속도가 그보다 낮거나 나누어떨어지지 않음 — ipnc는 올려 주지 않는다).
				// 카메라 캡처 속도로 다시 열고 엔진 쪽 적응기(audio.Capture)가 16k로 바꾼다.
				log.Printf("acused: compass: %d Hz 거부(%v) — 카메라 캡처 속도(rate 0)로 다시 연다", s.cfg.Rate, err)
				cl.close()
				s.fallback.Store(true)
				ncl, oerr := s.open(s.opts())
				if oerr != nil {
					report(fmt.Errorf("compass: audio reopen(rate 0): %w", oerr))
					return
				}
				cl, deadline = ncl, time.Now().Add(s.cfg.FirstChunkTimeout)
				s.st.newHandle()
				continue
			case code == codeVersion || code == codeInval:
				cl.close()
				report(fmt.Errorf("compass: audio: %w — 카메라 펌웨어와 SDK(libcompass 1.3)가 맞지 않는다", err))
				return
			}
			if time.Now().After(deadline) {
				cl.close()
				if streaming {
					report(fmt.Errorf("compass: audio %v 동안 청크 없음: %w", s.cfg.StallTimeout, err))
				} else {
					report(fmt.Errorf("compass: audio %v 안에 첫 청크 없음(Compass audio 서비스·libcompass 1.3 펌웨어인지 확인): %w%s",
						s.cfg.FirstChunkTimeout, err, s.connHint(cl)))
				}
				return
			}
			continue
		}
		buf = c.pcm[:cap(c.pcm)]
		deadline = time.Now().Add(s.cfg.StallTimeout)
		if tp := s.tap.Load(); tp != nil {
			(*tp)(audio.RawChunk{
				PCM: c.pcm[:c.frames*c.channels], Frames: c.frames, Rate: c.rate, Channels: c.channels,
				Seq: c.seq, Flags: c.flags, Generation: c.generation, TsMonoNs: c.tsMonoNs,
			})
		}
		ev := s.st.push(c, onBlock)
		switch {
		case !streaming:
			s.logFirst(cl, c)
		case ev.reset:
			log.Printf("acused: compass: 캡처 재시작(generation %d → %d, %d Hz %dch) — 카메라 오디오 설정이 바뀌었다",
				ev.oldGen, c.generation, c.rate, c.channels)
		}
		if ev.missed > 0 && time.Since(lastLog) > 10*time.Second {
			lastLog = time.Now()
			log.Printf("acused: compass: 청크 %d개 빠짐(무음 %d개 채움) — 누적 빠짐 %d / 받음 %d",
				ev.missed, ev.filled, s.st.stats.gapChunks, s.st.stats.chunks)
		}
		streaming = true
	}
}

func (s *Source) logFirst(cl client, c chunk) {
	msg := fmt.Sprintf("acused: compass: 오디오 받는 중 — PCM %d Hz %dch, %d frames/청크, generation %d",
		c.rate, c.channels, c.frames, c.generation)
	if in, err := cl.info(); err == nil {
		msg += fmt.Sprintf(" (카메라 캡처 %d Hz, 제공 %s, 입력 %s)", in.deviceRate, ratesString(in.rates), inputName(in.input))
	}
	log.Print(msg)
}

func (s *Source) connHint(cl client) string {
	in, err := cl.info()
	if err != nil || in.connErr == codeOK {
		return ""
	}
	return fmt.Sprintf(" [연결 상태: %s]", codeName(in.connErr))
}

func (s *Source) logStats(why string) {
	st := s.st.stats
	if st.chunks == 0 {
		return
	}
	log.Printf("acused: compass: %s — 받음 %d, 빠짐 %d(무음 채움 %d), GAP 플래그 %d, 재시작 %d, stream_ts %.1fs",
		why, st.chunks, st.gapChunks, st.filledChunks, st.gapFlags, st.resets, s.st.streamTS())
}
