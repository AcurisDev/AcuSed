# 리샘플러 교차검증 골든 (torchaudio 기준) — GD-068

생성: `conda activate py310 && python3 tools/golden/gen_resample_golden.py`
대조: `go test ./internal/audio/ -run TestResample`

## 이 골든의 판정 기준이 다른 골든과 다른 이유 ★

detect·asr·logmel 골든은 Python 원본을 **1:1 포팅**한 것이라 `±1e-4`(GD-009) 같은 tight
tolerance가 옳다. 그러나 리샘플러는 **포팅이 아니라 독립 구현**이다:

| | 필터 설계 |
|---|---|
| torchaudio `resample` | Hann 창 sinc 보간 (`sinc_interp_hann`, `lowpass_filter_width=6`, `rolloff=0.99`) |
| Go `internal/audio/resample.go` | Kaiser windowed-sinc 폴리페이즈 (`beta=8.6`, 128 taps/phase) |

임펄스 응답 자체가 다르므로 **샘플 단위 일치는 원리적으로 불가능**하다.
"torchaudio 출력을 재현한다"를 목표로 삼으면 영원히 red다 — 후임자가 가장 헷갈릴 지점이라
명문화해 둔다. 대신 **설계 차이에는 둔감하고 gross error에는 민감한** 3층으로 잠근다.

### 1층: 절대 스톱밴드 스펙 (`TestResamplerMeetsAliasSpec`, fixture 불필요)

10kHz 이상 신호의 앨리어싱 누출 **≤ -45dB**. 결함을 직접 기술하는 테스트라 이게 진짜 게이트다.

**왜 하한이 8kHz가 아니라 10kHz인가**: 전이대역은 0폭일 수 없으므로 "8kHz 바로 위에서 -45dB"는
어떤 FIR로도 불가능하다. 기준인 torchaudio 자신도 8.5kHz에서 **-10.8dB**뿐이다. 리뷰 문서가
인용한 "torchaudio -45dB"는 **10kHz 실측치**다(→ `stopband.json`). 8.5k/9k 전이대역은 절대
스펙 대신 2층의 상대 비교로 잠근다.

### 2층: torchaudio 대비 상대 비교

- `stopband.json` — torchaudio의 앨리어싱 감쇠 실측(rate → freq → dB).
  Go는 **모든 프로브에서 이 값 이상**이어야 한다(`TestResampleStopbandBeatsTorchaudio`).
- 시나리오별 **대역 에너지비**(`TestResampleGoldenVsTorchaudio`):
  - **≤6kHz**: ±0.5dB. 두 설계 모두 이 구간은 평탄하다(torchaudio 실측 ±0.04dB).
  - **6~8kHz**: ±6dB로 느슨. torchaudio는 `rolloff=0.99`로 6kHz -0.13 → 7kHz -1.78 →
    7.5kHz -3.67dB로 롤오프하는 반면 Go(Kaiser 128탭)는 7kHz에서도 -0.02%로 평탄하다.
    **차이가 결함이 아니라 설계 선택**인 유일한 구간이라 tight tolerance를 걸면 안 된다.
  - **잡음 바닥 가드**: 신호 전체 에너지 대비 **-60dB 미만**인 대역은 건너뛴다.
    (예: 1kHz 순음의 2~4kHz 대역은 전체 대비 -148dB — 가드가 없으면 두 구현의 *잡음 바닥*을
    비교하는 무의미한 판정이 된다. 이 가드가 없어 초기 구현이 오탐했다.)
- 시간영역 게이트:
  - `tone` 시나리오: 원파형 상호상관 ≥ 0.99(최적 정수 lag 탐색).
  - `modulated` 시나리오: **포락(10ms 프레임 RMS) 상관** ≥ 0.99.

**원파형 상관을 주 지표로 쓰지 않는 이유**: 두 필터의 group delay 차이가 정수가 아닌
**분수 샘플**이라 정수 lag 정렬로는 고역 위상이 맞지 않는다. 실측상 1kHz 순음은 0.998이지만
5kHz까지 성분이 있는 신호는 **0.07**까지 떨어진다 — 결함이 아니라 지표의 한계다. 서로 다른
설계의 필터 대조는 크기(magnitude) 영역이 표준이고, 타이밍 감시는 지연에 둔감한 포락 상관이 맡는다.

### 3층: 16k 패스스루

`TestFileSource16kIsBytewisePassthrough` — 16k 입력은 `ident` 경로로 **바이트 동일**.
기존 골든(detect·sed_onnx·sed_logmel·logmel·asr_*)이 전부 16k 입력이므로 이것이 그들의 국소 증명이다.

## 시나리오 설계: 왜 스윕(chirp)이 아니라 정상 신호인가 ★

처프는 **대역 에너지가 곧 "그 주파수를 지나던 시각"**이라 시간·주파수가 얽힌다. 판정용 Hann 창의
가중이 구간마다 다르므로:

- 신호 초반에 지나가는 저역 → 창에 크게 억제됨
- 후반 고역이 접혀 들어온 앨리어스 → 창 가중이 높아 그대로 남음

결과적으로 **앨리어싱을 더 잘 막는 구현이 오히려 대역 에너지가 낮게** 나온다(초기 실측: Go가
2~4kHz에서 -7.6dB로 "실패"). 우수함을 결함으로 오독하는 지표라, 대역 에너지가 시간 위치와
무관하게 잘 정의되는 **정상(stationary) 신호**로 대체했다.

| kind | 시나리오 | 판정 |
|---|---|---|
| `tone` | `tone_1k_*` | 대역 에너지 + 원파형 상관 |
| `stationary` | `multitone_pb_*`, `speechlike_*`, `multitone_wide_*`, `white_noise_*` | 대역 에너지 |
| `modulated` | `am_burst_*` | 대역 에너지 + 포락 상관 |

레이트 커버리지: **48000**(대다수 마이크·시드 클립) / **44100**(시드 클립) / **24000**
(`sample_sound/glass_3.wav`). `multitone_wide_*`는 Nyquist 초과 성분을 포함해 대역별 앨리어스
유입을 직접 대조하고, `white_noise_*`는 `Hiss`/`White noise` 클래스 부풀림 회귀를 방어한다.

## 파일 구조

```
manifest.json           시나리오 목록 + 기준 버전(torch/torchaudio) + kind
stopband.json           torchaudio 앨리어싱 감쇠 실측(dB)
<scenario>/input.f32    입력 mono float32 LE @ in_rate
<scenario>/expected.f32 torchaudio 16k 출력 float32 LE
```

파형은 JSON이 아니라 **raw float32 LE**로 둔다(텍스트 변환 손실 없음 + 용량). 다른 골든의
JSON 관례와 다른 유일한 지점이다.
