#!/usr/bin/env python3
"""리샘플러 교차검증 골든 생성기 (torchaudio 기준) — GD-068.

    conda activate py310 && python3 tools/golden/gen_resample_golden.py

## 왜 "torchaudio 출력 재현"이 목표가 아닌가

torchaudio `resample`은 **Hann 창 sinc 보간**(`sinc_interp_hann`, `lowpass_filter_width=6`,
`rolloff=0.99`)이고, Go(`internal/audio/resample.go`)는 **Kaiser windowed-sinc 폴리페이즈**다.
필터 설계가 다르므로 임펄스 응답이 다르고, 따라서 **샘플 단위 ±1e-4 일치는 원리적으로 불가능**하다.
다른 골든(detect/asr)처럼 tight tolerance를 걸면 영원히 red다 — 이 골든은 그 함정을 피하려고
**의도적으로 다른 판정 기준**을 쓴다.

대신 "설계 차이에는 둔감하고 gross error(비율 오류·타이밍 밀림·앨리어싱 누출·부호/스케일 붕괴)에는
민감한" 두 지표로 잠근다:

1. **대역별 에너지비**(`bands`): 0~7kHz를 옥타브형 대역으로 나눠 Go/torchaudio 에너지를 dB로 비교.
   통과대역 스펙트럼이 어긋나면 즉시 잡힌다. 7~8kHz는 두 설계의 롤오프가 **정당하게** 다르므로
   (torchaudio는 rolloff=0.99로 7.5kHz에서 -3.6dB, Go Kaiser는 거의 평탄) 느슨한 한계만 둔다.
2. **최적 지연 정규화 상호상관**(`corr`): 대역제한 시나리오에서 두 출력의 파형 상관.
   필터마다 group delay가 달라 상수 시프트는 허용(최적 lag 탐색)하되, 파형이 깨지면 잡힌다.

3. 추가로 `stopband.json`에 torchaudio의 **앨리어싱 감쇠 실측치**를 남긴다. Go 테스트는
   "모든 프로브 주파수에서 torchaudio **이상**"을 단언한다 — 절대 스펙(≥10kHz에서 -45dB)과 함께
   이중 게이트. 참고로 torchaudio 자신의 8.5kHz 감쇠는 -10.8dB뿐이라, "8kHz 이상 전부 -45dB"는
   torchaudio도 만족하지 못하는 과한 스펙이다(전이대역이 0폭일 수 없으므로 당연).

## 출력 구조

    go_port/testdata/resample/
      manifest.json            시나리오 목록 + 판정 파라미터
      stopband.json            torchaudio 앨리어싱 감쇠 실측(rate → freq → dB)
      <scenario>/
        input.f32              입력 mono float32 LE @ in_rate
        expected.f32           torchaudio 16k 출력 float32 LE

파형은 JSON이 아니라 **raw float32 LE**로 둔다(텍스트 변환 손실 없음 + 용량). 다른 골든의
JSON 관례와 다른 유일한 지점이며, 이유는 이 문단이 근거다.
"""

import json
import os
import numpy as np
import torch
import torchaudio

OUT_ROOT = os.path.join(
    os.path.dirname(os.path.abspath(__file__)), "..", "..", "go_port", "testdata", "resample"
)
TARGET = 16000

# 앨리어싱 감쇠 프로브(출력 Nyquist 8kHz 초과 순음 → 출력에 남는 에너지 = 전부 누출).
PROBE_FREQS = [8500, 9000, 10000, 12000, 15000, 20000]
PROBE_RATES = [48000, 44100, 24000]


def resample(x: np.ndarray, in_rate: int) -> np.ndarray:
    t = torch.tensor(x, dtype=torch.float32)
    return torchaudio.functional.resample(t, in_rate, TARGET).numpy().astype(np.float32)


def tone(rate: int, freq: float, amp: float, n: int) -> np.ndarray:
    return (amp * np.sin(2 * np.pi * freq * np.arange(n) / rate)).astype(np.float32)


def multitone(rate: int, freqs, amp: float, n: int) -> np.ndarray:
    """정상(stationary) 다중 순음. 대역별 에너지가 시간 위치와 무관하게 잘 정의된다.

    **스윕(chirp)을 쓰지 않는 이유**: 처프는 대역 에너지가 곧 "그 주파수를 지나던 시각"이라
    시간·주파수가 얽힌다. 창(Hann) 가중이 구간마다 다르므로, 신호 초반에 지나가는 저역은
    크게 억제되는 반면 후반의 고역 앨리어스는 그대로 남아 **앨리어싱을 더 잘 막는 쪽이
    오히려 대역 에너지가 낮게** 나온다(실측: Go가 2~4kHz에서 -7.6dB). 판정 지표가
    우수함을 결함으로 오독하는 것이라, 정상 신호로 대체했다."""
    t = np.arange(n) / rate
    sig = np.zeros(n, dtype=np.float64)
    for i, f in enumerate(freqs):
        if f >= rate / 2:
            continue
        sig += np.sin(2 * np.pi * f * t + 0.37 * i)  # 위상 분산(크레스트 팩터 완화)
    sig /= np.max(np.abs(sig)) + 1e-12
    return (amp * sig).astype(np.float32)


def am_burst(rate: int, n: int) -> np.ndarray:
    """1kHz 반송파 + 뚜렷한 버스트 포락. 포락 상관(타이밍 게이트)용."""
    t = np.arange(n) / rate
    env = np.zeros(n)
    dur = n / rate
    for lo, hi in ((0.05, 0.15), (0.22, 0.28), (0.35, 0.48)):
        m = (t >= lo * dur / 0.5) & (t < hi * dur / 0.5)
        env[m] = 1.0
    # 클릭 방지용 짧은 스무딩(광대역 트랜지언트가 판정을 흐리지 않게).
    k = max(1, int(rate * 0.004))
    env = np.convolve(env, np.hanning(k) / (np.hanning(k).sum() + 1e-12), mode="same")
    return (0.6 * env * np.sin(2 * np.pi * 1000 * t)).astype(np.float32)


def speechlike(rate: int, n: int) -> np.ndarray:
    """대역제한(≤5kHz) 유사 음성: 기본주파수 harmonics + 포먼트 강조(정상 신호)."""
    t = np.arange(n) / rate
    sig = np.zeros(n, dtype=np.float64)
    f0 = 140.0
    for k in range(1, 36):
        f = f0 * k
        if f > 5000:
            break
        # 포먼트 근사(700/1200/2600Hz 부근 강조).
        g = sum(np.exp(-(((f - fc) / bw) ** 2)) for fc, bw in ((700, 250), (1200, 350), (2600, 600)))
        sig += (g / k) * np.sin(2 * np.pi * f * t + k * 0.7)
    # **포락을 걸지 않는다**: 대역 에너지 판정이 시간 위치에 좌우되지 않도록 정상 신호로 둔다.
    sig /= np.max(np.abs(sig)) + 1e-12
    return (0.6 * sig).astype(np.float32)


def white_noise(rate: int, n: int, seed: int) -> np.ndarray:
    rng = np.random.default_rng(seed)
    return (0.3 * rng.standard_normal(n)).astype(np.float32)


def main():
    os.makedirs(OUT_ROOT, exist_ok=True)

    dur = 0.5  # 초. 판정에 충분하고 fixture 용량이 작다.
    scenarios = []

    def add(name, in_rate, x, kind, note):
        n = len(x)
        y = resample(x, in_rate)
        d = os.path.join(OUT_ROOT, name)
        os.makedirs(d, exist_ok=True)
        x.astype("<f4").tofile(os.path.join(d, "input.f32"))
        y.astype("<f4").tofile(os.path.join(d, "expected.f32"))
        scenarios.append(
            {
                "scenario": name,
                "in_rate_hz": in_rate,
                "out_rate_hz": TARGET,
                "in_samples": int(n),
                "out_samples": int(len(y)),
                # kind가 판정 방식을 고른다:
                #   "tone"       = 대역에너지 + 파형 상관
                #   "stationary" = 대역에너지만(정상 신호)
                #   "modulated"  = 대역에너지 + 포락 상관
                "kind": kind,
                "note": note,
            }
        )
        print(f"  {name:24s} {in_rate}→{TARGET}  {n}→{len(y)}")

    for rate in (48000, 44100):
        n = int(rate * dur)
        tag = f"{rate // 1000}k" if rate % 1000 == 0 else "44k1"
        add(f"tone_1k_{tag}", rate, tone(rate, 1000, 0.5, n), "tone",
            "통과대역 중앙 순음 — 진폭 보존 + 파형 상관(저역이라 group delay 영향 작음)")
        add(f"multitone_pb_{tag}", rate,
            multitone(rate, [250 * k for k in range(1, 24)], 0.5, n), "stationary",
            "통과대역 다중 순음(≤5.75kHz) — 대역별 이득 평탄성")
        add(f"speechlike_{tag}", rate, speechlike(rate, n), "stationary",
            "유사 음성(≤5kHz) — 실사용 신호에 가까운 대조")
        add(f"multitone_wide_{tag}", rate,
            multitone(rate, [500 * k for k in range(1, 41)], 0.5, n), "stationary",
            "Nyquist 초과 포함 다중 순음 — 대역별 앨리어스 유입 대조")
        add(f"white_noise_{tag}", rate, white_noise(rate, n, seed=1234 + rate), "stationary",
            "광대역 잡음 — 스펙트럼 전역 대조(Hiss/White noise 클래스 회귀 방어)")
        add(f"am_burst_{tag}", rate, am_burst(rate, n), "modulated",
            "버스트 포락 1kHz — 포락 상관(타이밍/드롭아웃 게이트)")

    # 24k(sample_sound/glass_3.wav이 24k) 최소 커버리지.
    n24 = int(24000 * dur)
    add("white_noise_24k", 24000, white_noise(24000, n24, seed=24000), "stationary",
        "24kHz 소스(glass_3.wav) 경로")

    # 스톱밴드 참조: torchaudio 실측 감쇠(dB, 클수록 좋음).
    ref = 0.5 / np.sqrt(2.0)
    stopband = {}
    for rate in PROBE_RATES:
        per = {}
        for f in PROBE_FREQS:
            if f >= rate / 2:
                continue
            x = tone(rate, f, 0.5, rate * 2)
            y = resample(x, rate).astype(np.float64)
            tail = y[len(y) // 4:]  # 시작 전이 skip
            rms = float(np.sqrt((tail ** 2).mean()))
            per[str(f)] = round(float(20 * np.log10(ref / (rms + 1e-15))), 2)
        stopband[str(rate)] = per
        print(f"  stopband {rate}: {per}")

    with open(os.path.join(OUT_ROOT, "manifest.json"), "w") as fp:
        json.dump(
            {
                "generator": "tools/golden/gen_resample_golden.py",
                "reference": {
                    "torch": torch.__version__,
                    "torchaudio": torchaudio.__version__,
                    "method": "sinc_interp_hann, lowpass_filter_width=6, rolloff=0.99 (torchaudio defaults)",
                },
                "scenarios": scenarios,
            },
            fp,
            indent=2,
        )
    with open(os.path.join(OUT_ROOT, "stopband.json"), "w") as fp:
        json.dump(
            {
                "note": "torchaudio 실측 앨리어싱 감쇠(dB). Go는 모든 항목에서 이 값 이상이어야 한다.",
                "probe_amp": 0.5,
                "measure": "출력 tail RMS 대비 입력 RMS(0.5/sqrt2), 20*log10",
                "attenuation_db": stopband,
            },
            fp,
            indent=2,
        )
    print(f"\nwrote {len(scenarios)} scenarios → {os.path.normpath(OUT_ROOT)}")


if __name__ == "__main__":
    main()
