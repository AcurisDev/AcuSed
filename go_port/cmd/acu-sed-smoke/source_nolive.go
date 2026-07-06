//go:build !live

package main

import (
	"errors"

	"github.com/acuris/pytogo/internal/audio"
)

// newLiveSource(tag 없음): LiveSource는 CGO 캡처 라이브러리가 필요하다.
func newLiveSource(captureSpec) (audio.Source, error) {
	return nil, errors.New("live source requires building with -tags live (CGO + miniaudio)")
}
