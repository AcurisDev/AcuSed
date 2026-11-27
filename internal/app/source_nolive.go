//go:build !live

package app

import (
	"errors"

	"github.com/milesgo/acused/internal/audio"
)

// NewLiveSource(tag 없음): LiveSource는 CGO 캡처 라이브러리가 필요하다.
func NewLiveSource(CaptureSpec) (audio.Source, error) {
	return nil, errors.New("live source requires building with -tags live (CGO + miniaudio)")
}
