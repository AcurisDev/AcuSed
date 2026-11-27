#!/usr/bin/env bash
# AcuSed 실행 파일 빌드 — Ambarella CV72 (linux/arm64). 결과: platforms/ambarella/dist/bin/acused
#
# 기본(GD-096): Ubuntu에서 Ambarella SDK 툴체인으로 빌드한다. SDK 환경을 먼저 잡고 CC를 지정한다.
#   export CC=<SDK>/.../aarch64-linux-gnu-gcc      # SDK가 주는 C 컴파일러(sysroot 포함)
#   platforms/ambarella/build.sh
# 맥 개발 편의(zig 크로스 컴파일, glibc 2.27 기준 — 보드 glibc 2.40/2.42에서 동작 확인):
#   ZIG=1 platforms/ambarella/build.sh             # brew install zig
#
# 태그: onnx(ORT, dlopen) · live(ALSA 장치 — 개발보드) · zmq. Go 1.25 이상(go.mod).
set -euo pipefail
HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO="$(cd "$HERE/../.." && pwd)"
OUT="${OUT:-$HERE/dist/bin/acused}"
mkdir -p "$(dirname "$OUT")"

# GOWORK=off: 빌드 머신(Ubuntu + SDK)에는 상위 SED go.work가 없다 — 이 모듈만 단독으로 빌드한다.
export GOWORK=off CGO_ENABLED=1 GOOS=linux GOARCH=arm64
if [ "${ZIG:-0}" = "1" ]; then
  command -v zig >/dev/null || { echo "error: zig 없음 — brew install zig" >&2; exit 1; }
  export CC="zig cc -target aarch64-linux-gnu.2.27" CXX="zig c++ -target aarch64-linux-gnu.2.27"
elif [ -z "${CC:-}" ]; then
  echo "error: CC가 없다 — Ambarella SDK의 aarch64 C 컴파일러를 CC로 지정하거나, 맥이면 ZIG=1" >&2
  exit 1
fi
echo "빌드: linux/arm64 tags 'onnx live zmq' CC=$CC → $OUT"
( cd "$REPO" && go build -trimpath -tags 'onnx live zmq' -o "$OUT" ./platforms/ambarella )
ls -l "$OUT"
