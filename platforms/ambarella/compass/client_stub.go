//go:build !compass || !cgo

package compass

import "errors"

// openClient: -tags compass(cgo) 없이 빌드한 실행 파일. 태그 없는 빌드가 CGO 없이 통과하게 둔다.
func openClient(openOpts) (client, error) {
	return nil, errors.New("compass: 이 실행 파일은 compass_audio 없이 빌드됐다(-tags compass, CGO_ENABLED=1 — platforms/ambarella/build.sh)")
}
