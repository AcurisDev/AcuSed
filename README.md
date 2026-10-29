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
    internal/{config,msg,rt,audio,sed,detect}/  도메인 그룹형 패키지
    cmd/acu-sed-smoke/   최소 실행/스모크 러너
    testdata/detect/     detect parity 골든 fixture
  tools/golden/          골든 생성기 (Python 원본 import만)
  docs/                  아래 문서
```

## 문서 (읽는 순서)

| 문서 | 내용 |
|---|---|
| [CLAUDE.md](CLAUDE.md) | 작업 규칙·핵심 계약·Go/Python 환경 (가장 먼저) |
| [docs/python_dev_status.md](docs/python_dev_status.md) | **정본** — Python이 실제로 구현한 것(문서≠코드 불일치 포함) |
| [docs/go_porting_plan.md](docs/go_porting_plan.md) | 핵심 요소 추출 + 요소별 Go 이식 설계 + 마일스톤 |
| [docs/test_plan.md](docs/test_plan.md) | 테스트/ parity 전략 |
| [docs/decisions.md](docs/decisions.md) | 확정/미결 결정 로그 (GD-xxx) |
| [docs/impl_history.md](docs/impl_history.md) | 페이즈별 구현 히스토리 |
| [tools/golden/README.md](tools/golden/README.md) | 골든 fixture 생성 방법·스키마 |

## 핵심 계약 (요약)

- **시간축**: 모든 timestamp는 `stream_ts`(스트림 시작 기준 seconds) 단일 timebase.
- **오디오**: PCM은 큐가 아닌 RingBuffer로만 공유(overwrite). 엔진 고정 포맷 16kHz mono float32.
- **큐**: bounded + non-blocking + drop. `sed_score`=DROP_OLD, `segment_cmd`=DROP_NEW.
- **메시지**: `type`/`schema_version`/`stream_ts` 공통 필드, snake_case JSON.
- **종료**: 강제 종료 금지. `context` 전파로 graceful shutdown, 예외는 system event로 승격.

## 빠른 시작

```bash
# Go 빌드/검증 (개발 1.26.x, go.mod 지시어 1.25.0)
cd go_port && go build ./... && go vet ./... && go test ./...

# 크로스 컴파일 (타깃 Linux)
GOOS=linux GOARCH=amd64 go build ./...      # 서버
GOOS=linux GOARCH=arm64 go build ./...      # ARM 보드

# detect parity 골든 생성 (Python 3.10 + numpy; 로컬은 conda py310 권장)
python3 tools/golden/gen_detect_golden.py   # → go_port/testdata/detect/
```

## 현재 상태

계획·설계·테스트 전략·골든 파이프라인 확립 완료. 구현 진행 상황은 [docs/impl_history.md](docs/impl_history.md) 참조.
