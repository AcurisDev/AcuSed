# 실기 통합 검증 런북 (CPU 기준선)

> **주의(2026-11-27, 036 재구성 이후)**: 아래 명령은 재구성 이전 형식이다 — `go_port/` 폴더는 저장소 루트로 옮겨졌고(`cd go_port` 불필요), 생산 러너 `cmd/acu-sed`와 그 플래그는 플랫폼 실행 파일 `platforms/<p>`의 `acused --config config.yaml`로 바뀌었다(스모크는 `cmd/acused-smoke`). 단계(V0~V6)와 판정 기준은 그대로 유효하다. 현재 빌드·실행은 [README](../README.md)와 `platforms/<p>/README.md`를 따른다.

CPU 기준선(mac/Linux)이 기능적으로 완성된 시점에서, **각 슬라이스의 골든/합성 검증을 넘어 실제 바이너리·실제 오디오·마이크로 end-to-end를 확인**하기 위한 단계별 절차다. 크로스컴파일/배포 착수 전에 한 번 통과시켜 두는 것을 권장.

- 대상 러너: `cmd/acu-sed`(생산, unbounded, 시그널 graceful) · `cmd/acu-sed-smoke`(bounded, 파일 리플레이 결정적)
- 빌드 태그: 기본=CGO-free(dummy) / `-tags onnx`(ONNX, CGO+ORT) / `-tags live`(마이크 캡처, CGO+miniaudio) / `-tags zmq`(ZeroMQ PUSH, 순수 Go)
- 모델·ORT dylib은 리포 미포함(GD-021) → 경로/env로 주입. 자세한 ORT 셋업은 [validation_phase1.md](validation_phase1.md) §1 참조.

> 진행 방식: 아래 V0→V6을 순서대로. 각 단계는 이전 단계가 통과해야 의미가 있다. 실패 시 그 단계의 "문제 해결"부터.

---

## 0. 준비물

| 항목 | 필요 단계 | 비고 |
|---|---|---|
| Go 툴체인(1.23+) | 전부 | `go version` |
| C 컴파일러(clang/gcc) | onnx·live | CGO 빌드용 |
| ORT C 라이브러리(1.22.x) + `ORT_DYLIB_PATH` | onnx | `onnxruntime==1.22.2`의 dylib. onnxruntime_go v1.22.0과 버전 일치(GD-012) |
| SED 모델 + class-map | V2~ (onnx SED) | `Python/src/models/model_fixed_b1_15360.onnx`, `yamnet_class_map.csv` |
| ASR 모델 + labels | V5 (asr onnx) | `iitp_model.onnx` + `iitp_model.labels.json`(sidecar) |
| 마이크 | V3~ | mac CoreAudio / Linux ALSA·PulseAudio |
| 테스트 WAV | V1~V2 | `test_16k_smoke.wav`(이 리포에 동봉, 16k mono 6.5s) 또는 실제 음원 |
| conda py310 | 레퍼런스 대조(선택) | Python SSoT import용 |

**16k mono 변환**(다른 포맷 음원을 파일 소스로 쓸 때):
```bash
ffmpeg -y -i <src.wav> -ac 1 -ar 16000 -sample_fmt s16 <out_16k.wav>
```

**빌드**(작업은 `go_port/`에서):
```bash
cd go_port
# 기본(CGO-free): dummy backend·no-op notifier
go build -o bin/acu-sed        ./cmd/acu-sed
go build -o bin/acu-sed-smoke  ./cmd/acu-sed-smoke
# ONNX(SED/ASR): CGO + ORT
CGO_ENABLED=1 go build -tags onnx        -o bin/acu-sed-onnx      ./cmd/acu-sed
# 마이크 + ONNX + ZeroMQ 전부:
CGO_ENABLED=1 go build -tags 'onnx live zmq' -o bin/acu-sed-full  ./cmd/acu-sed
```

---

## V0 — 유닛 게이트 (내 환경에선 실행 불가 → 네가 확인)

가장 먼저 전 테스트가 green인지 확인. (나는 샌드박스에 Go가 없어 직접 못 돌렸다 — 이 단계는 네가 실행.)
```bash
cd go_port
go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...
# 태그별 빌드가 깨지지 않는지:
CGO_ENABLED=1 go build -tags onnx ./... && go build -tags live ./... && go build -tags zmq ./...
CGO_ENABLED=1 go build -tags 'onnx live zmq' ./...
# (모델/ORT 있으면) ONNX 골든까지:
ORT_DYLIB_PATH=<lib> go test -tags onnx ./internal/sed/onnx/ ./internal/asr/
```
✅ 성공 기준: `gofmt -l`은 출력 없음(clean), `go test -race ./...` 전부 `ok`, 태그 빌드 에러 없음.

---

## V1 — 파일 리플레이, dummy backend (가장 빠른 end-to-end 스모크)

모델·ORT 없이 파이프라인 배관(FileSource→RingBuffer→SED 루프→detect→event, 종료·집계)만 확인.
```bash
./bin/acu-sed-smoke --source file --wav ../test_16k_smoke.wav \
  --backend dummy --max-windows 12 --ring-buffer-seconds 8 --out /tmp/v1_events.jsonl
```
관찰:
- 종료 로그에 `sed_score=…`, `yamnet_scores=…`(dummy도 class_scores 발행), `final_severity=…` 출력.
- 크래시·행(hang) 없이 정상 종료(exit 0).
- `/tmp/v1_events.jsonl`에 JSONL 이벤트가 쌓임(dummy라 severity는 대부분 NORMAL일 수 있음).

✅ 성공 기준: 정상 종료 + `sed_score`가 window 수(~12)와 일치 + system_event(에러) 없음.

---

## V2 — 파일 리플레이 + ONNX SED backend (실제 감지 + parity)

실제 waveform ONNX로 감지하고, 원하면 Python 레퍼런스와 대조(GD-009). [validation_phase1.md](validation_phase1.md) 재현.
```bash
ORT_DYLIB_PATH=<lib> ./bin/acu-sed-onnx --source file --wav <실제_16k.wav> \
  --backend onnx \
  --model Python/src/models/model_fixed_b1_15360.onnx \
  --class-map Python/src/models/yamnet_class_map.csv \
  --config Python/src/configs/event_detection.yaml \
  --expected-num-samples 15360 --force-batch-dim --aggregation max \
  --ring-buffer-seconds 13 --timeout 30s --out /tmp/v2_events.jsonl
```
관찰:
- 실제 음원에서 `class_event`/`severity_change`가 소리 이벤트에 맞춰 발생.
- (선택) Python 레퍼런스 대조:
  ```bash
  conda activate py310 && python3 tools/validate/gen_sed_onnx_reference.py --wav <wav> \
    --model … --class-map … --config … --out-dir /tmp/ref/
  python3 tools/validate/compare_events.py /tmp/v2_events.jsonl /tmp/ref/events.jsonl
  ```
✅ 성공 기준: 크래시 없음 + (대조 시) `PARITY OK`(±1e-4, 상태전이 프레임 일치).

문제 해결: `ORT_DYLIB_PATH` 경로/버전(1.22↔v1.22.0), `--expected-num-samples 15360`·`--force-batch-dim`가 waveform 모델과 맞는지(GD-011).

---

## V3 — 라이브 마이크 캡처 (실기 첫 관문, `-tags live`)

마이크 → 캡처 경계 적응(48k/스테레오/int16 → 16k mono) → RingBuffer → SED → detect. 실제 하드웨어.
```bash
# dummy backend로 캡처·레벨·종료부터 (모델 없이):
CGO_ENABLED=1 go build -tags live -o bin/acu-sed-live ./cmd/acu-sed
./bin/acu-sed-live --source live --backend dummy \
  --capture-rate 48000 --capture-channels 1 --capture-dtype int16
# Ctrl-C(SIGINT)로 graceful 종료.
```
관찰(말하거나 손뼉 등 소리 내기):
- 시작 로그 `acu-sed: live capture rate=48000 ch=1 dtype=int16 → 16k mono`, `SIGINT/SIGTERM으로 graceful 종료`.
- **Ctrl-C 시 즉시 죽지 않고 graceful 종료**(강제 종료 없음, 종료 로그 + exit 0).
- system_event에 `AUDIO_ERROR`/`AUDIO_FATAL`가 정상 상황에서 뜨지 않음.

디바이스 지정이 필요하면 `--device "<이름/ID>"`. 실제 감지까지 보려면 위 `--backend onnx …`(+`-tags 'onnx live'`)로.

✅ 성공 기준: 마이크 열림 + 지속 구동 + Ctrl-C graceful 종료 + 누수/행 없음.
문제 해결: 권한(마이크 접근 허용), 디바이스 이름, 캡처 포맷(장치 실제 포맷에 맞춰 `--capture-*`).

---

## V4 — 마이크 + Speech FSM + Segment Extractor (음성 구간 WAV 저장)

`--enable-speech-fsm`이면 sed_score를 fan-out해 Speech FSM이 발화 구간을 판정 → Segment Extractor가 RingBuffer에서 잘라 **WAV 파일로 저장**.
```bash
mkdir -p /tmp/segs
CGO_ENABLED=1 go build -tags 'onnx live' -o bin/acu-sed-ol ./cmd/acu-sed
ORT_DYLIB_PATH=<lib> ./bin/acu-sed-ol --source live --backend onnx \
  --model Python/src/models/model_fixed_b1_15360.onnx \
  --class-map Python/src/models/yamnet_class_map.csv \
  --config Python/src/configs/event_detection.yaml \
  --enable-speech-fsm --segment-dir /tmp/segs
# 몇 초간 말하기 → Ctrl-C
ls -la /tmp/segs/    # seg_<startMs>_<endMs>.wav 파일들
```
관찰:
- 말한 뒤 `/tmp/segs/`에 `seg_*.wav`가 생김(`.tmp`는 남지 않음 — 원자적 rename).
- 저장된 WAV를 재생해 발화 구간이 맞게 잘렸는지 확인(앞뒤 lookback/lookahead 포함).

✅ 성공 기준: 발화마다 세그먼트 WAV 생성 + 재생 시 음성 포함 + `.tmp` 잔존 없음.
참고: Speech FSM 임계값(evidence=human_speech, Enter 0.35/Exit 0.20 등)은 운영 YAML 차용값 — 실측에서 너무 민감/둔감하면 이게 튜닝 지점(실측 튜닝은 후속 하드닝).

---

## V5 — 마이크 + ASR (음성 → 인식 결과, `-tags 'onnx live'`)

detect가 `human_speech` class_event를 asr_trigger로 forward → ASR 스테이지가 구간을 mel→ONNX→top-K 라벨로 분류.
```bash
ORT_DYLIB_PATH=<lib> ./bin/acu-sed-ol --source live --backend onnx \
  --model Python/src/models/model_fixed_b1_15360.onnx \
  --class-map Python/src/models/yamnet_class_map.csv \
  --config Python/src/configs/event_detection.yaml \
  --enable-asr --asr-backend onnx \
  --asr-model Python/src/models/iitp_model.onnx \
  --asr-labels Python/src/models/iitp_model.labels.json \
  --out /tmp/v5.jsonl
# 키워드/발화 → Ctrl-C, 그다음:
grep asr_result /tmp/v5.jsonl
```
관찰:
- 발화 시 `asr_result` 메시지(text=`"라벨 | topK: …"`, confidence, segment_start/end) 발행.
- `--asr-backend dummy`로 먼저 배관만 확인 가능(text=`[dummy] N samples`).

✅ 성공 기준: 발화 → asr_result 발행 + top-1 라벨/confidence가 그럴듯 + 크래시 없음.
문제 해결: `iitp_model.onnx`/labels 경로, ORT 버전, ASR가 안 트리거되면 detect config에 `human_speech` 카테고리가 있는지(트리거 소스).

---

## V6 — ZeroMQ KWS 알림 (선택, `-tags zmq`)

Segment Extractor가 세그먼트 WAV 경로/메타를 ZeroMQ PUSH로 KWS 프로세스(PULL)에 알림.
```bash
CGO_ENABLED=1 go build -tags 'onnx live zmq' -o bin/acu-sed-full ./cmd/acu-sed
# 별도 터미널에서 PULL 리스너(예: python)로 수신 확인:
#   python -c "import zmq,sys; s=zmq.Context().socket(zmq.PULL); s.connect('tcp://127.0.0.1:5599'); \
#     [print(s.recv_string()) for _ in iter(int,1)]"
ORT_DYLIB_PATH=<lib> ./bin/acu-sed-full --source live --backend onnx \
  --model … --class-map … --config … \
  --enable-speech-fsm --segment-dir /tmp/segs \
  --zmq-endpoint tcp://127.0.0.1:5599 --zmq-bind
# 말하기 → PULL 리스너에 파일 경로 JSON 수신
```
✅ 성공 기준: 세그먼트 생성 시 PULL 쪽에 `{path,start_ts,end_ts,duration_s}` JSON 수신(오디오 데이터 자체는 미전송 — 경로만).

---

## V7 — 브라우저 실시간 모니터 (`--web`, GD-083)

엔진 결과를 같은 네트워크의 브라우저로 본다(데모용). 순수 Go라 태그와 무관하게 들어간다.
```bash
ORT_DYLIB_PATH=<lib> ./bin/acu-sed-full --source live --backend onnx \
  --model … --class-map … --config configs/event_detection.yaml \
  --expected-num-samples 15360 --force-batch-dim --aggregation max \
  --scream-head ../tl_model/deploy/models/scream_head_v1.onnx \
  --enable-speech-fsm --enable-asr --asr-backend onnx --asr-model … --asr-labels … \
  --web :8080 --web-name "CCTV-01 · 거실"            # (선택) --web-audio: 발화 WAV 재생 허용
# 콘솔에 "web monitor http://<IP>:8080/" 가 기기 IP마다 찍힌다 → 브라우저로 접속
```
✅ 성공 기준: 오른쪽 위가 **"실시간 연결"**, 음량 그래프가 움직이고, 말하면 "대화 감지"·음성 키워드가 뜬다. Ctrl-C 시 브라우저는 "연결 끊김 · 재연결 중"(가짜 데이터로 넘어가지 않음), 엔진은 `done` 로그로 graceful 종료.
- 화면만 미리 보려면 `go_port/internal/web/static/index.html`을 브라우저로 직접 열면 시뮬레이션이 돈다(`?demo=1`과 같음).
- 포트가 이미 쓰이면 setup 오류(exit 2). 인증이 없으므로 인터넷에 직접 노출하지 말 것.

---

## 무엇이 검증됐나 (요약 표)

| 단계 | 확인 대상 | 태그 | 필요 자산 |
|---|---|---|---|
| V0 | 유닛/골든 게이트 green | (all) | (onnx 골든엔 모델·ORT) |
| V1 | 파이프라인 배관·종료·집계 | 기본 | 테스트 WAV |
| V2 | 실제 SED 감지 + Python parity | onnx | 모델·ORT |
| V3 | 마이크 캡처·적응·graceful 종료 | live | 마이크 |
| V4 | Speech FSM→세그먼트 WAV | onnx live | 모델·마이크 |
| V5 | ASR 인식(mel→ONNX→라벨) | onnx live | ASR 모델·마이크 |
| V6 | ZeroMQ KWS 알림 | onnx live zmq | +PULL 리스너 |

---

## 내가(어시스턴트) 이미 검증한 것 / 네가 실행할 것

- **내가 검증(코드 정독·골든 리뷰)**: 각 슬라이스 계약·parity 골든(detect·전처리 ±1e-6·mel ±1e-3·ASR ONNX top1 정확일치)·tag 격리(기본 빌드 CGO-free)·wiring·플래그 표면. 이 런북의 명령·플래그는 실제 코드(`cmd/acu-sed`·`cmd/acu-sed-smoke`)와 대조해 정확.
- **내가 못 한 것(네가 실행)**: 실제 `go test -race`·바이너리 빌드·ORT 링크·**마이크 실입력**·세그먼트/ASR 실동작. (샌드박스에 Go 툴체인·마이크 없음.)
- 실행 결과(각 V의 성공/실패, 관찰 로그, parity 수치)를 알려주면, 이슈 분석 + 필요한 수정 프롬프트를 만들어 줄게. 통과분은 `docs/history/`에 통합검증 기록으로 남겨 두는 걸 권장.
