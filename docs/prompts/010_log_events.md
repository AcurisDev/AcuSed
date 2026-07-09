아래 코드블록 하나를 VS Code Claude Code에 그대로 붙여넣으면 된다. (콜드 스타트 전제 자기완결형)

````text
# 작업: 러너 관측성 개선 — `--log-events` 콘솔 실시간 출력 + asr_result 라우팅

너는 PyToGo 리포에서 콜드 스타트로 시작한다. **새 파이프라인 기능이 아니라 러너 관측성(UX) 개선**이다.
현재 생산 러너(`cmd/acu-sed`)는 실행 중 콘솔에 이벤트를 찍지 않아 마이크 대화형 검증이 불편하다(시작 로그 2줄 → 침묵 → 종료 시 요약만). 이를 개선한다.

## 0) 먼저 읽어 오리엔트
- docs/handoff.md, CLAUDE.md ← 현재 상태·절대 규칙·게이트·"작업 기록·커밋" 규칙
- docs/runbook_integration.md ← 마이크 검증 절차(이 개선이 그 UX를 돕는다)
- docs/history/009_integration_smoke.md ← "asr_result 텍스트 미노출·관측성 개선" 한계로 이미 기록된 지점(이 작업이 그 해소)
- docs/decisions.md ← 최신 GD 번호 확인(현재 GD-065까지 → 다음은 GD-066부터). GD-047(주기적 상태 출력 유예 — 이번은 "이벤트 발생 시 로그"라 별개)
- 대상 코드:
  - go_port/internal/app/pipeline.go ← `collectEvent`(events 수집 + `opts.OnEvent` 호출) / `event_consumer`(event_output→collectEvent) / **`asr_consumer`(현재 asr_result를 카운트만, collectEvent 미호출 — 이게 갭)** / 취소 후 asr_output 드레인부 / `Result`(AsrResults 등)
  - go_port/cmd/acu-sed/main.go ← `--out`일 때만 `onEvent`(JSONL 파일 encoder) 설치. `--log-events` 플래그·포매터 추가 지점. 종료 요약 log.Printf.
  - go_port/cmd/acu-sed-smoke/main.go ← 동일 패턴(일관성 위해 같이 추가 권장)
  - go_port/internal/msg/messages.go ← 메시지 타입(ClassEvent{Label,Category,PrevState,NewState,SmoothedScore,RawScore}, SeverityChange, SeverityStatus, YamnetScores, AsrResult{Text,Confidence,SegmentStartTs,SegmentEndTs,DurationS})

## 1) 착수 전 확정할 계약 (코드 쓰기 전에 간단 설계로 제시·승인)

(A) asr_result를 OnEvent 경로로 라우팅.
  - `asr_consumer`가 `collectEvent(m)`을 호출하도록(=`opts.OnEvent`로 흐르게) 하고 AsrResults 카운트는 유지(이중 카운트 금지). 취소 후 asr_output 드레인부도 동일 처리.
  - 효과: `--out` JSONL에 asr_result도 포함되고, 아래 `--log-events`로도 출력됨. 기존 event_output 경로·카운트·테스트 불변.

(B) `--log-events` 플래그(기본 false).
  - 켜지면 콘솔에 사람이 읽는 한 줄/이벤트를 `log.Printf`. `--out`(파일 JSONL)과 **독립·병용 가능**(OnEvent를 멀티플렉서로: 파일 encoder + 콘솔 로거를 모두 fan).
  - 출력 대상(노이즈 억제): 기본은 **class_event · severity_change · asr_result**만. per-frame 다발인 `yamnet_scores`·`severity_status`는 기본 제외(verbose 확장은 이번 스코프 밖, 결정만 남김).

(C) 포매터(순수 함수).
  - `formatEventLine(m msg.Message) (line string, show bool)` — 타입별 사람이 읽는 포맷, show=false면 스킵(노이즈 타입). 예:
    - class_event: `event class=<Label> cat=<Category> <PrevState>-><NewState> smooth=<.3f> raw=<.3f> ts=<.2f>`
    - severity_change: `severity <prev>-><new> cat=<...> ts=<.2f>`
    - asr_result: `asr "<Text>" conf=<.3f> seg=[<start>,<end>] ts=<.2f>`
  - stream_ts는 msg 공통필드. 순수 함수라 tag-free 단위 테스트.

승인 후 GD-066으로 기록(관측성: asr_result OnEvent 라우팅 + --log-events, 기본 필터).

## 2) 구현 (승인 후)
- internal/app/pipeline.go: `asr_consumer`(+드레인)에서 `collectEvent(m)` 호출로 asr_result를 OnEvent에 흘림(카운트 유지).
- cmd/acu-sed/main.go(및 acu-sed-smoke): `--log-events` 플래그. OnEvent 구성을 멀티플렉서로 — `--out`이면 파일 encoder, `--log-events`면 `formatEventLine`->`log.Printf`. 둘 다면 둘 다.
- 포매터는 cmd 공용 헬퍼(예: `eventlog.go`)로 두고 순수 함수 + 단위 테스트.

## 3) 테스트 (tag-free, -race)
- 포매터 단위: 각 타입(class_event/severity_change/asr_result) 포맷 문자열, 노이즈 타입(yamnet_scores/severity_status) show=false.
- 라우팅: `EnableAsr`+OnEvent 수집 콜백을 준 파이프라인에서 **asr_result가 OnEvent로 전달**되는지(현재는 안 됨) + AsrResults 카운트 정확(이중 카운트 없음). 기존 pipeline/leak/parity 테스트 green 유지.

## 4) 검증 게이트 (변경 전/후, 전부 green)
```
cd go_port
go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...
# 기존 -tags onnx / live / zmq / 조합 빌드 불변
```
수동 확인(선택, 실기): `acu-sed … --enable-asr --log-events` 로 말하면 콘솔에 event/asr 줄이 실시간으로 뜬다.

## 5) 기록 (완료 시) — CLAUDE.md 규칙
- docs/decisions.md: GD-066 추가(요약표 행 + 상세).
- docs/history/010_log_events.md 신규(한 일/변경 파일/검증/GD/한계/다음).
- docs/impl_history.md 인덱스 + docs/handoff.md "현재 상태" 갱신(러너 `--log-events` 관측성 추가; asr_result가 --out/로그에 포함).
- Python/src/ 불변.

## 6) 커밋 (슬라이스)
- 논리 슬라이스(①포매터+테스트, ②asr_result 라우팅, ③cmd 플래그·배선, ④문서). 게이트 green 자족. history 010 + 인덱스 + handoff 포함. 무관 파일 미스테이징. 커밋 후 해시 보고.

## 절대 규칙 재확인
- 파이프라인 계약(큐/드롭·stream_ts·graceful) 불변. 이번은 **관측성만** — 이벤트 발생 로직/parity 건드리지 말 것.
- 기본 동작 불변(--log-events 기본 off, 안 주면 오늘과 동일). 기본 빌드 CGO-free.
- 과설계 금지(노이즈 타입 기본 제외, verbose 확장은 유예). 불확실하면 진행 전 확인.
````
