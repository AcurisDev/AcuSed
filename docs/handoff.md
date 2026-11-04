# PyToGo — 핸드오프 (Handoff)

이 문서는 **계정/세션과 무관하게** 프로젝트를 이어받기 위한 단일 진입점이다. 새 Claude(또는 사람)는 이 문서 → [CLAUDE.md](../CLAUDE.md) → [impl_history.md](impl_history.md) → [decisions.md](decisions.md) 순으로 읽으면 전체 맥락이 복원된다.

> SSoT(Single Source of Truth)는 리포 안의 문서·코드다. 대화 기억에 의존하지 말 것. 각 작업 프롬프트는 콜드 스타트에서도 스스로 오리엔트되게 자기완결형으로 작성한다.

## 프로젝트 개요

Python 실시간 오디오 SED(Sound Event Detection) 엔진 `acu_sed`(`Python/src/`)를 **Go로 포팅**(`go_port/`, module `github.com/acuris/pytogo`). 문법 복제가 아니라 **계약·상태전이·부동소수 순서의 동등성** 유지 + Go 관용구(goroutine/channel/context) 최적화가 원칙.

**절대 규칙**: `Python/src/`는 참조 전용(SSoT), **절대 수정 금지**. 대용량 자산(onnx/rknn/npz/wav/rfft)은 리포 미추적(gitignore).

## 현재 상태 (2026-11-04 — 마지막 작업 history 032(Ambarella 문서 정정) · GD-092)

**Phase 1(M0~M7) 완료 + LiveSource 하드닝 완료 + Phase 2 신규설계 4건(Speech FSM, Segment Extractor+ZeroMQ, Supervisor, 통합 러너) 완료 + ASR end-to-end 완료(골격 1/3·전처리 2/3·mel 3a/4·ONNX 3b/4 포팅) + 개선 로드맵(P0·P1·P5·P2+P3, 012~017) 완료 + Scream 헤드 통합·측정(018~025) 진행 중(측정·권고 완료, and_gate detect 연결 전) + 브라우저 실시간 모니터(026, `--web`) 완료 + 보완 검출기 2종(027: 사이렌 패턴 `--siren-dsp`, 복합 사건·차량 사고 `--composite`) 완료 + **Ambarella CV72 보드 기동(028) — 보드에서 실시간 동작·골든 PASS.** + 총성 강화(029: 순간음 `--gun-impulse` + 총성 복합 사건, 사건 간 우선순위) + 조건부 정규화·보드 오디오 기준선·데모용 `run.sh`(030: `--normalize`, 48kHz·DMIC 210 고정) + go 지시어 1.25.0(031) + Ambarella 관련 문서 정정·arm64 크로스 빌드 절차 기록(032).** **Ambarella 보드는 2026-11-04 사용자 확인으로 정상 동작 중**(032 작업에서는 보드에 접속하지 않았다). 기본 빌드는 CGO-free, ONNX는 `-tags onnx`, 라이브 캡처는 `-tags live`, ZeroMQ PUSH는 `-tags zmq`(순수 Go).

| 영역 | 패키지 | 상태 |
|---|---|---|
| 런타임 코어 | `internal/rt` (큐/드롭·metrics·SystemBus·Wiring·Runner·RunTee) | ✅ |
| 오디오 | `internal/audio` (RingBuffer·levels·FileSource·input·resample·LiveSource·WAV writer, **EXTENSIBLE/int32 WAV**) | ✅ LiveSource 하드닝(GD-027/028) + **캡처 적응 경로 정합(GD-068)**: 파일도 라이브와 동일 `Adapter` 경유, 리샘플 128탭, parity 골든 13종 |
| 순수 로직 | `internal/detect` (EMA/FSM/aggregate + YAML + 스테이지) | ✅ 골든 12종 parity ±1e-4 + **`aggregate_groups`(GD-070)**: 상관 카테고리 그룹 MAX/residual_max. **미선언 시 비트 동일** |
| 메시지 | `internal/msg` (발행 8종, SegmentCmd 포함) | ✅ |
| SED 루프 | `internal/sed` (루프 + DummyModel + Model 인터페이스) | ✅ |
| log-mel 프론트엔드 | `internal/logmel` (순수 Go, 안티앨리어싱 FFT) | ✅ Go fft vs Py fft 1.2e-6 |
| ONNX 백엔드 | `internal/sed/onnx` (waveform + logmel-onnx CNN, `-tags onnx`) | ✅ class_scores 비트~8.9e-7 |
| **Speech FSM** | `internal/speech` (FSM + sed_score fan-out `rt.RunTee` + SegmentCmd, `--enable-speech-fsm`) | ✅ 신규설계 GD-029~031 + **YAML 외부화(GD-071)** + **미탐 해소(GD-072)**: `ema_alpha` 0.25→0.35로 짧은 발화도 잘린다(2차원 스윕 근거, 시드 오탐 0). 발화 기준선 6클립 |
| **Segment Extractor** | `internal/segment` (segment_cmd→RingBuffer 추출→PCM16 WAV(.tmp→rename)→Notifier; ZeroMQ PUSH `-tags zmq`) | ✅ 신규설계 GD-033~037 |
| **Supervisor** | `internal/rt` (SystemBus 유일 소비자 → 정책 Decide → graceful shutdown=cancel, os.Exit 금지) | ✅ 신규설계 GD-038~042 |
| **공유 조립부** | `internal/app` (`Run(ctx, Options) Result` — 전 스테이지 배선 + backend/source/notifier tag 팩토리, bounded/unbounded) | ✅ 신규설계 GD-043 |
| **생산 러너** | `cmd/acu-sed` (unbounded 기본, `signal.NotifyContext(SIGINT/SIGTERM)` graceful, exit code: 정상 0/치명 1/setup 2; **`--log-events` 콘솔 실시간 이벤트 출력**, `--out`과 병용) | ✅ 신규설계 GD-044~047, 관측성 GD-066 |
| **ASR 골격(1/3)** | `internal/asr` (포팅: 순수 Machine 상태기계 + RunStage + DummyAsrModel; detect asr_trigger 훅; `--enable-asr`) | ✅ 포팅 GD-048~052 |
| **ASR 전처리(2/3)** | `internal/asr` (`StandardPreprocessor` = preprocess_for_asr exact: copy→noiseGate?→trimSilence?→normalizePeak?, RMS/dBFS float64) | ✅ 포팅 GD-053~055, 골든 7종 parity ±1e-6 |
| **ASR mel(3a/4)** | `internal/asr` (`ComputeMel` = _compute_mel_features torchaudio exact: pre-emph→reflect pad→hann→rfft512→power→slaney mel→log→z-score; hann·fb embed 자산) | ✅ 포팅 GD-056~060, 골든 6종 parity ±1e-3 |
| **ASR 재트리거(GD-072)** | `internal/app` (`triggerActiveTracker` — event_output 관찰로 트리거 카테고리 활성 추적 → `asr.StageParams.TriggerActive` 주입, EnableAsr 시) | ✅ 연속 발화 시 첫 결과 뒤 ASR이 멈추던 갭(GD-051) 해소. 파일 리플레이로는 관측 불가(wall clock) → Go 테스트 3층으로 증명 |
| **ASR ONNX(3b/4)** | `internal/asr` (`OnnxNemoAsrModel`=transcribe exact: mel→ONNX(`processed_signal`+`_length`)→`logits`[1,501]→softmax→top-K 라벨, `-tags onnx`; classify 순수 로직 tag-free; `app.NewAsrModel` 팩토리·`--asr-backend/--asr-model/--asr-labels`) | ✅ 포팅 GD-061~065, 골든 4종 parity(top1 정확·probs ±1e-3) — **ASR end-to-end 완료** |
| 스모크 러너 | `cmd/acu-sed-smoke` (bounded `--max-windows`/`--timeout`, `app.Run` 얇은 호출자) | ✅ end-to-end |
| **튜닝·회귀 하네스** | `internal/eval`(순수 판정) + `cmd/acu-sed-eval`(evaluate/sweep/distribution/**compare**, `app.Run` 재사용 오프라인 소비자) | ✅ 신규설계 GD-069 · 기준선 `testdata/eval/`: `seed_clips.yaml`(12)·`speech_clips.yaml`(6)·`seed_clips_scream_head.yaml`(head-on)·`negative_clips.yaml`(오탐 감시). compare(헤드 프레임 미탐/오탐·결합 5종) GD-078~082 |
| **웹 모니터** | `internal/web` (허브·HTTP/WebSocket `/ws`·내장 화면 `/`·발화 WAV `/segments/`) + `acu-sed --web :8080 [--web-name] [--web-audio]` + SED 관측 훅 `OnScore` | ✅ 신규설계 GD-083 · 순수 Go(기본 빌드 포함) · 엔진 JSON 불변 + 보조 4종 · 브라우저별 DROP_OLD · Ambarella CCTV 데모용 |
| **보완 검출기** | `internal/siren`(음높이 궤적 → `__siren_dsp__`) · `internal/impulse`(총성 순간음 → `__gun_impulse__`, 029) · `internal/normalize`(조건부 정규화 — 모델 입력 사본만, 030) · `internal/composite`(YAML `composite_events:` → `__vehicle_crash__`·`__gunfire_event__`, 카테고리 3.0, 사건 간 `suppressed_by`) — 둘 다 SED 모델 래퍼, 플래그 opt-in | ✅ GD-084/085 · 경보 인식 30~36%→51~52% · 사고 긴급 1%→10% · 주방·문 오탐 0% · **음악 오탐 미측정** · 측정 도구 `acu-sed-eval siren` |
| **Scream 헤드** | `internal/sed/onnx` (`scream_head.go`: YAMNet `output_1`→MLP 헤드→`__scream_head__` 합성 클래스, `--scream-head`, `-tags onnx`) + `configs/event_detection.yaml` `human_scream_shout`에 augment 연결 | 🔨 GD-076/077 배선·parity(6.6e-7) ✅ · 측정 GD-078~082 ✅ · **and_gate detect 연결 ⬜(026)** · FA/hour ⬜(020) |

실환경 검증: 실제 wav + ORT 1.22로 Python 레퍼런스와 이벤트 시퀀스 parity OK(최대차 3.77e-6), RTF ~0.005. mac mic → logmel-onnx → CNN → detect 실동작 확인. 상세: [validation_phase1.md](validation_phase1.md).

**통합 스모크(2026-07-08, 파일 기반 CPU 기준선 PASS)**: runbook 마이크 불필요 사다리 전부 통과 — V0(게이트+태그빌드+골든)·V1(파일 dummy)·V2(파일+ONNX SED, **Python parity 1.68e-7**)·V5-file(ASR dummy·onnx 트리거→asr_result 발행). 마이크 단계(V3~V6)는 사람이 [runbook_integration.md](runbook_integration.md)로 수동. 상세: [history/009_integration_smoke.md](history/009_integration_smoke.md).

**관측성 II(2026-07-13, GD-067)**: ASR 상태 전이(`asr[COLLECTING]`→`PREPROCESSING`→`PROCESSING`→`IDLE`)를 콘솔에 노출 + `--log-verbose`(per-frame 하트비트). ASR은 `collect_timeout`(2.5s)+`tail_margin`(0.5s) 동안 **설계상 대기**하는데 그 사이 detect 전이가 없어 "멈춘 것처럼" 보였던 문제 해소(**추론 자체는 6.1ms**). Go 런타임 config를 **`go_port/configs/event_detection.yaml`로 분리**(Python/src는 수정 금지 SSoT) — `human_speech` 문턱 상향. 상세: [history/011_asr_observability.md](history/011_asr_observability.md).

**✅ 캡처 적응 경로 정합(2026-07-20, GD-068)** — 2026-07-13까지 "미해결 최우선 결함"으로 남아 있던 캡처 **리샘플러 안티앨리어싱 부실**을 해소: `ResampleTaps` 32→**128**로 10kHz 앨리어싱 -21.9dB→**-119.9dB**(torchaudio -45.2dB 상회). 덤으로 **7kHz 통과대역이 -2.5dB 깎이던 미문서화 결함**도 -0.02%로 해소. 동시에 `NewFileSourceFromWAV`가 sr≠16k를 **라이브와 동일한 `audio.Adapter`**로 적응하게 배선(GD-019 supersede) → `sample_sound/` **12개 클립 전부(44.1k/48k/24k 스테레오) 리플레이 가능**, 그리고 "골든이 리샘플러를 전혀 안 지나감"도 **리샘플러 parity 골든 13종**(torchaudio 교차검증) 신설로 해소. 16k 입력은 바이트 동일 패스스루라 기존 골든 전부 불변. 상세: [history/012_resample_fidelity.md](history/012_resample_fidelity.md).

> **주의**: 리샘플러 parity는 **"torchaudio 샘플 재현"이 아니다**(독립 구현이라 원리적으로 불가능). 절대 스톱밴드 스펙(≥10kHz -45dB) + 느슨한 교차검증으로 정의했다 — 후임자가 가장 헷갈릴 지점이라 [GD-068](decisions.md)·[testdata/resample/README.md](../go_port/testdata/resample/README.md)에 명문화.

**✅ 상관 카테고리 그룹(2026-07-20, GD-070)** — **detect 코어를 건드린 첫 변경**. 한 사건이 상관 카테고리 여럿을 동시 점화해 aggregate가 과도 상승하던 것(EMERGENCY 임계 3.0인데 비명 1건이 6.1~9.4)을 `aggregate_groups`로 제어했다 → **3.5~5.6으로 정상화하면서 EMERGENCY 도달은 유지**. **그룹 미선언 시 기존과 비트 동일**(detect 골든 12종이 증명, 하위호환 유지). 실측이 가설을 두 번 뒤집었다: 순수 MAX는 **과교정**이었고(→`secondary_weight` 0.25), `loud_unknown`은 latch 아티팩트가 아니라 **대수적 항등식**이었다(`1 − maxKnown`이라 알려진 클래스와 raw 합이 정확히 1.0000 → `residual_max`). 상세: [history/014_aggregate_groups.md](history/014_aggregate_groups.md).

**관측성(2026-07-09, GD-066)**: 두 러너에 **`--log-events`**(기본 off) 추가 — class_event·severity_change·asr_result를 발생 즉시 콘솔 출력(`--out` JSONL과 병용). `asr_result`가 이제 OnEvent sink로도 흘러 `--out`에 포함된다(009의 미노출 한계 해소). OnEvent는 **직렬화 호출**이 계약(sink 자체 락 불필요). 상세: [history/010_log_events.md](history/010_log_events.md).

**🔨 Scream 헤드(YAMNet 임베딩 전이학습) 효과·검증(2026-08-20, GD-076~082)** — 남자 비명/고함 인지 강조용으로 YAMNet output_1(1024-d 임베딩) 위에 **별도 ONNX 헤드**(MLP)를 얹어 `__scream_head__` 합성 스코어를 detect `human_scream_shout`에 주입한다(`--scream-head`, binary v1 / 멀티라벨 v2). **YAMNet 골든 불변**(헤드는 별도 그래프). `compare` 하네스(`internal/eval` 순수 로직 + `cmd/acu-sed-eval compare`, `-tags onnx`)로 미탐/오탐을 프레임·이벤트 층위로 측정. **측정 결론**: ① 헤드는 **미탐 확실히 감소**(YAMNet 놓친 비명 프레임 회복, 손실 0) ② 오탐의 대부분인 **침묵-오탐은 detect 레벨 게이트(-55dB, 이미 켜짐)가 이벤트 층위에서 해결**(024/GD-081 evaluate 확정) ③ **게이트가 못 막는 잔존 오탐 = 큰 소리 격앙/고성 말소리**(YAMNet=Speech인데 헤드가 scream으로 오인, head 0.952 > onset 0.824) → ④ **AND 게이트 결합**(`head≥onset AND yamnet_scream≥0.15`)이 이 loud-speech 오탐을 **검출 손실 없이** 분리한다(025/GD-082: POS 5·NEG 3에서 **and_gate 5/5·0/3**, weighted는 3/5로 진짜 비명 사망 → **021 weighted 권고 정정**). 안전 마진 6.6배(최저 POS 0.315 vs 최고 NEG 0.048), 평탄 구간 yamnet_thr [0.06, 0.30]. **⚠️ and_gate 약점**: recall이 YAMNet 비명 민감도에 종속(YAMNet 침묵 비명은 미탐). **미결**: and_gate detect 연결(026 이후)·positive 확충·v3(loud-speech 하드네거, and_gate와 병행 옵션). 회귀 자산: `testdata/eval/negative_clips.yaml`(오탐 감시, sample_4+neg_fight_1/2/3) + `seed_clips_scream_head.yaml`(검출, binary v1). 헤드 onnx는 gitignore, 텍스트 계약은 `tl_model/deploy/`(코워커 대면 RUNTIME_FINDINGS 포함). 상세: [history/018~025](history/025_and_gate_combine.md).

## 검증 게이트 (변경 전/후 필수)

```
cd go_port
go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...   # 기본(CGO-free) 전부 green
# 선택: CGO_ENABLED=1 go build -tags onnx ./...   (실행 시 ORT_DYLIB_PATH 필요 — 바인딩 onnxruntime_go v1.22.0 = ORT C API 22 이상. 맥 1.22.2·Ambarella 보드 1.25.1 동작 확인)
#       go build -tags live ./... / -tags 'onnx live' ./...   (malgo/miniaudio, 실기)
```

행동 회귀(GD-069, 클립 있는 환경에서만):

```
ORT_DYLIB_PATH=<libonnxruntime> CGO_ENABLED=1 go run -tags onnx ./cmd/acu-sed-eval evaluate \
  --manifest testdata/eval/seed_clips.yaml \
  --model ../Python/src/models/model_fixed_b1_15360.onnx \
  --class-map ../Python/src/models/yamnet_class_map.csv     # PASS 12/12 = 감지 품질 회귀 없음

# 발화 기준선(GD-071). 클립은 로컬 생성물이라 먼저 만든다:
python3 ../tools/eval/gen_speech_clips.py
ORT_DYLIB_PATH=<libonnxruntime> CGO_ENABLED=1 go run -tags onnx ./cmd/acu-sed-eval evaluate \
  --manifest testdata/eval/speech_clips.yaml \
  --model ../Python/src/models/model_fixed_b1_15360.onnx \
  --class-map ../Python/src/models/yamnet_class_map.csv     # PASS 6/6 = detect+Speech FSM 두 층 회귀 없음
```

parity 기준(GD-009): 상태전이 시퀀스·프레임 **정확 일치** + 수치 **±1e-4**(ASR 전처리는 **±1e-6 + 길이/인덱스 정확일치**, ASR mel은 **±1e-3**: FFT+z-score 증폭, 기준=torchaudio; ASR ONNX는 **top1 인덱스·라벨 정확일치 + probs/confidence ±1e-3**, 실측 1.3e-6). 골든은 `go_port/testdata/`(detect·sed_onnx·sed_logmel·logmel·asr_preprocess·asr_mel·asr_onnx·**resample**), 생성기는 `tools/`(Python **import/호출만**, 원본 불변).

## 다음 할 일 / 유예 (착수 전 사용자 확인)

- **Ambarella CV72 보드(데모용 추가 타깃, [GD-087](decisions.md)) — 기동 완료(028), 2026-11-04 사용자 확인: "현재 암바렐라 개발보드에서는 잘 돈다."** 032 작업에서는 보드에 접속하지 않았으므로 보드의 바이너리 버전·설정은 직접 확인하지 않았다. 보드에 올라간 바이너리가 어느 커밋인지는 기록이 없다. **arm64 크로스 빌드(zig)·업데이트 절차: [history/032 §크로스 빌드](history/032_ambarella_docs_correction.md)** — 이 절차는 RockChip에도 그대로 쓸 수 있다(미시도). 접속: `ssh cpro`(**192.168.100.188**, root, 키 인증 — 2026-10-23 이름·IP 변경, 옛 `Ambarella`/192.168.0.100) → `cd /mnt/data/siren && ./run.sh`(인자 없이 = 기존 엔진 정리·DMIC 210 고정·백그라운드 시작·웹 확인, `stop`/`status`/`log`/`fg`, 시험용 `NORM=0`·`RATE=`·`GAIN=`·`NAME=`), 모니터 `http://192.168.100.188:8080`. 재부팅해도 설치 유지, 엔진은 자동 시작 아님. 030에서 캡처 48kHz·DMIC 210 고정·정규화 기본 켬([GD-091](decisions.md)). 보드 사양·오디오 조치는 [history/028](history/028_ambarella_board_bringup.md)(028의 업데이트 절차는 미추적 `acu-run.sh`에 기대므로 032 절차를 쓴다). 남은 것: **부팅 자동 시작(systemd) 여부 결정**, 장시간 안정성(몇 시간 연속 미확인), 보드 마이크로 감지 품질 확인, 시연 거리에 맞춘 DMIC(현재 210 고정), 음량 하한 보드 조정(−48dB 후보), 보드 바이너리↔커밋 대응 기록(다음 배포부터), 실시간 입력의 Python 대조(보드에서 한 것은 골든 fixture 테스트뿐). NPU(CVflow)는 다음 문제(사용자 결정).
- **데모(예정 2026-10-26)** — 예정일이 지났고, 실시 여부와 결과는 repo에 기록이 없다(2026-11-04 기준). 보드 시연 운용 메모(030 결정, 계속 유효): 보드 총성은 음향 경로로 고음이 뭉개져 총 라벨이 약하다 → 소프트웨어 보정 없이 스피커를 마이크 정면 20~30cm·크게(보정 버전은 원하면 스위치 기본 끔으로 비교용). 화면 문구 고정(머리글 "On-device 분석 · AcuSed", 하단 "모델 AcuSed") — 임의로 늘리지 말 것. 맥은 로컬 `./acu-run.sh web`(미추적 스크립트, 정규화 기본 켬).
- **★지금 다음 (1-b) 027 후속★** — **음악 녹음으로 사이렌·사고 오탐 측정**(가장 큰 빈칸) → 사고 충격 에너지 조건 → 데이터 쌓이면 학습형과 비교. 상세 [history/027](history/027_siren_crash_detectors.md).
- **★지금 다음 (2) Scream 헤드, 025 이후★** — 순서대로:
  1. **positive 확충(선결)** — 도메인 통제된 비명(연속·다양한 마이크·**YAMNet이 놓치는 비명** 포함)으로 and_gate recall 재확인. and_gate의 미탐 리스크(YAMNet 비명 민감도 종속) 정량화. 현 표본은 POS 5(짧은 크롭)·NEG 3(30초)으로 비대칭이고 `sample_4`는 로컬에서 삭제됨.
  2. **and_gate detect 연결 — 033 이후 번호**(026~032가 번호 사용) — `head≥0.824 AND yamnet_scream≥0.15`를 detect에 넣는 설계(detect ClassSpec co-condition vs app 층 결합). 신규설계라 착수 전 계약 사용자 승인. 런타임은 현재 019 augment 그대로.
  3. **020 연속오디오 FA/hour** — 배포 관문(번호 예약, 미착수).
  4. **v3 재학습(코워커 TL 팀)** — loud/격앙 말소리 하드 네거. and_gate와 병행 옵션.
  - 상세: [history/025](history/025_and_gate_combine.md) §다음 할 일, [GD-082](decisions.md).
- **(중단점) CM3 보드 CPU 실측** — RK3566 aarch64(`radxa@rad1`). 2026-07-23 rsync 설치 실패(벤더 패키지 의존성)에서 중단. 재개 절차·측정 목표 3종(arm64 골든·RTF·라이브 CPU%)은 [HandOff_2026-07-23.md](HandOff_2026-07-23.md) §5. 당시 계획은 보드에서 직접 빌드였지만, 이제 맥에서 zig로 arm64 크로스 빌드한 바이너리만 보내는 방법이 있다(Ambarella에서 확보, [history/032](history/032_ambarella_docs_correction.md)). CM3에서는 미시도 — 보드 glibc·aarch64 `libonnxruntime.so`(C API 22 이상)·ALSA 확인 필요.
- **Scream 헤드 통합 경과(018~025, 참고)** — 외부 팀이 YAMNet 1024-d 임베딩(`output_1`) 위에 얕은 MLP를 전이학습한 `scream_head_v1`(`tl_model/deploy/`). **018 완료(GD-076)**: `output_1`→헤드→`sigmoid`→`class_scores["__scream_head__"]` 가산 주입(`__loud_unknown__`과 동일 합성 라벨 패턴). YAMNet 521-class 불변 → sed_onnx 골든 불변. `--scream-head <path>` opt-in, 미지정 시 바이트 동일. parity 골든(logit_abs<1e-4, 실측 6.6e-7) + **sha256 feature-parity 가드**(헤드 활성 시 로드 YAMNet이 학습 골든 134b1567…462c와 다르면 에러). 실증: scream 0.98~0.99 / explosion 0.06. **018 범위는 스코어 생성까지** — detect config 연결·FSM·임계 튜닝은 **019**(계획: [prompts/018_scream_head.md](prompts/018_scream_head.md) §019), 배포 관문은 **020 연속오디오 FA/hour**. 헤드 onnx 본체는 `*.onnx` 정책상 미추적(경로 주입), 텍스트 계약만 커밋. **019 완료(GD-077)**: `human_scream_shout`에 `__scream_head__` 추가 클래스 연결(augment) → seed 12클립 중 2건만 변화(scream_2 ATTENTION→WARNING=014 민감도 회복, scream_4 final만 하락 max EMERGENCY 유지). 기준선 2개(head-off `seed_clips.yaml` 불변 + head-on `seed_clips_scream_head.yaml`).
  - **★실기 평가(2026-08-12, [tl_model/deploy/RUNTIME_FINDINGS.md](../tl_model/deploy/RUNTIME_FINDINGS.md))★**: 실제 녹음 4종 실측. **미탐 보강 입증**(유튜브 비명 커버리지 78→99%·손실 0; sample_3는 YAMNet이 "개 소리"로 오인한 비명을 헤드가 0.908로 잡아 WARNING→EMERGENCY). **경계 문제 발견**: 짧은 진짜 비명(0.708) < 싸우는 목소리(0.751) < 강한 비명(0.908) — **약한 비명↔격앙 말소리가 겹쳐 임계값 분리 불가** → **v2 재학습 타깃**(하드 네거=싸움/고함 + 도메인 약한 비명). 강한 비명만 목표면 현 헤드로 충분(캘리브레이션+FA검증). **코워커(TL 팀) 대상 문서**.
  - **★021 compare 하네스(2026-08-20, GD-078)★**: 프레임 레벨 미탐/오탐 직접 측정 + 결합 4종. **멀티라벨 v2**(6클래스) 도입(eval 전용). 실측: **미탐 확실 감소**(YAMNet 놓친 32프레임 회복·손실 0), **오탐은 augment면 늘지만 weighted 결합이 YAMNet-veto로 완화**(싸움 fa 27%→1%, recall 84%). 019 augment(max)가 못 하던 것. `acu-sed-eval compare --head <ml.onnx> --collect-negatives <dir>`. 상세 [history/021](history/021_head_effect_harness.md). **022 관측성(GD-079)**: `--timeline --show-top`로 프레임 궤적 확인 → **021 해석 교정**: 헤드 오탐 18프레임이 **전부 YAMNet Silence**(실제 발화선 헤드 옳게 낮음). '격앙 말소리 혼동'은 클립-max 아티팩트, **실제 오탐원은 침묵·한숨/신음**. v3 하드 네거 최우선=침묵(RUNTIME_FINDINGS 갱신). 상세 [history/022](history/022_compare_observability.md). **023 레벨 게이트(GD-080)**: 침묵 오탐을 detect 게이트(-55dB, 이미 구현)가 막는지 실측 → **augment fa 27%→4.5%**(제거분 전부 깊은 침묵), recall 93→88.6%(소폭). **우선순위 재조정: 침묵은 weighted/재학습 아니라 레벨 게이트로 해결 → augment 유지. v3는 큰 소리 한숨/신음에 집중.** 상세 [history/023](history/023_level_gate_effect.md). **024 이벤트 층위 검증(GD-081)**: evaluate(detect FSM 전체)로 확인 → 침묵 결론은 맞지만 **잔존 오탐은 한숨이 아니라 큰 소리 격앙 말소리**(023은 타임라인 40행 절단으로 오지목). **025 AND 게이트(GD-082)**: and_gate 5/5·0/3, **weighted 권고(021) 정정**(3/5로 진짜 비명 사망). 상세 [history/024](history/024_gate_event_verification.md)·[history/025](history/025_and_gate_combine.md).
- **타깃 순서(GD-032)**: mac/Linux **CPU 기본 버전 먼저 완성·안정화** → 그다음 RockChip NPU(RKNN fp16). 아래 남은 코어도 CPU 기준선 위에서 진행. **Ambarella CV72는 GD-032와 별개인 데모용 추가 타깃**([GD-087](decisions.md)) — CPU로 실행 중, 제품 타깃 순서는 바꾸지 않는다.
- **Phase 2 신규설계 완료** — Speech FSM·Segment Extractor·ZeroMQ·Supervisor·통합 러너(`cmd/acu-sed`) 완료. **ASR end-to-end 완료**: 골격(1/3, GD-048~052)·전처리(2/3, GD-053~055)·mel(3a/4, GD-056~060)·ONNX(3b/4, GD-061~065). **크로스 빌드·배포는 Ambarella CV72(데모용 추가 타깃)에서 먼저 확보했다**(028, 절차 [history/032](history/032_ambarella_docs_correction.md)). **GD-032 기준으로 남은 것: RockChip 보드 배포(CM3 실측) → RKNN fp16 NPU.** 유예: stage 재시작(GD-039)·AUDIO_ERROR escalation(GD-040)·주기적 상태 출력(GD-047).
- **(조건부) P4 class_defaults** — 착수 전 전제 재검토 필요: 전역 `defaults:` 메커니즘이 **이미 있고 운영 YAML이 쓰고 있다**(`detect/yaml.go`의 `categoryFromDictWithDefaults`). 없는 건 **카테고리 단위** defaults뿐이라, 실제 중복량을 먼저 재고 미미하면 착수하지 않는다. → 2026-07-23 점검 메모([thought/2026-07-23_sed_class_weight_review.md](thought/2026-07-23_sed_class_weight_review.md), 커밋 `c361698`)가 **중복 필드 836개**를 실측해 착수를 권고했다(사용자 판단 대기). 같은 메모의 F1(hard 카테고리의 일상음 클래스)·F2(그룹 밖 교차 SUM)도 후보.
- **(다음) 남은 임계값 튜닝** — 016이 speech 쪽 2건(미탐·재트리거)을 해소했다. 남은 것: ①**scream_2 민감도 손실**(014: WARNING→ATTENTION; 이전 WARNING은 잔차 이중 계상 덕이라 정당한 탐지가 아니었다. head-on에서는 019가 WARNING으로 회복, head-off는 그대로), ②**`loud_unknown` weight 2.3 재평가**(014: 이중 계상 해소로 전제가 달라졌다), ③폭발/유리 오분류. 하네스(013) + 두 기준선(013·015) 위에서 근거 있게 할 수 있다.
- **(사용자 판단 대기) 이벤트 입자 크기** — 017 라이브 진단 완료: **미탐이 아니었다**. YAMNet(Speech≈0.99)·캡처 경로(라이브 p50 0.9794 = 파일과 동일)·레벨(-40.9dB) 전부 정상이고, 원인은 **latch로 인한 이벤트 입자 크기**다. 말 사이 쉼이 **5초보다 짧으면**(detect latch 4.8초 / speech FSM ~4.9초) "계속 말하는 중"으로 보여 새 이벤트가 안 난다. 발화마다 이벤트를 원하면 `recent_latch_steps`(10→4~5) 하향이 후보지만, 이벤트가 잦아지고 severity가 출렁이는 트레이드오프가 있다. **현재 방향은 ASR 재진입(GD-072/075)으로 충분한지 먼저 보는 것** — 실기에서 작동 확인됨.
- ✅ **실기 마이크 재검증(016 수정)** — 017 라이브 진단에서 ASR 재진입 실기 동작 확인(`'출혈이야'` 인식), 그때 드러난 반복 인식은 GD-075로 수정, ASR 타이밍은 실기 튜닝으로 정착(collect 1.5 / cooldown 0.8, 커밋 `60989b7`). ASR 재트리거는 파일 리플레이로 관측 불가라 이후 회귀 확인도 runbook V5(사람).
- **(신규 후보) 튜닝 슬라이스** — `acu-sed-eval`을 근거로 `seed_clips.yaml`의 `TODO(tuning):` 항목 해소(폭발/유리 오분류, `loud_unknown` 전역 점화). **일상음/무음 클립 추가**로 오탐 감시(`must_not_trigger`) 실효화.
- **개선 로드맵**: [Review_Improve.md](Review_Improve.md) — **P0 ✅ · P1 ✅(P6 흡수) · P5 ✅ · P2+P3 ✅(015)** / 남은 것은 P4 class_defaults(조건부, 위 항목).
- **(다음) RockChip 배포** — 타깃 Linux arm64(Rockchip). **선행 성과**: Ambarella에서 맥 → linux/arm64 크로스 빌드를 확보했다 — `CGO_ENABLED=1` + `CC/CXX="zig cc/c++ -target aarch64-linux-gnu.2.27"` + `-tags 'onnx live zmq'`, ORT는 링크하지 않고 실행 시 `ORT_DYLIB_PATH`로 연다, miniaudio는 ALSA를 실행 시 연다(절차 [history/032](history/032_ambarella_docs_correction.md)). RockChip에서 남은 것: 보드에 aarch64 `libonnxruntime.so`(C API 22 이상) 두기, glibc·ALSA 장치 확인, 보드 실행 스크립트, 보드 골든·RTF·라이브 CPU% 실측(위 CM3 항목). `GOTOOLCHAIN=local` 오프라인.
- **잔여 하드닝(선택)** — log-mel exact 이식, 실측 오디오로 Speech FSM/ASR 임계값 튜닝, stage 재시작(GD-039)·AUDIO_ERROR escalation(GD-040)·주기적 상태 출력(GD-047).
- **RKNN FP16 백엔드 (★맨 마지막★ — 사용자 지시로 최후로 미룸)** — 실배포 NPU. 음성모델 int8 정확도 붕괴 → **fp16**. log-mel은 CPU 전처리, CNN만 NPU fp16. **Rockchip 보드 + rknn SDK(aarch64/CGO) 필요**. `logmel-onnx`(CNN-only ONNX fp32)가 이미 **parity 앵커** — RKNN 착수 시 CNN 세션만 교체해 대조.

## 작업 방식 메모 (상세 규칙은 CLAUDE.md "작업 기록·커밋·프롬프트 규칙")

- **프롬프트 작성**: VS Code Claude Code를 태스크마다 compact/clear하며 쓰므로, 각 구현 프롬프트는 콜드 스타트 전제 **자기완결형**으로, 복사 편하게 **단일 코드블록**으로 만든다. 프롬프트 파일은 `docs/prompts/NNN_<slug>.md`(실행순서 넘버링, history 번호와 일치).
- **작업 단위 = 프롬프트 실행 단위.** 각 실행 완료 시: ①`docs/history/NNN_<slug>.md`에 자기완결형 기록 신규 생성, ②`impl_history.md`는 **인덱스/현황표만** 갱신, ③**이 handoff.md "현재 상태"도 갱신**(진입점이 stale해지지 않게), ④논리 슬라이스로 커밋(히스토리 문서 포함).
- 새 결정은 `decisions.md`에 GD-xxx로 추가(현재 **GD-092**까지 → 다음 GD-093). 요약표와 상세 둘 다 쓴다. 기존 결정 변경 시 조용히 고치지 말고 Superseded 처리.
- **번호**: history는 032까지 사용. **020은 연속오디오 FA/hour용 예약**(미실행), 011·026~032는 프롬프트 파일 없는 실행. 새 슬라이스는 **033**부터.
- **보조 검출기로 이벤트 강화하기**(사이렌·차량 사고 방식): 진단 → 사용자가 틀고 녹음 → 분석 → 신호 검출기 또는 `composite_events` 설정 → 측정 → 연결 절차가 [history/027 §플레이북](history/027_siren_crash_detectors.md)에 있다. 도구: `tools/eval/ws_collect.mjs`·`tools/eval/composite_probe.py`·`acu-sed-eval siren`.
- 착수 전 Python 원본을 읽어 계약을 이해하고, "동등해 보이는 새 구현"으로 대체하지 않는다. 신규설계(Python 원본 없음)는 골든 대신 합성 시나리오로 검증하고 착수 전 계약을 사용자 승인.

## 결정 로그 요약

GD-001~092(전문 [decisions.md](decisions.md)). 핵심: GD-005(16k mono float32 고정)·GD-007(채널 backbone+context)·GD-009(parity 기준)·GD-011(waveform ONNX CPU 기준선)·GD-012(onnxruntime_go CGO, tag onnx)·GD-013(malgo, tag live)·GD-024(log-mel pure-Go)·GD-025(logmel-onnx)·GD-026(캡처 적응·resample·stream_ts)·GD-027/028(LiveSource 중간 분리 복원력·reopen stream_ts 단조)·GD-029(sed_score fan-out=RunTee)·GD-030(SegmentCmd 메시지)·GD-031(Speech FSM 계약)·**GD-032(타깃 순서: CPU 먼저→RKNN 후속)**·GD-033~037(Segment Extractor: ZMQ 순수Go+tag·Notifier 추상화·추출 경계·PCM16 WAV·원자적 저장)·GD-038~042(Supervisor: 정책표·graceful-shutdown-only·escalation 유예·단일 소비자·idempotent cancel)·GD-043~047(통합 러너: 조립부 internal/app·exit code·notifier tag 격리·unbounded 플래그·종료 3소스 단일 cancel)·GD-048~052(ASR 골격: 인터페이스·detect 트리거 훅·구간 경계·상태기계 parity·발행/배선)·GD-053~055(ASR 전처리 exact: preprocess_for_asr 1:1·골든 ±1e-6·StandardPreprocessor 기본 배선)·GD-056~060(ASR mel exact: torchaudio 기준·hann/slaney fb embed 자산·pre-emph→reflect pad→rfft512→power→mel→log→z-score·±1e-3 골든·≤256 error)·GD-061~065(ASR ONNX: classify 순수 로직 tag-free·tie-break·I/O를 GetInputOutputInfo+DataType로 발견·OnnxNemoConfig/sidecar 라벨·NewAsrModel tag 팩토리·골든 4종 top1 정확+probs ±1e-3)·GD-066(관측성: asr_result OnEvent 라우팅·OnEvent 직렬화 계약·--log-events)·GD-067(ASR 상태 전이 콘솔 노출·--log-verbose 하트비트·Go 런타임 config 분리 go_port/configs)·**GD-068(캡처 적응 경로 정합: 파일 리플레이도 라이브와 동일 Adapter 경유[GD-019 supersede]·ResampleTaps 32→128·리샘플러 parity는 "torchaudio 재현"이 아니라 "절대 스톱밴드 스펙+느슨한 교차검증")**·**GD-069(튜닝·회귀 하네스 acu-sed-eval: internal/eval 순수 판정·app.Run 재사용 오프라인 소비자·기준선은 "실측 후 고정"·분포는 모델 데코레이터로 전체 class_scores[top-8 함정]·P5 착수 권고)**·**GD-070(상관 카테고리 그룹 aggregate_groups: 미선언 시 비트 동일·mode max[+secondary_weight 0.25]/residual_max·loud_unknown은 대수적 항등식이라 잔차 전용 처리·soft/nonsoft는 억제 이전 기여로 판정)**·**GD-071(speech/asr YAML 외부화: 로더는 소비자 패키지[공용 internal/config는 순환이라 불가능]·섹션 없으면 Default 동등·zero-value는 키 존재 검사·P2 재정의[detect는 max(EMA,peak) vs 0.60 / FSM은 EMA만 vs 0.35 → 다른 신호를 다른 값과 비교]·detect가 잡는 발화 10건 중 1건을 FSM이 못 자름을 기준선에 고정)**·**GD-072(speech 품질 2종: `ema_alpha` 0.25→0.35로 weak_cut 미탐 해소[근본 원인은 임계값이 아니라 EMA 속도, 2차원 스윕 18조합 근거, candidate_hold 하향은 지속성 요구를 없애 미채택]·`TriggerActive` app 레벨 관찰 배선으로 연속 발화 재트리거 갭 해소[라벨별 집합 = Python is_category_active 대응])**·**GD-073(실기 미탐 진단: 세 가설 전부 반증[Speech raw p50 0.9952·rms -38.4dB·미탐 재현 안 됨]·임계값 변경 없음·onset 하향은 ambient 오탐으로 역효과·WAVE_FORMAT_EXTENSIBLE+int32 PCM 지원 추가)**·**GD-074(--capture-dump 라이브 캡처 덤프[Source 데코레이터, ErrSource 보존 필수] + ORT 종료 abort 수정[세션·환경 미정리로 exit code가 SIGABRT였다])**·**GD-075(ASR 재진입 전진 가드: 링 전진량을 안 봐 같은 오디오를 반복 인식하던 것을 min_segment 기준으로 차단, 실측 17건→2건)**·**GD-076(Scream 헤드 통합: YAMNet 분류기 불변·output_1→MLP→`__scream_head__` 합성 클래스 가산 주입·opt-in·parity 골든+sha256 feature-parity 가드·헤드 onnx 미추적)**·**GD-077(헤드 detect 연결: `human_scream_shout`에 추가 클래스[augment, 카테고리 내부 MAX]·기준선 head-off/head-on 2개)**·**GD-078(compare 하네스: 프레임 레벨 미탐/오탐·결합 4종·멀티라벨 계약 eval 전용)**·**GD-079(compare 타임라인·YAMNet top-K 관측: 헤드 오탐은 침묵 프레임에서 난다고 021 해석 교정)**·**GD-080(compare 레벨 게이트 관측: 침묵 오탐은 기존 -55dB 게이트로 해결, augment 유지)**·**GD-081(네거 매니페스트 + 이벤트 층위 검증: 잔존 오탐은 큰 소리 격앙 말소리, 023 오지목 정정)**·**GD-082(AND 게이트 결합 측정 전용: and_gate 5/5·0/3·평탄 구간 [0.06,0.30]·021 weighted 권고 정정·약점=recall이 YAMNet 비명 민감도에 종속)**·**GD-083(브라우저 실시간 모니터: internal/web 순수 Go·엔진 JSON 불변+보조 4종[hello·audio_level·asr_status·segment]·브라우저별 DROP_OLD·접속 스냅샷·발화 WAV는 --web-audio로만·기기 페이지는 끊겨도 시뮬레이션으로 안 넘어감·인증 없음[LAN 전제])**·**GD-084(사이렌 음높이 패턴 검출기: 학습 없는 신호 처리·4초 궤적 4패턴·모델 래퍼 `__siren_dsp__`·onset_hold 2·음악 오탐 미측정)**·**GD-085(복합 사건: `composite_events` 성분 묶음·차량 성분이 구분자·`__vehicle_crash__` 가중치 3.0·subpattern_bonus로는 못 푸는 이유)**·**GD-086(캡처 백엔드 명시·`--device` 결함 수정·`--mic-gain`)**·**GD-087(Ambarella 배포 기준선: `/mnt/data/siren`·보드 venv ORT 1.25.1·alsa 2ch 16k·DMIC Gain 189·`sys_stats`)**·**GD-088(총성 순간음 검출기: 상승 10→50%·중심·고역·크레스트, `__gun_impulse__`)**·**GD-089(총성 복합 사건 + composite `exclude_any`·`component_min_score`·`suppressed_by` 우선순위)**·**GD-090(조건부 정규화 `--normalize`: 소리 있을 때만 모델 입력 사본 −20dBFS, 가장 안쪽 래퍼, 보드·맥 스크립트 기본 켬)**·**GD-091(Ambarella 오디오 기준선 갱신: 48kHz 캡처·DMIC 210 고정·EQ 보정 안 함·`./run.sh` 데모 실행 — GD-087 (C) 대체)**·**GD-092(go.mod 지시어 1.25.0 — SIREN 워크스페이스 통일, GD-004 대체)**.
