"""log-mel 상수 자산 추출(import-only, 원본 불변).

npz(yamnet_frontend_constants_16k_15600_96x64.npz)에서 커밋용 소형 자산을 뽑는다:
- window.bin     : float32[400]      (periodic Hann, exact)
- mel_weights.bin: float32[257*64]   (row-major, exact)
두 파일(≈67KB)만 go_port/internal/logmel/assets/ 에 커밋한다.
provenance(소스 npz sha256 + 각 자산 sha256)는 assets/PROVENANCE.txt 에 기록(GD-021 방식).

matmul(참조/ONNX-exact) backend용 rfft_const_t(2*512*257≈1MB)는 **로컬 전용**(리포 미커밋):
--rfft-out 지정 시에만 덤프(parity 테스트에서만 사용).

실행: conda activate py310 && python3 tools/logmel/gen_logmel_assets.py
"""

from __future__ import annotations

import argparse
import hashlib
from pathlib import Path

import numpy as np

_REPO = Path(__file__).resolve().parents[2]
_NPZ = _REPO / "Python" / "src" / "models" / "yamnet_frontend_constants_16k_15600_96x64.npz"
_ASSETS = _REPO / "go_port" / "internal" / "logmel" / "assets"


def _sha256(b: bytes) -> str:
    return hashlib.sha256(b).hexdigest()


def main() -> None:
    ap = argparse.ArgumentParser()
    ap.add_argument("--npz", default=str(_NPZ))
    ap.add_argument("--rfft-out", default="", help="rfft_const_t float32 .bin 로컬 덤프 경로(선택, 미커밋)")
    args = ap.parse_args()

    npz_bytes = Path(args.npz).read_bytes()
    z = np.load(args.npz)

    window = np.ascontiguousarray(z["window"], dtype="<f4")
    mel = np.ascontiguousarray(z["mel_weights"], dtype="<f4")  # (257,64) row-major
    assert window.shape == (400,), window.shape
    assert mel.shape == (257, 64), mel.shape

    _ASSETS.mkdir(parents=True, exist_ok=True)
    win_b = window.tobytes()
    mel_b = mel.tobytes()
    (_ASSETS / "window.bin").write_bytes(win_b)
    (_ASSETS / "mel_weights.bin").write_bytes(mel_b)

    prov = [
        "log-mel 상수 자산 provenance (GD-021)",
        f"source npz: {Path(args.npz).name}",
        f"  npz sha256: {_sha256(npz_bytes)}",
        f"window.bin: float32[400] little-endian, sha256 {_sha256(win_b)}",
        f"mel_weights.bin: float32[257*64] row-major little-endian, sha256 {_sha256(mel_b)}",
        "생성: tools/logmel/gen_logmel_assets.py (Python 원본 import만).",
    ]
    (_ASSETS / "PROVENANCE.txt").write_text("\n".join(prov) + "\n", encoding="utf-8")
    print("\n".join(prov))

    if args.rfft_out:
        rfft_t = np.ascontiguousarray(z["rfft_const_t"], dtype="<f4")  # (2,512,257)
        assert rfft_t.shape == (2, 512, 257), rfft_t.shape
        Path(args.rfft_out).write_bytes(rfft_t.tobytes())
        print(f"rfft_const_t → {args.rfft_out} (로컬 전용, 미커밋) sha256 {_sha256(rfft_t.tobytes())}")


if __name__ == "__main__":
    main()
