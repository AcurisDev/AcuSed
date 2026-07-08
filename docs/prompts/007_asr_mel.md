아래 코드블록 하나를 VS Code Claude Code에 그대로 붙여넣으면 된다. (콜드 스타트 전제 자기완결형)

````text
# 작업: ASR (3a/4) — mel feature exact 포팅 (_compute_mel_features, 순수 Go + 골든 parity)

너는 PyToGo 리포에서 콜드 스타트로 시작한다. 대화 기억에 의존하지 말고,
SSoT는 리포 안의 문서·코드다. 아래를 순서대로 읽고 계약을 복원한 뒤 진행한다.

## 0) 먼저 읽어 오리엔트 (이 순서)
- docs/handoff.md            ← 진입점. ASR 골격(005)·전처리(006) 완료. 이번은 mel feature(FFT parity 고위험).
- CLAUDE.md                  ← 절대 규칙·핵심 계약 + "작업 기록·커밋·프롬프트 규칙"
- docs/decisions.md          ← 최신 GD 번호 확인(현재 GD-055까지 → 다음은 GD-056부터). ★GD-009(parity)★, ★GD-024(log-mel pure-Go: 순수 Go FFT가 numpy rfft에 1.2e-6, 상수 자산·tolerance 근거 방식 — 이번의 정본 참조)★, GD-025(logmel-onnx)
- docs/history/006_asr_preprocess.md ← 직전 슬라이스(전처리). mel은 전처리 다음, 모델 입력 직전.
- ★Python 원본(참조 전용, 수정 금지 — exact 포팅 대상)★:
  - Python/src/acu_sed/asr_model.py  ← `_compute_mel_features(wav, sr)` + 상수: `_PREEMPH=0.97`, `_WIN_LENGTH=320`(20ms), `_HOP_LENGTH=160`(10ms), `_N_MELS=64`, `_LOWFREQ=0.0`, `_HIGHFREQ=None`(→sr/2=8000), `_LOG_ZERO_GUARD=2**-24`, `_MEL_NORM="slaney"`, `n_fft=_next_pow2(320)=512`. 파이프라인: pre-emphasis → MelSpectrogram(slaney, hann periodic=False, center=True, power=2) → `log(mel + 2**-24)` → **per-frequency z-score**(시간축 mean/std, std=sqrt(clamp(sumsq/max(T-1,1), 2**-24)), `(mel-mean)/(std+1e-5)`) → `feats[1,64,T]`, `feat_len[1]`.
- ★기존 Go 자산(재사용 정본)★:
  - go_port/internal/logmel/fft.go     ← ★순수 Go radix-2 DIT FFT(size 512, float64, numpy np.fft.rfft=pocketfft 대응)★ — ASR mel도 n_fft=512라 이 FFT 재사용 후보.
  - go_port/internal/logmel/logmel.go  ← 상수 자산(embed window/mel_weights, sha256=PROVENANCE.txt) + Compute 구조. **YAMNet mel(다른 파라미터)**이라 그대로는 못 쓰지만 관용구(assets·backend·tolerance) 정본.
  - go_port/internal/logmel/golden_test.go, assets/PROVENANCE.txt ← 골든 로드·tolerance 비교·자산 provenance 관례.
  - tools/golden/{gen_detect_golden.py, gen_sed_onnx_golden.py, README.md} ← 골든 생성 관례(원본 import만, conda py310).
- ※ ONNX 세션·softmax·라벨 분류(`OnnxNemoAsrModel.transcribe`)는 **008(다음 슬라이스)** — 이번은 mel 계산까지만(순수 Go, CGO 없음).

## 1) 이 작업의 성격
- mel feature는 **Python 원본이 있는 exact 포팅**이며 **FFT parity 고위험**(log-mel과 동류). numpy/torch 순서·윈도우·slaney 필터뱅크·z-score를 그대로 맞춰 골든 대조한다(GD-009·GD-024 방식).
- **순수 Go(CGO 없음)** — mel은 CPU 전처리라 ONNX/NPU op 아님(handoff RKNN 노트). 이번 슬라이스는 런타임 파이프라인 배선 변경 없음(mel 함수 + 골든만; 008이 이 mel을 소비).

## 2) ★착수 전 반드시 확정할 계약 (코드 쓰기 전에 설계표로 제시하고 승인받을 것) — 여기서 멈추고 나에게 확인★

(A) ★기준 구현 선택 — 가장 중요★.
  - Python은 **torchaudio(slaney) 우선 → 실패 시 librosa(slaney) 폴백**. 둘은 STFT/패딩/필터뱅크 구현 디테일이 미세하게 달라 산출이 완전히 같지 않을 수 있다.
  - **먼저 py310에서 두 경로의 산출 차이를 실측**(동일 wav로 torchaudio vs librosa max abs diff)해서 보고하라.
  - Go가 **어느 쪽을 골든 기준으로 맞출지** 확정: (권장) numpy 기반 librosa — 기존 `internal/logmel`이 numpy rfft에 1.2e-6로 맞춰져 있어 순수 Go로 재현 가능성이 높다. 단, **프로덕션 모델이 실제로 먹는 입력이 torchaudio 경로면** librosa 매칭은 앵커가 어긋날 수 있으니, torchaudio-librosa 차이가 모델 tolerance 내인지 함께 판단해 결정하라. 이 결정을 GD-056으로 남긴다.

(B) FFT·필터뱅크 재사용 vs 신규.
  - FFT: `internal/logmel/fft.go`(512, numpy 대응) 재사용 가능한지 확인(rfft 반환 레이아웃·정규화). 안 맞으면 ASR 전용으로 두되 동일 numpy 대응 성질 유지.
  - hann(win_length=320, **periodic=False=symmetric**), slaney mel 필터뱅크(64, f_min=0, f_max=8000, n_fft=512)는 ASR 전용 — 기준 구현에서 추출해 **커밋 자산(assets/, sha256 PROVENANCE)** 으로 둘지, Go에서 결정적으로 생성할지 확정. 패키지 위치(`internal/asr/mel.go` 신규 vs `internal/logmel` 확장) 결정.

(C) 수치 parity 디테일(표로):
  - pre-emphasis: `y[0]` 보존, `y[1:] - 0.97*y[:-1]`(원본 순서 그대로).
  - center=True 패딩(반사 등 librosa 기본 `reflect`, n_fft//2), 프레임 수 `T = 1 + len//hop`(center) — 기준 구현과 정확히 일치.
  - 윈도우 프레임(320) → n_fft(512) zero-pad, power=2.0(|STFT|^2), slaney mel norm.
  - `log(mel + 2**-24)`. z-score: 시간축 mean, std=`sqrt(clamp(sum((x-mean)^2)/max(T-1,1), 2**-24))`, `(x-mean)/(std+1e-5)`.
  - float32/float64 경계(누산은 float64 권장, 최종 float32). 목표 tolerance 제안(예: ±1e-3; z-score가 오차 증폭 → log-mel의 1e-6보다 느슨할 수 있음. 기준 구현 실측으로 확정).

(D) 출력 계약: `feats [1,64,T]` float32 + `feat_len [1] int64`. 008이 소비할 함수 시그니처(예: `ComputeMel(wav []float32, sr int) (feats []float32, nMels, T int)`).

(E) 골든 시나리오·검증: `tools/golden/gen_asr_mel_golden.py`(기준 구현 import/호출) → `go_port/testdata/asr_mel/<scn>/`(wav 입력 + feats 기대, float32 LE base64/npy). 시나리오: 사인(단일/복합 주파수)·백색잡음(seed 고정)·묵음·짧은 입력(<win)·speech-like. Go 테스트가 로드→비교(±(C) tolerance, shape 정확일치).

승인받은 (A)~(E)를 decisions.md에 GD-056부터 추가한다. **(A) 기준 구현 차이 실측은 코드 착수 전에 반드시 보고.**

## 3) 구현 (승인 후)
- mel 패키지/함수((B) 확정): pre-emphasis → frame(center pad, hann) → FFT(512) → power → slaney mel(64) → log → per-freq z-score → feats[1,64,T]. 순수 Go, float64 누산.
- 자산((B)): hann/slaney-mel 필터뱅크를 기준 구현에서 추출해 embed(assets/ + PROVENANCE sha256) 또는 결정적 생성.
- 008이 부를 공개 함수/시그니처((D)) 노출. 런타임 배선은 008에서(이번엔 계산+골든만).

## 4) 테스트 (tag-free/CGO-free, -race)
- mel_golden_test.go: testdata 시나리오 로드→비교((C) tolerance, shape 정확일치).
- 단위: pre-emphasis 경계(y[0]), 프레임 수 T(center), 짧은 입력(<win) 처리, z-score(단일 프레임 T=1 분모 max(T-1,1)=1), 상수 자산 sha256(PROVENANCE) 검증.

## 5) 검증 게이트 (변경 전/후 필수, 전부 green)
```
cd go_port
go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...
# 골든 생성(참조): conda activate py310 && python tools/golden/gen_asr_mel_golden.py
# 기존 -tags onnx / -tags live / -tags zmq 빌드 불변 확인
```

## 6) 기록 (완료 시) — CLAUDE.md "작업 기록·커밋·프롬프트 규칙" 준수
- docs/decisions.md: (A)~(E)를 GD-056부터 추가(요약표 행 + 상세 섹션 **둘 다**). (A) torchaudio-vs-librosa 실측 차이도 근거로 기록.
- **docs/history/007_asr_mel.md** 신규 생성(자기완결형): 한 일 / 변경 파일 / 검증(골든 tolerance·기준 구현) / 결정(GD) / 알려진 한계(기준 구현 선택 트레이드오프) / 다음(008 OnnxNemoAsrModel: mel→ONNX→softmax→라벨, -tags onnx).
- docs/impl_history.md: **인덱스/현황표만** 갱신(한 줄 요약 + history 007 링크 + 상태표 행 "ASR mel").
- **docs/handoff.md "현재 상태"도 갱신**: ASR mel 완료 반영, "다음 할 일"=ASR 008(ONNX NeMo 분류). (기록 3종 함께.)
- Python/src/ 는 절대 건드리지 않는다.

## 7) 커밋 (슬라이스) — CLAUDE.md 규칙
- 논리 슬라이스로 커밋(예: ①골든 생성기+testdata+자산, ②mel 구현+테스트, ③문서). 각 슬라이스 게이트 green 자족.
- 생성한 docs/history/007_*.md + impl_history 인덱스 + handoff 갱신을 커밋에 포함. 무관 파일 미스테이징. 커밋 후 해시 보고.

## 절대 규칙 재확인
- Python/src/ 참조 전용, 수정 금지(골든은 import/호출만). Go는 go_port/에만. exact 포팅 — 계산·순서·윈도우·필터뱅크 동등성.
- 순수 Go(CGO 없음). numpy/torch 대응은 float64 누산 후 float32. parity는 (C) tolerance + shape 정확일치(GD-009).
- 대용량/파생 자산(rfft_const 등)은 미커밋 원칙 유지(필요 시 주입). 소형 필터뱅크 자산은 sha256 PROVENANCE.
- 과설계 금지. ★(A) 기준 구현 선택·차이 실측은 코드 착수 전 반드시 나에게 확인★.
````
