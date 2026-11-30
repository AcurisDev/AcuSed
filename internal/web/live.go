package web

// 원음 듣기(GD-101): 입력 장치·SDK가 준 PCM을 **받은 그대로**(게인·변환 전 S16LE) 바이너리 WebSocket(/audio)으로
// 흘린다. 어떤 품질·크기로 들어오는지 귀와 숫자로 확인하는 진단용이다. 엔진 JSON 스트림(/ws)과 분리해,
// 듣는 브라우저가 없으면 아무 일도 하지 않고(인코딩도 안 함), 있으면 브라우저마다 bounded 큐 + DROP_OLD.
//
// 프레임(리틀엔디언) = 헤더 32바이트 + PCM:
//
//	0  "ACA1"        magic
//	4  u32 rate      Hz
//	8  u16 channels
//	10 u16 flags     0x1 = GAP(앞 청크가 빠졌음)
//	12 u32 seq       장치·SDK 청크 번호
//	16 u32 generation
//	20 u32 frames    채널당 샘플 수
//	24 u64 ts_mono_ns 장치 쪽 첫 샘플 시각(없으면 0)
//	32 S16LE interleaved PCM (frames*channels*2 바이트)
//
// 개인정보: 카메라 마이크가 그대로 밖으로 나가는 경로다. 설정 output.web.live_audio로 명시적으로 켤 때만 제공한다
// (기본 꺼짐, 꺼져 있으면 /audio는 404).

import (
	"context"
	"encoding/binary"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/acurisdev/acused/internal/audio"
)

const (
	liveHeaderSize = 32
	// liveClientBuffer는 브라우저 1개당 대기 청크 수다(100 ms 청크면 3.2초). 넘치면 가장 오래된 것을 버린다.
	liveClientBuffer = 32
)

var liveMagic = [4]byte{'A', 'C', 'A', '1'}

// EncodeLiveFrame은 RawChunk 하나를 /audio 프레임으로 만든다(새 슬라이스 — 원본 PCM은 붙잡지 않는다).
func EncodeLiveFrame(c audio.RawChunk) []byte {
	n := c.Frames * c.Channels
	if n > len(c.PCM) {
		n = len(c.PCM)
	}
	b := make([]byte, liveHeaderSize+2*n)
	copy(b[0:4], liveMagic[:])
	le := binary.LittleEndian
	le.PutUint32(b[4:], uint32(c.Rate))
	le.PutUint16(b[8:], uint16(c.Channels))
	le.PutUint16(b[10:], uint16(c.Flags))
	le.PutUint32(b[12:], c.Seq)
	le.PutUint32(b[16:], c.Generation)
	if c.Channels > 0 {
		le.PutUint32(b[20:], uint32(n/c.Channels))
	}
	le.PutUint64(b[24:], c.TsMonoNs)
	for i, v := range c.PCM[:n] {
		le.PutUint16(b[liveHeaderSize+2*i:], uint16(v))
	}
	return b
}

// LiveAudio는 원음 프레임을 듣는 브라우저들에 나눠 준다. 모든 메서드는 goroutine-safe다.
type LiveAudio struct {
	mu        sync.Mutex
	listeners map[*liveClient]struct{}
	n         atomic.Int32 // 듣는 브라우저 수 — 0이면 Publish가 곧바로 돌아온다(인코딩 안 함)
	dropped   atomic.Uint64
}

type liveClient struct{ ch chan []byte }

// NewLiveAudio는 빈 방송기를 만든다.
func NewLiveAudio() *LiveAudio { return &LiveAudio{listeners: map[*liveClient]struct{}{}} }

// Listeners는 듣는 브라우저 수다.
func (l *LiveAudio) Listeners() int { return int(l.n.Load()) }

// Dropped는 느린 브라우저 때문에 버린 청크 수다.
func (l *LiveAudio) Dropped() uint64 { return l.dropped.Load() }

// Publish는 청크를 듣는 모든 브라우저에 보낸다. 절대 블록하지 않는다(가득 찬 브라우저는 가장 오래된 청크를 버린다).
func (l *LiveAudio) Publish(c audio.RawChunk) {
	if l.n.Load() == 0 {
		return
	}
	b := EncodeLiveFrame(c)
	l.mu.Lock()
	defer l.mu.Unlock()
	for lc := range l.listeners {
		for {
			select {
			case lc.ch <- b:
			default:
				select { // 가득 참 → 가장 오래된 것 하나 버리고 다시
				case <-lc.ch:
					l.dropped.Add(1)
				default:
				}
				continue
			}
			break
		}
	}
}

func (l *LiveAudio) subscribe() *liveClient {
	lc := &liveClient{ch: make(chan []byte, liveClientBuffer)}
	l.mu.Lock()
	l.listeners[lc] = struct{}{}
	l.n.Store(int32(len(l.listeners)))
	l.mu.Unlock()
	return lc
}

func (l *LiveAudio) unsubscribe(lc *liveClient) {
	l.mu.Lock()
	delete(l.listeners, lc)
	l.n.Store(int32(len(l.listeners)))
	l.mu.Unlock()
}

// handleAudio는 /audio — 원음 바이너리 스트림이다. 설정으로 켜지 않았으면 404.
func (s *Server) handleAudio(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Live == nil {
		http.NotFound(w, r)
		return
	}
	select {
	case <-s.done:
		http.Error(w, "shutting down", http.StatusServiceUnavailable)
		return
	default:
	}
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	s.wg.Add(1)
	defer s.wg.Done()
	defer c.CloseNow()

	lc := s.cfg.Live.subscribe()
	defer s.cfg.Live.unsubscribe(lc)
	ctx := c.CloseRead(context.Background()) // 브라우저가 보내는 건 없다(Stop = 연결 닫기)
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.done:
			closed := make(chan struct{})
			go func() { _ = c.Close(websocket.StatusGoingAway, "server shutdown"); close(closed) }()
			select {
			case <-closed:
			case <-time.After(closeGrace):
			}
			return
		case b := <-lc.ch:
			wctx, cancel := context.WithTimeout(ctx, writeTimeout)
			err := c.Write(wctx, websocket.MessageBinary, b)
			cancel()
			if err != nil {
				return
			}
		}
	}
}
