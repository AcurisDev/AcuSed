# 044 — 게인 단계: 게인 전 고역통과 + 게인 뒤 피크 리미터 (GD-102)

- 날짜: 2026-11-30
- 계기: CCTV 플러그인(0.1.1) compass 입력이 작다. SDK에 게인 API가 없고(042, GD-101) **카메라 웹에도 마이크 볼륨이 없다**(사용자 확인). 사용자가 `audio.gain` 약 10배로 시험한 뒤 물음: "단순히 곱해서 올린 거잖아 — 좋은 필터 라이브러리가 있을까?" → "음성인식뿐 아니라 소음 인식을 해야 해서 잡음 없애면 안 돼. 내가 원하는 건 추가되는 노이즈 최소화."

## 한 일

1. **원음 분석**(042의 `/audio` 녹음 6 s·20 s, 16 kHz S16LE):
   - 직류 +15 LSB(-66.8 dBFS), 조용할 때 블록 RMS -62 dBFS(약 25 LSB — 16비트 양자화보다 40 dB 위, 양자화 잡음은 문제 아님).
   - 조용할 때 바닥 잡음 에너지의 **47%가 80 Hz 아래**(0–40 Hz 22.9%, 40–80 Hz 24.0%; 25·29·47·57·98 Hz 성분). 목소리 녹음에서도 25%.
   - 2차 고역통과 추정 효과: 40 Hz -1.3 dB, 80 Hz -2.7 dB, 100 Hz -3.2 dB(조용할 때 잡음).
2. **라이브러리 검토 → 직접 구현**: WebRTC APM(NS·AGC2)·RNNoise·SpeexDSP는 음성용 — 잡음 제거가 사이렌·유리·총성 같은 음성이 아닌 소리를 지우고, 자동 게인은 절대 음량 기준(level_gate)을 흔든다. 모델 입력 쪽 자동 게인은 이미 조건부 정규화(GD-090)가 한다. 필요한 것은 게인이 **새로 더하는** 손해(저역 잡음 증폭·하드 클리핑)를 막는 것뿐 → 순수 Go 약 80줄.
3. **`internal/audio/condition.go`(신규)**: `gainStage` = 고역통과(2차 버터워스 RBJ, Q=1/√2, float64 상태, 게인 전) → 게인 → 피크 리미터(상한 -1 dBFS, 순간 어택, 상한 -1 dB 안이면 20 ms 홀드, 릴리스 50 ms) 또는 [-1,1] 자르기. 할 일이 없으면 nil(기본 = 예전 경로). `captureCore.emit`이 쓴다 → device·ipnc·compass 모두 같은 규칙.
   - 첫 리미터(홀드 없음)는 1 kHz 사인에서 피크마다 배율이 조금 돌아왔다 다시 눌려 왜곡 -41.7 dB → 홀드 추가로 < -60 dB.
4. **설정 연결**: `CaptureConfig`·`IpncConfig`·`compass.Config`에 `HighpassHz`·`Limiter`, `source.DeviceConfig`에 `Highpass`·`Limiter`, 플랫폼 설정 `audio.highpass_hz`·`audio.limiter`, 시작 로그 `gain 10.00 hp 80Hz limiter`(`gainDesc`). mac·ambarella main 전달.
5. **플러그인 설정**: `config-plugin.yaml`·CCTV `config.yaml` = `gain: 10.0`·`highpass_hz: 80`·`limiter: true`. `info.dat` 0.1.2.
6. **문서 정정**: "입력 크기는 카메라 웹 Audio Volume이 정한다"류 문구(config 2개·README·run.sh·run_manual·가이드 §5.5)를 "카메라 웹에 볼륨 없음 — `audio.gain`·고역통과·리미터"로. history 034·시험 보고서는 그때 기록이라 그대로 둠.

## 실측 효과(원음 녹음에 같은 필터를 파이썬으로 적용)

| | ×10만 | 80 Hz 고역통과 + ×10 |
|---|---|---|
| 조용할 때(블록 RMS 하위 5%) | -41.1 / -41.6 dBFS | **-45.8 / -46.2** |
| 중앙값 | -39.4 / -35.3 | -43.6 / -37.6 |
| 피크(목소리 녹음) | -10.1 | -10.6 |

→ 조용할 때 바닥이 개발보드 기준선(-46)과 같아지고 목소리 피크는 그대로. 리미터는 이 녹음에서는 걸리지 않는다(피크 -10) — 비명·유리·총성 같은 큰 소리용.

## 변경 파일

- 신규: `internal/audio/condition.go`, `internal/audio/condition_test.go`, `docs/history/044_gain_stage.md`
- 코드: `internal/audio/capture.go`·`ipnc.go`, `source/source.go`·`device_live.go`, `platforms/ambarella/compass/source.go`·`stream.go`, `internal/platform/config.go`·`run.go`, `platforms/ambarella/main.go`, `platforms/mac/main.go`
- 설정·패키지: `platforms/ambarella/config-plugin.yaml`·`config.yaml`·`plugin/web/info.dat`(0.1.2)·`run.sh`(주석)·`README.md`
- 문서: `docs/decisions.md`(GD-102), `docs/cpro/2026-11-27-cpro-ambarella-plugin-guide.md` §5.5, `docs/cpro/run_manual.md`(문제 해결·0.1.2 행), `docs/impl_history.md`, `docs/handoff.md`

## 검증

- `go build ./... && go vet ./... && go test ./...` 통과(태그 없음).
- 새 테스트 7개(`condition_test.go`): 기본값이면 단계 없음 / 80 Hz 응답(1 kHz ±0.05 dB, 300 Hz, 80 Hz -3 dB, 20 Hz -22~-26 dB, 직류 +15 LSB ×10 → rms < 1e-6) / 리미터 상한·모양(왜곡 < -60 dB vs 하드 클리핑 -10 dB, 작은 소리 정확히 ×10) / 큰 소리 0.3초 뒤 배율 복귀 / 100 ms 블록 분할 불변 / 장치 버퍼 불변. 기존 `TestCaptureCoreGain`(곱하고 자르기) 그대로 통과.
- cv72 크로스 빌드 `TOOLCHAIN=…/cortex-a76-2025.02-gcc14.2-linux5.15 ./build.sh`(tags `onnx live zmq compass`) 성공, 9.0 MB.
- 보드 확인은 아직(0.1.2 패키지 서명·설치는 사용자).

## 결정

- [GD-102](../decisions.md) — 게인 단계 순서·리미터 파라미터·잡음 제거/AGC 기각·기본값은 예전과 같음.

## 알려진 한계

- 소프트웨어 게인은 SNR을 좋게 하지 못한다. 진짜 해결은 하드웨어(DMIC) 게인 → CPRO 요청(웹 볼륨 메뉴 또는 compass_audio 게인 옵션).
- 원음 듣기(`/audio`)는 여전히 **게인 전** 원본이다 — 게인 단계 결과를 귀로 들으려면 "엔진 입력(게인 후)" 전환이 필요(미구현).
- 리미터 순간 어택이라 새 큰 피크가 올 때 첫 반 주기 남짓은 살짝 눌린다(미리보기 없음의 대가). 총성 순간음 판정(상승 시간·점프 dB)에 주는 영향은 보드 실측 전.
- `gain 10`에서 조용한 방 잡음 오탐(030의 "차량" 오인 같은)이 늘어나는지 보드에서 봐야 한다.

## 다음 할 일

1. 사용자: `make_plugin.sh`로 0.1.2 만들고 서명·설치 → 8090 "마이크 입력 음량"(엔진 입력, 게인 후)으로 조용할 때 약 -46, 목소리 약 -38 dBFS 확인, 오탐 관찰.
2. 선택: 원음 듣기에 "원음 / 엔진 입력" 전환, 재생 볼륨 최대 ×64, Safari `resume()`.
3. CPRO에 마이크 게인 제어 요청문.
4. 기존: 재부팅 자동 시작, 장시간 메모리, `compass_event` 출력 단위, 제품 배포 전 `live_audio`·8090 끄기.
