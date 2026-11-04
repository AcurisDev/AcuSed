# PyToGo

Python으로 프로토타이핑한 실시간 오디오 **SED(Sound Event Detection) 엔진**(`acu_sed`)을 **Go로 포팅**하는 프로젝트.

옮기는 것은 문법이 아니라 **계약과 상태 전이의 동등성**이다. Python 구조를 1:1 복제하지 않고 goroutine/channel/context 등 Go 관용구로 최적화한다.

## 저장소 구조

```text
PyToGo/
  CLAUDE.md              작업 규칙·핵심 계약 (에이전트/세션 지침)
  Python/src/            포팅 원본 (참조 전용, 변경 금지)
    acu_sed/             엔진 코어 (config/ring_buffer/queues/event_detection/…)
    scripts/             smoke test / 모델 생성 / 프로파일링
    configs/ models/     event_detection.yaml, ONNX·RKNN 모델, class map
  go_port/               Go 포팅 코드 (module github.com/acuris/pytogo)
    internal/            도메인 그룹형 패키지 — rt·audio·detect·msg·sed(+onnx)·logmel·speech·segment·
                         asr·app·eval·web·siren·impulse·normalize·composite·config
    cmd/acu-sed/         생산 러너 (라이브/파일, --web 모니터)
    cmd/acu-sed-eval/    튜닝·회귀 하네스
    cmd/acu-sed-smoke/   bounded 스모크 러너
    configs/             Go 런타임 config (event_detection.yaml)
    testdata/            parity 골든 fixture·평가 매니페스트
  tools/golden/ ...      골든 생성기 (Python 원본 import만) · tools/eval/ 평가 도구
  tools/board/           보드 실행 스크립트 (run_ambarella.sh → Ambarella 보드의 run.sh)
  docs/                  아래 문서
```

## 문서 (읽는 순서)

| 문서 | 내용 |
|---|---|
| [docs/handoff.md](docs/handoff.md) | **진입점** — 현재 상태·다음 할 일 (가장 먼저) |
| [CLAUDE.md](CLAUDE.md) | 작업 규칙·핵심 계약·Go/Python 환경 |
| [docs/python_dev_status.md](docs/python_dev_status.md) | **정본** — Python이 실제로 구현한 것(문서≠코드 불일치 포함) |
| [docs/go_porting_plan.md](docs/go_porting_plan.md) | 핵심 요소 추출 + 요소별 Go 이식 설계 + 마일스톤 |
| [docs/test_plan.md](docs/test_plan.md) | 테스트/ parity 전략 |
| [docs/decisions.md](docs/decisions.md) | 확정/미결 결정 로그 (GD-xxx) |
| [docs/impl_history.md](docs/impl_history.md) | 구현 히스토리 인덱스 (상세는 `docs/history/NNN_*.md`) |
| [tools/golden/README.md](tools/golden/README.md) | 골든 fixture 생성 방법·스키마 |

## 핵심 계약 (요약)

- **시간축**: 모든 timestamp는 `stream_ts`(스트림 시작 기준 seconds) 단일 timebase.
- **오디오**: PCM은 큐가 아닌 RingBuffer로만 공유(overwrite). 엔진 고정 포맷 16kHz mono float32.
- **큐**: bounded + non-blocking + drop. `sed_score`=DROP_OLD, `segment_cmd`=DROP_NEW.
- **메시지**: `type`/`schema_version`/`stream_ts` 공통 필드, snake_case JSON.
- **종료**: 강제 종료 금지. `context` 전파로 graceful shutdown, 예외는 system event로 승격.

## 빠른 시작

```bash
# Go 빌드/검증 (go.mod 지시어 1.25.0 — Go 1.25 이상 툴체인)
cd go_port && go build ./... && go vet ./... && go test ./...

# 크로스 컴파일 — 기본 빌드(CGO-free: ONNX·라이브 캡처 없음)
GOOS=linux GOARCH=amd64 go build ./...
GOOS=linux GOARCH=arm64 go build ./...

# 보드용 전체 기능 바이너리(ONNX·라이브 캡처·ZeroMQ, CGO) — zig 필요(brew install zig)
CGO_ENABLED=1 GOOS=linux GOARCH=arm64 \
  CC="zig cc -target aarch64-linux-gnu.2.27" CXX="zig c++ -target aarch64-linux-gnu.2.27" \
  go build -tags 'onnx live zmq' -o bin/acu-sed-linux-arm64-full ./cmd/acu-sed
#   ORT는 링크하지 않는다 — 실행 시 ORT_DYLIB_PATH로 libonnxruntime(C API 22 이상)을 연다.
#   절차·배포: docs/history/032_ambarella_docs_correction.md

# detect parity 골든 생성 (Python 3.10 + numpy; 로컬은 conda py310 권장)
python3 tools/golden/gen_detect_golden.py   # → go_port/testdata/detect/
```

## 타깃

- **기본**: mac/Linux CPU. 제품 타깃 순서는 CPU 기준선 → RockChip NPU(RKNN fp16) ([GD-032](docs/decisions.md)). RockChip 보드 배포는 아직 안 했다.
- **데모용 추가 타깃**: Ambarella CV72 개발보드(2코어 Cortex-A76, CPU 실행) ([GD-087](docs/decisions.md), [history/028](docs/history/028_ambarella_board_bringup.md)). 보드 실행은 `tools/board/run_ambarella.sh`. 2026-11-04 사용자 확인으로 정상 동작 중. NPU(CVflow)는 미착수.

## 현재 상태

Phase 1 포팅(런타임 코어·RingBuffer·SED 루프·Event Detection·메시지·ONNX CPU)과 Phase 2 신규설계(Speech FSM·Segment Extractor·Supervisor·통합 러너·ASR), 웹 모니터·보완 검출기까지 구현되어 있다. 최신 상태와 다음 할 일은 [docs/handoff.md](docs/handoff.md), 작업별 기록은 [docs/impl_history.md](docs/impl_history.md).
