# 004 — 통합 러너 / 생산 entrypoint `cmd/acu-sed` (Phase 2, 신규 설계·포팅 아님)

- **일자**: 2026-07-08
- **상태**: ✅
- **성격**: Python 원본 코드 없음(각 smoke가 따로 조립, python_dev_status §10). 골든/parity 대상 아님 — 조립·수명주기(시그널→graceful shutdown, 치명→종료·exit code) 단위/스모크 테스트로 검증. **알고리즘이 아니라 조립·수명주기·시그널·exit code**가 본질.

## 배경

전 스테이지 배선(audio_input→sed→detect→(+speech→segment)→supervisor)이 `cmd/acu-sed-smoke`의 `runPipeline`에 갇혀 있어 생산 러너가 재사용 못 했다(smoke 전용: `--max-windows`/`--timeout` bounded, OS 시그널 처리 없음). 이 작업은 조립 로직을 재사용 패키지로 추출하고, 그 위에 상시 구동용 생산 entrypoint `cmd/acu-sed`(unbounded, 시그널 graceful shutdown, exit code)를 얹는다.

## 착수 전 확정한 계약 (사용자 승인, GD-043~047)

- **(A) 공유 조립부**[GD-043]: `internal/app.Run(ctx, Options) Result`로 `runPipeline` 이전. bounded(MaxWindows>0)/unbounded(<=0) 파라미터화. backend/source/notifier tag 팩토리도 `internal/app`으로 co-locate(두 cmd 공유). smoke 동작·테스트 불변.
- **(B) exit code**[GD-044]: 정상/시그널=0, Supervisor 치명 shutdown(ShutdownTriggered)=1, setup 오류=2. `os.Exit`는 main 끝 1회.
- **(C) notifier tag 격리**[GD-045]: `app.NewNotifier` — 기본 CollectorNotifier, `-tags zmq`+endpoint면 ZmqNotifier. 기본 빌드 CGO-free.
- **(D) 플래그 표면**[GD-046]: unbounded 기본(`--max-windows` 없음, `--timeout` 0=무제한). source 기본 `live`.
- **(E) 종료 수렴·관측**[GD-047]: 3소스(시그널·치명·완료)가 단일 context cancel로 수렴. root ctx=`signal.NotifyContext(SIGINT/SIGTERM)`. 로깅 최소, 주기적 상태 출력은 스코프 밖.

## 한 일

- **신규 패키지 `internal/app`**:
  - `pipeline.go` — `Options`/`Result`(+`ShutdownTriggered`) + `Run(ctx, Options) Result`. `runPipeline`의 goroutine 구성 그대로 이전, Supervisor 배선(GD-041/042) 포함. `MaxWindows<=0`=unbounded. `countingNotifier`로 주입 notifier를 감싸 `SegmentCmds` 집계(Collector/Zmq 무관).
  - 팩토리 이동(`cmd/acu-sed-smoke`→여기): `backend.go`(`ModelSpec`/`NewModel`)+`backend_onnx.go`(`//go:build onnx`)+`backend_noonnx.go`, `source_live.go`(`//go:build live`,`NewLiveSource`)+`source_nolive.go`, 신규 `notifier_zmq.go`(`//go:build zmq`,`NewNotifier`)+`notifier_nozmq.go`.
- **신규 `cmd/acu-sed/main.go`**(생산 entrypoint): `parseFlags`(unbounded 기본) → `run(ctx, o) (Result, error)`(팩토리 조립 + `app.Run`, setup 오류는 error) → `exitCode(Result) int` → `main`은 `signal.NotifyContext`로 root ctx(선택 `--timeout`) + `os.Exit` 1회. main 얇게, 로직은 `run`/`exitCode`로 빼 테스트 가능.
- **`cmd/acu-sed-smoke` 리팩터**: `runPipeline`/팩토리 제거, `app.Run`+`app.New*` 호출자로 축소(플래그·JSONL out·bounded 특성 유지). 파이프라인 테스트는 `internal/app`으로 이동.

## 변경 파일

- 신규: `go_port/internal/app/{pipeline,backend,backend_onnx,backend_noonnx,source_live,source_nolive,notifier_zmq,notifier_nozmq}.go` + `{pipeline,leak,pipeline_onnx}_test.go`
- 신규: `go_port/cmd/acu-sed/main.go` + `main_test.go`
- 수정: `go_port/cmd/acu-sed-smoke/main.go`(app.Run 호출자로 축소)
- 삭제(이동): `go_port/cmd/acu-sed-smoke/{backend,backend_onnx,backend_noonnx,source_live,source_nolive}.go` + `{main,leak,main_onnx}_test.go`
- 문서: `docs/decisions.md`(GD-043~047 요약표+상세), `docs/impl_history.md`, `docs/handoff.md`, 본 파일.

## 검증

- **기본(CGO-free) 게이트 전부 green**: `cd go_port && go build ./... && go vet ./... && gofmt -l .(clean) && go test -race ./...`. `internal/app`·`cmd/acu-sed`·`cmd/acu-sed-smoke` 포함 전 패키지 ok. app/cmd 테스트 `-count=3` 무플레이크.
- **tag 빌드 불변**: `go build ./cmd/acu-sed`, `-tags zmq`/`-tags live`/`-tags 'live zmq'`, `-tags onnx`(CGO_ENABLED=1)/`-tags 'onnx live zmq'` 전부 exit 0.
- **조립부 회귀 없음**: 이전한 파이프라인 테스트(EndToEndEvents 카운트·WithSpeechFsm fan-out parity 불변·SupervisorShutdownOnCriticalThreadDied·CancelTerminates·goroutine 누수 2종·onnx e2e)가 `internal/app`에서 그대로 green.
- **생산 수명주기**: `cmd/acu-sed` `TestExitCode`(0/1 매핑), `TestRunGracefulOnCancel`(root ctx 취소=시그널 모사 → dummy backend 파이프라인 graceful 종료·행 없음·ShutdownTriggered=false→exit 0), `TestRunSetupErrorNoWav`(source=file+wav 누락→error→exit 2). 치명→ShutdownTriggered=true→exit 1은 app의 `TestPipelineSupervisorShutdownOnCriticalThreadDied` + cmd `TestExitCode`가 담보.
- **실 바이너리 구동**: `go run ./cmd/acu-sed -source file -wav <silence> -backend dummy -timeout 250ms` → 시작 로그 → graceful done → **exit 0** 확인.

## 결정 / 링크

- [GD-043](../decisions.md)(공유 조립부 internal/app) · [GD-044](../decisions.md)(exit code) · [GD-045](../decisions.md)(notifier tag 격리) · [GD-046](../decisions.md)(unbounded 플래그) · [GD-047](../decisions.md)(종료 3소스 단일 cancel).
- 입력 계약: [GD-020](../decisions.md)(조립 얇게) · [GD-041](../decisions.md)/[GD-042](../decisions.md)(Supervisor) · history [003_supervisor.md](003_supervisor.md).

## 알려진 한계 / 다음

- **주기적 상태 출력 없음**(GD-047): 장시간 라이브 관측용 `--status-every`는 스코프 밖(후속). 현재는 시작 요약 + 시스템 이벤트 + 종료 사유/exit code만.
- **AUDIO_FATAL 직접 주입 e2e 없음**: 치명→ShutdownTriggered→exit 매핑은 THREAD_DIED e2e + supervisor 단위 테스트(AUDIO_FATAL→Shutdown)로 간접 담보. app.Run에 버스 주입 훅이 없어 AUDIO_FATAL 합성 주입은 미포함(과설계 회피).
- **시그널 실전송 테스트 없음**: SIGINT 실제 전송 대신 ctx 취소로 동형 검증(NotifyContext는 시그널→cancel 어댑터일 뿐).
- 다음: ASR(유예 해제 시), 크로스컴파일/배포(Rockchip arm64), RKNN FP16 백엔드 — 모두 CPU 기준선 위에서 후속(GD-032). log-mel exact 잔여 하드닝.
