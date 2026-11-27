//go:build zmq

package segment

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/go-zeromq/zmq4"
)

// TestZmqNotifierRoundTrip은 PUSH notifier가 보낸 SegmentFile JSON을 PULL이 그대로 수신함을 검증한다.
// go-zeromq/zmq4는 순수 Go라 이 테스트도 CGO-free(-tags zmq에서만 컴파일).
func TestZmqNotifierRoundTrip(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	const ep = "inproc://acu-seg-test"
	// PULL이 먼저 bind, PUSH가 dial해 붙는다.
	pull := zmq4.NewPull(ctx)
	defer pull.Close()
	if err := pull.Listen(ep); err != nil {
		t.Fatalf("pull listen: %v", err)
	}

	n, err := NewZmqNotifier(ctx, ZmqConfig{Endpoint: ep, Bind: false})
	if err != nil {
		t.Fatalf("NewZmqNotifier: %v", err)
	}
	defer n.Close()

	want := SegmentFile{Path: "/tmp/seg_000001000_000002000.wav", StartTs: 1.0, EndTs: 2.0, DurationS: 1.0, Reason: "speech"}

	recvCh := make(chan SegmentFile, 1)
	errCh := make(chan error, 1)
	go func() {
		m, err := pull.Recv()
		if err != nil {
			errCh <- err
			return
		}
		var got SegmentFile
		if err := json.Unmarshal(m.Bytes(), &got); err != nil {
			errCh <- err
			return
		}
		recvCh <- got
	}()

	if err := n.Notify(want); err != nil {
		t.Fatalf("Notify: %v", err)
	}

	select {
	case got := <-recvCh:
		if got != want {
			t.Fatalf("received %+v, want %+v", got, want)
		}
	case err := <-errCh:
		t.Fatalf("recv: %v", err)
	case <-ctx.Done():
		t.Fatal("timed out waiting for PULL recv")
	}
}
