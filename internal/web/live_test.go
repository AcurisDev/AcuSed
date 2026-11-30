package web

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/acurisdev/acused/internal/audio"
)

func rawChunk(seq uint32, v int16) audio.RawChunk {
	p := make([]int16, 1600)
	for i := range p {
		p[i] = v
	}
	return audio.RawChunk{PCM: p, Frames: 1600, Rate: 16000, Channels: 1, Seq: seq, Flags: 1, Generation: 7, TsMonoNs: 123456789}
}

// 프레임 = 헤더 32B + 받은 그대로의 S16LE. 원본 슬라이스는 붙잡지 않는다(복사).
func TestEncodeLiveFrame(t *testing.T) {
	c := rawChunk(42, -1234)
	b := EncodeLiveFrame(c)
	if len(b) != 32+1600*2 || string(b[0:4]) != "ACA1" {
		t.Fatalf("len %d magic %q", len(b), b[0:4])
	}
	le := binary.LittleEndian
	if le.Uint32(b[4:]) != 16000 || le.Uint16(b[8:]) != 1 || le.Uint16(b[10:]) != 1 || le.Uint32(b[12:]) != 42 ||
		le.Uint32(b[16:]) != 7 || le.Uint32(b[20:]) != 1600 || le.Uint64(b[24:]) != 123456789 {
		t.Fatalf("헤더 %v", b[:32])
	}
	if int16(le.Uint16(b[32:])) != -1234 || int16(le.Uint16(b[len(b)-2:])) != -1234 {
		t.Fatal("PCM 값이 다르다")
	}
	c.PCM[0] = 0 // 원본을 바꿔도 프레임은 그대로
	if int16(le.Uint16(b[32:])) != -1234 {
		t.Fatal("프레임이 원본 PCM을 공유한다")
	}
}

// 듣는 브라우저가 없으면 아무것도 하지 않고, 느린 브라우저는 가장 오래된 청크부터 버린다(블록 없음).
func TestLiveAudioDropOld(t *testing.T) {
	l := NewLiveAudio()
	l.Publish(rawChunk(1, 1)) // 듣는 사람 없음
	lc := l.subscribe()
	defer l.unsubscribe(lc)
	for i := 0; i < liveClientBuffer+5; i++ {
		l.Publish(rawChunk(uint32(i), 1))
	}
	if l.Dropped() != 5 || len(lc.ch) != liveClientBuffer {
		t.Fatalf("dropped %d, queued %d", l.Dropped(), len(lc.ch))
	}
	first := <-lc.ch
	if seq := binary.LittleEndian.Uint32(first[12:]); seq != 5 { // 0..4는 버려졌다
		t.Fatalf("가장 오래 남은 seq %d, want 5", seq)
	}
}

// 꺼져 있으면 /audio는 404, hello에 live_audio가 없다.
func TestLiveAudioOffIs404(t *testing.T) {
	ts := httptest.NewServer(NewServer(NewHub("d", ""), Config{}).Handler())
	defer ts.Close()
	if code, _ := get(t, ts.URL+"/audio"); code != 404 {
		t.Fatalf("/audio = %d, want 404", code)
	}
	_, snap := NewHub("d", "").subscribe()
	if strings.Contains(string(snap), "live_audio") {
		t.Fatalf("hello에 live_audio: %s", snap)
	}
}

// 켜져 있으면 hello가 알리고, /audio 브라우저는 받은 그대로의 프레임을 받는다.
func TestLiveAudioStream(t *testing.T) {
	hub := NewHub("d", "")
	hub.SetLiveAudio(true)
	live := NewLiveAudio()
	ts := httptest.NewServer(NewServer(hub, Config{Live: live}).Handler())
	defer ts.Close()

	_, snap := hub.subscribe()
	var frames []map[string]any
	if err := json.Unmarshal(snap, &frames); err != nil || frames[0]["live_audio"] != true {
		t.Fatalf("hello live_audio: %s", snap)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http")+"/audio", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	deadline := time.Now().Add(3 * time.Second)
	for live.Listeners() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	live.Publish(rawChunk(9, 300))
	typ, b, err := c.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if typ != websocket.MessageBinary || string(b[0:4]) != "ACA1" || binary.LittleEndian.Uint32(b[12:]) != 9 ||
		int16(binary.LittleEndian.Uint16(b[32:])) != 300 {
		t.Fatalf("frame type=%v len=%d", typ, len(b))
	}
	_ = c.Close(websocket.StatusNormalClosure, "")
	for live.Listeners() != 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if live.Listeners() != 0 {
		t.Fatal("Stop 뒤에도 듣는 브라우저가 남았다")
	}
}
