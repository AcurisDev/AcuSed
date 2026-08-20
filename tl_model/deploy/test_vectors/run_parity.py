"""다중라벨 parity 자체검증 — 6클래스 헤드가 골든 I/O와 일치하는지.
Go/RKNN 통합 시 이 로직을 포팅해 대조. 실행: python run_parity.py (onnxruntime 필요)."""
import json, math
from pathlib import Path
import numpy as np, onnxruntime as ort

HERE = Path(__file__).resolve().parent
MODEL = HERE.parent / "models" / "multilabel_head_v1.onnx"

def main():
    data = json.loads((HERE / "parity_vectors.json").read_text(encoding="utf-8"))
    classes, thr, tol = data["classes"], data["thresholds"], data["tolerance"]["logit_abs"]
    sess = ort.InferenceSession(str(MODEL), providers=["CPUExecutionProvider"])
    worst, ok = 0.0, True
    for v in data["vectors"]:
        x = np.asarray(v["embedding"], dtype=np.float32)[None, :]
        logits = sess.run(["logits"], {"embedding": x})[0][0]
        probs = 1/(1+np.exp(-logits))
        d = float(np.max(np.abs(logits - np.asarray(v["expected_logits"]))))
        worst = max(worst, d); ok = ok and d < tol
        fired = [c for i,c in enumerate(classes) if probs[i] >= thr[c]]
        print(f"  [{'OK' if d<tol else 'FAIL'}] {v['id'][:34]:34} Dlogit {d:.1e}  fired={fired}")
    print(f"\n최대 Dlogit = {worst:.2e} (tol {tol}) -> {'PASS' if ok else 'FAIL'}")
    print("클래스별 임계 초과 = 해당 클래스 프레임. 클래스 순서:", classes)

if __name__ == "__main__":
    main()
