아래 코드블록 하나를 VS Code Claude Code에 그대로 붙여넣으면 된다. (콜드 스타트 전제 자기완결형)

````text
# 작업: Phase 2 — Speech FSM (신규 설계, 포팅 아님)

너는 PyToGo 리포에서 콜드 스타트로 시작한다. 대화 기억에 의존하지 말고,
SSoT는 리포 안의 문서·코드다. 아래를 순서대로 읽고 계약을 복원한 뒤 진행한다.

## 0) 먼저 읽어 오리엔트 (이 순서)
- docs/handoff.md           ← 프로젝트 단일 진입점(현재 상태/게이트/작업방식)
- CLAUDE.md                 ← 절대 규칙·핵심 계약·개발환경
- docs/python_dev_status.md ← §1 구현상태표, §2 데이터플로우, §3 런타임코어(Settings/큐/메시지), §10 미구현(Speech FSM은 ❌ 문서에만 존재)
- Python/src/docs/prd.md    ← §5(데이터 전달 원칙), §6.4 Speech FSM Thread, §6.5 Segment Extractor(경계만 참고)
- Python/src/docs/todo.md   ← "Phase 4 — Speech FSM Thread" 절(Deliverables/Tasks/Success)
- Python/src/docs/fsm_analyze.md ← ★스타일 참조 전용★. 이건 이미 구현된 "Non-speech Event Detection FSM" 문서다(Speech FSM 아님). 히스테리시스/hold_steps/latch 관용구만 차용.
- docs/decisions.md         ← 최신 GD 번호 확인(다음 GD-xxx 부여용). 특히 GD-002(큐), GD-003/메시지, GD-007(채널 백본)
- 기존 Go 코드(참조):
  - go_port/internal/detect/ (state.go, detector.go, config.go, stage.go) ← FSM+Config+Stage 구현 관용구의 정본 참조
  - go_port/internal/rt/queue.go, wiring.go ← SegmentCmd 큐는 이미 배선됨: `Wiring.SegmentCmd *Queue[msg.Message]`, DropNew + EmitQueueFullEvent=true, maxsize=Settings.SegmentCmdQueueMaxsize(512)
  - go_port/internal/msg/messages.go ← Base(type/schema_version/stream_ts) + SedScore(ClassScores map[string]float64). ★현재 segment_cmd 메시지 타입은 없다(파일 상단 주석이 "미구현이라 제외"라고 명시).★
  - go_port/internal/sed/ ← sed_score 생산자(class_scores 키 형태 확인)
  - go_port/cmd/acu-sed-smoke/main.go ← 스테이지 배선/소비 패턴의 정본(detect.RunStage가 sed_score의 "유일 소비자"라고 주석에 명시됨 — 아래 fan-out 계약과 직결)

## 1) 이 작업의 성격
- Speech FSM은 **Python 코드 원본이 없다**(PRD 문서에만 존재). 따라서 **골든/parity 대상이 아니다**.
  검증은 "합성 sed_score 시퀀스 → 기대 상태전이/세그먼트 명령" 단위 테스트로 한다(todo.md Phase 4 Success 기준).
- "동등해 보이는 새 구현"이 아니라, PRD 계약(상태/출력)을 만족하고 기존 detect FSM의 관용구와 일관된 순수 로직을 설계·구현한다.
- 실시간 정책을 blocking으로 단순화하지 않는다(non-blocking + drop 유지, context 취소로 graceful shutdown).

## 2) ★착수 전 반드시 확정할 계약 (코드 쓰기 전에 나에게 제시하고 승인받을 것)★
아래를 설계표로 정리해 먼저 제시하라. 승인 전에는 구현 코드를 쓰지 마라.

(A) sed_score fan-out — **가장 중요**.
  - 현재 `Wiring.SedScore`는 단일 채널 큐이고 detect.RunStage가 유일 소비자다(읽으면 훔쳐감).
  - Speech FSM은 detect와 **동일한** sed_score 스트림을 소비해야 한다(PRD §6.4/§6.6: 둘은 같은 source).
  - 두 소비자가 같은 채널을 get하면 서로 프레임을 훔쳐 detect parity가 깨진다. → fan-out(tee/broadcast) 설계가 필요.
  - 제약: 기존 detect의 골든 parity(±1e-4, 시퀀스 정확일치)를 절대 깨지 마라. non-blocking·drop 정책 유지. goroutine 누수 없음(-race).
  - 선택지(예): sed 루프 출력을 tee하는 fan-out 스테이지 도입 / 각 소비자용 별도 DROP_OLD 큐 2개로 복제 / 브로드캐스터. 트레이드오프와 함께 1안 추천하고, 이걸 GD-xxx로 남길지 제안하라.

(B) SegmentCmd 메시지 타입(신규) — internal/msg에 추가.
  - PRD §6.4 출력: `{start_ts, end_ts, type}`. Base 공통필드(type/schema_version=1/stream_ts) + snake_case JSON 준수.
  - 메시지의 `type` 필드값(예: "segment_cmd")과 payload의 세그먼트 `type`(예: "speech") 이름 충돌을 피하도록 필드명을 정하라(예: segment_type). 제안 후 확정.
  - messages.go 상단의 "segment_cmd 제외" 주석도 실제와 맞게 갱신.

(C) Speech FSM 계약표 — 아래를 표로 확정:
  - 상태: IDLE / SPEECH_CANDIDATE / SPEECH_ACTIVE / SILENCE_CANDIDATE (PRD §6.4 고정).
  - speech evidence: 어떤 class_scores 키/조합을 speech 신호로 쓸지(YAMNet "Speech" 계열). 근거 명시.
  - 히스테리시스: 시작/종료 임계 분리(enter>exit), 진동(chattering) 방지 갭.
  - 후보 유지시간/종료후보 조건: hold_steps(예: candidate_hold, silence_hangover)를 hop(0.48s) 단위 표로.
  - 세그먼트 경계 산출: start_ts/end_ts를 lookback/lookahead로 어떻게 정하는지. **모든 ts는 stream_ts 단일 timebase**(초). 프레임 ts는 sed_score.stream_ts 사용.
  - 파라미터는 detect처럼 Config 구조체(+기본값)로 노출(YAML은 이번 범위 밖, 코드 기본값이면 충분).

승인받은 (A)(B)(C)를 decisions.md에 GD-xxx로 남긴다(다음 번호부터). 기존 결정 변경 시 조용히 고치지 말고 Superseded.

## 3) 구현 (승인 후)
- 새 패키지 `go_port/internal/speech/`:
  - `config.go`   — SpeechFsmConfig(+DefaultSpeechFsmConfig)
  - `fsm.go`      — 순수 FSM 코어(입력: 프레임별 speech signal + stream_ts, 출력: SegmentCmd 발생 이벤트). detect/state.go 관용구 참조. 부작용 없는 순수 로직으로, 단위 테스트 용이하게.
  - `stage.go`    — RunStage(ctx, in <-sed_score, out segment_cmd 큐, cfg): sed_score 소비 → fsm 구동 → segment_cmd put_nowait(DropNew). context 취소로 종료.
- internal/msg: SegmentCmd 타입 + NewSegmentCmd 생성자(정규화).
- fan-out((A) 승인안) 배선: detect parity를 깨지 않도록 최소 침습으로. 필요 시 internal/rt 또는 cmd 레벨에서 tee.
- cmd/acu-sed-smoke: Speech FSM 스테이지를 **옵션 플래그**로 추가(기본 off 권장), segment_cmd 발행 수를 요약에 집계. 기존 detect 경로 동작/집계는 불변.

## 4) 테스트 (골든 아님 — 합성 시나리오)
- fsm_test.go: 합성 sed_score 시퀀스로 전 상태전이 커버:
  IDLE→CANDIDATE→ACTIVE(정상 발화), CANDIDATE에서 조기 탈락(false trigger), ACTIVE→SILENCE_CANDIDATE→종료(세그먼트 명령 1건 발생), 짧은 끊김에서 hangover로 재활성(세그먼트 분할 방지), 경계 ts(lookback/lookahead) 정확성.
- stage_test.go: RunStage가 non-blocking·context 취소로 깔끔히 종료, segment_cmd_queue full 시 DropNew + QUEUE_FULL SystemEvent 관측(rt 계약), goroutine 누수 없음.
- fan-out 회귀: detect 기존 골든 테스트가 여전히 green인지 확인(parity 불변 증명).

## 5) 검증 게이트 (변경 전/후 필수, 전부 green)
```
cd go_port
go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...
```
(선택) `-tags onnx` / `-tags live` / `-tags 'onnx live'` 빌드가 깨지지 않는지도 확인.

## 6) 기록 (완료 시) — CLAUDE.md "작업 기록·커밋·프롬프트 규칙" 준수
- docs/decisions.md: (A)(B)(C) 결정을 GD-xxx로 추가(현재 최신 번호 다음부터, 기존 변경 시 Superseded).
- **docs/history/NNN_speech_fsm.md** 신규 생성(자기완결형): `NNN`=`ls docs/history/`의 기존 최댓값+1(없으면 001). 내용 = 한 일 / 변경 파일 / 검증(게이트·테스트 결과) / 결정(GD 링크) / 알려진 한계 / 다음.
- docs/impl_history.md: **인덱스/현황표만** 갱신 — 한 줄 요약 + 위 history 파일 링크 + 상태표 행. 상세 본문은 여기 쌓지 말 것.
- Python/src/ 는 절대 건드리지 않는다.

## 7) 커밋 (슬라이스) — CLAUDE.md 규칙
- 작업을 논리 슬라이스로 커밋한다(무관 변경 뭉친 대형 단일 커밋 지양). 각 슬라이스는 그 자체로 게이트 green인 자족 상태.
- **생성한 docs/history/NNN_*.md + impl_history 인덱스 갱신을 커밋에 포함**한다(문서만 별도 슬라이스로 두어도 됨).
- 이 작업과 무관한 미추적/기존 파일은 스테이징하지 않는다. 커밋 후 해시를 보고한다.

## 절대 규칙 재확인
- Python/src/ 참조 전용, 수정 금지. Go는 go_port/에만.
- 큐 정책 유지: segment_cmd=DROP_NEW(+full시 SystemEvent), sed_score=DROP_OLD.
- 모든 timestamp는 stream_ts 단일 timebase(초).
- 강제 종료 금지, context 전파로 graceful shutdown. 예외는 crash 대신 system event로.
- 불확실한 스코프/계약 결정은 진행 전 나에게 확인(특히 §2 (A) fan-out).
````
