//go:build !live

package source

import (
	"errors"

	"github.com/acurisdev/acused"
)

// Device(태그 없음): 오디오 장치 입력은 -tags live(CGO, malgo)로 빌드해야 들어간다.
func Device(DeviceConfig) (acused.Source, error) {
	return nil, errors.New("source: 오디오 장치 입력은 -tags live로 빌드해야 한다(CGO + miniaudio)")
}

// DeviceAvailable은 이 빌드에 오디오 장치 입력이 들어 있는지다.
const DeviceAvailable = false
