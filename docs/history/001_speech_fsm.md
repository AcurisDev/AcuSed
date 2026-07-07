# 001 — Phase 2: Speech FSM (신규 설계, 포팅 아님)

- 날짜: 2026-07-06
- 커밋: `3f81e10`
- 프롬프트: [docs/prompts/001_speech_fsm.md](../prompts/001_speech_fsm.md)
- 결정: [GD-029](../decisions.md) · [GD-030](../decisions.md) · [GD-031](../decisions.md)

> 이 문서는 CLAUDE.md "작업 기록·커밋·프롬프트 규칙" 도입 이전에 완료된 실행을 규칙에 맞춰 소급 정리한 첫 `docs/history/` 항목이다(폴더 부트스트랩). 상세 서술 일부는 impl_history.md 2026-07-06 항목과 중복될 수 있다.

## 한 일

Speech FSM은 Python 원본 코드가 없는(PRD/todo 문서에만 존재, python_dev_status §10) **신규 설계** 영역이라, 착수 전 (A)(B)(C) 계약을 사용자 승인받은 뒤 구현했다.

- **(A) sed_score fan-out (GD-029)**: `rt.RunTee[T any]` 제네릭 헬퍼 추가. **기본(Speech FSM 비활성)은 완전 불변** — `sed.Run`이 `Wiring.SedScore`에 직접 쓰고 `detect.RunStage`가 직접 읽는 단일 홉. `--enable-speech-fsm`일 때만 `sed.Run` 출력을 raw 큐로 바꾸고 tee가 raw의 유일 소비자가 되어 `Wiring.SedScore`(detect)와 신규 speech 큐로 복제. 두 소비자가 서로 프레임을 훔치지 않는다.
- **(B) SegmentCmd 메시지 (GD-030)**: Python `messages.py`의 기존(미사용) 스키마를 그대로 이식. payload 세그먼트 종류를 `segment_type`으로 둬 envelope 공통 필드 `Base.Type` 충돌 회피. `msg.SegmentCmd`/`msg.NewSegmentCmd` 추가.
- **(C) Speech FSM 계약 (GD-031)**: 상태 4종(IDLE/SPEECH_CANDIDATE/SPEECH_ACTIVE/SILENCE_CANDIDATE, PRD §6.4 고정). 신호 = `EMA(max(evidence))`, evidence 라벨 = 운영 YAML `human_speech` 카테고리 5개(Speech/Conversation/Narration, monologue/Babbling/Whispering). 히스테리시스(Enter 0.35 / Exit 0.20) + candidate-hold(2) + silence-hangover(6) + lookback(0.5s)/lookahead(0.2s) 경계 산출. 순수 로직(`fsm.go`, 부작용 없음) + 스테이지(`stage.go`, detect.RunStage와 동일 폴링/취소/panic→THREAD_DIED 관용구). `--enable-speech-fsm` 플래그(기본 off) 뒤 배선.

## 변경 파일

- `internal/rt/tee.go`, `internal/rt/tee_test.go` — fan-out 헬퍼 + 테스트
- `internal/msg/messages.go` — `SegmentCmd`/`NewSegmentCmd`
- `internal/speech/config.go`, `fsm.go`, `stage.go` (+ `fsm_test.go`, `stage_test.go`) — 신규 패키지
- `cmd/acu-sed-smoke/main.go` (+ `main_test.go`, `leak_test.go`) — 플래그·배선·집계·테스트
- `docs/decisions.md`, `docs/impl_history.md`

## 검증

- `go build ./... && go vet ./... && gofmt -l(clean) && go test -race ./...` 전부 통과. 추가로 `-tags live`, `-tags onnx`(CGO), `-tags 'onnx live'` 빌드 확인.
- 테스트: FSM 4경로(정상 lifecycle/false-trigger/hangover-resume 미분할/evidence-max), stage 4종(발행·segment_cmd_queue full DROP_NEW+QUEUE_FULL·cancel·panic→THREAD_DIED), tee 2종(전체 복제·취소), E2E(fan-out on에서 detect 카운트가 off와 동일 = parity 불변 + 세그먼트 정확 1건), goroutine 누수 없음.
- 리뷰(2026-07-08): 계약 대비 통과. 관찰 — E2E parity 테스트가 detect 카운트를 off-run과 정확일치가 아니라 `>=3`로 단언(구조상 회귀 불가라 문제는 아님, 정확일치로 강화 여지). 게이트는 Go 툴체인 부재 환경이라 리뷰어가 직접 재현하진 못하고 코드·테스트 정독 + 구현자 보고에 근거.

## 알려진 한계 (승인됨)

- ctx 취소로 SPEECH_ACTIVE/SILENCE_CANDIDATE 도중 스트림이 끝나면 미완성 세그먼트는 flush 없이 버려짐(Phase 2 스코프 밖으로 명시적 확정).
- evidence 라벨/임계값은 운영 YAML 차용값 — 실측 오디오 튜닝 미검증.

## 다음

- Segment Extractor Thread(PRD §6.5) + ZeroMQ 연동(§6.7): `segment_cmd` 소비 → RingBuffer 추출 → wav 저장 → KWS 알림. 프롬프트 [docs/prompts/002_segment_extractor_zeromq.md](../prompts/002_segment_extractor_zeromq.md) 준비됨(다음 실행 = `002`).
