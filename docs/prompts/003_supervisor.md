아래 코드블록 하나를 VS Code Claude Code에 그대로 붙여넣으면 된다. (콜드 스타트 전제 자기완결형)

````text
# 작업: Phase 2 — Supervisor (신규 설계, 포팅 아님)

너는 PyToGo 리포에서 콜드 스타트로 시작한다. 대화 기억에 의존하지 말고,
SSoT는 리포 안의 문서·코드다. 아래를 순서대로 읽고 계약을 복원한 뒤 진행한다.

## 0) 먼저 읽어 오리엔트 (이 순서)
- docs/handoff.md            ← 프로젝트 단일 진입점(현재 상태/게이트/작업방식)
- CLAUDE.md                  ← 절대 규칙·핵심 계약·개발환경 + "작업 기록·커밋·프롬프트 규칙"(이 프롬프트의 §6/§7 근거)
- docs/python_dev_status.md  ← §3.4(events/system_bus), §3.5(ManagedThread; **Supervisor 없음**), §10(Supervisor ❌ 문서에만 존재)
- Python/src/docs/prd.md     ← §6.8 Supervisor Thread(책임=상태 감시·시스템 이벤트 수신·graceful shutdown 판단), §7 오류/종료 정책(강제 종료 ❌, stop 플래그 전파, 파일 write 완료 후 종료)
- docs/decisions.md          ← 최신 GD 번호 확인(현재 GD-037까지 → 다음은 GD-038부터). GD-007(채널 백본+context), 큐/시스템이벤트 관련
- docs/history/001_speech_fsm.md, docs/history/002_segment_extractor_zeromq.md ← 직전 신규 설계 슬라이스의 형식·관용구 참고
- 기존 Go 코드(참조/의존):
  - go_port/internal/rt/event.go   ← `SystemEventKind`(AUDIO_ERROR/AUDIO_FATAL/THREAD_DIED/QUEUE_FULL) + `SystemEvent{Kind,StreamTs,Detail,ThreadName}` + `SystemBus`(DROP_OLD, `C()`/`TryGet()`/`Emit()`). 주석에 "Supervisor(미구현)가 C()/TryGet()으로 관측한다".
  - go_port/internal/rt/runner.go  ← `Runner.Go(ctx,name,fn)`: panic→THREAD_DIED 발행 후 프로세스 유지, ctx 취소로 graceful 종료, `Wait()`. **stage 재시작 기능은 없다.**
  - go_port/internal/rt/queue.go   ← DROP_OLD/DROP_NEW·metrics·QUEUE_FULL 발행 계약
  - go_port/cmd/acu-sed-smoke/main.go ← 현재 `bus_consumer` goroutine이 SystemBus를 단순 수집(collectEvent)만 한다. 이 소비 지점을 Supervisor로 대체한다. ctx/cancel 생성·전파 위치 확인.

## 1) 이 작업의 성격
- Supervisor는 **Python 코드 원본이 없다**(PRD 문서에만 존재, 미구현). **골든/parity 대상이 아니다.** 검증은 합성 SystemEvent 시퀀스 → 정책 판단(계속/종료) 단위 테스트로 한다.
- **과설계 금지**(CLAUDE.md·runner.go 주석): 최소·명확한 정책 엔진으로 만든다. 실시간·비차단 유지, 강제 종료 금지(§7: os.Exit/panic 금지, context 전파로만 graceful shutdown).

## 2) ★착수 전 반드시 확정할 계약 (코드 쓰기 전에 설계표로 제시하고 승인받을 것)★

(A) 이벤트→액션 정책표 — 핵심.
  - 각 `SystemEventKind`에 대한 액션을 표로: 예)
    - `AUDIO_FATAL` → **Shutdown**(회복 불가, graceful 종료 트리거)
    - `THREAD_DIED` → 결정 필요: 즉시 Shutdown(재시작 없음 → 코어 스테이지 사망=파이프라인 열화)인지, 아니면 특정 thread만 치명으로 볼지(ThreadName 화이트/블랙리스트). 근거와 함께 확정.
    - `QUEUE_FULL` → **Observe**(비치명; 카운트/로그, 필요 시 rate 관측)
    - `AUDIO_ERROR` → **Observe**(비치명). 선택: 짧은 창에서 N회 연속/초과 시 Shutdown으로 escalation 할지(임계·창 크기). 넣는다면 파라미터화, 안 넣으면 명시적으로 스코프 밖.
  - 정책은 순수 함수(부작용 없음)로 두어 단위 테스트가 쉽게.

(B) 재시작(restart) 스코프 — 결정.
  - 현재 `Runner`에는 stage 재시작 기능이 없다. 이번 슬라이스는 **graceful-shutdown-only**(재시작 미포함)로 한정하고, stage 재시작은 별도 후속(GD/프롬프트)으로 유예할지 확정. (PRD §6.8도 shutdown 판단만 명시.)

(C) SystemBus 단일 소비자 — 채널 훔침 방지.
  - Supervisor가 SystemBus의 **유일한 소비자**가 된다(GD-029 sed_score와 동형 문제: 두 소비자가 같은 채널을 get하면 서로 훔친다). 기존 `bus_consumer`(수집)를 Supervisor로 **대체**하고, UI/테스트가 봐야 할 관측 이벤트는 Supervisor가 노출하는 스냅샷(누적 목록/카운트)으로 제공한다(버스를 2차 소비하지 않는다).

(D) Shutdown 메커니즘 — graceful only.
  - Supervisor는 생성 시 주입받은 `shutdown func()`(= root context의 cancel)을 호출해 종료를 트리거한다. os.Exit·panic·강제 종료 금지. 트리거 후에도 ctx.Done까지 계속 이벤트를 관측(배수)한다. 중복 트리거는 idempotent.

(E) 배치(패키지) — minor.
  - `internal/rt`(SystemBus/Runner와 동일 런타임 코어에 co-locate) vs 신규 `internal/supervisor`(detect/speech/segment처럼 도메인 분리). import cycle 없는 쪽으로 택1하고 근거 남겨라(기본 권장: `internal/rt`, rt 타입 강결합이라).

승인받은 (A)~(E)를 decisions.md에 GD-038부터 추가한다. 기존 결정 변경 시 Superseded.

## 3) 구현 (승인 후)
- Supervisor 정책 코어(순수): `Policy`(Config) + `Decide(SystemEvent) Action`(Continue|Shutdown) [+ 선택적 상태: 연속 에러 카운터/창]. 부작용 없음 → 단위 테스트 용이.
- Supervisor 스테이지: `RunSupervisor(ctx, bus *rt.SystemBus, shutdown func(), cfg, hooks)`:
  - `bus.C()`/`TryGet()` 폴링·select로 이벤트 소비 → `Decide` → Shutdown이면 `shutdown()` 1회 트리거(idempotent) → 계속 관측/배수. ctx 취소로 반환(graceful). detect/speech/segment.RunStage 관용구와 정합.
  - 관측 노출: 처리한 이벤트 스냅샷/카운트(kind별) 접근자(동시성 안전) — UI/집계/테스트용.
  - 로깅은 최소·구조적(과설계 금지).
- Config: `DefaultConfig`(치명 kind 집합, THREAD_DIED 정책, 선택적 AUDIO_ERROR escalation 파라미터).
- cmd/acu-sed-smoke: 기존 `bus_consumer`(단순 collectEvent)를 **Supervisor로 대체**. AUDIO_FATAL/THREAD_DIED 발생 시 파이프라인이 graceful하게 접히는지 스모크로 확인. 기존 요약 집계(SystemEvents 등)는 Supervisor 스냅샷에서 얻도록 조정(동작 불변).

## 4) 테스트 (골든 아님 — 합성 시나리오, tag-free/CGO-free, -race)
- policy_test.go: 각 kind → 기대 Action(표 (A) 그대로). THREAD_DIED 정책(치명/화이트리스트) 분기. (넣었다면) AUDIO_ERROR 연속 임계 escalation 경계.
- supervisor_test.go: 합성 이벤트 주입 → AUDIO_FATAL에서 `shutdown()` 정확히 1회 호출(중복 트리거 idempotent), 비치명 이벤트만으로는 shutdown 없음, ctx 취소 시 즉시 반환·goroutine 누수 없음, 스냅샷/카운트 정확.
- cmd 스모크: THREAD_DIED(스테이지 panic 유발)·AUDIO_FATAL 주입 시 러너가 graceful 종료(강제 종료·행 없음), 정상 실행에선 종료 트리거 없음.

## 5) 검증 게이트 (변경 전/후 필수, 전부 green)
```
cd go_port
go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...
# 기존 -tags onnx / -tags live / -tags 'onnx live' / -tags zmq 빌드 불변 확인
```

## 6) 기록 (완료 시) — CLAUDE.md "작업 기록·커밋·프롬프트 규칙" 준수
- docs/decisions.md: (A)~(E) 결정을 GD-038부터 추가(기존 변경 시 Superseded).
- **docs/history/003_supervisor.md** 신규 생성(자기완결형): `NNN`=`ls docs/history/`의 기존 최댓값+1(= 003 예상). 내용 = 한 일 / 변경 파일 / 검증(게이트·테스트 결과) / 결정(GD 링크) / 알려진 한계 / 다음.
- docs/impl_history.md: **인덱스/현황표만** 갱신 — 한 줄 요약 + history 003 링크 + 상태표 행(Supervisor). 상세 본문은 여기 쌓지 말 것.
- **docs/handoff.md "현재 상태"도 갱신**(진입점이 stale해지지 않게): 상태표에 Supervisor 행 추가, "다음 할 일"에서 Supervisor→통합 러너로 이동, 결정 요약에 GD-038~ 반영. (기록 3종=history 신규·impl_history 인덱스·handoff 현재상태를 함께.)
- Python/src/ 는 절대 건드리지 않는다.

## 7) 커밋 (슬라이스) — CLAUDE.md 규칙
- 작업을 논리 슬라이스로 커밋한다(무관 변경 뭉친 대형 단일 커밋 지양). 각 슬라이스는 그 자체로 게이트 green인 자족 상태.
- **생성한 docs/history/003_*.md + impl_history 인덱스 갱신을 커밋에 포함**한다(문서만 별도 슬라이스로 두어도 됨).
- 이 작업과 무관한 미추적/기존 파일은 스테이징하지 않는다. 커밋 후 해시를 보고한다.

## 절대 규칙 재확인
- Python/src/ 참조 전용, 수정 금지. Go는 go_port/에만.
- 강제 종료 금지: os.Exit/panic으로 죽이지 말고 context cancel 전파로만 graceful shutdown(§7). 파일 write 완료 후 종료 존중.
- SystemBus는 Supervisor 단일 소비자(2차 소비로 훔치지 않기). 비차단·drop 정책 유지.
- 모든 timestamp는 stream_ts 단일 timebase(초). 기본 빌드 CGO-free 유지.
- 과설계 금지(최소·명확). 불확실한 스코프/계약 결정은 진행 전 나에게 확인(특히 §2 (A) 정책표·(B) 재시작 스코프).
````
