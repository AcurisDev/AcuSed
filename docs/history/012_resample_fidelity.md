# 012 — 캡처 적응 경로 정합 (FileSource resample + 안티앨리어싱 + parity 골든)

> 실행: 2026-07-20. [Review_Improve.md](../Review_Improve.md) §2 **P0** 구현. 결정: [GD-068](../decisions.md#gd-068--파일-리플레이-캡처-적응-경로-정합--리샘플러-품질-스펙)(신규) / [GD-019](../decisions.md#gd-019--filesource-포맷-적응-정책)(Superseded).
> 번호 주의: `docs/prompts/`가 010까지·`docs/history/`가 011까지라 한 칸 어긋나 있었다. "프롬프트 번호 = history 번호" 불변식을 우선해 **011을 건너뛰고 012부터** 재정렬(프롬프트 012 ↔ 이 파일).

## 한 일

한 코드에 모여 있던 세 결함을 함께 풀었다.

1. **파일 리플레이가 시드 클립을 열지 못했다.** `NewFileSourceFromWAV`가 sr≠16k를 에러로 반환(GD-019). `Python/src/sample_sound/`는 전부 44.1k/48k/24k **스테레오**라, P1 튜닝 하네스(013)가 착수 즉시 막히는 상태였다.
2. **리샘플러 안티앨리어싱 부실.** `ResampleTaps` 기본 32 → 48k의 10kHz가 -21.9dB밖에 안 막혔다(handoff "미해결 최우선 결함").
3. **어떤 골든도 이 경로를 통과하지 않았다.** 기존 골든은 전부 16k 입력이라 리샘플러가 `ident` 패스스루로 빠져나갔다.

(1)을 풀면 48k 파일 리플레이가 곧 (3)의 회귀 테스트가 되고, 그 위에서 (2)를 고쳐야 P1이 결함 섞인 스펙트럼에서 임계값을 잡는 사고를 피한다 — 이 순서가 P0을 P1보다 앞에 둔 이유다.

### (a) FileSource 적응 배선

`NewFileSourceFromWAV`가 sr≠target일 때 **`audio.Adapter`(= LiveSource가 쓰는 바로 그 적응기)** 를 `Channels: 1`로 경유해 16k mono로 적응한다. `Resampler`를 직접 부르지 않고 Adapter를 고른 이유: 목표가 "파일과 라이브가 **같은 적응 코드**를 탄다"이기 때문이다(경로가 갈리면 골든의 의미가 준다). `ParseWAVMono`가 이미 downmix를 마쳐 `downmixInto`는 무비용 패스스루가 된다. 라이브와 동일하게 **블록 단위 스트리밍**으로 밀어넣어 리샘플러 history 유지까지 같은 상태를 거친다.

- 적응 목적지는 엔진 고정 16k(GD-005)뿐 — 그 외 target은 명확한 에러.
- `sampleRate`/`DurationSeconds()`/`stream_ts`는 **적응 후 16k 기준**으로 일관.
- **16k 입력은 바이트 동일 패스스루**(`ident`) — 기존 골든 불변의 근거.
- `NewFileSource`(이미 적응된 샘플 직접 주입) 시그니처·동작은 불변.

### (b) 안티앨리어싱 상향 — `ResampleTaps` 32 → 128

`DefaultResampleTaps`/`DefaultResampleBeta` 상수 신설(`capture.go`), `NewCaptureAdapter`·`NewResampler` 폴백이 공유. beta는 8.6 유지.

48k→16k는 gcd 약분으로 L=1·M=3이라 프로토타입 길이 `n = p*l = p` — **phase당 탭 수가 곧 총 필터 길이**다. 탭 수를 스윕해 스펙을 만족하는 최소값을 골랐다.

### (c) 리샘플러 parity 골든 (이 슬라이스의 핵심 산출물)

`tools/golden/gen_resample_golden.py` 신설 → `go_port/testdata/resample/`(13 시나리오 + `stopband.json`, 1.3MB). 판정은 **3층**:

1. **절대 스톱밴드 스펙**(`resample_quality_test.go`, fixture·Python 불필요): 10kHz 이상 앨리어싱 누출 ≤ -45dB + 통과대역(1k/4k/7kHz) ±0.5% 평탄성.
2. **torchaudio 교차검증**(`resample_golden_test.go`): 모든 프로브에서 torchaudio 이상 + 대역 에너지비 + 시간영역 상관.
3. **16k 패스스루 바이트 동일**(`source_test.go`).

## 변경 파일

| 파일 | 내용 |
|---|---|
| `go_port/internal/audio/source.go` | `NewFileSourceFromWAV` 적응 배선 + `adaptToEngineRate` 신설 |
| `go_port/internal/audio/capture.go` | `DefaultResampleTaps=128`/`DefaultResampleBeta=8.6` 상수 + 근거 주석 |
| `go_port/internal/audio/resample.go` | 폴백 탭 수를 공유 상수로 |
| `go_port/internal/audio/resample_quality_test.go` | **신규** 절대 스펙 게이트(스톱밴드·통과대역·32탭 fail 고정) |
| `go_port/internal/audio/resample_golden_test.go` | **신규** torchaudio 교차검증(대역 에너지·상관·스톱밴드 대조) |
| `go_port/internal/audio/source_test.go` | GD-019 테스트를 GD-068 계약으로 교체 + 패스스루/스테레오48k/블록불변 테스트 |
| `tools/golden/gen_resample_golden.py` | **신규** 골든 생성기 |
| `go_port/testdata/resample/**` | **신규** fixture 13종 + `stopband.json` + `README.md` |
| `docs/decisions.md` | GD-068 추가, GD-019 Superseded |

## 검증

```
cd go_port && go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...
```

**전부 green** — 기존 골든(detect·sed_onnx·sed_logmel·logmel·asr_*) 전 항목 통과 = 16k 경로 불변의 증명. `go build -tags live ./...`·`go vet -tags zmq ./...` 통과.

### 측정한 스톱밴드 dB 수치 (전후)

48k→16k, 앨리어싱 감쇠(클수록 좋음):

| 주파수 | 32탭(구) | **128탭(신)** | torchaudio |
|---|---|---|---|
| 8.5kHz | 8.7 | **22.5** | 10.8 |
| 9kHz | 12.2 | **72.8** | 16.8 |
| **10kHz** | **21.9** | **119.9** | **45.2** |
| 12kHz | 67.3 | 101.3 | 54.9 |
| 15kHz | 119.8 | 112.7 | 73.2 |
| 7kHz 통과대역 | **-24.6%(-2.5dB)** | **-0.02%** | -18.5%(-1.8dB) |

- 32탭 10kHz **-21.9dB**는 handoff가 기록한 "-22dB"와 정확히 일치 — 결함을 재현한 뒤 고쳤다.
- **부수 발견(문서에 없던 두 번째 결함)**: 32탭은 전이대역이 너무 넓어 **7kHz 통과대역까지 -2.5dB 깎아먹고 있었다**. 128탭에서 -0.02%로 해소.
- 96탭도 앨리어싱 스펙은 만족하나 7kHz가 -1.17%라 통과대역 평탄성(±0.5%)에서 탈락 → **128 채택**.
- **연산량(추정 아닌 측정)**: 48k 1초 리샘플 1.03ms → **2.85ms**(Apple M1 Pro, RTF 0.003). group delay 1.33ms(hop 0.48s 대비 무의미).

### 회귀 테스트가 실제로 회귀를 잡는가

`DefaultResampleTaps`를 32로 되돌려 확인:

```
--- FAIL: TestResamplerMeetsAliasSpec        10000Hz alias 감쇠 21.9 dB < 스펙 45 dB
--- FAIL: TestResampleStopbandBeatsTorchaudio 10000Hz: Go 21.9 dB < torchaudio 45.2 dB
--- FAIL: TestResamplerPassbandFlatness
```

`TestLegacy32TapsFailsSpec`으로 "32탭은 스펙 미달"을 상시 고정했다(측정 로직이 망가지면 이 테스트가 깨진다).

### 실증 — P1 착수 가능의 실질 증명

`sample_sound/` **12개 클립 전부**(48k/44.1k/24k 스테레오) `acu-sed-smoke` 리플레이 성공.

```
변경 전: acu-sed-smoke: audio: WAV sample rate 48000 != engine 16000 (resample not supported in Phase 1)  → exit 1
변경 후: acu-sed-smoke done: backend=dummy sed_score=3 ... final_severity=NORMAL
```

## 결정

- **[GD-068](../decisions.md#gd-068--파일-리플레이-캡처-적응-경로-정합--리샘플러-품질-스펙)** 신규 — 파일 리플레이 적응 정책 / 탭 수 128과 근거 / **리샘플러 parity의 정의**.
- **[GD-019](../decisions.md#gd-019--filesource-포맷-적응-정책) Superseded** — 요약표 상태 + 상세 본문 둘 다 표기(조용히 수정 금지).

### ★ 후임자가 가장 헷갈릴 지점: 리샘플러 parity는 "torchaudio 재현"이 아니다

detect/asr 골든은 Python 원본의 **1:1 포팅**이라 ±1e-4(GD-009)가 옳다. 그러나 리샘플러는 **독립 구현**이다 — torchaudio는 Hann 창 sinc 보간(`sinc_interp_hann`, width=6, `rolloff=0.99`), Go는 Kaiser windowed-sinc 폴리페이즈. 임펄스 응답이 다르므로 **샘플 단위 일치는 원리적으로 불가능**하고, tight tolerance를 걸면 영원히 red다. 그래서 "설계 차이에 둔감 + gross error에 민감"한 지표를 쓴다.

**하한을 8kHz가 아니라 10kHz로 잡은 이유**도 같은 맥락이다: 전이대역은 0폭일 수 없어 "8kHz 바로 위에서 -45dB"는 어떤 FIR로도 불가능하고, 기준인 torchaudio 자신도 8.5kHz에서 -10.8dB뿐이다. 리뷰 문서가 인용한 "torchaudio -45dB"는 **10kHz 실측치**였다. 8.5k/9k 전이대역은 절대 스펙 대신 "torchaudio 이상" 상대 비교로 잠갔다.

### 지표 설계에서 배운 것 (같은 함정 재발 방지)

작업 중 셋 다 **실제로 오탐을 냈고**, 고친 뒤 통과했다:

- **잡음 바닥 가드 필수** — 1kHz 순음의 2~4kHz 대역은 전체 대비 **-148dB**다. 가드 없이 비교하면 두 구현의 *잡음 바닥*을 대조해 "+22dB 불일치"로 오탐한다. → 전체 에너지 대비 -60dB 미만 대역은 건너뛴다.
- **스윕(chirp)을 시나리오로 쓰면 안 된다** — 처프는 대역 에너지가 곧 "그 주파수를 지나던 시각"이라 판정 창 가중과 얽힌다. 초반 저역은 창에 억제되고 후반 고역 앨리어스는 남아, **앨리어싱을 더 잘 막는 구현이 오히려 낮은 점수**를 받는다(실측: Go가 2~4kHz에서 -7.6dB로 "실패"). → 정상(stationary) 신호로 대체.
- **원파형 상호상관은 주 지표로 부적합** — group delay 차이가 **분수 샘플**이라 정수 lag 정렬로 고역 위상이 안 맞는다(1kHz 순음 0.998 vs 5kHz 성분 신호 **0.07**). → 크기 영역(대역 에너지)이 주 지표, 타이밍은 지연에 둔감한 **포락 상관**이 담당.

## 알려진 한계

- **8~9kHz 전이대역은 여전히 -22~-73dB**(128탭). 절대 스펙을 10kHz부터 건 이유가 이것이며, torchaudio 대비로는 모든 프로브에서 우위다. 더 좁히려면 탭 수를 크게 늘려야 하는데(256탭에서 8.5kHz -74dB) 이득 대비 불필요하다고 판단했다.
- **골든은 torchaudio 2.9.1 실측에 고정**. 버전이 바뀌면 `stopband.json` 재생성 필요(`manifest.json`에 버전 기록).
- **`sample_sound/` 클립 자체는 미커밋**(gitignore 대상 자산). 위 실증은 로컬 실행 결과다.
- 파일 적응은 **로드 시 일괄 변환**(스트리밍 리플레이 중 변환 아님). 긴 파일은 16k 변환본이 메모리에 통째로 올라간다 — 기존 `FileSource`가 이미 전체 샘플을 들고 있었으므로 특성 변화는 없다.
- **24k 커버리지는 white noise 1종**(`glass_3.wav` 대응 최소선).

## 다음 할 일

- **[013] P1 튜닝 하네스 `acu-sed-eval`** — 이 슬라이스로 **선행 조건이 해소**됐다(시드 클립 12종 전부 리플레이 가능). 매니페스트 평가 + 임계값 스윕 + 점수 분포 수집(P6 흡수).
- 이후 `docs/prompts/014_runtime_yaml.md`(P2+P3) → `015_class_defaults.md`(P4) → 조건부 `016_aggregate_groups.md`(P5, 013 실측 후 판단).
- 무관하지만 미해결: `asr.StageParams.TriggerActive`가 nil이라 **연속 발화 시 재트리거 안 됨**(GD-051) — 013 완성 후 소슬라이스.
