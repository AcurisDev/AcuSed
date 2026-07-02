# CLAUDE.md

**PyToGo** — Python으로 프로토타이핑한 실시간 오디오 SED(Sound Event Detection) 엔진(`acu_sed`)을 **Go로 포팅**하는 프로젝트.

## 목표

- 실시간 SED + Event Detection 엔진 코어를 Go로 이전한다.
- **Python 구조를 그대로 복제하지 않는다.** goroutine/channel/context 등 Go 관용구에 맞게 최적화한다.
- 옮기는 것은 문법이 아니라 **계약과 상태 전이의 동등성**이다.

## 절대 규칙

- **Python 원본(`Python/src/`)은 변경하지 않는다.** 참조 전용(SSoT).
- Go 코드는 `go_port/`에 신규 작성한다.
- 현재 Python이 실제로 무엇을 구현했는지는 **먼저 [docs/python_dev_status.md](docs/python_dev_status.md)를 참조**한다. (`Python/src/docs/`는 코드와 어긋나는 부분이 있어 코드/이 문서를 정본으로 본다.)

## 보존해야 할 핵심 계약

- **시간축**: 모든 timestamp는 `stream_ts`(스트림 시작 기준 seconds) 단일 timebase.
- **오디오 전달**: PCM은 큐로 넘기지 않고 RingBuffer로만 공유(overwrite 허용).
- **오디오 I/O(플랫폼 의존)**: 엔진은 16kHz mono float32 고정. 디바이스(mac CoreAudio / Linux USB·ALSA)의 실제 포맷(48k·스테레오·int16 등)은 `audio` 캡처 경계에서 resample·downmix·변환해 흡수 — 플랫폼 차이가 엔진에 새어들지 않게. 캡처 config는 엔진 `Settings`와 분리. 상세는 [docs/go_porting_plan.md](docs/go_porting_plan.md) §C9. 오디오 캡처/재생은 실사용 첫 관문이라 병렬로 조기 검증.
- **큐 정책**: 모든 큐 bounded + non-blocking + drop. `sed_score_queue`=DROP_OLD(최신 유지), `segment_cmd_queue`=DROP_NEW.
- **메시지**: `type`/`schema_version`/`stream_ts` 공통 필드, snake_case, JSON 직렬화 가능.
- **종료**: 강제 종료 금지. stop 신호(→ `context.Context`) 전파로 graceful shutdown. 예외는 crash 대신 system event로 승격.

## Go 개발 환경

- Go 코드는 `go_port/`(module `github.com/acuris/pytogo`). 도메인 그룹형 패키지.
- **go.mod 지시어 `go 1.23`** — 개발 툴체인은 최신(예: 1.26.x)이라도, 최소 버전은 1.23으로 낮게 유지해 Linux 배포판/오프라인·펌웨어 빌드에서 범용성 확보. (1.22+에서 for 루프 변수 per-iteration 생성 → goroutine 안전. 제네릭 1.18+.)
- 개발 머신 버전 ≠ 타깃. 크로스 컴파일로 배포: `GOOS=linux GOARCH=amd64|arm64 go build ./...`.
- **CGO 주의**: 순수 Go면 크로스 컴파일이 그대로 쉬움. ONNX 등 CGO 사용 시 타깃 C 크로스 툴체인(`CC`) 필요 → 백엔드 바인딩 선택과 직결.
- 오프라인/펌웨어 빌드가 잦으면 `GOTOOLCHAIN=local`로 자동 다운로드 차단 고려.

## Python 실행 환경 (참조/골든 생성용)

- Python 원본은 **변경 없이 참조만** 한다. 단, parity 골든 fixture 생성 등으로 smoke 스크립트를 실행할 때가 있다.
- 실행은 **conda `py310` 가상환경**(Python 3.10)에서 한다: `conda activate py310`.
- 예: `conda activate py310 && cd Python/src && python scripts/smoke_phase4_event_detection.py`.

## 포팅 순서 (권장)

1. 순수 로직: 큐/드롭 정책 → RingBuffer → Event Detection(+config/YAML) → 메시지
2. 런타임 계약: Settings/wiring/system bus/metrics → SED loop
3. 기준 백엔드: waveform-input **ONNX CPU** 우선

## 범위

- **Phase 1(대상)**: 런타임 코어, RingBuffer, SED loop, Event Detection, 메시지, ONNX CPU 백엔드.
- **유예**: log-mel exact 이식, RKNN(NPU), ASR.
- **미구현(포팅 아님, 신규 설계)**: Speech FSM, Segment Extractor, ZeroMQ, Supervisor. → 상세는 [docs/python_dev_status.md](docs/python_dev_status.md) §10.

## 작업 방식

- 착수 전 Python 원본을 읽어 계약을 이해한다. "동등해 보이는 새 구현"으로 대체하지 않는다.
- 실시간 정책을 blocking으로 단순화하지 않는다(non-blocking + drop 유지).
- 각 포팅 단위마다 parity 검증 자산(테스트/replay/fixture)을 함께 만든다. 테스트 전략은 [docs/test_plan.md](docs/test_plan.md) 참조. detect 골든 생성기: `tools/golden/gen_detect_golden.py`(원본 import만, 시나리오는 smoke_phase4에서 착안) → `go_port/testdata/detect/`. SED+ONNX 골든은 M6에서 `smoke_phase3_file_sed_onnx.py` 기반으로 추가.
- 변경 전 `go build ./... && go vet ./... && go test ./...`.
- **결정 로그**: 확정/미결 결정은 [docs/decisions.md](docs/decisions.md)(GD-xxx) 참조. 새 결정은 여기에 추가하고, 기존 결정을 바꿀 땐 Superseded 처리(조용히 수정 금지).
- **구현 히스토리**: 각 페이즈(마일스톤) 완료 시 [docs/impl_history.md](docs/impl_history.md)에 한 일·검증·결정·다음을 기록하고 현황 표를 갱신한다.
- 불확실한 스코프 결정(RKNN/ASR 착수 시점 등)은 진행 전 사용자에게 확인한다.
