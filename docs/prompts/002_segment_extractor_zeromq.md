아래 코드블록 하나를 VS Code Claude Code에 그대로 붙여넣으면 된다. (콜드 스타트 전제 자기완결형)

````text
# 작업: Phase 2 — Segment Extractor + ZeroMQ 연동 (신규 설계, 포팅 아님)

너는 PyToGo 리포에서 콜드 스타트로 시작한다. 대화 기억에 의존하지 말고,
SSoT는 리포 안의 문서·코드다. 아래를 순서대로 읽고 계약을 복원한 뒤 진행한다.

## 0) 먼저 읽어 오리엔트 (이 순서)
- docs/handoff.md            ← 프로젝트 단일 진입점(현재 상태/게이트/작업방식)
- CLAUDE.md                  ← 절대 규칙·핵심 계약·개발환경(특히 ★CGO/크로스컴파일 주의★: 순수 Go면 GOOS/GOARCH 그대로, CGO면 타깃 C 툴체인 필요. 타깃은 Linux arm64 Rockchip)
- docs/python_dev_status.md  ← §2 데이터플로우, §3 런타임코어, §10 미구현(Segment Extractor/ZeroMQ는 ❌ 문서에만 존재)
- Python/src/docs/prd.md     ← §6.5 Segment Extractor Thread, §6.7 ZeroMQ 연동(KWS 알림). §5(오디오는 RingBuffer로만 공유)
- Python/src/docs/todo.md    ← "Phase 6 — Segment Extractor Thread + ZeroMQ 연동" 절
- docs/decisions.md          ← 최신 GD 번호 확인(현재 GD-031까지 → 다음은 GD-032부터). GD-002(큐), GD-005(16k mono float32), GD-029(fan-out), GD-030(SegmentCmd), GD-031(Speech FSM)
- docs/impl_history.md       ← 최신 항목(2026-07-06 Speech FSM): 이 작업이 그 segment_cmd 소비자다
- 기존 Go 코드(참조/의존):
  - go_port/internal/msg/messages.go  ← `SegmentCmd{SegmentType, StartTs, EndTs, Reason, Meta}` (GD-030). 이게 이 스레드의 입력.
  - go_port/internal/speech/stage.go  ← 생산자. `out.PutNowait(NewSegmentCmd(...))`로 segment_cmd 발행. StartTs/EndTs는 stream_ts(초).
  - go_port/internal/rt/wiring.go     ← `Wiring.SegmentCmd *Queue[msg.Message]` = DropNew + EmitQueueFullEvent=true, maxsize=Settings.SegmentCmdQueueMaxsize(512). 이 큐의 소비자를 만든다.
  - go_port/internal/audio/ring_buffer.go ← ★오디오 추출 API★: `AvailableWindow() (oldestTs,newestTs,ok)`, `ReadRange(startTs,endTs, allowPartial) ([]float32, bool)`, `ReadInto(dst,...)`. 16k mono float32.
  - go_port/internal/audio/source.go  ← `ParseWAVMono` (WAV 리더). ★WAV writer는 없다 — 새로 만든다.★ 이 리더의 헤더 파싱을 writer 포맷의 참조로 삼아 round-trip 되게.
  - go_port/cmd/acu-sed-smoke/main.go ← 스테이지 배선/소비 패턴 정본. `--enable-speech-fsm` 뒤에 segment 소비자가 붙는 지점(현재는 collectEvent로만 카운트).

## 1) 이 작업의 성격
- Segment Extractor·ZeroMQ는 **Python 코드 원본이 없다**(PRD 문서에만 존재). **골든/parity 대상이 아니다.**
  검증은 합성 RingBuffer + fake Notifier로 "명령→추출→파일→알림"을 단위 테스트한다.
- 실시간 정책 유지: segment_cmd 소비는 non-blocking·context 취소로 graceful shutdown. 오디오는 RingBuffer로만(큐 금지).
- CGO를 기본 빌드에 새로 끌어들이지 마라(크로스컴파일 타깃 Rockchip arm64). ZeroMQ 바인딩 선택이 이와 직결(§2 (A)).

## 2) ★착수 전 반드시 확정할 계약 (코드 쓰기 전에 설계표로 제시하고 승인받을 것)★

(A) ZeroMQ 바인딩 — **CGO 여부가 핵심**.
  - 순수 Go `github.com/go-zeromq/zmq4`(CGO-free, 크로스컴파일 그대로) vs `github.com/pebbe/zmq4`(libzmq CGO 필요).
  - CLAUDE.md 크로스컴파일 원칙상 **순수 Go(go-zeromq/zmq4) 권장**. 근거/트레이드오프와 함께 확정하고 GD-xxx로 남겨라.
  - 빌드 게이팅: 기존 관용구(onnx→`-tags onnx`, live→`-tags live`)와 정합하게, ZeroMQ 실제 소켓 코드는 **`-tags zmq`** 뒤에 두고 기본 빌드는 CGO-free·의존 최소 유지 여부를 제안. (아래 (B) 인터페이스로 tag-free 부분과 분리.)

(B) Notifier 추상화 — 테스트 용이성 + tag 분리.
  - Segment Extractor는 구체 ZeroMQ가 아니라 인터페이스에 의존한다: 예)
    `type Notifier interface { Notify(SegmentFile) error }` (SegmentFile = {Path, StartTs, EndTs, DurationS, ...}).
  - ZeroMQ PUSH는 이 인터페이스의 한 구현(`-tags zmq`). 테스트/기본 러너는 fake(수집)·no-op 구현. → 추출 로직은 tag-free·CGO-free로 유지되어 `-race`로 전면 테스트 가능.

(C) RingBuffer 추출 의미론 — 경계/가용성 정책.
  - 명령 [StartTs, EndTs]가 링 용량(기본 10s) 밖으로 **이미 덮여쓰기**된 경우(오래된 세그먼트) 처리: `ReadRange(allowPartial=true)`로 교집합만 저장할지, 스킵하고 AUDIO_ERROR/SystemEvent로 관측할지 결정.
  - EndTs가 아직 **미래**(lookahead가 available newest보다 큼)일 수 있다: 짧게 대기(polling)해 채울지, available로 clamp할지 결정. 무한 대기 금지(실시간·취소 존중).
  - 결정 규칙을 표로. stream_ts 단일 timebase 유지.

(D) WAV 출력 포맷 — 새 writer.
  - 16k mono. PCM 인코딩: **int16 LE(표준, KWS 친화)** 권장 — float32[-1,1]→int16 변환(클리핑 규칙 명시). `ParseWAVMono`와 round-trip 되게(테스트로 증명).
  - `internal/audio`에 `WriteWAVMono(path, samples []float32, sampleRate int)` 또는 `EncodeWAVMono([]float32,int) []byte` 추가.

(E) 파일 쓰기·명명 — 원자성.
  - PRD §6.5: `.tmp`로 write 후 `rename()` → 최종 `.wav`(같은 파일시스템에서 원자적). fsync 후 rename 권장.
  - 출력 디렉터리·파일명 스킴(예: `seg_<start_ts>_<end_ts>.wav` 또는 단조 카운터/타임스탬프)을 config로.

승인받은 (A)~(E)를 decisions.md에 GD-xxx로 남긴다(GD-032부터). 기존 결정 변경 시 Superseded.

## 3) 구현 (승인 후)
- 새 패키지 `go_port/internal/segment/`:
  - `config.go`    — Config(출력 dir, 파일명 스킴, allow_partial/미래 대기 정책 파라미터, DefaultConfig)
  - `extractor.go` — 순수/부작용 최소 추출 로직: SegmentCmd + RingBuffer → []float32(경계 해석) → SegmentFile. 파일 쓰기·Notifier 호출 포함하되 의존은 인터페이스로.
  - `stage.go`     — RunStage(ctx, in segment_cmd 큐, rb *RingBuffer, notifier Notifier, cfg): DROP_NEW 큐 소비 → 추출 → WAV 저장(.tmp→rename) → Notifier.Notify. detect/speech.RunStage와 동일 폴링/취소/panic→THREAD_DIED 관용구.
  - `notifier.go`  — Notifier 인터페이스 + no-op/collector(테스트·기본용).
  - `notifier_zmq.go` (`//go:build zmq`) — ZeroMQ PUSH 구현((A) 확정 바인딩). 소켓 endpoint config.
- `internal/audio`: WAV writer((D)).
- cmd/acu-sed-smoke: `--enable-speech-fsm`가 켜졌을 때 기존 segment_consumer(단순 카운트)를 **실제 Segment Extractor 스테이지**로 대체(또는 `--enable-segment` 별도 플래그). ZeroMQ는 기본 off(no-op notifier), `-tags zmq`+플래그일 때만 실제 PUSH. 요약에 저장된 세그먼트 수 집계.

## 4) 테스트 (골든 아님 — 합성 시나리오, 전부 tag-free/CGO-free)
- extractor_test.go / stage_test.go:
  - 정상: RingBuffer에 알려진 램프/사인 채우고 [start,end] 추출 → 프레임 수·경계 정확, WAV 저장 후 `ParseWAVMono`로 되읽어 round-trip 일치, fake Notifier가 올바른 path/메타로 1회 호출.
  - 경계: 요청 구간이 available보다 오래됨(부분/스킵 정책대로), EndTs 미래(대기/clamp 정책대로), 빈/역전 구간.
  - 원자성: 저장 중 `.tmp` 존재 → 완료 시 `.wav`만 남고 `.tmp` 없음(rename 증명).
  - 실시간/견고성: segment_cmd_queue DROP_NEW 유지, ctx 취소 즉시 반환, panic→THREAD_DIED 승격(파일/소켓 오류가 crash로 번지지 않음), goroutine 누수 없음(-race).
- Speech FSM→Segment 연동(선택): cmd 레벨에서 --enable-speech-fsm로 세그먼트 1건이 파일까지 만들어지는 스모크(no-op notifier).

## 5) 검증 게이트 (변경 전/후 필수, 전부 green)
```
cd go_port
go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...
# 추가: go build -tags zmq ./...  (순수 Go 바인딩이면 CGO 불필요) — 깨지지 않는지 확인
#       기존 -tags onnx / -tags live / -tags 'onnx live' 도 불변인지 확인
```

## 6) 기록 (완료 시) — CLAUDE.md "작업 기록·커밋·프롬프트 규칙" 준수
- docs/decisions.md: (A)~(E) 결정을 GD-032부터 추가(기존 변경 시 Superseded).
- **docs/history/NNN_segment_extractor_zeromq.md** 신규 생성(자기완결형): `NNN`=`ls docs/history/`의 기존 최댓값+1(없으면 001). 내용 = 한 일 / 변경 파일 / 검증(게이트·테스트 결과) / 결정(GD 링크) / 알려진 한계 / 다음.
- docs/impl_history.md: **인덱스/현황표만** 갱신 — 한 줄 요약 + 위 history 파일 링크 + 상태표 행(Segment Extractor/ZeroMQ). 상세 본문은 여기 쌓지 말 것.
- Python/src/ 는 절대 건드리지 않는다.

## 7) 커밋 (슬라이스) — CLAUDE.md 규칙
- 작업을 논리 슬라이스로 커밋한다(무관 변경 뭉친 대형 단일 커밋 지양). 각 슬라이스는 그 자체로 게이트 green인 자족 상태.
- **생성한 docs/history/NNN_*.md + impl_history 인덱스 갱신을 커밋에 포함**한다(문서만 별도 슬라이스로 두어도 됨).
- 이 작업과 무관한 미추적/기존 파일은 스테이징하지 않는다. 커밋 후 해시를 보고한다.

## 절대 규칙 재확인
- Python/src/ 참조 전용, 수정 금지. Go는 go_port/에만.
- 오디오는 RingBuffer로만 공유(큐 금지). 큐 정책 유지: segment_cmd=DROP_NEW(+full시 SystemEvent).
- 모든 timestamp는 stream_ts 단일 timebase(초).
- 기본 빌드 CGO-free 유지(크로스컴파일 타깃 Rockchip arm64) — ZeroMQ는 tag 뒤로.
- 강제 종료 금지, context 전파로 graceful shutdown. 예외는 crash 대신 system event로.
- 불확실한 스코프/계약 결정은 진행 전 나에게 확인(특히 §2 (A) 바인딩·(C) 가용성 정책).
````
