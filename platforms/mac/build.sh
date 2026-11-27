#!/usr/bin/env bash
# AcuSed 빌드 — 맥(개발). 결과: platforms/mac/dist/acused
#   platforms/mac/build.sh && cd platforms/mac && dist/acused --config config.yaml
# 태그: onnx(ORT) · live(CoreAudio 장치) · zmq. CGO 필요(Xcode 명령줄 도구). Go 1.25 이상.
set -euo pipefail
HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO="$(cd "$HERE/../.." && pwd)"
mkdir -p "$HERE/dist"
# GOWORK=off: 상위 SED go.work 유무와 상관없이 이 모듈만 단독으로 빌드한다(워크스페이스 밖 clone에서도 같은 결과).
( cd "$REPO" && GOWORK=off CGO_ENABLED=1 go build -tags 'onnx live zmq' -o "$HERE/dist/acused" ./platforms/mac )
ls -l "$HERE/dist/acused"
