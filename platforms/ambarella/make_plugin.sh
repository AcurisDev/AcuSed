#!/usr/bin/env bash
# AcuSed CCTV 카메라 플러그인 패키지(.enc) 만들기 — CPRO 플러그인 SDK v1.3.0 방식(GD-100).
#
#   platforms/ambarella/make_plugin.sh
#   → platforms/ambarella/dist/plugin/_stage/<PLUGIN_NAME>/          카메라 /mnt/plugin/<PLUGIN_NAME>/ 에 설치될 모습
#   → platforms/ambarella/dist/plugin/plugin-<PLUGIN_NAME>-V<버전>-<YYYYMMDD>.bin   tar.gz(서명 전)
#   → platforms/ambarella/dist/plugin/plugin-<PLUGIN_NAME>-V<버전>-<YYYYMMDD>.enc   ★ 카메라 웹 Setup > System > Plugin에 올린다
#
# 순서: build.sh(Go, cv72 툴체인) → 틀(plugin/) + 실행 파일·설정·규칙·모델·lib을 _stage에 모음 → @PLUGIN_NAME@/@APPNAME@ 치환
#       → tar czf .bin → SDK install/enc2_sign.sh(서명, vendor.key passphrase를 물음) → enc2_verify로 확인.
# SDK 원본 make_plugin.sh는 CMake로 C 앱을 빌드하므로 쓰지 않고, 같은 순서를 따른다. 서명 도구(install/protect/)는
# SDK·펌웨어와 짝이라 복사하지 않고 SDK 폴더에서 바로 부른다.
#
# 환경변수:
#   SDK_DIR       플러그인 SDK(plugin-sdk-example) 폴더   기본 <저장소>/../plugin/plugin-sdk-example_v1.3.0_20261117/plugin-sdk-example
#   ENC2_KEY_DIR  vendor.key·vendor.crt 폴더              기본 <저장소>/../plugin/vendor_kit/enc2_keys   (절대 커밋 금지)
#   ASSETS        모델·ORT·libcompass 폴더                 기본 platforms/ambarella/assets (ASSETS.md)
#   BIN           이미 빌드한 실행 파일(주면 build.sh 생략) · TOOLCHAIN/CC는 build.sh로 넘어간다
#   NOSIGN=1      서명하지 않고 .bin까지만(구성 확인용)
set -euo pipefail
HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO="$(cd "$HERE/../.." && pwd)"
TPL="$HERE/plugin"
OUTDIR="$HERE/dist/plugin"
ASSETS="${ASSETS:-$HERE/assets}"
SDK_DIR="${SDK_DIR:-$REPO/../plugin/plugin-sdk-example_v1.3.0_20261117/plugin-sdk-example}"
export ENC2_KEY_DIR="${ENC2_KEY_DIR:-$REPO/../plugin/vendor_kit/enc2_keys}"
CHIPSET=cv72

die() { echo "error: $*" >&2; exit 1; }

# 1) 이름·버전 (SDK make_plugin.sh와 같은 검사)
# shellcheck disable=SC1091
. "$TPL/plugin.conf"
case "$PLUGIN_NAME" in ""|*[!a-z0-9_-]*) die "PLUGIN_NAME='$PLUGIN_NAME' — 소문자·숫자·_·- 만";; esac
[ ${#PLUGIN_NAME} -le 63 ] || die "PLUGIN_NAME이 63자를 넘는다"
[ -n "${APPNAME:-}" ] || die "plugin.conf에 APPNAME이 없다"
version="$(sed -n 's:.*<version>\([^<]*\)</version>.*:\1:p' "$TPL/web/info.dat" | head -1)"
[ -n "$version" ] || die "web/info.dat에 <version>이 없다"
package="plugin-$PLUGIN_NAME-V$version-$(date +%Y%m%d)"
echo "plugin: $PLUGIN_NAME  app: $APPNAME  version: $version  chipset: $CHIPSET"

# 2) 자산 확인 (없으면 바로 멈춘다 — 빌드 전에)
MODELS="model_fixed_b1_15360.onnx yamnet_class_map.csv scream_head_v1.onnx iitp_model.onnx iitp_model.labels.json"
LIBS="libcompass.so.1 libonnxruntime.so.1.25.1"
for f in $MODELS; do [ -f "$ASSETS/models/$f" ] || die "자산 없음 — $ASSETS/models/$f (ASSETS.md)"; done
for f in $LIBS; do [ -f "$ASSETS/lib/$f" ] || die "자산 없음 — $ASSETS/lib/$f (ASSETS.md)"; done
if [ -z "${NOSIGN:-}" ]; then
  [ -x "$SDK_DIR/install/enc2_sign.sh" ] || die "SDK 서명 도구 없음 — $SDK_DIR/install/enc2_sign.sh (SDK_DIR=)"
  for f in vendor.key vendor.crt; do [ -f "$ENC2_KEY_DIR/$f" ] || die "서명 키 없음 — $ENC2_KEY_DIR/$f (ENC2_KEY_DIR=)"; done
fi

# 3) 실행 파일
if [ -z "${BIN:-}" ]; then
  "$HERE/build.sh"
  BIN="$HERE/dist/bin/acused"
fi
[ -x "$BIN" ] || die "실행 파일 없음 — $BIN"
file "$BIN" | grep -q "ARM aarch64" || die "$BIN 은 linux/arm64 실행 파일이 아니다"

# 4) 모으기 — _stage/<PLUGIN_NAME>/ = 카메라 /mnt/plugin/<PLUGIN_NAME>/
#    카메라 setup.sh는 pre_startup.sh·post_startup.sh·bin·lib·libs·script·web 만 복사한다 → 모두 이 안에 둔다.
STAGE="$OUTDIR/_stage/$PLUGIN_NAME"
rm -rf "$OUTDIR/_stage" "$OUTDIR/$package.bin" "$OUTDIR/$package.enc"
mkdir -p "$STAGE"
cp -a "$TPL/." "$STAGE/"
mkdir -p "$STAGE/bin/rules" "$STAGE/bin/models" "$STAGE/lib"
cp "$BIN" "$STAGE/bin/$APPNAME"
cp "$HERE/config-plugin.yaml" "$STAGE/bin/config.yaml"
cp "$REPO"/configs/engine/*.yaml "$STAGE/bin/rules/"
for f in $MODELS; do cp "$ASSETS/models/$f" "$STAGE/bin/models/"; done
for f in $LIBS; do cp "$ASSETS/lib/$f" "$STAGE/lib/"; done
commit="$(git -C "$REPO" rev-parse --short HEAD)"
dirty=""
[ -n "$(git -C "$REPO" status --porcelain -- '*.go' go.mod go.sum configs platforms/ambarella)" ] && dirty="-dirty"
cat > "$STAGE/bin/BUILD_INFO" <<INFO
plugin: $PLUGIN_NAME $version
commit: $commit$dirty
built: $(date '+%Y-%m-%d %H:%M:%S %z')
go: $(go version | awk '{print $3}')
binary: $(file -b "$BIN" | cut -c1-80)
INFO
# 텍스트 파일만 치환(-I: 바이너리 제외)
grep -rlIE '@(PLUGIN_NAME|APPNAME)@' "$STAGE" | xargs -r sed -i "s/@PLUGIN_NAME@/$PLUGIN_NAME/g; s/@APPNAME@/$APPNAME/g"
chmod 755 "$STAGE"/*.sh "$STAGE"/script/*.sh "$STAGE/bin/$APPNAME"
( cd "$STAGE" && find . -type f ! -name MANIFEST.md5 | sort | xargs md5sum > bin/MANIFEST.md5 )

# 5) tar.gz — SDK와 같이 폴더 안 내용을 맨 위에 둔다(setup.sh가 /firmware/plugin/<항목>을 복사)
( cd "$STAGE" && tar czf "$OUTDIR/$package.bin" * )
echo "✅ $OUTDIR/$package.bin ($(du -h "$OUTDIR/$package.bin" | cut -f1))"
du -sh "$STAGE"/* | sed 's#'"$STAGE"'/#   #'

if [ -n "${NOSIGN:-}" ]; then
  echo "NOSIGN=1 — 서명하지 않았다(.enc 없음)"
  exit 0
fi

# 6) 서명(SDK enc2_sign.sh — passphrase를 묻는다) + 카메라와 같은 검사
"$SDK_DIR/install/enc2_sign.sh" "$OUTDIR/$package.bin" "$OUTDIR/$package.enc" "$PLUGIN_NAME" "$version" "$CHIPSET"
"$SDK_DIR/install/protect/enc2_verify" -r "$SDK_DIR/install/protect/root.crt" "$OUTDIR/$package.enc"
echo "✅ $OUTDIR/$package.enc ($(du -h "$OUTDIR/$package.enc" | cut -f1)) — 카메라 웹 Setup > System > Plugin 에 올린다"
