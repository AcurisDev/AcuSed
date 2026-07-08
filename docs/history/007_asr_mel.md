# 007 — ASR (3a/4) mel feature exact 포팅 (ComputeMel + 골든 parity)

## 한 일

Python `acu_sed/asr_model._compute_mel_features`(torchaudio 경로)를 순수 Go `ComputeMel`로 **exact 포팅**하고 골든 parity 자산을 만들었다. 전처리(006) 다음, ONNX 모델 입력(008) 직전의 log-mel feature 계산이다. **FFT parity 고위험**(log-mel 동류)이라 착수 전 계약을 실측으로 확정했다.

- **착수 전 실측(STOP 게이트)**:
  - **librosa가 py310 미설치** → `try torchaudio → except librosa`가 항상 torchaudio로 귀결 → **기준 구현=torchaudio 확정**(GD-056). librosa 비교는 부재로 불가(설치는 사용자 환경 변경이라 안 함).
  - torch.stft의 윈도우 배치를 실측 검증: 대칭 hann(320)을 512 프레임 **offset 96(중앙)**에 둘 때 power diff 1.8e-5 (offset 0은 91% 오차) → offset 96 확정.
  - 입력 ≤256 샘플은 center reflect pad(256)가 torchaudio에서 crash → Go는 error(계약 밖, min_segment 가드).
- **`ComputeMel`** (`internal/asr/mel.go`): pre-emphasis → center reflect pad(256) → hann(320) offset 96 → rfft512 → power → slaney mel(257×64) matmul → log(+2⁻²⁴) → per-freq z-score(ss clamp) → feats[1,64,T] row-major([mel*T+t]). float64 누산, 최종 float32.
- **512 radix-2 FFT** (`internal/asr/mel_fft.go`): logmel `fft512`와 동형이나 asr 전용 자체 포함(패키지 디커플).
- **자산 추출** (`gen_asr_mel_golden.py`): torchaudio `MelSpectrogram`에서 hann·slaney filterbank를 추출해 `internal/asr/assets/`에 커밋(float32 LE + sha256 PROVENANCE). Go는 embed 후 float64 승격.
- **골든**: 동일 스크립트가 6 시나리오의 (wav·feats)를 `testdata/asr_mel/`에 덤프.

## 변경 파일

- **신규**
  - `go_port/internal/asr/mel.go`, `mel_fft.go`
  - `go_port/internal/asr/mel_golden_test.go`, `mel_test.go`
  - `go_port/internal/asr/assets/{asr_hann_320.bin, asr_mel_fb_257x64.bin, PROVENANCE.txt}`
  - `go_port/testdata/asr_mel/{manifest.json, <6 scn>/{config,input,expected}.json}`
  - `tools/golden/gen_asr_mel_golden.py`
  - `docs/history/007_asr_mel.md`(이 파일), `docs/prompts/007_asr_mel.md`
- **수정**: `docs/decisions.md`(GD-056~060), `docs/impl_history.md`, `docs/handoff.md`
- 런타임 파이프라인 배선 변경 **없음**(mel 계산+골든만; 008이 소비).

## 검증 (게이트·tolerance·기준 구현)

```
cd go_port
go build ./... && go vet ./... && gofmt -l .   # clean
go test -race ./...                            # 전 패키지 ok
go vet -tags zmq / build -tags onnx / build -tags live  # 불변(green)
conda activate py310 && python3 tools/golden/gen_asr_mel_golden.py  # 자산+6 골든
```

- 골든 6 시나리오 통과(**tolerance ±1e-3**, shape 정확일치): sine_440 4.3e-5, multi_tone 1.1e-5, white_noise 1.1e-5, speech_like 2.4e-5, short_gt_win 4.2e-6, **silence(노이즈 플로어) 4.5e-4**.
- 자산 sha256 = PROVENANCE.txt 일치(`TestMelAssetProvenance`).
- torch.stft vs 순수 Go rfft(power ~1.8e-5)가 log·z-score로 증폭 → 실 신호 ~1e-5대, 저잡음 4.5e-4. ±1e-3 여유.

## 결정 (GD 링크)

- [GD-056](../decisions.md#gd-056--asr-mel-기준-구현--torchaudio-asr-3a-a) — 기준=torchaudio(librosa 미설치).
- [GD-057](../decisions.md#gd-057--asr-mel-상수-자산--torchaudio-추출-커밋-asr-3a-b) — 자산 추출·FFT 자체 포함.
- [GD-058](../decisions.md#gd-058--asr-mel-수치-parity-파이프라인tolerance-asr-3a-c) — 파이프라인·offset 96·ss-clamp z-score·±1e-3.
- [GD-059](../decisions.md#gd-059--asr-mel-출력-계약짧은-입력-asr-3a-d) — ComputeMel 시그니처·≤256 error.
- [GD-060](../decisions.md#gd-060--asr-mel-골든-생성검증-asr-3a-e) — 골든·silence 노이즈 플로어.

## 알려진 한계

- **bit-zero 묵음 발산**: 완전 무음(bit-zero) 입력은 log-mel이 상수라 torch z-score가 **float32 mean 반올림 잡음(±0.03)**만 낸다. pure-Go float64 reduction은 정확히 0을 내 발산(0.03). 골든의 silence는 현실적 노이즈 플로어로 두어 회피했고, bit-zero 발산은 float32 reduction-order 한계로 수용(무음 mel은 무의미). Go 자체 일관성(row별 상수)은 `TestComputeMelSilenceConstantPerRow`로 확인.
- **기준 구현 트레이드오프**: torchaudio 앵커라 librosa 폴백 경로와의 미세차(STFT/필터뱅크 디테일)는 검증 못 함. 프로덕션이 torchaudio라 무관하나, 배포 환경에 librosa만 있고 torchaudio가 없으면 앵커가 달라질 수 있음(현 py310은 torchaudio 존재).
- **≤256 샘플 error**: 원본 torchaudio가 crash하는 구간이라 parity 기준이 없음 → error. min_segment(0.5s)로 실사용 가드.

## 다음 할 일

- **008 — OnnxNemoAsrModel**: `ComputeMel` → ONNX 세션(`processed_signal [1,64,T]` + `processed_signal_length [1]`) → logits → softmax → top-K 라벨. CGO tag 격리(`-tags onnx`, [GD-021](../decisions.md)). `AsrModel` 인터페이스 뒤 `DummyAsrModel` 대체/병존, 라벨 JSON 로드. 모델/라벨은 gitignore 아티팩트라 sha256 기록·주입.
