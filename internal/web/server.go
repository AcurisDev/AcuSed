package web

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"net"
	"net/http"
	"path/filepath"
	"regexp"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/acurisdev/acused/internal/segment"
)

//go:embed static/index.html
var indexHTML []byte

// 페이지는 기본적으로 "SIREN_SERVED = false"(파일로 열면 시뮬레이션). 이 서버가 줄 때만 true로 바꿔
// 같은 주소의 /ws에 붙고, 연결이 끊겨도 가짜 데이터로 넘어가지 않고 재연결만 시도하게 한다.
var servedHTML = bytes.Replace(indexHTML, []byte("window.SIREN_SERVED = false"), []byte("window.SIREN_SERVED = true"), 1)

// segName은 Segment Extractor 파일명(<prefix>_<startMs 9자리>_<endMs 9자리>[_n].wav, GD-037)만 허용한다.
// 경로 구분자·".."가 들어갈 수 없어 segment 디렉터리 밖은 읽을 수 없다.
var segName = regexp.MustCompile(`^[A-Za-z0-9-]+_[0-9]{9}_[0-9]{9}(_[0-9]+)?\.wav$`)

const (
	writeTimeout = 5 * time.Second
	closeGrace   = 500 * time.Millisecond
)

// Config는 웹 모니터 설정이다.
type Config struct {
	Addr string // 예: ":8080". 모든 인터페이스에서 받는다 — 같은 네트워크의 브라우저가 접속한다.
	// ServeAudio면 SegmentDir의 발화 WAV를 /segments/<file>로 제공한다(기본 off: 집 안 대화가
	// 밖으로 나가는 경로라 명시적으로 켤 때만 — Docs/Plan/05 프라이버시 경계).
	ServeAudio bool
	SegmentDir string
	// Live가 있으면 /audio로 원음(받은 그대로의 PCM)을 흘린다(GD-101, 기본 없음 — 마이크가 그대로 나가는 경로).
	Live *LiveAudio
}

// Server는 화면(/)·실시간 스트림(/ws)·발화 WAV(/segments/)를 제공한다.
type Server struct {
	hub  *Hub
	cfg  Config
	srv  *http.Server
	ln   net.Listener
	done chan struct{}
	once sync.Once
	wg   sync.WaitGroup // 열린 WebSocket 핸들러
	serr chan error
}

// NewServer는 서버를 만든다(아직 듣지 않는다).
func NewServer(hub *Hub, cfg Config) *Server {
	s := &Server{hub: hub, cfg: cfg, done: make(chan struct{}), serr: make(chan error, 1)}
	s.srv = &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 5 * time.Second}
	return s
}

// Handler는 라우팅이다(테스트에서 httptest로 직접 쓴다).
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleIndex)
	mux.HandleFunc("/ws", s.handleWS)
	mux.HandleFunc("/segments/", s.handleSegment)
	mux.HandleFunc("/audio", s.handleAudio)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok\n")) })
	return mux
}

// Start는 포트를 열고 백그라운드로 서비스한다. 포트 충돌 등은 여기서 바로 에러로 돌려준다(→ setup 오류).
func (s *Server) Start() error {
	ln, err := net.Listen("tcp", s.cfg.Addr)
	if err != nil {
		return err
	}
	s.ln = ln
	go func() {
		err := s.srv.Serve(ln)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		s.serr <- err
	}()
	return nil
}

// Addr는 실제로 열린 주소다(":0"으로 열었을 때 포트 확인용).
func (s *Server) Addr() string {
	if s.ln == nil {
		return ""
	}
	return s.ln.Addr().String()
}

// Shutdown은 graceful 종료다: 브라우저에 "서버 종료(1001)"를 알리고 연결을 닫는다. 강제 종료 없음.
// WebSocket은 hijack된 연결이라 http.Server.Shutdown이 기다려 주지 않으므로 done 채널로 직접 닫는다.
func (s *Server) Shutdown(ctx context.Context) error {
	s.once.Do(func() { close(s.done) })
	err := s.srv.Shutdown(ctx)
	waited := make(chan struct{})
	go func() { s.wg.Wait(); close(waited) }()
	select {
	case <-waited:
	case <-ctx.Done():
	}
	if s.ln != nil {
		select {
		case serr := <-s.serr:
			if err == nil {
				err = serr
			}
		case <-ctx.Done():
		}
	}
	return err
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(servedHTML)
}

func (s *Server) handleSegment(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Path[len("/segments/"):]
	if !s.cfg.ServeAudio || s.cfg.SegmentDir == "" || !segName.MatchString(name) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "audio/wav")
	http.ServeFile(w, r, filepath.Join(s.cfg.SegmentDir, name))
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	select {
	case <-s.done:
		http.Error(w, "shutting down", http.StatusServiceUnavailable)
		return
	default:
	}
	// 읽기 전용 스트림이고 쿠키·인증이 없어 Origin을 묻지 않는다(파일로 연 페이지가 ?ws=로 붙는 경우 포함).
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	s.wg.Add(1)
	defer s.wg.Done()
	defer c.CloseNow()

	cl, snapshot := s.hub.subscribe()
	defer s.hub.unsubscribe(cl)

	// 브라우저가 보내는 건 없다. CloseRead가 제어 프레임(ping/close)만 처리하고, 끊기면 ctx를 취소한다.
	ctx := c.CloseRead(context.Background())
	write := func(b []byte) error {
		wctx, cancel := context.WithTimeout(ctx, writeTimeout)
		defer cancel()
		return c.Write(wctx, websocket.MessageText, b)
	}
	if write(snapshot) != nil {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.done:
			// Close는 닫기 프레임을 보낸 뒤 상대의 응답을 최대 5초 기다린다. 종료를 그만큼 끌지 않도록
			// 짧게만 기다리고 나머지는 defer CloseNow로 끊는다(브라우저는 이미 1001을 받았다).
			closed := make(chan struct{})
			go func() { _ = c.Close(websocket.StatusGoingAway, "server shutdown"); close(closed) }()
			select {
			case <-closed:
			case <-time.After(closeGrace):
			}
			return
		case b := <-cl.ch:
			// 쓰기가 writeTimeout을 넘기면(멈춘 브라우저) 연결을 끊는다. 허브 쪽은 이미 DROP_OLD라 무관.
			if write(b) != nil {
				return
			}
		}
	}
}

// SegmentNotifier는 기존 Notifier(collector·ZeroMQ)에 알린 뒤 같은 세그먼트를 화면에도 보낸다.
type SegmentNotifier struct {
	inner      segment.Notifier
	hub        *Hub
	serveAudio bool
}

// NewSegmentNotifier는 inner를 감싼다. inner가 nil이면 화면에만 보낸다.
func NewSegmentNotifier(inner segment.Notifier, hub *Hub, serveAudio bool) *SegmentNotifier {
	return &SegmentNotifier{inner: inner, hub: hub, serveAudio: serveAudio}
}

// Notify는 inner 결과를 그대로 돌려준다(화면 전송은 실패가 없고 블록하지 않는다).
func (n *SegmentNotifier) Notify(f segment.SegmentFile) error {
	var err error
	if n.inner != nil {
		err = n.inner.Notify(f)
	}
	n.hub.Publish(NewSegment(f, n.serveAudio))
	return err
}

// Close는 inner를 닫는다.
func (n *SegmentNotifier) Close() error {
	if n.inner != nil {
		return n.inner.Close()
	}
	return nil
}
