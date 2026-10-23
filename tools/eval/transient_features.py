#!/usr/bin/env python3
"""순간음(충격음) 특징 추출 — 총성 vs 문·손뼉·풍선 등 비교용 (history/029).

5ms 에너지 열에서 직전 150ms 중앙값보다 ≥18dB 뛰어오르는 지점을 순간음으로 잡고, 각각에 대해
피크 dBFS · 상승 시간 · 크레스트(피크/50ms RMS) · 초반 20ms 스펙트럼 중심·고역 비율 · 잔향 감쇠(-20dB까지) ·
다음 순간음까지 간격을 낸다. 구간(초)을 주면 그 안만 본다.

  python3 tools/eval/transient_features.py sample_data/X.wav [시작초 끝초]
"""
import sys
import wave

import numpy as np


def load(path):
    w = wave.open(path)
    sr = w.getframerate()
    x = np.frombuffer(w.readframes(w.getnframes()), "<i2").astype(np.float64) / 32768.0
    # 100Hz 1차 고역 통과 — 맥 마이크의 저주파 웅웅거림·책상 진동이 중심 주파수·크레스트를 흐린다
    a = np.exp(-2 * np.pi * 100 / sr)
    y = np.empty_like(x)
    prev_x = prev_y = 0.0
    for i, v in enumerate(x):
        prev_y = a * (prev_y + v - prev_x)
        prev_x = v
        y[i] = prev_y
    return y, sr


def transients(x, sr, jump_db=18.0, min_peak_db=-45.0):
    hop = int(0.005 * sr)
    n = len(x) // hop
    e = np.array([np.mean(x[i * hop:(i + 1) * hop] ** 2) for i in range(n)])
    edb = 10 * np.log10(e + 1e-12)
    out, last = [], -1e9
    for i in range(30, n - 100):
        base = np.median(edb[i - 30:i])
        if edb[i] - base >= jump_db and i - last > 20:  # 100ms 안 재검출 금지
            seg = x[i * hop - hop: i * hop + int(0.05 * sr)]
            pk = np.max(np.abs(seg))
            pk_db = 20 * np.log10(pk + 1e-12)
            if pk_db < min_peak_db:
                continue
            pk_i = i * hop - hop + int(np.argmax(np.abs(seg)))
            # 상승 시간: 피크의 10% → 피크까지(ms)
            pre = np.abs(x[max(0, pk_i - int(0.02 * sr)):pk_i + 1])
            above = np.where(pre >= 0.1 * pk)[0]
            rise_ms = (len(pre) - 1 - above[0]) / sr * 1000 if len(above) else 0.0
            w50 = x[pk_i: pk_i + int(0.05 * sr)]
            crest_db = pk_db - 10 * np.log10(np.mean(w50 ** 2) + 1e-12)
            w20 = x[pk_i: pk_i + int(0.02 * sr)] * np.hanning(int(0.02 * sr))
            sp = np.abs(np.fft.rfft(w20, 1024)) ** 2
            f = np.fft.rfftfreq(1024, 1 / sr)
            centroid = float(np.sum(f * sp) / (np.sum(sp) + 1e-12))
            hi_ratio = float(np.sum(sp[f >= 3000]) / (np.sum(sp) + 1e-12))
            lo_ratio = float(np.sum(sp[f < 300]) / (np.sum(sp) + 1e-12))
            # 잔향 감쇠: 5ms 에너지가 피크 대비 -20dB 아래로 처음 내려가는 시간
            k = pk_i // hop
            dec = np.where(edb[k:k + 200] < edb[k] - 20)[0]
            decay_ms = float(dec[0] * 5) if len(dec) else 1000.0
            out.append(dict(t=pk_i / sr, peak_db=pk_db, rise_ms=rise_ms, crest_db=crest_db,
                            centroid=centroid, hi=hi_ratio, lo=lo_ratio, decay_ms=decay_ms))
            last = i
    for a, b in zip(out, out[1:]):
        a["ioi"] = b["t"] - a["t"]
    return out


def summary(name, ts):
    if not ts:
        print(f"{name}: 순간음 없음")
        return
    keys = ["peak_db", "rise_ms", "crest_db", "centroid", "hi", "lo", "decay_ms"]
    print(f"{name}: 순간음 {len(ts)}개")
    for k in keys:
        v = np.array([t[k] for t in ts])
        print(f"  {k:<9} 10/50/90%: {np.percentile(v, 10):8.2f} {np.percentile(v, 50):8.2f} {np.percentile(v, 90):8.2f}")
    ioi = np.array([t["ioi"] for t in ts if "ioi" in t and t["ioi"] < 2.0])
    if len(ioi):
        print(f"  간격<2s  10/50/90%: {np.percentile(ioi, 10):.2f} {np.percentile(ioi, 50):.2f} {np.percentile(ioi, 90):.2f}  ({len(ioi)}쌍)")


if __name__ == "__main__":
    x, sr = load(sys.argv[1])
    if len(sys.argv) >= 4:
        a, b = float(sys.argv[2]), float(sys.argv[3])
        x = x[int(a * sr):int(b * sr)]
    summary(sys.argv[1].split("/")[-1], transients(x, sr))
