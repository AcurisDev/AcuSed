//go:build !zmq

package app

import (
	"context"
	"errors"

	"github.com/milesgo/acused/internal/segment"
)

// NewNotifier(tag 없음): ZeroMQ PUSH는 -tags zmq에서만 링크된다. endpoint가 지정되면 에러로 안내하고,
// 비어 있으면 기본 CollectorNotifier(집계)를 반환한다(기본 빌드 CGO-free 유지, GD-045).
func NewNotifier(_ context.Context, endpoint string, _ bool) (segment.Notifier, error) {
	if endpoint != "" {
		return nil, errors.New("zmq endpoint requires building with -tags zmq")
	}
	return &segment.CollectorNotifier{}, nil
}
