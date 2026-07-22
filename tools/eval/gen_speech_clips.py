#!/usr/bin/env python3
"""발화 평가용 합성 클립 생성기 (015, Review_Improve P2+P3 선행 단계).

**왜 합성인가 — 원본 조각으로는 speech FSM을 측정할 수 없다.**

소재인 `Python/src/temp_record/NNNN_raw.wav`는 실측 "녹음"이 아니라 **ASR 디버그 덤프**다
(`acu_sed/threads/asr_thread.py`의 `_wav_dir = Path("temp_record")`). 167쌍 중 166개가 정확히
2.5초 = `AsrConfig.max_audio_seconds` 상한이며, **이전 실행의 트리거 경계에서 잘려나온 조각**이다.

그래서 그대로 쓰면 speech FSM 기준선이 공허해진다(실측):

    원본 2.5s 그대로            → segment_cmd = 0
    2.5s 무음 갭으로 이어붙임   → segment_cmd = 0
    4.5s 갭                     → segment_cmd = 1  ✅

이유는 `speech.Config.SilenceHangoverSteps = 6`이다. 세그먼트가 **닫히려면** 발화 뒤에
6 hop × 0.48s = **2.88초**의 무음이 필요한데, 2.5초 조각에는 그만한 뒤꼬리가 존재하지 않는다.
→ 발화 조각 사이에 충분한 무음을 넣어 **시작·끝 경계가 생기는** 클립을 합성한다.

**결정적**: 소재 파일명·갭 길이·순서를 코드에 고정한다(랜덤 없음). 같은 입력이면 같은 바이트가
나오므로 기준선이 재현된다.

원본은 **읽기만** 한다(CLAUDE.md 절대 규칙).

사용법:
    python3 tools/eval/gen_speech_clips.py [--out go_port/testdata/eval/clips]
"""

from __future__ import annotations

import argparse
import math
import struct
import sys
import wave
from pathlib import Path

REPO = Path(__file__).resolve().parents[2]
SRC_DIR = REPO / "Python" / "src" / "temp_record"
DEFAULT_OUT = REPO / "go_port" / "testdata" / "eval" / "clips"

SAMPLE_RATE = 16000

# 세그먼트가 닫히기까지 필요한 무음은 hangover(2.88s)보다 **길다**. 실측으로 분해하면:
#   ① SED 윈도우(0.96s)가 발화를 끌고 가는 지연        ~1.0s
#   ② speech FSM EMA(α=0.25)가 exit 0.20까지 감쇠      ~1.5s
#   ③ silence_hangover_steps 6 × hop 0.48s             2.88s
# 합 ~5.4s. 5.0s 갭으로 만든 첫 시도는 **닫히기 직전에 클립이 끝나** segment_cmd=0이었다.
# → 7.0s로 잡아 경계에서 흔들리지 않게 한다.
LONG_GAP_S = 7.0
# 짧은 갭은 위 합계 미만이라 두 발화가 **하나의 세그먼트로 병합**되어야 한다.
SHORT_GAP_S = 1.5
# 연속 발화(거의 쉬지 않고 말함) — ASR 재트리거 결함 재현용.
CONTINUOUS_GAP_S = 0.5
LEAD_S = 1.0

# 접합부 페이드(초). 무음↔발화를 그냥 이어붙이면 **계단 불연속 = 광대역 클릭**이 생겨
# YAMNet이 Hammer/Knock/Thunk 같은 충격음으로 잡는다(첫 시도에서 실제로 관측됐다).
# 짧은 코사인 페이드로 없앤다 — 발화 내용은 건드리지 않을 만큼 짧다.
FADE_S = 0.02

# 소재는 `_raw`를 쓴다 — `_processed`는 preprocess_for_asr(trim/normalize)를 이미 거쳐
# 마이크가 주는 것과 다르다. (실측상 detect 결과는 동일했지만 raw가 더 정직한 입력이다.)
#
# **소재 선별**: temp_record는 ASR을 트리거한 **모든** 구간의 덤프라 발화가 아닌 것도 섞여 있다.
# 개별 검사 결과 0003은 `loud_unknown`을, 0008은 아무 이벤트도 내지 않았다. 여기서는
# human_speech만 깨끗이 점화하는 0001·0002·0004·0005·0006만 쓴다(소재를 바꾸면 재검사할 것).
CLIPS = [
    # (출력 이름, [소재 인덱스...], 발화 사이 갭, 설명)
    ("speech_single", [1], LONG_GAP_S,
     "발화 1회 + 충분한 뒤꼬리 무음 → 세그먼트 1개가 닫힌다"),
    ("speech_double", [4, 5], LONG_GAP_S,
     "발화 2회, 갭이 충분히 길다 → 세그먼트 2개(각각 닫힘)"),
    ("speech_merged", [6, 7], SHORT_GAP_S,
     "발화 2회, 갭이 짧다 → 하나의 세그먼트로 병합"),
    # ★ detect는 잡는데 Speech FSM은 못 자르는 실측 케이스(P2 비대칭). 0002는 EMA가
    #   enter(0.35)를 넘은 뒤 candidate_hold(2스텝)를 채우기 전에 exit 아래로 떨어져
    #   CANDIDATE→IDLE로 되돌아간다. detect는 max(EMA,peak_hold) vs 0.60이라 정상 점화한다.
    #   소재 10개 중 1개 꼴(0001·0004~0007·0009~0012는 정상). 기준선에 **0으로 고정**해
    #   임계값을 고치면 여기가 깨지도록 남긴다.
    ("speech_weak_cut", [2], LONG_GAP_S,
     "detect는 발화로 잡지만 Speech FSM은 세그먼트를 못 만든다(P2 비대칭 실측)"),
    ("silence_only", [], LONG_GAP_S,
     "무음만 → 아무것도 점화되지 않아야 한다(오탐 감시)"),
    # ★ ASR 연속 발화 재트리거(GD-051 갭) 재현용. 갭이 hangover보다 짧아 **하나의 연속
    #   발화 구간**으로 보이므로, detect는 시작에서만 트리거 class_event를 낸다.
    #   `TriggerActive` 훅이 nil이면 ASR은 첫 결과 뒤 재진입 경로가 죽어 다시 돌지 않는다.
    #   주의: 하네스(정확 윈도우 종료)로는 ASR을 관측할 수 없다 — wall clock 의존이라
    #   `acu-sed-smoke --timeout`으로 실측한다(GD-071 (G) 참조).
    ("speech_continuous", [1, 4, 5], CONTINUOUS_GAP_S,
     "연속 3발화(갭 0.5s) → ASR 재트리거 결함 재현용(하네스 아닌 smoke로 관측)"),
]


def read_pcm16(path: Path) -> list[int]:
    with wave.open(str(path)) as w:
        if w.getnchannels() != 1 or w.getsampwidth() != 2 or w.getframerate() != SAMPLE_RATE:
            raise SystemExit(
                f"{path.name}: 16kHz mono PCM16을 기대했다 "
                f"({w.getframerate()}Hz {w.getnchannels()}ch {w.getsampwidth()*8}bit)"
            )
        n = w.getnframes()
        return list(struct.unpack(f"<{n}h", w.readframes(n)))


def silence(seconds: float) -> list[int]:
    return [0] * int(SAMPLE_RATE * seconds)


def fade_edges(samples: list[int]) -> list[int]:
    """앞뒤에 짧은 코사인 페이드를 적용해 접합부 클릭을 없앤다."""
    n = int(SAMPLE_RATE * FADE_S)
    if n <= 0 or len(samples) < 2 * n:
        return samples
    out = list(samples)
    for i in range(n):
        w = 0.5 - 0.5 * math.cos(math.pi * i / n)  # 0 → 1
        out[i] = int(out[i] * w)
        out[-1 - i] = int(out[-1 - i] * w)
    return out


def build(indices: list[int], gap_s: float) -> list[int]:
    out = silence(LEAD_S)
    for i, idx in enumerate(indices):
        if i > 0:
            out += silence(gap_s)
        out += fade_edges(read_pcm16(SRC_DIR / f"{idx:04d}_raw.wav"))
    # 마지막 발화 뒤에도 항상 긴 무음을 둔다 — 이게 없으면 마지막 세그먼트가 닫히기 전에
    # 클립이 끝나 segment_cmd를 하나 잃는다(실측으로 확인한 함정).
    out += silence(LONG_GAP_S)
    return out


def write_pcm16(path: Path, samples: list[int]) -> None:
    with wave.open(str(path), "w") as w:
        w.setnchannels(1)
        w.setsampwidth(2)
        w.setframerate(SAMPLE_RATE)
        w.writeframes(struct.pack(f"<{len(samples)}h", *samples))


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--out", type=Path, default=DEFAULT_OUT, help="출력 디렉터리")
    args = ap.parse_args()

    if not SRC_DIR.is_dir():
        print(f"소재 없음: {SRC_DIR}", file=sys.stderr)
        print("temp_record는 gitignore 자산이다 — 이 스크립트는 로컬에서만 실행된다.", file=sys.stderr)
        return 1

    args.out.mkdir(parents=True, exist_ok=True)
    for name, indices, gap, desc in CLIPS:
        for idx in indices:
            p = SRC_DIR / f"{idx:04d}_raw.wav"
            if not p.exists():
                print(f"소재 없음: {p}", file=sys.stderr)
                return 1
        samples = build(indices, gap)
        dst = args.out / f"{name}.wav"
        write_pcm16(dst, samples)
        print(f"{dst.name:22s} {len(samples)/SAMPLE_RATE:6.2f}s  {desc}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
