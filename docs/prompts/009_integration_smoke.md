아래 코드블록 하나를 VS Code Claude Code에 그대로 붙여넣으면 된다. (콜드 스타트 전제 자기완결형)

````text
# 작업: 실기 통합 스모크 — 자동 실행 가능 범위(마이크 불필요) 실행·보고·기록

너는 PyToGo 리포에서 콜드 스타트로 시작한다. 이 프롬프트는 **새 기능이 아니라 실행·측정·기록**이다.
[docs/runbook_integration.md](docs/runbook_integration.md)의 사다리 중 **마이크가 필요 없는 부분(V0·V1·V2·V5-file)**을
실제로 빌드·실행해 결과를 보고하고 docs/history에 남긴다. 마이크 의존(V3·V4-live·V5-live·V6)은 사람이 수동 실행하므로 제외.

## 0) 먼저 읽어 오리엔트
- docs/runbook_integration.md ← 실행 절차·명령·성공 기준의 정본(이 작업의 근거)
- docs/pipeline_overview.md    ← 전체 흐름 참조
- docs/handoff.md, CLAUDE.md   ← 현재 상태·절대 규칙·게이트·"작업 기록·커밋" 규칙
- 자산 위치 확인(있는 것만 해당 단계 실행): `test_16k_smoke.wav`(리포 루트), `Python/src/sample_sound/*.wav`,
  `Python/src/temp_record/*_processed.wav`(녹음 음성), `Python/src/models/{model_fixed_b1_15360.onnx,yamnet_class_map.csv,iitp_model.onnx,iitp_model.labels.json}`,
  `Python/src/configs/event_detection.yaml`, `tools/validate/{gen_sed_onnx_reference.py,compare_events.py}`.

## 1) 환경 프로브 (먼저 무엇이 가능한지 판정해 보고)
- `go version`, `uname -a`, C 컴파일러 유무(`cc --version` 또는 `clang`), `echo $ORT_DYLIB_PATH`(+파일 존재), conda `py310` 유무.
- 위 자산 파일들 존재 여부. **없는 것에 의존하는 단계는 SKIP(사유 명시)** — 실패로 치지 말 것.
- ffmpeg 유무(음원 16k mono 변환용). 없으면 sox 또는 파이썬(soundfile/scipy)로 대체하거나 해당 변환 단계 SKIP.

## 2) 실행 사다리 (가능한 것만, 각 단계 결과·로그 캡처)

### V0 — 게이트 (필수, 반드시 실행)
```
cd go_port
go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...
```
- 태그 빌드(각각 성공/실패 기록): `go build -tags zmq ./...`; (CC 있으면) `CGO_ENABLED=1 go build -tags onnx ./...`,
  `-tags live ./...`, `-tags 'onnx live zmq' ./...`.
- (ORT+모델 있으면) ONNX 골든: `ORT_DYLIB_PATH=$ORT_DYLIB_PATH go test -tags onnx ./internal/sed/onnx/ ./internal/asr/`.
- ✅ 기준: `gofmt -l` 무출력, `go test -race ./...` 전부 ok, 시도한 태그 빌드 에러 없음.

### V1 — 파일 리플레이 dummy (필수)
```
cd go_port && go build -o bin/acu-sed-smoke ./cmd/acu-sed-smoke
./bin/acu-sed-smoke --source file --wav ../test_16k_smoke.wav --backend dummy \
  --max-windows 12 --ring-buffer-seconds 8 --out /tmp/v1.jsonl
```
- ✅ 기준: exit 0, 종료 요약에 `sed_score≈12`, system_event(에러) 없음, `/tmp/v1.jsonl` 생성.

### V2 — 파일 + ONNX SED (+ Python parity) (ORT+모델 있을 때)
- 음원 16k mono 변환: `ffmpeg -y -i Python/src/sample_sound/scream_1.wav -ac 1 -ar 16000 -sample_fmt s16 /tmp/scream_16k.wav`(explosion/glass도 가능).
```
cd go_port && CGO_ENABLED=1 go build -tags onnx -o bin/acu-sed-onnx ./cmd/acu-sed-smoke
ORT_DYLIB_PATH=$ORT_DYLIB_PATH ./bin/acu-sed-onnx --source file --wav /tmp/scream_16k.wav --backend onnx \
  --model Python/src/models/model_fixed_b1_15360.onnx \
  --class-map Python/src/models/yamnet_class_map.csv \
  --config Python/src/configs/event_detection.yaml \
  --expected-num-samples 15360 --force-batch-dim --aggregation max \
  --ring-buffer-seconds 13 --max-windows 24 --out /tmp/v2.jsonl
```
- (conda py310 있으면) parity 대조:
  `conda run -n py310 python tools/validate/gen_sed_onnx_reference.py --wav /tmp/scream_16k.wav --model … --class-map … --config … --out-dir /tmp/ref/`
  → `conda run -n py310 python tools/validate/compare_events.py /tmp/v2.jsonl /tmp/ref/events.jsonl`
- ✅ 기준: 크래시 없음 + 이벤트 발행 + (대조 시) `PARITY OK`. 없으면 SKIP 사유 기록.

### V5-file — 파일 기반 ASR (best-effort, ORT+iitp 모델 있을 때)
- 녹음 음성 하나를 16k mono로: `ffmpeg -y -i Python/src/temp_record/<한 파일>_processed.wav -ac 1 -ar 16000 -sample_fmt s16 /tmp/speech_16k.wav`.
- 먼저 dummy ASR로 배관: `--backend onnx …(위 SED 인자)… --enable-asr --asr-backend dummy --out /tmp/v5d.jsonl` → `asr_result`(text=`[dummy]…`) 발행 확인.
- 그다음 실제 ASR:
```
ORT_DYLIB_PATH=$ORT_DYLIB_PATH ./bin/acu-sed-onnx --source file --wav /tmp/speech_16k.wav --backend onnx \
  --model Python/src/models/model_fixed_b1_15360.onnx --class-map Python/src/models/yamnet_class_map.csv \
  --config Python/src/configs/event_detection.yaml --ring-buffer-seconds 13 --max-windows 40 \
  --enable-asr --asr-backend onnx \
  --asr-model Python/src/models/iitp_model.onnx --asr-labels Python/src/models/iitp_model.labels.json \
  --out /tmp/v5.jsonl
grep asr_result /tmp/v5.jsonl || echo "no asr_result (트리거 미발생 가능 — 아래 노트)"
```
- ⚠️ 노트: ASR는 detect가 **human_speech class_event**를 낼 때만 트리거된다. waveform SED 모델이 그 음원을 human_speech로 분류하지 않으면 `asr_result`가 안 나올 수 있다 — 이 경우 **실패가 아니라 "트리거 미발생"으로 보고**(파일 소스 한계, 실제 검증은 마이크 V5). dummy ASR 배관이 되면 스테이지 자체는 정상.
- ✅ 기준(완화): dummy ASR 경로에서 asr_result 발행 = 스테이지 배관 OK. 실제 모델은 트리거 발생 시 top-1 라벨 확인, 미발생 시 사유 기록.

## 3) 결과 보고 (표)
각 단계를 표로: `단계 | 상태(PASS/FAIL/SKIP) | 핵심 수치/로그 | 사유(SKIP·FAIL 시)`. FAIL은 재현 명령 + 에러 로그 첨부.
환경 프로브 결과(go/OS/CC/ORT/py310/자산)도 함께.

## 4) 기록 (완료 시) — CLAUDE.md "작업 기록·커밋·프롬프트 규칙"
- **docs/history/009_integration_smoke.md** 신규(자기완결형): 실행 환경 / 단계별 결과표 / PASS·SKIP·FAIL과 사유 / 관찰된 수치(V1 요약, V2 parity, V5 트리거 여부) / 알려진 한계(마이크 단계 미실행) / 다음(크로스컴파일 또는 발견된 이슈 수정).
- docs/impl_history.md: 인덱스/현황표만 갱신(한 줄 요약 + history 009 링크 + 상태표 행 "실기 통합 스모크").
- docs/handoff.md "현재 상태"도 갱신: 통합 스모크 결과 한 줄 반영(예: "CPU 기준선 파일 기반 통합 스모크 PASS, 마이크 단계는 수동").
- Python/src/ 는 절대 건드리지 않는다(음원/모델은 읽기·오프라인 변환만, 변환 출력은 /tmp).

## 5) 커밋 (슬라이스)
- 문서 슬라이스로 커밋(docs/history/009 + impl_history + handoff). 실행 산출물(/tmp/*.jsonl, /tmp/*_16k.wav, go_port/bin/*)은 커밋하지 않는다(필요 시 .gitignore 확인). 무관 파일 미스테이징. 커밋 후 해시 보고.

## 절대 규칙 재확인
- Python/src/ 참조 전용(음원/모델 읽기·변환만, 원본 수정·이동 금지). Go는 go_port/에만.
- 없는 자산/툴에 의존하는 단계는 **SKIP(사유 명시)** — 환경 부재를 FAIL로 만들지 말 것. 진짜 회귀(빌드/테스트 실패, 크래시, parity FAIL)만 FAIL.
- 마이크 의존 단계(V3·V4-live·V5-live·V6)는 이 자동 실행 범위 밖 — 사람이 runbook으로 수동.
````
