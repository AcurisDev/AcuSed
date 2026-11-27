# CLAUDE.md

**AcuSed**(구 PyToGo) — Python으로 프로토타이핑한 실시간 오디오 SED(Sound Event Detection) 엔진(`acu_sed`)을 **Go로 포팅**한 음향 이벤트 인식 엔진.
멀티센싱 상황 판단 시스템 **SEIREN**의 소리 모듈이다 — SEIREN(Go)이 이 모듈을 import하고 종합 판단은 SEIREN이 한다(GD-094).
저장소 `git@github.com:AcurisDev/AcuSed.git`(비공개, SSH 별칭 `github.com-acurisdev`) · Go 모듈 `github.com/acurisdev/acused`(GD-098).

## 구조 (GD-094~097, 2026-11-27)

- `acused.go`(루트, package `acused`): **공개 API** — SEIREN이 쓰는 Run·Options·Features·LoadRules·메시지 타입. 바꾸면 SEIREN이 깨진다.
- `source/`(입력) · `backend/onnx/`(공통 추론, -tags onnx) · `sink/`(출력: console·jsonl·web·zmq).
- `internal/`: 엔진 코어(CGO 없음). `internal/platform`은 플랫폼 main 공통 실행기(설정 파일 + 플래그 최소).
- `configs/engine/`: 판정 규칙 4개 파일(detect·speech·asr·composite). `platforms/<mac|ambarella|rockchip>/`: 플랫폼별 main·`config.yaml`·빌드/실행 스크립트·`assets/`(git 제외, `ASSETS.md`).
- 백엔드는 공통 ONNX, 플랫폼 전용(RKNN·CVflow)은 나중에 그 플랫폼 폴더에(GD-095). 빌드는 각 플랫폼 환경에서 — Ubuntu + 플랫폼 SDK `CC`(GD-096).

## 목표

- 실시간 SED + Event Detection 엔진 코어를 Go로 이전한다.
- **Python 구조를 그대로 복제하지 않는다.** goroutine/channel/context 등 Go 관용구에 맞게 최적화한다.
- 옮기는 것은 문법이 아니라 **계약과 상태 전이의 동등성**이다.

## 절대 규칙

- **Python 원본(`Python/src/`)은 변경하지 않는다.** 참조 전용(SSoT).
- Go 코드는 저장소 루트 모듈에 둔다(코어는 `internal/`, 플랫폼 차이는 `source/`·`backend/`·`sink/`·`platforms/`로 — 코어에 플랫폼 분기를 넣지 않는다).
- 현재 Python이 실제로 무엇을 구현했는지는 **먼저 [docs/python_dev_status.md](docs/python_dev_status.md)를 참조**한다. (`Python/src/docs/`는 코드와 어긋나는 부분이 있어 코드/이 문서를 정본으로 본다.)

## 보존해야 할 핵심 계약

- **시간축**: 모든 timestamp는 `stream_ts`(스트림 시작 기준 seconds) 단일 timebase.
- **오디오 전달**: PCM은 큐로 넘기지 않고 RingBuffer로만 공유(overwrite 허용).
- **오디오 I/O(플랫폼 의존)**: 엔진은 16kHz mono float32 고정. 디바이스(mac CoreAudio / Linux USB·ALSA)의 실제 포맷(48k·스테레오·int16 등)은 `audio` 캡처 경계에서 resample·downmix·변환해 흡수 — 플랫폼 차이가 엔진에 새어들지 않게. 캡처 config는 엔진 `Settings`와 분리. 상세는 [docs/go_porting_plan.md](docs/go_porting_plan.md) §C9. 오디오 캡처/재생은 실사용 첫 관문이라 병렬로 조기 검증.
- **큐 정책**: 모든 큐 bounded + non-blocking + drop. `sed_score_queue`=DROP_OLD(최신 유지), `segment_cmd_queue`=DROP_NEW.
- **메시지**: `type`/`schema_version`/`stream_ts` 공통 필드, snake_case, JSON 직렬화 가능.
- **종료**: 강제 종료 금지. stop 신호(→ `context.Context`) 전파로 graceful shutdown. 예외는 crash 대신 system event로 승격.

## Go 개발 환경

- Go 모듈은 저장소 루트(`github.com/acurisdev/acused`). 도메인 그룹형 패키지.
- 상위 SED 워크스페이스(`Acuris/SED/go.work`)가 이 모듈(`./AcuSed`)을 포함하므로 워크스페이스 안에서는 그냥 `go build/vet/test`를 쓴다(루트 SD-012). `GOWORK=off`는 **워크스페이스 밖에서 단독으로 빌드할 때만**(보드·Ubuntu 빌드 머신에 clone한 경우 등) — `platforms/*/build.sh`는 그런 환경을 위해 이미 붙인다.
- 빌드 태그: `onnx`(ORT, CGO) · `live`(오디오 장치, CGO) · `zmq`. 태그 없는 `go build/vet/test ./...`는 CGO 없이 통과해야 한다.
- **go.mod 지시어 `go 1.25.0`**(GD-092, GD-004 대체) — SIREN `go.work`의 Go 모듈 전부를 가장 높은 버전에 맞춘다. 개발 툴체인은 최신이어도 되고, 오프라인·펌웨어 빌드 머신은 Go 1.25 이상을 둔다. (이전에는 Linux 배포판 범용성 때문에 1.23으로 낮게 유지했다.)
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

- **타깃 순서(GD-032)**: mac/Linux **CPU 기본 버전을 먼저 완성·안정화**한 뒤 **RockChip NPU(RKNN fp16)를 추가**한다. 크로스컴파일/배포·NPU 백엔드 확장은 CPU 기준선 안정화 후 착수(`logmel-onnx` fp32가 RKNN 대조 앵커). Phase 2·Supervisor·통합 러너 등 남은 코어도 CPU 기준선 위에서 진행.
- **플랫폼(GD-094)**: 맥(개발) · Ambarella CV72(CCTV SED 플러그인 — 제품 보드는 카메라 앱 플러그인 오디오 입력 GD-093, 개발보드는 ALSA; `platforms/ambarella/`) · Rockchip(SEIREN 메인 보드 — 자리만). 맥 + Ambarella를 먼저, Rockchip은 나중. 제품 타깃 순서(GD-032: CPU 먼저 → NPU)는 그대로. NPU(RKNN·CVflow)는 미착수.
- **Phase 1(대상)**: 런타임 코어, RingBuffer, SED loop, Event Detection, 메시지, ONNX CPU 백엔드.
- **유예**: log-mel exact 이식, RKNN(NPU), ASR.
- **미구현(포팅 아님, 신규 설계)**: Speech FSM, Segment Extractor, ZeroMQ, Supervisor. → 상세는 [docs/python_dev_status.md](docs/python_dev_status.md) §10.

## 작업 방식

- 착수 전 Python 원본을 읽어 계약을 이해한다. "동등해 보이는 새 구현"으로 대체하지 않는다.
- 실시간 정책을 blocking으로 단순화하지 않는다(non-blocking + drop 유지).
- 각 포팅 단위마다 parity 검증 자산(테스트/replay/fixture)을 함께 만든다. 테스트 전략은 [docs/test_plan.md](docs/test_plan.md) 참조. detect 골든 생성기: `tools/golden/gen_detect_golden.py`(원본 import만, 시나리오는 smoke_phase4에서 착안) → `testdata/detect/`. SED+ONNX 골든은 M6에서 `smoke_phase3_file_sed_onnx.py` 기반으로 추가.
- 변경 전후 `go build ./... && go vet ./... && go test ./...`(+ ORT가 있으면 `-tags 'onnx live zmq'`). 공개 API(`acused.go`)·입력·출력을 바꾸면 SEIREN 영향을 history에 적는다.
- **결정 로그**: 확정/미결 결정은 [docs/decisions.md](docs/decisions.md)(GD-xxx) 참조. 새 결정은 여기에 추가하고, 기존 결정을 바꿀 땐 Superseded 처리(조용히 수정 금지).
- **구현 히스토리**: 아래 "작업 기록·커밋·프롬프트 규칙" 참조(프롬프트 실행 단위로 `docs/history/`에 기록).
- 불확실한 스코프 결정(RKNN/ASR 착수 시점 등)은 진행 전 사용자에게 확인한다.

## 작업 기록·커밋·프롬프트 규칙

작업은 **프롬프트 실행 단위**(= 한 컨텍스트에서 끝낼 수 있는 작업 슬라이스)로 진행한다. 각 단위는 다음을 반드시 남긴다.

### 히스토리 기록 (프롬프트 실행 단위)

- 프롬프트 실행이 끝나면, 그 실행 내용을 **`docs/history/` 폴더에 자기완결형 한 파일**로 남긴다. (더 이상 한 파일에 누적하지 않는다.)
- 파일명: `NNN_<slug>.md` — `NNN`은 3자리 증가 순번(`ls docs/history/`의 기존 최댓값+1, 없으면 `001`). 예: `001_speech_fsm.md`.
- 내용(콜드 스타트에서 읽고 맥락 복원되게): **한 일 / 변경 파일 / 검증(게이트·테스트 결과) / 결정(GD 링크) / 알려진 한계 / 다음 할 일**.
- [docs/impl_history.md](docs/impl_history.md)는 **인덱스/현황표로만** 유지한다: 각 실행의 한 줄 요약 + `docs/history/NNN_*.md` 링크 + 상태표 행 갱신. 상세 본문은 `docs/history/`에만 둔다.
- **[docs/handoff.md](docs/handoff.md)의 "현재 상태"도 반드시 갱신**한다(패키지/상태표·완료·다음 할 일·결정 요약 범위). handoff는 모든 프롬프트가 **맨 먼저 읽는 진입점**이라, 여기가 stale하면 Claude Code가 이미 끝낸 작업을 미완으로 오인한다. 기록 3종(history 신규 · impl_history 인덱스 · handoff 현재상태)을 항상 함께 갱신.

### 커밋 (슬라이스)

- 작업을 **논리적 슬라이스로 커밋**한다(무관한 변경을 뭉친 대형 단일 커밋 지양). 각 슬라이스는 그 자체로 `go build/vet/test` green인 자족 상태.
- 프롬프트 실행의 산출물에는 **생성한 `docs/history/NNN_*.md`와 `impl_history.md` 인덱스 갱신을 커밋에 포함**한다(문서만 별도 슬라이스로 두어도 됨).
- 이 작업과 **무관한 미추적/기존 파일은 스테이징하지 않는다.** 커밋 후 해시를 보고한다.

### 프롬프트 작성 (핸드오프 견딤 + 단위 분할)

- 각 프롬프트는 `/clear`·`/compact` 이후 **콜드 스타트에서 단독 실행 가능한 자기완결형**으로 쓴다: 상단 오리엔테이션(무엇을·왜) → 읽을 파일 지목 → 착수 전 계약 확인 → 구현 → 검증 게이트 → **§기록(`docs/history/` 생성 + 인덱스 갱신)** → **§커밋(슬라이스)**.
- 큰 작업은 **한 컨텍스트에서 끝낼 크기의 단위로 잘라** 여러 프롬프트로 만든다. 한 프롬프트 = 한 슬라이스 = 한 `docs/history/` 파일 = 한(또는 소수) 논리 커밋.
- 프롬프트 파일은 [docs/prompts/](docs/prompts/)에 두고, 복사 편하게 **단일 코드블록**으로.
- **파일명은 실행 순서를 드러내도록 `NNN_<slug>.md` 프리픽스로 넘버링**한다(`NNN`=`ls docs/prompts/`의 기존 최댓값+1, 없으면 001). **프롬프트 번호는 그 실행이 남길 `docs/history/NNN_*.md` 번호와 동일하게** 맞춘다(1 프롬프트 = 같은 번호의 1 history 파일). 예: `docs/prompts/002_segment_extractor_zeromq.md` → 실행 후 `docs/history/002_segment_extractor_zeromq.md`.
