"""
parity 자체검증 — deploy 헤드가 골든 I/O와 일치하는지 확인 (레퍼런스 구현).
Go/RKNN 통합 시 이 로직을 포팅해 같은 결과가 나오는지 대조하라.

실행: python run_parity.py   (onnxruntime 필요)
"""
import json
import math
from pathlib import Path

import numpy as np
import onnxruntime as ort

HERE = Path(__file__).resolve().parent
MODEL = HERE.parent / "models" / "scream_head_v1.onnx"


def main():
    data = json.loads((HERE / "parity_vectors.json").read_text(encoding="utf-8"))
    tol = data["tolerance"]["logit_abs"]
    thr = data["threshold"]
    sess = ort.InferenceSession(str(MODEL), providers=["CPUExecutionProvider"])

    worst = 0.0
    ok = True
    for v in data["vectors"]:
        x = np.asarray(v["embedding"], dtype=np.float32)[None, :]
        logit = float(sess.run(["logit"], {"embedding": x})[0][0, 0])
        prob = 1 / (1 + math.exp(-logit))
        d = abs(logit - v["expected_logit"])
        worst = max(worst, d)
        flag = "scream" if prob >= thr else "-"
        status = "OK" if d < tol else "FAIL"
        if d >= tol:
            ok = False
        print(f"  [{status}] {v['id'][:40]:40} logit {logit:+.4f} (exp {v['expected_logit']:+.4f}, Δ{d:.1e}) "
              f"prob {prob:.3f} {flag}")
    print(f"\n최대 Δlogit = {worst:.2e}  (tol {tol})  → {'PASS' if ok else 'FAIL'}")
    print(f"임계값 threshold={thr}: prob>=threshold 이면 scream 프레임.")


if __name__ == "__main__":
    main()
