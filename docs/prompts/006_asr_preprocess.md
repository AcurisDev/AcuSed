아래 코드블록 하나를 VS Code Claude Code에 그대로 붙여넣으면 된다. (콜드 스타트 전제 자기완결형)

````text
# 작업: ASR (2/3) — asr_preprocess exact 포팅 (Preprocessor 구현 + 골든 parity)

너는 PyToGo 리포에서 콜드 스타트로 시작한다. 대화 기억에 의존하지 말고,
SSoT는 리포 안의 문서·코드다. 아래를 순서대로 읽고 계약을 복원한 뒤 진행한다.

## 0) 먼저 읽어 오리엔트 (이 순서)
- docs/handoff.md            ← 진입점(현재 상태/게이트). ASR 골격(005) 완료, 이번은 전처리 exact.
- CLAUDE.md                  ← 절대 규칙·핵심 계약 + "작업 기록·커밋·프롬프트 규칙"(§6/§7)
- docs/decisions.md          ← 최신 GD 번호 확인(현재 GD-052까지 → 다음은 GD-053부터). ★GD-009(parity 기준=상태전이 정확일치+수치 ±1e-4)★, GD-024(log-mel pure-Go: numpy 대응 시 float64 순서·tolerance 근거 방식 참고)
- docs/history/005_asr_skeleton.md ← 직전 슬라이스(골격). Preprocessor 인터페이스가 이번 대상.
- ★Python 원본(참조 전용, 수정 금지 — 이 슬라이스가 exact 포팅하는 대상)★:
  - Python/src/acu_sed/asr_preprocess.py ← ★핵심★: `preprocess_for_asr`(copy→noise_gate?→trim_silence?→normalize_peak?) + 내부 `_rms_energy_frames`/`_linear_to_dbfs`/`_normalize_peak`/`_noise_gate`/`_trim_silence`
  - Python/src/acu_sed/asr_config.py     ← `AsrPreprocessConfig`(기본: normalize_peak=False, noise_gate_enabled=False, noise_gate_threshold_db=-30, trim_silence=True, trim_threshold_db=-45, trim_margin_s=0.3, trim_frame_length=512)
  - ※ mel feature(`_compute_mel_features`)는 **007(OnnxNemoAsrModel) 소속**이라 이번 범위 밖(전처리는 FFT 없음).
- 기존 Go 자산(대상/재사용):
  - go_port/internal/asr/preprocess.go ← `Preprocessor` 인터페이스 + `IdentityPreprocessor`(005 임시). 이번에 exact 구현 추가.
  - go_port/internal/asr/config.go     ← `PreprocessConfig`(필드·기본값 이미 AsrPreprocessConfig와 일치) + `DefaultPreprocessConfig`
  - go_port/internal/asr/stage.go      ← 전처리 호출부(`prep.Process`). 기본 Preprocessor를 exact 구현으로 교체 배선.
  - tools/golden/{gen_detect_golden.py,gen_sed_onnx_golden.py}, tools/golden/README.md ← ★골든 생성 관례★(Python 원본 **import만**, 원본 불변). go_port/testdata/{detect,logmel,…} ← 골든 위치 관례.
  - go_port/internal/logmel/*_test.go ← 골든 로드·tolerance 비교 테스트 관용구 참고.

## 1) 이 작업의 성격
- ASR 전처리는 **Python 원본이 있는 exact 포팅**이다. FFT가 없어(RMS·dBFS·슬라이싱) **parity 리스크는 낮음** — 하지만 numpy 순서·float64·정수 절단·경계 인덱스를 그대로 맞춰 **골든 ±1e-6, 트리밍 인덱스/길이 정확일치**를 목표로 한다(GD-009).
- 신규 구현으로 대체 금지. `preprocess_for_asr`의 파이프라인·함수별 계산을 그대로 옮긴다.

## 2) ★착수 전 반드시 확정할 계약 (코드 쓰기 전에 설계표로 제시하고 승인받을 것)★

(A) 수치·순서 parity 포인트(numpy 대응) — 표로 확정:
  - RMS/에너지/dBFS는 **float64**로 계산(`np.sqrt(np.mean(x**2))`, `20*log10(max(linear,1e-10))`). 입출력 PCM은 float32.
  - 파이프라인 순서: copy → (noise_gate_enabled면) `_noise_gate` → (trim_silence면) `_trim_silence` → (normalize_peak면) `_normalize_peak`.
  - `_rms_energy_frames`: `num_frames = n // frame_length`; **0이면** 전체 mono의 단일 RMS 1개 반환; 아니면 `num_frames*frame_length`까지 reshape해 프레임별 RMS(**꼬리 샘플은 trim 에너지 계산에서 버려짐**).
  - `_noise_gate`: 프레임별 RMS<dBFS임계면 0으로. **꼬리 프레임(tail_start<n)은 별도로** 판정·zeroing(위 trim과 다른 처리 — 충실히). 반환은 copy.
  - `_trim_silence`: `above = frames where dBFS >= threshold`; **없으면 원본 그대로 반환**(트리밍 안 함). `margin_samples = int(margin_s*sr)`(0 방향 절단), `start=max(0, first*fl - margin)`, `end=min(len, (last+1)*fl + margin)`, 슬라이스.
  - `_normalize_peak`: `peak=max(abs)`; `peak<1e-10`면 그대로, 아니면 `pcm/peak`.
  - 입력은 mono float32(엔진 고정, GD-005). Python의 (frames,channels) 분기는 mono만 다루면 됨(단, 계약은 유지).

(B) 골든 생성·검증 방식(GD-009 관례) — 확정:
  - `tools/golden/gen_asr_preprocess_golden.py`: Python `preprocess_for_asr`를 **import만** 해서, 결정적 합성 PCM 시나리오의 (입력·config·출력)을 `go_port/testdata/asr_preprocess/<scenario>/`에 덤프(npy 또는 JSON+base64/float 배열). conda `py310`에서 실행(CLAUDE.md).
  - Go 테스트가 골든을 로드해 exact 포팅 출력과 비교(샘플 ±1e-6, 트리밍 길이/인덱스 정확일치).
  - 시나리오 목록: ①기본(trim만, 중앙 speech+양끝 묵음), ②전부 묵음(trim 원본 반환), ③sub-frame-length 입력(num_frames=0 경로), ④noise_gate on(프레임 zeroing+꼬리), ⑤normalize_peak on, ⑥3단계 모두 on 조합, ⑦꼬리 프레임 경계(n이 frame_length 배수 아님).

(C) 배선.
  - exact 구현(예: `StandardPreprocessor`)을 `Preprocessor`로 추가하고, ASR 스테이지가 EnableAsr 시 **기본으로 이 구현**을 쓰도록 교체(IdentityPreprocessor는 테스트/폴백 용도로 유지 여부 결정). app/러너 기본 PreprocessConfig=`DefaultPreprocessConfig`.

승인받은 (A)~(C)를 decisions.md에 GD-053부터 추가한다.

## 3) 구현 (승인 후)
- go_port/internal/asr/preprocess.go(또는 preprocess_std.go): `StandardPreprocessor` + 내부 함수(`rmsEnergyFrames`/`linearToDbfs`/`normalizePeak`/`noiseGate`/`trimSilence`)를 asr_preprocess.py 함수 1:1 대응으로 구현. float64 계산.
- stage.go: EnableAsr 경로의 기본 Preprocessor를 StandardPreprocessor로 배선(005 Identity 교체). PreprocessConfig 주입.
- tools/golden/gen_asr_preprocess_golden.py + go_port/testdata/asr_preprocess/… 생성.

## 4) 테스트 (tag-free/CGO-free, -race)
- preprocess_golden_test.go: testdata 시나리오 전부 로드→비교(샘플 ±1e-6, 길이/인덱스 정확일치).
- 단위 테스트(경계): num_frames=0, all-silence 원본반환, margin 절단, peak<1e-10 무변환, 꼬리 프레임 zeroing.
- 회귀: 기존 asr 스테이지 테스트(005)가 StandardPreprocessor 기본 배선 후에도 green(또는 필요 시 DummyAsrModel 길이 기대값만 조정).

## 5) 검증 게이트 (변경 전/후 필수, 전부 green)
```
cd go_port
go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...
# 골든 생성(참조): conda activate py310 && python tools/golden/gen_asr_preprocess_golden.py
# 기존 -tags onnx / -tags live / -tags zmq 빌드 불변 확인
```

## 6) 기록 (완료 시) — CLAUDE.md "작업 기록·커밋·프롬프트 규칙" 준수
- docs/decisions.md: (A)~(C)를 GD-053부터 추가(요약표 행 + 상세 섹션 **둘 다**).
- **docs/history/006_asr_preprocess.md** 신규 생성(자기완결형): 한 일 / 변경 파일 / 검증(골든 결과·tolerance) / 결정(GD 링크) / 알려진 한계 / 다음(007 OnnxNemoAsrModel: mel+ONNX+CTC).
- docs/impl_history.md: **인덱스/현황표만** 갱신(한 줄 요약 + history 006 링크 + 상태표 행 "ASR 전처리").
- **docs/handoff.md "현재 상태"도 갱신**: ASR 전처리 완료 반영, "다음 할 일"=ASR 007(mel+ONNX NeMo). (기록 3종=history·impl_history·handoff 함께.)
- Python/src/ 는 절대 건드리지 않는다.

## 7) 커밋 (슬라이스) — CLAUDE.md 규칙
- 논리 슬라이스로 커밋(예: ①골든 생성기+testdata, ②StandardPreprocessor+배선+테스트, ③문서). 각 슬라이스 게이트 green 자족.
- 생성한 docs/history/006_*.md + impl_history 인덱스 + handoff 갱신을 커밋에 포함. 무관 파일 미스테이징. 커밋 후 해시 보고.

## 절대 규칙 재확인
- Python/src/ 참조 전용, 수정 금지(골든은 import만). Go는 go_port/에만. exact 포팅 — 계산·순서·경계 동등성.
- 오디오는 RingBuffer로만·mono float32. numpy 대응은 float64로 계산 후 float32 반환. parity ±1e-6/인덱스 정확일치(GD-009).
- 기본 빌드 CGO-free. 과설계 금지. 불확실한 수치/경계는 진행 전 나에게 확인(특히 §2 (A) 꼬리 프레임·margin 절단·all-silence 반환).
````
