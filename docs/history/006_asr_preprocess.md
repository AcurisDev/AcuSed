# 006 — ASR (2/3) 전처리 exact 포팅 (StandardPreprocessor + 골든 parity)

## 한 일

Python `acu_sed/asr_preprocess.py`의 `preprocess_for_asr`를 Go `StandardPreprocessor`로 **exact 1:1 이식**하고, 골든 parity 자산을 함께 만들었다(005 골격의 `Preprocessor` 인터페이스 뒤 실전 구현).

- **`StandardPreprocessor`** (`go_port/internal/asr/preprocess.go`): 파이프라인 `copy → (noise_gate) → (trim_silence) → (normalize_peak)`. 내부 함수 `rmsSlice`/`linearToDbfs`/`rmsEnergyFrames`/`normalizePeak`/`noiseGate`/`trimSilence`를 asr_preprocess.py 함수 1:1 대응으로 구현. RMS/dBFS는 float64 누산, PCM 입출력은 float32(엔진 mono float32 고정 GD-005).
- **골든 생성기** `tools/golden/gen_asr_preprocess_golden.py`: Python `preprocess_for_asr`를 **import만** 해 7 시나리오의 (입력·config·출력)을 `go_port/testdata/asr_preprocess/<scn>/`에 덤프. PCM은 base64(float32 LE)로 비트 정확 재현.
- **배선 교체**: `internal/app/pipeline.go`의 ASR 경로 기본 Preprocessor를 `IdentityPreprocessor{}`→`StandardPreprocessor{}`로. PreprocessConfig zero(TrimFrameLength=0)면 `DefaultPreprocessConfig()`로 방어적 폴백(나눗셈 위험 + 전처리 무효화 방지).
- **테스트**: 골든 대조(`preprocess_golden_test.go`, 7 시나리오, 샘플 ±1e-6 + 길이 정확일치) + 경계 단위(`preprocess_test.go`, num_frames=0·all-silence 원본반환·margin clamp·정확 프레임경계·peak<1e-10 무변환·꼬리 zeroing/유지·입력 불변).

## 변경 파일

- **신규**
  - `go_port/testdata/asr_preprocess/{manifest.json, <7 scn>/{config,input,expected}.json}`
  - `go_port/internal/asr/preprocess_golden_test.go`, `preprocess_test.go`
  - `tools/golden/gen_asr_preprocess_golden.py`
  - `docs/history/006_asr_preprocess.md`(이 파일), `docs/prompts/006_asr_preprocess.md`
- **수정**
  - `go_port/internal/asr/preprocess.go`(StandardPreprocessor + 내부 함수 추가; IdentityPreprocessor 유지)
  - `go_port/internal/app/pipeline.go`(기본 Preprocessor 교체 + PreprocessConfig 폴백)
  - `docs/decisions.md`(GD-053~055), `docs/impl_history.md`, `docs/handoff.md`

## 검증 (게이트·테스트 결과)

```
cd go_port
go build ./... && go vet ./... && gofmt -l .   # clean
go test -race ./...                            # 전 패키지 ok
go vet -tags zmq ./... / go build -tags onnx|live ./...  # 불변(green)
conda activate py310 && python3 tools/golden/gen_asr_preprocess_golden.py  # 7 시나리오 생성
```

- 골든 7 시나리오 전부 통과: 샘플 **±1e-6**, 출력 길이 정확일치(예: basic_trim 22000→16256, all_on 22000→16256).
- 실제 parity는 사실상 exact: trim/gate 출력은 입력의 슬라이스·0, normalize는 float32/float32 나눗셈(동일 peak). float64는 RMS→dBFS→임계 **boolean 판정**에만 영향하며 시나리오를 임계에서 크게 이격(-13 vs -80 dBFS)해 flip 배제.

## 결정 (GD 링크)

- [GD-053](../decisions.md#gd-053--asr-전처리-exact-포팅-asr-23-a) — exact 포팅(파이프라인·함수 경계·float64/float32·꼬리 프레임·margin 절단·all-silence 반환).
- [GD-054](../decisions.md#gd-054--asr-전처리-골든-생성검증-asr-23-b) — 골든 생성(Python import만)·검증(±1e-6·길이 정확)·7 시나리오.
- [GD-055](../decisions.md#gd-055--asr-전처리-배선-asr-23-c) — 기본 Preprocessor=StandardPreprocessor(Identity는 테스트/폴백 유지)·PreprocessConfig zero 폴백.

## 알려진 한계

- **mel feature(`_compute_mel_features`)는 이번 범위 밖** — 007(OnnxNemoAsrModel) 소속. 전처리 자체는 FFT 없음.
- 골든 판정은 boolean flip이 없다는 전제로 exact를 노린다. numpy `np.mean` pairwise 합산과 Go 순차 float64 합산의 미세차(≪1e-6)는 임계 경계에서만 문제가 되는데, 시나리오를 크게 이격해 회피했다(경계 근접 신호는 골든에 포함 안 함).
- 스테레오/`(frames,channels)` 분기는 mono 경로만 옮김(엔진 계약이 mono float32라 동등). 다채널 입력이 엔진에 도달하는 경로는 없음.

## 다음 할 일

- **007 — OnnxNemoAsrModel**: mel feature 계산(`_compute_mel_features`, FFT 포함) + ONNX 세션 + CTC 디코딩. CGO tag 격리([GD-021](../decisions.md) 관용구, `-tags onnx`). `AsrModel` 인터페이스 뒤로 `DummyAsrModel`을 대체/병존. mel은 parity 리스크가 높아 골든·tolerance 근거를 별도 확정.
