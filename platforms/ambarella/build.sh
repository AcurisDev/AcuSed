#!/usr/bin/env bash
# AcuSed 실행 파일 빌드 — Ambarella CV72 (linux/arm64). 결과: platforms/ambarella/dist/bin/acused
#
# 기본(GD-096): Ubuntu에서 cv72 크로스 툴체인(gcc 14.2)으로 빌드한다. CC를 안 주면 툴체인 폴더에서 찾는다.
#   platforms/ambarella/build.sh                                 # /usr/local/cortex-a76-2025.02-gcc14.2-linux5.15 (SDK 표준 위치)
#   TOOLCHAIN=<툴체인 폴더> platforms/ambarella/build.sh          # 다른 곳에 설치했으면
#   CC=<…>/aarch64-linux-gnu-gcc platforms/ambarella/build.sh    # 컴파일러를 직접
# 맥 개발 편의(zig 크로스 컴파일, glibc 2.34 기준 — libcompass가 GLIBC_2.34를 요구, 보드는 2.40/2.42):
#   ZIG=1 platforms/ambarella/build.sh             # brew install zig
#
# 태그: onnx(ORT, dlopen) · live(ALSA 장치 — 개발보드) · zmq · compass(CPRO 플러그인 SDK compass_audio, GD-099).
# compass는 platforms/ambarella/assets/lib/libcompass.so(.1)에 링크한다(ASSETS.md). 실행 파일은 rpath로
# 같은 묶음의 lib을 찾는다: $ORIGIN/lib · $ORIGIN/assets/lib(지금 묶음) · $ORIGIN/../lib(플러그인 패키지 bin/).
# Go 1.25 이상(go.mod). TAGS로 태그를 바꿀 수 있다(예: TAGS='onnx live zmq' — compass 없이).
set -euo pipefail
HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO="$(cd "$HERE/../.." && pwd)"
OUT="${OUT:-$HERE/dist/bin/acused}"
TAGS="${TAGS:-onnx live zmq compass}"
mkdir -p "$(dirname "$OUT")"

# GOWORK=off: 빌드 머신(Ubuntu + SDK)에는 상위 SED go.work가 없다 — 이 모듈만 단독으로 빌드한다.
export GOWORK=off CGO_ENABLED=1 GOOS=linux GOARCH=arm64
if [ "${ZIG:-0}" = "1" ]; then
  command -v zig >/dev/null || { echo "error: zig 없음 — brew install zig" >&2; exit 1; }
  export CC="zig cc -target aarch64-linux-gnu.2.34" CXX="zig c++ -target aarch64-linux-gnu.2.34"
elif [ -z "${CC:-}" ]; then
  TOOLCHAIN="${TOOLCHAIN:-/usr/local/cortex-a76-2025.02-gcc14.2-linux5.15}"
  [ -x "$TOOLCHAIN/bin/aarch64-linux-gnu-gcc" ] || {
    echo "error: cv72 툴체인 없음 — $TOOLCHAIN (TOOLCHAIN=<폴더> 또는 CC=<aarch64 gcc>, 맥이면 ZIG=1)" >&2; exit 1; }
  export CC="$TOOLCHAIN/bin/aarch64-linux-gnu-gcc" CXX="$TOOLCHAIN/bin/aarch64-linux-gnu-g++"
fi
case " $TAGS " in
  *" compass "*)
    [ -e "$HERE/assets/lib/libcompass.so" ] || {
      echo "error: platforms/ambarella/assets/lib/libcompass.so 없음 — SDK libs/bin/cv72/compass/에서 복사(ASSETS.md)" >&2; exit 1; } ;;
esac
echo "빌드: linux/arm64 tags '$TAGS' CC=$CC → $OUT"
( cd "$REPO" && go build -trimpath -tags "$TAGS" \
    -ldflags '-s -w -extldflags=-Wl,-rpath,$ORIGIN/lib:$ORIGIN/assets/lib:$ORIGIN/../lib' \
    -o "$OUT" ./platforms/ambarella )
ls -l "$OUT"
