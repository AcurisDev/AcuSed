# 테스트 계획 (Test Plan)

Go 포팅(저장소 루트 모듈, 예전 `go_port/` — GD-094)의 테스트 전략. 이 프로젝트는 일반 앱이 아니라 **포팅**이므로 최우선 목표는 "새 코드가 잘 도는가"가 아니라 **"Python 원본과 동등한가(parity)"** 이다.

- 설계 근거: [go_porting_plan.md](go_porting_plan.md) (§5 parity 전략을 확장)
- 실제 구현 계약: [python_dev_status.md](python_dev_status.md)
- 골든 출력원: `Python/src/scripts/smoke_phase4_event_detection.py`, `smoke_phase3_file_sed_onnx.py` (conda `py310`에서 실행)

---

## 1. 테스트 피라미드 (이 프로젝트 버전)

```
        /   E2E    \        파일 리플레이 → 이벤트 시퀀스 (few)
       /  Parity    \       Python 골든 대조 (핵심, 중간 수)
      / Concurrency  \      -race, 드롭/종료 (some)
     /   Unit tests   \     패키지별 순수 로직 (many, fast)
```

일반 피라미드와 다른 점: **Parity 레이어가 별도로 존재**하고 가장 중요하다. 단위 테스트가 통과해도 Python과 전이가 다르면 포팅 실패다.

---

## 2. 테스트 레이어

### L1. 단위 테스트 (패키지별, stdlib `testing` + 테이블 주도)
- 순수 로직 우선. 외부 의존 없는 것부터.
- Go 표준 `testing` + 테이블 테스트. 서드파티 assert 라이브러리는 지양(표준으로 충분).

### L2. Parity 테스트 (골든 fixture 대조) — 최우선
- Python 결정적 실행 결과(메시지 시퀀스 JSON)를 `testdata/`에 fixture로 저장.
- Go 결과와 대조. **판정 기준**: (1) FSM 상태전이 시퀀스·프레임 동등, (2) 수치 허용오차 `score ±1e-4`.
- 담당: `parity-verifier` 에이전트.

### L3. 동시성 테스트 (`go test -race`)
- goroutine 누수, 데이터 경쟁, 채널 소유권, 드롭 정책, `context` 취소로 graceful shutdown.

### L4. 통합/E2E
- 파일 리플레이 소스 → RingBuffer → SED(Dummy 또는 ONNX) → detect → 이벤트 출력. 파이프라인 기동·종료·드롭 관측.

---

## 3. 컴포넌트별 테스트 매트릭스

| 컴포넌트 | 패키지 | 주 테스트 유형 | 핵심 케이스 |
|---|---|---|---|
| Drop 큐 | `rt` | 단위 + 동시성 | DROP_OLD가 최신 유지, DROP_NEW가 신규 드롭, full 시 non-blocking(절대 block 안 함), 드롭 카운터 증가, segment_cmd full→SystemEvent, 다중 goroutine 동시 put/get race |
| RingBuffer | `audio` | 단위 + property | append 후 read 동일, wrap 경계, overwrite(용량 초과 write는 마지막 capacity만), read_range partial/None 규칙, ts↔샘플 반올림, 반환 배열이 복사본(리더 격리) |
| Event Detection | `detect` | **Parity(최중요)** + 단위 | EMA·peak-hold 수치, 각 FSM 전이(IDLE→ONSET→ACTIVE→DECAY, 히스테리시스, hold/latch), aggregate 상승즉시·하강hold, 카테고리 MAX·간 SUM, subpattern bonus/cooccur/repeat/level gate/residual/sustained/soft/emergency confirm 각각 on/off, YAML defaults deep-merge |
| 메시지 | `msg` | 단위 | normalize가 없을 때만 채움(호출자 우선), snake_case json 라운드트립, 실제 발행 타입(yamnet_scores 포함, severity_change의 repeat_categories 포함) |
| SED 루프 | `sed` | 단위 + 통합 | sliding window 진행, 뒤처짐 시 resync(oldest로), window 미확보 시 대기, lag 계산, score_ts window_end/mid, max_windows 종료 |
| SedModel/ONNX | `sed`, `sed/onnx` | 단위 + Parity | DummyModel 배선, ONNX 출력 rank 정규화·max/mean 집계, pad/trim, class map CSV 파싱, Python predict와 class_scores 대조 |
| 런타임/종료 | `rt` | 동시성 + 통합 | build wiring, `context` cancel→전 goroutine 종료→WaitGroup 합류, panic→THREAD_DIED 이벤트(프로세스 유지), 강제종료 없음 |
| 오디오 입력 | `audio` | 단위 | 파일 리플레이 소스가 (pcm, stream_ts) 정확히 공급, backoff retry·AUDIO_FATAL(mock 소스로) |

---

## 4. 우선순위 & 마일스톤 연동

[go_porting_plan.md](go_porting_plan.md) §4의 M1~M7과 짝을 이룬다. **각 마일스톤은 테스트 통과가 완료 조건.**

| 마일스톤 | 필수 테스트 게이트 |
|---|---|
| M1 rt(큐) | L1 큐 단위 + L3 race |
| M2 RingBuffer | L1 단위 + property(경계/wrap) |
| M3 **detect** | **L2 parity 골든(`tools/golden`, detect 시나리오)** ← 가장 엄격, 여기서 막히면 진행 금지 |
| M4 msg + sed loop | L1 단위 + 결정적 fake audio 통합 |
| M5 wiring + 종료 | L3 race + L4 기동/종료 |
| M6 onnx | L2 parity 골든(smoke_phase3_file) |
| M7 러너 | L4 end-to-end 재현 |

---

## 5. 골든 fixture 생성 파이프라인

1. **입력 고정**: 결정적 시나리오(합성 score 시퀀스, 또는 지정 wav 파일). 랜덤/실시간 요소 배제.
2. **생성기 실행 (detect, 구현됨)**: `python3 tools/golden/gen_detect_golden.py` — Python 원본을 **import만** 하여(원본 불변) `EventDetector.process_scores`를 프레임별로 돌려 덤프. smoke_phase4 시나리오에서 착안했으나 smoke 스크립트 자체는 assert/print라 골든 덤퍼가 아니다. Python 3.10 + numpy 면 어디서든 동일 재현(로컬은 conda `py310` 권장). 상세: [../tools/golden/README.md](../tools/golden/README.md).
3. **저장**: `testdata/detect/<scenario>/{config.json, input.jsonl, expected.jsonl}` + `manifest.json`. `expected.jsonl` 한 줄 = 한 프레임(class_transitions + severity_transition + snapshot).
4. **Go 대조**: 동일 입력을 Go에 넣어 출력 → 상태전이 시퀀스·프레임 일치 + 수치 허용오차(±1e-4) 검사. `snapshot.aggregate_score`가 주 신호.
5. **SED+ONNX 골든(M6, 이후)**: `smoke_phase3_file_sed_onnx.py`(wav+모델)용 별도 생성기를 M6에서 추가.
5. **회귀 고정**: fixture는 커밋해 회귀 방지. Python이 바뀌면(원칙상 안 바뀜) 재생성.

> 주의: Python 원본은 수정 금지. fixture 생성용 덤프가 필요하면 원본을 건드리지 말고 **별도 러너 스크립트**(원본을 import만)로 뽑는다.

---

## 6. 커버리지 목표

- **`detect`, `rt`, `audio`(순수 로직)**: 라인 90%+ 및 **분기(전이) 커버리지 중시**. 모든 FSM 전이 경로가 최소 1개 테스트로 커버.
- **`sed`, `msg`**: 80%+.
- **`sed/onnx`, 오디오 캡처**: 스모크 수준(HW/런타임 의존이라 목표 낮게). Dummy/mock로 로직 경로만.
- 커버리지 수치보다 **parity 통과와 전이 경로 커버가 우선**. 단순 getter/생성자에 테스트 낭비 금지.

---

## 7. 도구 & 실행

- 기본: `go test ./...`, 경쟁 검사 `go test -race ./...`, 커버리지 `go test -cover ./...`.
- 사전 승인됨(.claude/settings.json): `go build ./...`, `go test ./...`, `go vet ./...`.
- 벤치: 실시간 경로(RingBuffer, drop 큐, detect step)는 `testing.B`로 회귀 감시(선택).
- CI(도입 시): `go vet` + `go test -race -cover` + 크로스 빌드(`GOOS=linux GOARCH=amd64,arm64 go build ./...`)를 게이트로.

---

## 8. 커버 vs 스킵

**반드시 커버**: 실시간 정책(non-blocking+drop), FSM 상태전이 전 경로, RingBuffer 경계/overwrite, ts↔샘플 반올림, graceful shutdown, 메시지 계약, Python parity.

**스킵**: 단순 getter/생성자, 서드파티/런타임 내부(onnxruntime 자체), 일회성 스크립트, 미구현 영역(Speech FSM/Segment/ZeroMQ/RKNN/ASR — 착수 시 별도 계획).

---

## 9. 현재 갭 & 리스크

- **골든 fixture 아직 없음** → M3 착수 전 생성 파이프라인(§5)부터 세팅 필요. onnxruntime 설치된 py310 환경 확보가 선결.
- **parity 최대 리스크**: 부동소수 연산 순서(EMA/peak-hold/contrib), ts↔샘플 반올림, DROP_OLD 원자성, YAML defaults 병합 → 이 4개는 전용 단위 테스트로 조기 고정.
- **ONNX Go 바인딩 미결정**(plan §6) → 결정 전까지 `sed/onnx` parity는 DummyModel로 파이프라인만 검증.
- **비결정성 원천 차단**: 테스트에서 wall-clock·실시간 sleep 의존 최소화. stream_ts는 샘플 기반으로 주입해 재현성 확보.
