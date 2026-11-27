//go:build zmq

package app

import (
	"context"

	"github.com/milesgo/acused/internal/segment"
)

// NewNotifier(tag zmq): endpoint가 지정되면 ZeroMQ PUSH notifier를, 비어 있으면 CollectorNotifier를 만든다(GD-045).
// bind=true면 이 프로세스가 소켓을 bind(KWS가 connect), false면 connect.
func NewNotifier(ctx context.Context, endpoint string, bind bool) (segment.Notifier, error) {
	if endpoint == "" {
		return &segment.CollectorNotifier{}, nil
	}
	return segment.NewZmqNotifier(ctx, segment.ZmqConfig{Endpoint: endpoint, Bind: bind})
}
