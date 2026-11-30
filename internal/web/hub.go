package web

import (
	"encoding/json"
	"sync"
	"sync/atomic"
	"time"

	"github.com/acurisdev/acused/internal/msg"
)

const (
	// clientBuffer는 브라우저 1개당 대기 프레임 수다. 0.48초 hop에 프레임 3~4개라 약 30초 분량.
	clientBuffer = 256
	// historyEvents는 새로 접속한 브라우저에 다시 보내는 최근 이벤트(class_event·severity_change·asr_result·segment) 수다.
	historyEvents = 200
	// historyLevels는 다시 보내는 audio_level 수다(0.48초 × 130 ≈ 62초 = 화면 음량 그래프 폭).
	historyLevels = 130
)

// Hub은 메시지를 JSON으로 한 번 직렬화해 모든 브라우저에 나눠 준다. 모든 메서드는 goroutine-safe다.
// Publish는 OnEvent(직렬화 호출)·OnSedScore(SED goroutine)·OnAsrStatus(ASR goroutine)에서 동시에 불린다.
type Hub struct {
	device, meta string
	now          func() time.Time
	liveAudio    atomic.Bool // hello에 "원음 듣기 가능"을 싣는다

	mu      sync.Mutex
	clients map[*client]struct{}
	events  [][]byte
	levels  [][]byte
	// 최신값만 의미 있는 프레임 메시지: 새 브라우저가 첫 화면을 바로 채우도록 마지막 것만 보관한다.
	lastScores, lastStatus, lastAsr, lastStats []byte
	lastTs                                     float64

	dropped atomic.Uint64
}

type client struct{ ch chan []byte }

// NewHub은 허브를 만든다. device·meta는 화면 머리글에 표시된다.
func NewHub(device, meta string) *Hub {
	return &Hub{device: device, meta: meta, now: time.Now, clients: map[*client]struct{}{}}
}

// SetLiveAudio는 새로 접속하는 브라우저에 원음 듣기(/audio) 가능 여부를 알린다.
func (h *Hub) SetLiveAudio(on bool) { h.liveAudio.Store(on) }

// Dropped는 느린 브라우저 때문에 버린 프레임 수다(관측용).
func (h *Hub) Dropped() uint64 { return h.dropped.Load() }

// Clients는 접속 중인 브라우저 수다.
func (h *Hub) Clients() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.clients)
}

// Publish는 메시지를 모든 브라우저에 보낸다. 절대 블록하지 않는다(가득 찬 브라우저는 가장 오래된 프레임을 버린다).
// 모르는 타입은 무시한다(sed_score 원본 등 — 521개 점수는 화면에 쓰지 않는다).
func (h *Hub) Publish(v any) {
	kind, ts, ok := classify(v)
	if !ok {
		return
	}
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if ts > h.lastTs {
		h.lastTs = ts
	}
	switch kind {
	case kindEvent:
		h.events = appendCapped(h.events, b, historyEvents)
		// NORMAL로 내려가면 이전 severity_status는 낡은 값이다(NORMAL일 땐 status가 발행되지 않는다).
		if sc, ok := v.(msg.SeverityChange); ok && sc.NewLevel == "NORMAL" {
			h.lastStatus = nil
		}
	case kindLevel:
		h.levels = appendCapped(h.levels, b, historyLevels)
	case kindScores:
		h.lastScores = b
	case kindStatus:
		h.lastStatus = b
	case kindAsr:
		h.lastAsr = b
	case kindStats:
		h.lastStats = b
	}
	for c := range h.clients {
		h.sendLocked(c, b)
	}
}

// sendLocked는 DROP_OLD로 넣는다: 가득 차면 가장 오래된 것을 하나 빼고 넣는다. h.mu 보유 중 호출.
// 같은 브라우저에 넣는 쪽은 언제나 h.mu 아래라 "빼고-넣기"가 다른 Publish와 섞이지 않는다.
func (h *Hub) sendLocked(c *client, b []byte) {
	select {
	case c.ch <- b:
		return
	default:
	}
	select {
	case <-c.ch:
		h.dropped.Add(1)
	default:
	}
	select {
	case c.ch <- b:
	default:
		h.dropped.Add(1)
	}
}

// subscribe는 브라우저를 등록하고, 첫 화면을 채울 스냅샷(hello + 최근 기록)을 JSON 배열 하나로 돌려준다.
// 스냅샷과 등록을 같은 락 안에서 해, 그 사이에 발행된 메시지가 빠지거나 겹치지 않는다.
func (h *Hub) subscribe() (*client, []byte) {
	c := &client{ch: make(chan []byte, clientBuffer)}
	h.mu.Lock()
	defer h.mu.Unlock()
	hello, _ := json.Marshal(Hello{
		Base:   base(TypeHello, h.lastTs),
		Device: h.device, Meta: h.meta, WallMs: h.now().UnixMilli(), LiveAudio: h.liveAudio.Load(),
	})
	frames := make([][]byte, 0, 1+len(h.levels)+len(h.events)+4)
	frames = append(frames, hello)
	frames = append(frames, h.levels...)
	frames = append(frames, h.events...)
	for _, b := range [][]byte{h.lastStatus, h.lastScores, h.lastAsr, h.lastStats} {
		if b != nil {
			frames = append(frames, b)
		}
	}
	h.clients[c] = struct{}{}
	return c, joinArray(frames)
}

// streamTs는 지금까지 본 가장 최신 stream_ts다(자원 사용량처럼 오디오 시각이 없는 메시지용).
func (h *Hub) streamTs() float64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.lastTs
}

func (h *Hub) unsubscribe(c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.clients, c)
}

type kind int

const (
	kindEvent kind = iota
	kindLevel
	kindScores
	kindStatus
	kindAsr
	kindStats
)

func classify(v any) (kind, float64, bool) {
	switch m := v.(type) {
	case msg.ClassEvent:
		return kindEvent, m.StreamTs, true
	case msg.SeverityChange:
		return kindEvent, m.StreamTs, true
	case msg.AsrResult:
		return kindEvent, m.StreamTs, true
	case msg.SystemEvent:
		return kindEvent, m.StreamTs, true
	case Segment:
		return kindEvent, m.StreamTs, true
	case AudioLevel:
		return kindLevel, m.StreamTs, true
	case msg.YamnetScores:
		return kindScores, m.StreamTs, true
	case msg.SeverityStatus:
		return kindStatus, m.StreamTs, true
	case AsrStatus:
		return kindAsr, m.StreamTs, true
	case SysStats:
		return kindStats, m.StreamTs, true
	}
	return 0, 0, false
}

func appendCapped(s [][]byte, b []byte, max int) [][]byte {
	if len(s) >= max {
		copy(s, s[1:])
		s = s[:len(s)-1]
	}
	return append(s, b)
}

func joinArray(frames [][]byte) []byte {
	n := 2
	for _, f := range frames {
		n += len(f) + 1
	}
	out := make([]byte, 0, n)
	out = append(out, '[')
	for i, f := range frames {
		if i > 0 {
			out = append(out, ',')
		}
		out = append(out, f...)
	}
	return append(out, ']')
}
