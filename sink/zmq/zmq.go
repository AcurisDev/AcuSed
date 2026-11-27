//go:build zmq

// Package zmq는 발화 구간 알림을 ZeroMQ PUSH로 보낸다(GD-033/045). -tags zmq로 빌드해야 동작한다.
package zmq

import (
	"context"

	"github.com/acurisdev/acused"
	"github.com/acurisdev/acused/internal/segment"
)

// Available은 이 빌드에 ZeroMQ가 들어 있는지다.
const Available = true

// NewNotifier는 endpoint로 PUSH하는 Notifier를 만든다. bind=true면 bind, false면 connect.
func NewNotifier(ctx context.Context, endpoint string, bind bool) (acused.Notifier, error) {
	return segment.NewZmqNotifier(ctx, segment.ZmqConfig{Endpoint: endpoint, Bind: bind})
}
