//go:build zmq

package segment

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/go-zeromq/zmq4"
)

// ZmqConfig는 ZeroMQ PUSH notifier 설정이다(-tags zmq).
type ZmqConfig struct {
	// Endpoint는 소켓 엔드포인트다(예: "tcp://127.0.0.1:5599", "ipc:///tmp/acu_seg.ipc").
	Endpoint string
	// Bind=true면 Listen(bind)로 PUSH를 열고 KWS PULL이 dial해 붙는다. false면 Dial(connect).
	Bind bool
}

// DefaultZmqConfig는 기본 PUSH 설정을 반환한다(로컬 IPC, bind).
func DefaultZmqConfig() ZmqConfig {
	return ZmqConfig{Endpoint: "tcp://127.0.0.1:5599", Bind: true}
}

// ZmqNotifier는 세그먼트 파일 경로/메타를 ZeroMQ PUSH로 KWS 프로세스에 알린다(PRD §6.7).
// 오디오 데이터 자체는 전송하지 않고 경로·타임스탬프·duration만 JSON으로 보낸다.
// 순수 Go go-zeromq/zmq4 바인딩(CGO-free, 크로스컴파일 그대로; GD-032).
type ZmqNotifier struct {
	sock zmq4.Socket
}

// NewZmqNotifier는 PUSH 소켓을 열어 endpoint에 bind/connect한다.
func NewZmqNotifier(ctx context.Context, cfg ZmqConfig) (*ZmqNotifier, error) {
	sock := zmq4.NewPush(ctx)
	var err error
	if cfg.Bind {
		err = sock.Listen(cfg.Endpoint)
	} else {
		err = sock.Dial(cfg.Endpoint)
	}
	if err != nil {
		sock.Close()
		return nil, fmt.Errorf("segment: zmq open %q (bind=%v): %w", cfg.Endpoint, cfg.Bind, err)
	}
	return &ZmqNotifier{sock: sock}, nil
}

// Notify는 SegmentFile을 JSON 프레임으로 PUSH한다.
func (z *ZmqNotifier) Notify(f SegmentFile) error {
	payload, err := json.Marshal(f)
	if err != nil {
		return fmt.Errorf("segment: marshal segment file: %w", err)
	}
	if err := z.sock.Send(zmq4.NewMsg(payload)); err != nil {
		return fmt.Errorf("segment: zmq send: %w", err)
	}
	return nil
}

// Close는 소켓을 닫는다.
func (z *ZmqNotifier) Close() error {
	if z.sock == nil {
		return nil
	}
	return z.sock.Close()
}
