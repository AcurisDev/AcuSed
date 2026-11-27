package web

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/acurisdev/acused/internal/msg"
)

func get(t *testing.T, url string) (int, string) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// 기기가 주는 페이지는 SIREN_SERVED=true로 바뀌어 /ws에 붙는다(파일 원본은 false = 시뮬레이션).
func TestIndexServedFlag(t *testing.T) {
	ts := httptest.NewServer(NewServer(NewHub("d", ""), Config{}).Handler())
	defer ts.Close()
	code, body := get(t, ts.URL+"/")
	if code != 200 || !strings.Contains(body, "window.SIREN_SERVED = true") || !strings.Contains(body, "<title>SEIREN") {
		t.Fatalf("index: code=%d served=%v", code, strings.Contains(body, "SIREN_SERVED = true"))
	}
	if !strings.Contains(string(indexHTML), "window.SIREN_SERVED = false") {
		t.Fatal("embedded page lost the SIREN_SERVED marker")
	}
	if code, _ := get(t, ts.URL+"/nope"); code != 404 {
		t.Fatalf("/nope = %d, want 404", code)
	}
}

// 발화 WAV는 켰을 때만, 세그먼트 파일명 형식만 제공한다(디렉터리 밖 경로 차단).
func TestSegmentsServingAndTraversal(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "seg_000001420_000005000.wav"), []byte("RIFFdata"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "secret.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	off := httptest.NewServer(NewServer(NewHub("d", ""), Config{SegmentDir: dir}).Handler())
	defer off.Close()
	if code, _ := get(t, off.URL+"/segments/seg_000001420_000005000.wav"); code != 404 {
		t.Fatalf("audio off: code=%d, want 404", code)
	}
	on := httptest.NewServer(NewServer(NewHub("d", ""), Config{SegmentDir: dir, ServeAudio: true}).Handler())
	defer on.Close()
	if code, body := get(t, on.URL+"/segments/seg_000001420_000005000.wav"); code != 200 || body != "RIFFdata" {
		t.Fatalf("audio on: code=%d body=%q", code, body)
	}
	for _, bad := range []string{"secret.txt", "..%2Fsecret.txt", "../secret.txt", "seg_1_2.wav"} {
		if code, _ := get(t, on.URL+"/segments/"+bad); code != 404 {
			t.Fatalf("%s: code=%d, want 404", bad, code)
		}
	}
}

// 브라우저 왕복: 접속하면 스냅샷 배열(hello 포함)을 받고, 이후 발행은 한 프레임씩 실시간으로 받는다.
// Shutdown은 열린 연결을 "going away"로 닫고 반환한다(강제 종료 없음).
func TestWebSocketRoundTripAndShutdown(t *testing.T) {
	hub := NewHub("CCTV-01", "")
	srv := NewServer(hub, Config{Addr: "127.0.0.1:0"})
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws://"+srv.Addr()+"/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()

	_, first, err := c.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	snap := decodeArray(t, first)
	if len(snap) != 1 || snap[0]["type"] != TypeHello || snap[0]["device"] != "CCTV-01" {
		t.Fatalf("snapshot = %v", snap)
	}

	for hub.Clients() == 0 {
		time.Sleep(time.Millisecond)
	}
	hub.Publish(msg.NewAsrResult(47.42, msg.AsrResult{Text: "살려주세요 | top3: 살려주세요(0.941)", Confidence: 0.941}))
	_, b, err := c.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	_ = json.Unmarshal(b, &got)
	if got["type"] != "asr_result" || got["confidence"].(float64) != 0.941 {
		t.Fatalf("live frame = %s", b)
	}

	// 실제 브라우저처럼 계속 읽는다(닫기 프레임에 응답해야 handshake가 끝난다).
	readErr := make(chan error, 1)
	go func() {
		for {
			if _, _, err := c.Read(ctx); err != nil {
				readErr <- err
				return
			}
		}
	}()
	sctx, scancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer scancel()
	start := time.Now()
	if err := srv.Shutdown(sctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("Shutdown took %v, want < 1s with a responsive browser", d)
	}
	if err := <-readErr; websocket.CloseStatus(err) != websocket.StatusGoingAway {
		t.Fatalf("after shutdown read err = %v, want StatusGoingAway", err)
	}
	if hub.Clients() != 0 {
		t.Fatalf("clients after shutdown = %d, want 0", hub.Clients())
	}
}

// 포트가 이미 쓰이면 Start가 바로 에러를 돌려준다(러너는 setup 오류 exit 2로 처리).
func TestStartPortInUse(t *testing.T) {
	a := NewServer(NewHub("d", ""), Config{Addr: "127.0.0.1:0"})
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	defer a.Shutdown(context.Background())
	b := NewServer(NewHub("d", ""), Config{Addr: a.Addr()})
	if err := b.Start(); err == nil {
		_ = b.Shutdown(context.Background())
		t.Fatal("second Start on the same port succeeded, want error")
	}
}
