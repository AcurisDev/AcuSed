# 003 — Supervisor (Phase 2, 신규 설계·포팅 아님)

- **일자**: 2026-07-08
- **상태**: ✅
- **성격**: Python 원본 코드 없음(PRD §6.8 문서에만 존재, python_dev_status §10). 골든/parity 대상 아님 — 합성 SystemEvent 시퀀스 → 정책 판단(계속/종료) 단위 테스트로 검증.

## 배경

`SystemBus`(THREAD_DIED/AUDIO_ERROR/AUDIO_FATAL/QUEUE_FULL 발행)에는 이제껏 상위 소비자가 없었다 — `cmd/acu-sed-smoke`의 `bus_consumer` goroutine이 이벤트를 단순 수집만 했다. 이 작업은 그 소비 지점을 **Supervisor**로 대체한다: 시스템 이벤트를 관측해 정책을 적용하고, 치명 이벤트면 graceful shutdown(강제 종료 없음)을 트리거한다. Runner에 stage 재시작 기능이 없으므로 이번 슬라이스는 **graceful-shutdown-only**.

## 착수 전 확정한 계약 (사용자 승인, GD-038~042)

- **(A) 이벤트→액션 정책표**[GD-038]: 순수 함수 `Decide`. `AUDIO_FATAL`→Shutdown, `THREAD_DIED`→치명 스레드(`audio_input`/`sed`/`event_detection`)면 Shutdown·아니면 Observe(PRD §8: KWS/segment 사이드 브랜치 사망은 메인 불가침), `QUEUE_FULL`/`AUDIO_ERROR`→Observe.
- **(B) 재시작 스코프**[GD-039]: graceful-shutdown-only. stage 재시작은 유예(Runner 재시작 부재, PRD §6.8도 shutdown 판단만).
- **(C) AUDIO_ERROR escalation**[GD-040]: 이번 슬라이스 스코프 아웃. `Decide`를 순수·무상태 유지, 오디오 스레드가 backoff→AUDIO_FATAL 승격을 이미 소유.
- **(D) SystemBus 단일 소비자**[GD-041]: Supervisor가 유일 소비자(채널 훔침 방지, GD-029 동형). 관측은 버스 2차 소비 없이 `Snapshot()`으로 노출.
- **(E) Shutdown 메커니즘·배치**[GD-042]: 주입받은 `shutdown func()`(=root cancel)을 idempotent 1회 호출, `os.Exit`/panic 금지, 트리거 후에도 ctx.Done까지 배수. 패키지는 `internal/rt`(SystemBus/Runner와 co-locate, import cycle 없음).

## 한 일

- **신규 `go_port/internal/rt/supervisor.go`**:
  - `SupervisorAction`(Continue|Shutdown) + `SupervisorConfig{CriticalThreads}` + `DefaultSupervisorConfig()`(코어 3스테이지 치명).
  - `SupervisorConfig.Decide(SystemEvent) SupervisorAction` — 순수 함수(정책표 GD-038).
  - `Supervisor`(struct): `NewSupervisor(cfg, shutdown)`, `Run(ctx, bus)`(select 폴링 → observe → 치명이면 shutdown 1회 → ctx 취소 시 배수 후 반환, detect/speech/segment.RunStage와 동일 취소 관용구), `Drain(bus)`(잔여 non-blocking 배수), `observe`(기록+정책 적용, shutdown은 락 밖 호출·idempotent), `Snapshot() SupervisorSnapshot`(이벤트 목록 + kind별 카운트 + ShutdownTriggered, 동시성 안전 사본).
- **`cmd/acu-sed-smoke/main.go` 배선**: 기존 `bus_consumer`(collectEvent) → `supervisor` 스테이지(`sup.Run`)로 대체. `sup := rt.NewSupervisor(DefaultSupervisorConfig(), cancel)` — 치명 이벤트가 root ctx의 `cancel`을 호출해 파이프라인을 graceful하게 접는다. 취소 후 잔여 버스 이벤트는 `sup.Drain(w.Bus)`로 배수, 요약의 `SystemEvents`는 `sup.Snapshot().Events`에서 얻는다(동작 불변 — 정상 실행은 여전히 0건).
- **주석 정정**: `event.go`/`runner.go`의 "Supervisor(미구현)" 주석을 실제 구현 반영으로 갱신(Runner엔 재시작 없음 명시).

## 변경 파일

- 신규: `go_port/internal/rt/supervisor.go`(+`supervisor_test.go`)
- 수정: `go_port/cmd/acu-sed-smoke/main.go`(bus_consumer→supervisor 대체, 스냅샷 집계), `main_test.go`(panicModel + THREAD_DIED graceful shutdown e2e 테스트, `rt` import)
- 수정: `go_port/internal/rt/event.go`·`runner.go`(스테일 주석 정정)
- 문서: `docs/decisions.md`(GD-038~042), `docs/impl_history.md`(인덱스), 본 파일.

## 검증

- **기본(CGO-free) 게이트 전부 green**: `cd go_port && go build ./... && go vet ./... && gofmt -l .(clean) && go test -race ./...`. `internal/rt`·`cmd/acu-sed-smoke` 포함 전 패키지 ok.
- **tag 빌드 불변**: `-tags zmq`, `-tags live`, `-tags 'zmq live'`, `-tags onnx`(CGO_ENABLED=1) 전부 exit 0.
- **supervisor 단위 테스트**(합성, tag-free, `-race`, `-count=5` 무플레이크): `Decide` 표 전 항목(치명/비치명 스레드 분기·미지 kind 포함); AUDIO_FATAL 1건→shutdown 정확히 1회+카운트; 다중 치명→idempotent 1회; 비치명(AUDIO_ERROR/QUEUE_FULL/비치명 THREAD_DIED)만으로 shutdown 없음+카운트 정확; 치명/비치명 스레드 사망 분기; `Run`+실 cancel 주입→AUDIO_FATAL이 shutdown 트리거→Run 반환(누수 없음); ctx 취소만으로 즉시 반환+잔여 이벤트 배수.
- **cmd 통합**: `TestPipelineSupervisorShutdownOnCriticalThreadDied` — panicModel이 매 프레임 sed THREAD_DIED 유발 → Supervisor 치명 판단 → ctx 타임아웃(10s) 전에 파이프라인 자립 붕괴(가드 3s 내), 스냅샷에 THREAD_DIED 관측. 기존 e2e 2종(정상 실행)은 SystemEvents 여전히 0 — 동작 불변 확인.

## 결정 / 링크

- [GD-038](../decisions.md)(정책표) · [GD-039](../decisions.md)(graceful-shutdown-only) · [GD-040](../decisions.md)(AUDIO_ERROR escalation 유예) · [GD-041](../decisions.md)(SystemBus 단일 소비자) · [GD-042](../decisions.md)(shutdown 메커니즘·배치).
- 입력 계약: [runner.go] THREAD_DIED 승격, [event.go] SystemBus, [GD-007](../decisions.md)(채널 backbone+context), [GD-029](../decisions.md)(단일 소비자).

## 알려진 한계 / 다음

- **stage 재시작 없음**(GD-039): 치명 스레드가 죽으면 재시작이 아니라 전체 graceful shutdown이다. 회복형 운영이 필요하면 Runner에 재시작(팩토리 추적·재spawn)을 더하는 별도 슬라이스 필요.
- **AUDIO_ERROR escalation 미포함**(GD-040): 연속/빈발 비치명 오디오 오류를 상위에서 종료로 승격하는 로직은 없다(오디오 스레드 자체 backoff→AUDIO_FATAL에 의존). 실측 스트림에서 필요성 확인 후 파라미터화 재개.
- **정책 관측 UI 미연동**: `Snapshot()`(카운트/이벤트)은 노출되나 실사용 UI/모니터링 소비는 후속. 로깅은 최소·구조적만.
- Phase 2 남은 축: ZeroMQ 실기 KWS 연동, log-mel exact 잔여 하드닝, ASR. 통합 러너는 CPU 기준선 위에서 계속.
