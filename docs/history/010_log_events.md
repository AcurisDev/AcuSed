# 010 — 러너 관측성: `--log-events` 콘솔 실시간 출력 + asr_result 라우팅

## 한 일

새 파이프라인 기능이 아니라 **러너 관측성(UX) 개선**. 생산 러너가 실행 중 콘솔에 아무것도 찍지 않아
(시작 로그 2줄 → 침묵 → 종료 요약) 마이크 대화형 검증이 불편했던 점, 그리고 [009](009_integration_smoke.md)에서
"asr_result 텍스트 미노출"로 남겼던 한계를 함께 해소했다. 파이프라인 계약(큐/드롭·stream_ts·graceful·발행 로직·parity)은 불변.

- **asr_result → OnEvent 라우팅**: `asr_consumer`(및 취소 후 asr_output 드레인)가 `collectEvent(m)`를 호출.
  `Result.AsrResults`는 여전히 1회만 증가(이중 계상 없음), 요약 집계 switch는 `msg.AsrResult`를 매치하지 않아
  기존 카운트 불변. 이제 `--out` JSONL에 asr_result가 포함되고 `--log-events`로도 출력된다.
- **★발견·수정한 data race★**: `collectEvent`가 mutex **밖에서** `opts.OnEvent`를 호출하고 있었다. 지금까진
  호출자가 `event_consumer` 단일 goroutine이라 무사했으나, asr_consumer가 합류하면 **두 goroutine이 OnEvent를
  동시 호출** → `cmd/acu-sed`의 json encoder+bufio writer에서 경쟁. `collectEvent`가 mu를 잡은 채 OnEvent를
  호출하도록 바꿔 **직렬화를 계약화**하고 `Options.OnEvent`에 문서화. 덕분에 smoke의 자체 mutex는 제거.
- **`--log-events` 플래그**(기본 off, 두 러너 공통): 이벤트 발생 즉시 사람이 읽는 한 줄을 `log.Print`.
  `--out`과 독립·병용(OnEvent 멀티플렉서로 fan-out). 콘솔 대상은 노이즈 억제를 위해
  **class_event·severity_change·asr_result**만(per-frame 다발인 yamnet_scores·severity_status 제외).
- **포매터** `app.FormatEventLine`(순수 함수, tag-free): 두 러너가 별개 main 패키지라 파일 공유가 안 돼
  둘 다 import하는 `internal/app`에 배치. severity_change의 active_categories는 키 정렬(맵 비결정성 제거).

## 변경 파일

- **신규**: `go_port/internal/app/eventlog.go`, `eventlog_test.go`, `docs/history/010_log_events.md`(이 파일)
- **수정**:
  - `go_port/internal/app/pipeline.go` — collectEvent 직렬화 + `Options.OnEvent` 계약 주석 + asr_consumer/드레인에서 collectEvent 호출
  - `go_port/internal/app/asr_test.go` — `TestPipelineAsrResultReachesOnEvent`(라우팅 + 이중 계상 없음) 추가
  - `go_port/cmd/acu-sed/main.go` — `--log-events` 플래그 + sink 멀티플렉서
  - `go_port/cmd/acu-sed-smoke/main.go` — 동일(+ 이제 불필요한 자체 mutex·`sync` import 제거)
  - `docs/decisions.md`(GD-066), `docs/impl_history.md`, `docs/handoff.md`
- Python/src/ **불변**.

## 검증

```
cd go_port
go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...   # 전부 green
CGO_ENABLED=1 go build -tags zmq|onnx|live|'onnx live zmq' ./...       # 4종 태그 빌드 불변
```

- **단위**: `FormatEventLine` 타입별 포맷(class_event/severity_change/asr_result), 노이즈 타입 show=false
  (yamnet_scores/severity_status/sed_score), active_categories 정렬 안정성(20회 반복), 빈 맵.
- **라우팅**(-race, `-count=3`): `TestPipelineAsrResultReachesOnEvent` — OnEvent가 본 asr_result 수 == `Result.AsrResults`,
  class_event 수 == `Result.ClassEvents`(기존 경로 불변). sink가 자체 락 없이 집계해도 -race 통과 = 직렬화 계약 검증.
- **실기 확인**(ORT + 실제 모델):
  - SED: `--log-events`로 scream_16k에서 실시간 출력 —
    `event class=Screaming cat=human_scream_shout IDLE->ONSET smooth=0.488 raw=0.488 ts=0.96`,
    `severity WARNING->EMERGENCY agg=4.174 cat=[human_scream_shout,loud_unknown,siren] ts=1.44`
  - ASR: `--enable-asr --asr-backend onnx --log-events --out` →
    콘솔 `asr "unknown | top3: unknown(1.000), 호이스트YES(0.000), 화재발생(0.000)" conf=1.000 seg=[0.00,2.50] ts=1.92`
    + `/tmp/v10.jsonl`에 `"type":"asr_result"` 1건 **포함**(009의 한계 해소 확인).
  - **기본 동작 불변**: 플래그 없이 실행 시 출력 라인 수 = 1(종료 요약만), 종전과 동일.

## 결정 (GD 링크)

- [GD-066](../decisions.md#gd-066--러너-관측성-asr_result-라우팅--onevent-직렬화--log-events) — asr_result 라우팅 + OnEvent 직렬화 계약 + `--log-events` + 순수 포매터.

## 알려진 한계

- **verbose 모드 없음**: `yamnet_scores`·`severity_status`는 콘솔 출력 대상에서 제외(고정). 필요하면 후속으로
  `--log-events=verbose` 같은 레벨 플래그 추가(이번 스코프 밖, 과설계 회피).
- **OnEvent 락 중 I/O**: 직렬화를 위해 mutex 보유 중 sink(파일 write/log)를 호출한다. 이벤트 레이트가 낮아
  실사용에선 무해하나, 매우 느린 sink(원격 전송 등)를 물리면 event_consumer/asr_consumer가 대기할 수 있다.
  그런 sink가 필요해지면 sink 쪽에서 버퍼링/비동기화할 것.
- **GD-047(주기적 상태 출력)은 여전히 유예** — 타이머 기반 스냅샷은 별개 기능.

## 다음 할 일

- 마이크 대화형 검증(runbook V3~V6)이 이제 실시간 관측 가능 — 사람이 `--enable-asr --log-events`로 수동 확인.
- 본류는 GD-032 순서대로 **크로스컴파일/배포(Linux arm64 Rockchip)** → RKNN fp16 NPU.
