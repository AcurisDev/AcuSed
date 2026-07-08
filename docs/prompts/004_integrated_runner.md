아래 코드블록 하나를 VS Code Claude Code에 그대로 붙여넣으면 된다. (콜드 스타트 전제 자기완결형)

````text
# 작업: Phase 2 — 통합 러너 / 생산 entrypoint `cmd/acu-sed` (신규 설계, 포팅 아님)

너는 PyToGo 리포에서 콜드 스타트로 시작한다. 대화 기억에 의존하지 말고,
SSoT는 리포 안의 문서·코드다. 아래를 순서대로 읽고 계약을 복원한 뒤 진행한다.

## 0) 먼저 읽어 오리엔트 (이 순서)
- docs/handoff.md            ← 프로젝트 단일 진입점(현재 상태/게이트/작업방식)
- CLAUDE.md                  ← 절대 규칙·핵심 계약·개발환경 + "작업 기록·커밋·프롬프트 규칙"(§6/§7 근거)
- docs/python_dev_status.md  ← §2 데이터플로우, §10(통합 러너/main ❌ 미구현 — smoke 스크립트가 각자 조립)
- Python/src/docs/prd.md     ← §4 Thread 구성, §7 종료 정책(강제 종료 ❌, stop 플래그 전파, 파일 write 완료 후 종료), §8 비기능(입력 지연 최소화·KWS 영향 격리)
- docs/decisions.md          ← 최신 GD 번호 확인(현재 GD-042까지 → 다음은 GD-043부터). GD-007(채널 백본+context), GD-020(조립은 cmd 얇게·Runner·context+WaitGroup 종료), GD-042(graceful shutdown)
- docs/history/003_supervisor.md ← 직전 슬라이스(Supervisor); 이 러너가 Supervisor를 배선한다
- 기존 Go 코드(정본 참조 — 대부분 이미 있다):
  - go_port/cmd/acu-sed-smoke/main.go ← ★핵심★ `runPipeline(parent, opts) pipelineResult`가 전 스테이지(audio_input→sed→detect→(+speech→segment)→supervisor)를 이미 배선한다. **그러나 smoke 전용**: `--max-windows`/`--timeout`으로 bounded 종료, **OS 시그널 처리 없음**. 이 조립 로직이 재사용 대상.
  - go_port/cmd/acu-sed-smoke/{backend,backend_onnx,backend_noonnx}.go ← SED 백엔드 팩토리(tag onnx 격리 관용구)
  - go_port/cmd/acu-sed-smoke/{source_live,source_nolive}.go ← LiveSource 팩토리(tag live 격리 관용구)
  - go_port/internal/rt/{runner,event,supervisor,wiring}.go ← Runner(panic→THREAD_DIED)·SystemBus·Supervisor(cancel로 graceful)·Wiring
  - go_port/internal/segment/notifier.go(+notifier_zmq.go `//go:build zmq`) ← Notifier 인터페이스 / ZeroMQ PUSH 구현
  - go_port/internal/config/… ← `config.Settings`(Default), detect YAML 로더는 `internal/detect`

## 1) 이 작업의 성격
- 통합 러너는 **Python 원본 코드가 없다**(각 smoke가 따로 조립, python_dev_status §10). **골든/parity 대상 아님.** 검증은 조립·수명주기(시그널→graceful shutdown, fatal→종료·exit code) 단위/스모크 테스트.
- **기존 스테이지/계약은 그대로 재사용**한다("동등해 보이는 새 구현" 금지). 이번 작업의 본질은 **알고리즘이 아니라 조립·수명주기·시그널·exit code**다.
- 절대 규칙 유지: 강제 종료 금지(context cancel 전파만), 실시간 비차단, 오디오는 RingBuffer로만.

## 2) ★착수 전 반드시 확정할 계약 (코드 쓰기 전에 설계표로 제시하고 승인받을 것)★

(A) 공유 조립부 추출 — 핵심.
  - 현재 전 스테이지 배선이 `cmd/acu-sed-smoke`의 `runPipeline`에 갇혀 있어 생산 러너가 재사용 못 한다.
  - 조립 로직을 **재사용 패키지**(예: `internal/app` 또는 `internal/pipeline`)로 추출: `Build(wiring, opts)`·`Run(ctx) Result` 형태로, **bounded(smoke: MaxSteps/timeout)** 와 **unbounded(prod: 무제한, 시그널로만 종료)** 를 옵션으로 파라미터화.
  - **기존 smoke 동작·테스트 불변**(smoke는 추출된 조립부를 호출하도록 리팩터, 카운트/집계 결과 동일). 패키지명·경계·시그니처를 확정하고 GD-043으로 남겨라.

(B) 시그널 & 종료 소스 — graceful.
  - 생산 러너 root context = `signal.NotifyContext(ctx, SIGINT, SIGTERM)`. 시그널 → root cancel → 전 스테이지 graceful 종료(파일 write 완료 후).
  - **종료 트리거 3소스가 같은 cancel로 수렴**: ①OS 시그널, ②Supervisor 치명 이벤트(GD-042), ③(옵션)작업 완료. 강제 종료·os.Exit 중간 사용 금지(마지막에 exit code만).
  - **Exit code 정책 확정**: 정상/시그널 종료=0, Supervisor 치명 shutdown(AUDIO_FATAL/코어 THREAD_DIED)로 끝나면 비0. Supervisor 스냅샷의 `ShutdownTriggered`로 판별. 표로.

(C) ZeroMQ notifier 배선 — tag 격리.
  - segment 스테이지의 Notifier를 생산 러너에서 선택: 기본 no-op/collector, `-tags zmq`+엔드포인트 플래그면 `ZmqNotifier`. backend/source 팩토리와 동일한 **tag 격리 팩토리** 관용구(`notifier_zmq.go`쪽은 이미 `//go:build zmq`). 기본 빌드 CGO-free 유지.

(D) 설정/플래그 표면 — unbounded 기본.
  - 생산 러너 플래그: source(file|live)·device/capture-*·backend(dummy|onnx|logmel-onnx)·model·class-map·config(detect yaml)·ring-buffer-seconds·enable-speech-fsm·segment-dir·zmq-endpoint(-tags zmq)·log 포맷. **`--max-windows` 없음(무제한)**, `--timeout`은 선택(0=무제한 기본). smoke의 플래그 집합을 참고하되 생산 기본값으로 조정. 표로 확정.

(E) 관측/로깅 — 과설계 금지.
  - 시작 요약(backend/source/tags), 실행 중 Supervisor가 관측한 시스템 이벤트 로그, 종료 사유(signal/fatal)와 exit code. 최소·구조적. 주기적 상태 출력은 넣을지 결정(넣으면 간격 플래그).

승인받은 (A)~(E)를 decisions.md에 GD-043부터 추가한다. 기존 결정 변경 시 Superseded.

## 3) 구현 (승인 후)
- 공유 조립부((A) 승인안): 예) `internal/app/pipeline.go` — Wiring+스테이지 배선(오늘 `runPipeline`의 goroutine 구성 그대로 이전), `Run(ctx) Result`. bounded/unbounded·notifier·backend·source를 옵션 주입. `internal/rt.Runner`로 goroutine+panic 승격, `Supervisor`가 버스 단일 소비자, `work.Wait()→cancel()` 및 시그널/치명 cancel 수렴.
- `cmd/acu-sed/main.go`(신규): 플래그/설정 파싱 → `signal.NotifyContext`로 root ctx → backend/source/notifier 팩토리(tag 격리) → 공유 조립부 `Run` → `Result`→exit code(os.Exit는 여기서 1회만).
- `cmd/acu-sed`의 backend/source/notifier 팩토리는 smoke의 tag 격리 파일 관용구를 재사용/공유(중복 최소화). ZeroMQ 팩토리 `//go:build zmq` + no-op 기본.
- smoke는 추출된 조립부를 호출하도록 리팩터(동작·테스트 불변).

## 4) 테스트 (골든 아님 — 조립/수명주기, tag-free/CGO-free, -race)
- 공유 조립부 테스트: 기존 smoke 테스트(파이프라인 카운트·fan-out parity·goroutine 누수)가 **추출 후에도 green**(회귀 없음 증명).
- 생산 수명주기: ①root ctx 취소(시그널 모사)로 전 스테이지 graceful 종료·행 없음·goroutine 누수 없음, ②합성 AUDIO_FATAL 주입 시 Supervisor가 cancel→러너 종료 + `Result.ShutdownTriggered`=true(→exit code 비0 매핑), ③정상 완료 경로 exit 0.
- `cmd/acu-sed`는 `main`을 얇게 유지하고 로직은 조립부/`run() (Result,error)` 헬퍼로 빼 테스트 가능하게(os.Exit는 main에서만).

## 5) 검증 게이트 (변경 전/후 필수, 전부 green)
```
cd go_port
go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...
go build ./cmd/acu-sed                       # 생산 러너 기본 빌드(CGO-free)
# 기존 -tags onnx / -tags live / -tags zmq / -tags 'onnx live' / 'onnx live zmq' 빌드 불변 확인
```

## 6) 기록 (완료 시) — CLAUDE.md "작업 기록·커밋·프롬프트 규칙" 준수
- docs/decisions.md: (A)~(E) 결정을 GD-043부터 추가(요약표 행 + 상세 섹션 **둘 다**; 요약표 누락 주의).
- **docs/history/004_integrated_runner.md** 신규 생성(자기완결형): 한 일 / 변경 파일 / 검증(게이트·테스트) / 결정(GD 링크) / 알려진 한계 / 다음.
- docs/impl_history.md: **인덱스/현황표만** 갱신(한 줄 요약 + history 004 링크 + 상태표 행).
- **docs/handoff.md "현재 상태"도 갱신**: 상태표에 `cmd/acu-sed` 러너 행/갱신, "다음 할 일"에서 통합 러너 제거(다음=ASR/배포), 결정 요약 GD-043~ 반영. (기록 3종=history·impl_history·handoff 함께.)
- Python/src/ 는 절대 건드리지 않는다.

## 7) 커밋 (슬라이스) — CLAUDE.md 규칙
- 논리 슬라이스로 커밋(예: ①조립부 추출+smoke 리팩터, ②cmd/acu-sed+팩토리, ③문서). 각 슬라이스는 게이트 green 자족.
- **생성한 docs/history/004_*.md + impl_history 인덱스 + handoff 갱신을 커밋에 포함**.
- 무관한 미추적/기존 파일은 스테이징하지 않는다. 커밋 후 해시를 보고한다.

## 절대 규칙 재확인
- Python/src/ 참조 전용, 수정 금지. Go는 go_port/에만. 기존 스테이지/계약 재사용(새 구현 대체 금지).
- 강제 종료 금지: 시그널/치명/완료 모두 **context cancel로 수렴**, os.Exit는 main 끝에서 exit code 목적 1회만. 파일 write 완료 후 종료 존중.
- 오디오는 RingBuffer로만. 큐 정책·비차단·drop 유지. 모든 ts는 stream_ts. 기본 빌드 CGO-free(zmq/onnx/live는 tag 뒤).
- 과설계 금지. 불확실한 스코프/계약은 진행 전 나에게 확인(특히 §2 (A) 조립부 추출·(B) exit code 정책).
````
