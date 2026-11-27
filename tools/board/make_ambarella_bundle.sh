#!/usr/bin/env bash
# Ambarella CV72 설치 묶음 만들기(맥에서 실행). 결과는 보드의 /mnt/data/siren 에 그대로 풀면 되는 폴더 + tar.gz.
#
#   tools/board/make_ambarella_bundle.sh
#   → ambarella/bundle/siren/            (acu-sed · run.sh · configs/ · models/ · lib/ · etc/asound.conf · BUILD_INFO · MANIFEST.md5)
#   → ambarella/siren-<커밋>[-dirty].tar.gz
#
# 준비: Go 1.25 이상, zig(brew install zig — C 크로스 컴파일러), ORT 라이브러리(ambarella/ort/, 미추적).
#   ORT는 개발보드 Python 가상환경의 libonnxruntime.so.1.25.1을 보관한 것이다(history 033). ORT_DIR=로 바꿀 수 있다.
# 모델은 저장소 원본(Python/src/models, tl_model/deploy/models — 둘 다 미추적)에서 가져온다.
# 보드 설치: tar 풀기 → (새 보드면) ./run.sh setup-audio → ./run.sh. 설치 확인: md5sum -c MANIFEST.md5
set -euo pipefail

REPO="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
OUT_ROOT="${OUT_ROOT:-$REPO/ambarella}"
ORT_DIR="${ORT_DIR:-$OUT_ROOT/ort}"
STAGE="$OUT_ROOT/bundle/siren"
BIN="$REPO/bin/acu-sed-linux-arm64-full"
MODELS="$REPO/Python/src/models"

die() { echo "error: $*" >&2; exit 1; }
command -v zig >/dev/null || die "zig 없음 — brew install zig"
for f in "$ORT_DIR/libonnxruntime.so.1.25.1" "$MODELS/model_fixed_b1_15360.onnx" "$MODELS/yamnet_class_map.csv" \
  "$MODELS/iitp_model.onnx" "$MODELS/iitp_model.labels.json" "$REPO/tl_model/deploy/models/scream_head_v1.onnx"; do
  [ -e "$f" ] || die "파일 없음 — $f"
done

# 어떤 소스로 만들었는지 남긴다. 묶음에 들어가는 쪽(Go 소스·tools/board)에 커밋 안 된 변경이 있으면 -dirty.
commit="$(git -C "$REPO" rev-parse --short HEAD)"
dirty=""
[ -n "$(git -C "$REPO" status --porcelain -- cmd internal configs go.mod go.sum tools/board)" ] && dirty="-dirty"

echo "크로스 빌드(linux/arm64, onnx live zmq) — $commit$dirty"
( cd "$REPO" && GOWORK=off CGO_ENABLED=1 GOOS=linux GOARCH=arm64 \
    CC="zig cc -target aarch64-linux-gnu.2.27" CXX="zig c++ -target aarch64-linux-gnu.2.27" \
    go build -tags 'onnx live zmq' -o "$BIN" ./cmd/acu-sed )

rm -rf "$STAGE"
mkdir -p "$STAGE"/{configs,models,lib,etc}
cp "$BIN" "$STAGE/acu-sed"
cp "$REPO/tools/board/run_ambarella.sh" "$STAGE/run.sh"
cp "$REPO/tools/board/asound.conf" "$STAGE/etc/asound.conf"
cp "$REPO/configs/event_detection.yaml" "$STAGE/configs/"
cp "$MODELS/model_fixed_b1_15360.onnx" "$MODELS/yamnet_class_map.csv" \
   "$MODELS/iitp_model.onnx" "$MODELS/iitp_model.labels.json" "$STAGE/models/"
cp "$REPO/tl_model/deploy/models/scream_head_v1.onnx" "$STAGE/models/"
cp "$ORT_DIR/libonnxruntime.so.1.25.1" "$STAGE/lib/"
chmod 755 "$STAGE/acu-sed" "$STAGE/run.sh"

cat > "$STAGE/BUILD_INFO" <<EOF
commit: $commit$dirty
built: $(date '+%Y-%m-%d %H:%M:%S %z')
go: $(go version | awk '{print $3}')
zig: $(zig version)
ort: libonnxruntime.so.1.25.1 (개발보드 venv 보관본, C API 22 하위호환)
EOF
# 보드에서 md5sum -c 로 확인할 수 있는 형식("해시  경로").
( cd "$STAGE" && find . -type f ! -name MANIFEST.md5 | sort | xargs md5 -r | awk '{print $1"  "$2}' > MANIFEST.md5 )

tarball="$OUT_ROOT/siren-$commit$dirty.tar.gz"
COPYFILE_DISABLE=1 tar -czf "$tarball" -C "$OUT_ROOT/bundle" siren
echo "✅ $STAGE"
echo "✅ $tarball ($(du -h "$tarball" | cut -f1))"
