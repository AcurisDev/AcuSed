# 002 — Segment Extractor + ZeroMQ 연동 (신규 설계, 포팅 아님)

- **일자**: 2026-07-08
- **상태**: ✅
- **성격**: Python 원본 코드 없음(PRD 문서에만 존재, python_dev_status §10). 골든/parity 대상 아님 — 합성 RingBuffer + fake Notifier로 "명령→추출→파일→알림"을 단위 검증.

## 배경

`segment_cmd`(GD-030) 큐는 Speech FSM(GD-031, history 001)이 생산하지만 소비자가 없었다(`cmd/acu-sed-smoke`의 `segment_consumer`가 단순 카운트만). 이 작업은 그 소비자 — **Segment Extractor 스테이지**를 만든다: RingBuffer에서 오디오를 추출해 원자적 WAV로 저장하고, ZeroMQ PUSH(또는 임의 Notifier)로 KWS 프로세스에 파일 경로를 알린다. 오디오는 RingBuffer로만 공유(큐 금지).

## 착수 전 확정한 계약 (사용자 승인, GD-033~037)

- **(A) ZeroMQ 바인딩**: 순수 Go `go-zeromq/zmq4`(CGO-free), 실제 PUSH는 `-tags zmq` 뒤 → 기본 빌드 CGO-free 유지(크로스컴파일 타깃 Rockchip arm64). [GD-033]
- **(B) Notifier 추상화**: 추출 로직은 `Notifier` 인터페이스에만 의존 → tag-free·CGO-free로 `-race` 전면 테스트. ZeroMQ는 한 구현. [GD-034]
- **(C) RingBuffer 추출 경계**: 과거 일부 유실=교집합만 저장(AllowPartial), 완전 유실/빈 구간만 skip+AUDIO_ERROR; 미래 EndTs=bounded 대기 후 available로 clamp(무한 대기 금지, ctx 존중). [GD-035]
- **(D) WAV writer**: 16k mono PCM16 LE, float32→int16 포화·반올림, `ParseWAVMono`와 int16-grid round-trip. [GD-036]
- **(E) 파일 원자성·명명**: `.tmp`→fsync→`rename()`, `seg_<startMs>_<endMs>.wav`(충돌 시 카운터). [GD-037]

## 한 일

- **`internal/audio` WAV writer**(`wav_writer.go`): `EncodeWAVMono([]float32,int)[]byte` + `WriteWAVMono(path,...)`. 표준 44바이트 RIFF/WAVE + fmt(PCM,1ch,16bit) + data. `floatToInt16`은 `ParseWAVMono`의 정확한 역.
- **신규 패키지 `internal/segment`**:
  - `config.go` — `Config`(OutputDir, FilePrefix, SampleRateHz, AllowPartial, MaxFutureWaitSeconds, FuturePollSeconds, FsyncBeforeRename) + `DefaultConfig()`.
  - `notifier.go` — `SegmentFile`{Path,StartTs,EndTs,DurationS,Reason} + `Notifier`{Notify,Close} 인터페이스 + `NoopNotifier`/`CollectorNotifier`(동시성 안전 수집·집계).
  - `extractor.go` — `Extract(ctx, cmd, rb, cfg)`: (미래 대기 →) `rb.ReadRange(allowPartial)` → effStart는 available oldest로 clamp·dur는 반환 프레임에서 유도 → `.tmp`→(fsync)→`rename` 원자적 저장 → `SegmentFile`. `ErrNoAudioAvailable`(교집합 없음/빈 구간). `waitForNewest`는 ctx 취소·데드라인 즉시 존중.
  - `stage.go` — `RunStage(ctx, in *rt.Queue[msg.Message], rb, notifier, params)`: DROP_NEW 큐 소비 → 추출 → Notify. **detect/speech.RunStage와 동일 폴링/취소/panic→THREAD_DIED 관용구**. 유실 구간·파일/소켓 오류는 crash 대신 `AUDIO_ERROR` SystemEvent로 관측하고 계속.
  - `notifier_zmq.go`(`//go:build zmq`) — `ZmqNotifier`(PUSH) + `ZmqConfig`(Endpoint, Bind). `SegmentFile` JSON을 PUSH(경로·메타만, 오디오 데이터 미전송).
- **`cmd/acu-sed-smoke` 배선**: 기존 `segment_consumer`(카운트)를 실제 `segment.RunStage`(`segment_extractor`)로 대체. 기본 러너는 `CollectorNotifier`로 집계(ZeroMQ는 `-tags zmq`에서만). `--segment-dir` 플래그(빈 값=pid 기반 임시 dir). 취소 후 큐 잔여 명령은 동기 추출로 배출(집계 결정성). 요약의 `segment_cmd` = 실제 저장된 세그먼트 수.

## 변경 파일

- 신규: `go_port/internal/audio/wav_writer.go`(+`wav_writer_test.go`)
- 신규: `go_port/internal/segment/{config,notifier,extractor,stage,notifier_zmq}.go` + `{extractor,stage,notifier_zmq}_test.go`
- 수정: `go_port/cmd/acu-sed-smoke/main.go`(segment 스테이지 배선, `--segment-dir`), `main_test.go`(speech e2e에 temp OutputDir + segment import)
- 수정: `go_port/go.mod`/`go.sum`(`go-zeromq/zmq4` direct + 전이 의존, `go mod tidy`)
- 문서: `docs/decisions.md`(GD-033~037), `docs/impl_history.md`(인덱스), 본 파일.

## 검증

- **기본(CGO-free) 게이트 전부 green**: `cd go_port && go build ./... && go vet ./... && gofmt -l ./(clean) && go test -race ./...`. `internal/audio`·`internal/segment`·`cmd/acu-sed-smoke` 포함 전 패키지 ok.
- **tag 빌드 불변**: `go build -tags zmq ./...`, `-tags onnx`, `-tags live`, `-tags 'onnx live'`, `-tags 'zmq live'`, `-tags 'onnx zmq'` 전부 exit 0.
- **segment 단위 테스트**(합성, tag-free, `-race`): 정상 추출(프레임·경계·WAV round-trip 일치 + Notifier 1회), 과거 부분 유실(교집합 clamp), 완전 과거(skip+ErrNoAudioAvailable), 미래 EndTs(bounded→clamp), 빈/역전 구간, ctx 취소 중 미래 대기 즉시 종료. 스테이지: 큐→추출→Notify 1회, ctx 취소 즉시 반환, Notify panic→THREAD_DIED 승격(crash 없음), 유실 구간→AUDIO_ERROR(저장 0). WAV: int16-grid 무손실 round-trip, 포화·양자화(≤1/32768), 빈 입력.
- **zmq round-trip**(`-tags zmq -race`): PUSH notifier→PULL 수신 SegmentFile JSON 일치(순수 Go라 CGO-free).
- **cmd 통합**: `TestPipelineEndToEndWithSpeechFsm`가 실제 추출까지 확장 — detect 카운트는 fan-out 유무와 불변 + Speech FSM이 낸 세그먼트 1건이 파일까지 저장(SystemEvent 0, drop 0). goroutine 누수 없음(20회 반복).

## 결정 / 링크

- [GD-033](../decisions.md)(ZMQ 순수 Go+tag) · [GD-034](../decisions.md)(Notifier 추상화) · [GD-035](../decisions.md)(추출 경계) · [GD-036](../decisions.md)(WAV writer) · [GD-037](../decisions.md)(원자적 저장·명명).
- 입력 계약: [GD-030](../decisions.md)(SegmentCmd) · [GD-031](../decisions.md)(Speech FSM) · history [001_speech_fsm.md](001_speech_fsm.md).

## 알려진 한계 / 다음

- ZeroMQ endpoint·bind/connect·재시도 정책은 `ZmqConfig` 기본값만 있고 CLI 노출/실기 KWS 연동 검증은 미착수(실배포 시 튜닝). `-tags zmq` 바이너리에서 PUSH 활성화 플래그 배선은 후속.
- 미래 대기(`MaxFutureWaitSeconds` 기본 0.5s)는 실측 스트림에서 lookahead 대비 튜닝 여지 — 실사용상 대개 clamp까지 안 감.
- Supervisor(SystemEvent 소비·graceful shutdown 오케스트레이션)·통합 러너는 여전히 미구현(python_dev_status §10). AUDIO_ERROR로 승격된 유실/IO 오류를 관측·판단할 상위 로직 후속.
- 파일 rotation/정리(오래된 세그먼트 삭제)는 범위 밖 — 출력 dir 관리는 운영 몫.
