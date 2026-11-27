//go:build !zmq

// Package zmq는 발화 구간 알림을 ZeroMQ PUSH로 보낸다(GD-033/045). -tags zmq로 빌드해야 동작한다.
package zmq

import (
	"context"
	"errors"

	"github.com/acurisdev/acused"
)

// Available은 이 빌드에 ZeroMQ가 들어 있는지다.
const Available = false

// NewNotifier(태그 없음): 오류.
func NewNotifier(context.Context, string, bool) (acused.Notifier, error) {
	return nil, errors.New("zmq: ZeroMQ 알림은 -tags zmq로 빌드해야 한다")
}
