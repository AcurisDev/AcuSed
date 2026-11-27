#!/usr/bin/env bash
# AcuSed 설치 묶음 — Ambarella CV72. 보드의 /mnt/plugin/acuris/ 에 풀면 바로 실행된다.
#
#   platforms/ambarella/build.sh                  # 먼저 실행 파일(dist/bin/acused). 또는 BIN=경로
#   platforms/ambarella/make_bundle.sh
#   → platforms/ambarella/dist/acused/            acused · run.sh · config.yaml · config-devboard.yaml · rules/ ·
#                                                 assets/(models·lib) · etc/asound.conf · BUILD_INFO · MANIFEST.md5
#   → platforms/ambarella/dist/acused-<커밋>[-dirty].tar.gz
#
# 자산(assets/)은 git 밖이다(GD-096) — platforms/ambarella/assets/에 ASSETS.md 목록대로 두어야 한다.
# 보드: tar xzf … && cd acused && md5sum -c MANIFEST.md5 && ./run.sh   (자세한 것은 README.md)
set -euo pipefail
HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO="$(cd "$HERE/../.." && pwd)"
BIN="${BIN:-$HERE/dist/bin/acused}"
STAGE="$HERE/dist/acused"
TMP_STAGE="$HERE/dist/.stage"

die() { echo "error: $*" >&2; exit 1; }
[ -x "$BIN" ] || die "실행 파일 없음 — $BIN (먼저 build.sh)"
file "$BIN" 2>/dev/null | grep -q "ARM aarch64" || die "$BIN 은 linux/arm64 실행 파일이 아니다"
for f in models/model_fixed_b1_15360.onnx models/yamnet_class_map.csv models/scream_head_v1.onnx \
  models/iitp_model.onnx models/iitp_model.labels.json lib/libonnxruntime.so.1.25.1 lib/libcompass.so.1; do
  [ -e "$HERE/assets/$f" ] || die "자산 없음 — platforms/ambarella/assets/$f (ASSETS.md 참고)"
done

# 어떤 소스로 만들었는지 남긴다. 커밋 안 된 Go 소스·설정·이 폴더 변경이 있으면 -dirty.
commit="$(git -C "$REPO" rev-parse --short HEAD)"
dirty=""
[ -n "$(git -C "$REPO" status --porcelain -- '*.go' go.mod go.sum configs platforms/ambarella)" ] && dirty="-dirty"

rm -rf "$TMP_STAGE"
mkdir -p "$TMP_STAGE"/{rules,etc}
cp "$BIN" "$TMP_STAGE/acused"
cp "$HERE/run.sh" "$TMP_STAGE/run.sh"
cp "$REPO"/configs/engine/*.yaml "$TMP_STAGE/rules/"
cp "$HERE/devboard/asound.conf" "$TMP_STAGE/etc/asound.conf"
cp -R "$HERE/assets" "$TMP_STAGE/assets"
# 저장소 안에서는 rules가 ../../configs/engine — 묶음 안에서는 rules/ 로 바꾼다.
for c in config.yaml config-devboard.yaml; do
  sed 's#^rules: .*#rules: rules#' "$HERE/$c" > "$TMP_STAGE/$c"
done
chmod 755 "$TMP_STAGE/acused" "$TMP_STAGE/run.sh"
cat > "$TMP_STAGE/BUILD_INFO" <<INFO
commit: $commit$dirty
built: $(date '+%Y-%m-%d %H:%M:%S %z')
go: $(go version | awk '{print $3}')
binary: $(file -b "$BIN" | cut -c1-80)
INFO
# 보드에서 md5sum -c 로 확인할 수 있는 형식("해시  경로"). 맥은 md5 -r, 리눅스는 md5sum.
if command -v md5sum >/dev/null; then sum() { md5sum "$@"; }; else sum() { md5 -r "$@" | awk '{print $1"  "$2}'; }; fi
( cd "$TMP_STAGE" && find . -type f ! -name MANIFEST.md5 | sort | while read -r f; do sum "$f"; done > MANIFEST.md5 )

rm -rf "$STAGE" && mv "$TMP_STAGE" "$STAGE"
tarball="$HERE/dist/acused-$commit$dirty.tar.gz"
COPYFILE_DISABLE=1 tar -czf "$tarball" -C "$HERE/dist" acused
echo "✅ $STAGE"
echo "✅ $tarball ($(du -h "$tarball" | cut -f1))"
