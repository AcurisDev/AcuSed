아래 코드블록 하나를 VS Code Claude Code에 그대로 붙여넣으면 된다. (콜드 스타트 전제 자기완결형)

````text
# 작업: speech 경로 품질 결함 2종 — ①speech_weak_cut 해소(튜닝) + ②ASR 연속 발화 재트리거

너는 PyToGo 리포에서 콜드 스타트로 시작한다. 대화 기억에 의존하지 말고, SSoT는 리포 안의 문서·코드다.
이 작업은 실측으로 확인·잠금된 **동작 결함 2건**을 해소한다. 015까지로 도구가 완비됐다(YAML 런타임 설정 + eval 하네스)
— 재빌드 없이 튜닝하고, 전후를 기준선으로 증명한다.

## 0) 먼저 읽어 오리엔트 (이 순서)
- docs/handoff.md, CLAUDE.md ← 현재 상태·절대 규칙·게이트·기록 규칙
- docs/Review_Improve.md ← §3 로드맵(미배정 후보 "TriggerActive 재트리거 갭" = 이 작업 ②)
- docs/history/015_runtime_yaml.md ← ★결함 ①의 발견 경위 정독★: detect가 발화로 잡는 10건 중 1건을 speech FSM이 못 자름
  (EMA가 enter(0.35)를 넘은 뒤 candidate_hold 2스텝을 채우기 전에 떨어져 CANDIDATE→IDLE). 기준선 `speech_weak_cut`=0으로 **잠가만** 둠.
  + ★P2 재정의★: detect는 `max(EMA, peak_hold)`, speech FSM은 **EMA만** 본다 — 신호 자체가 다르다.
- docs/decisions.md ← 최신 GD 확인(현재 GD-071까지 → 다음 GD-072부터). GD-031(Speech FSM 계약)·GD-051(ASR 상태기계, TriggerActive=optional)·GD-069(기준선 규율)·GD-071(YAML 외부화)
- 결함 ② 코드 근거:
  - go_port/internal/asr/stage.go:23,89 ← `StageParams.TriggerActive func() bool`(선택). **재진입 경로가 이것에 의존**:
    쿨다운 후 큐가 비어 있어도 ClassFSM이 아직 ACTIVE면 링 최신 지점으로 재수집. **nil이면 이 경로가 죽어**
    연속 발화 시 ASR이 첫 결과 후 다시 안 돈다(트리거 class_event는 발화 시작에만 나오므로).
  - go_port/internal/app/pipeline.go:255~ ← asr.StageParams 배선부. TriggerActive **미설정**(이게 갭).
  - go_port/internal/detect/stage.go:87~100 ← class_event 발행 + AsrTrigger forward 지점(트리거 카테고리 상태 관찰 소스).
- 튜닝 도구:
  - go_port/testdata/eval/speech_clips.yaml + tools/eval/gen_speech_clips.py ← 발화 클립 기준선(weak_cut 포함)·생성기
  - cmd/acu-sed-eval ← evaluate/sweep/분포 모드(GD-069). 기준선 재생성은 `--write-baseline` + diff 리뷰(조용히 덮어쓰기 금지)
  - go_port/configs/event_detection.yaml `speech_fsm:`/`asr:` 섹션 ← 재빌드 없는 튜닝 지점(GD-071)

## 1) 이 작업의 성격
- ①은 **설정 튜닝**(코드 변경 없이 YAML+기준선), ②는 **기존 훅의 배선**(stage 로직은 이미 지원, GD-051). 둘 다 detect 코어/parity 불변.
- 기준선 규율(GD-069): 의도한 변경으로 기준선이 바뀌면 `--write-baseline` 재생성 + **diff를 리뷰해 승인 기록**(history에 전후 표).

## 2) ★착수 전 확정할 계약 (설계표로 제시·승인 후 진행)★

(A) 결함① speech_weak_cut — 튜닝 방침.
  - **1차: 설정만으로**(권장) — 하네스 sweep으로 `speech_fsm` 파라미터 탐색: `candidate_hold_steps`(2→1?), `enter_threshold`(0.35→0.30?),
    `ema_alpha`(0.25→0.35? 빠른 추종), `exit_threshold` 조합. 대상: speech_clips 전체(+시드 비발화 클립 오탐 감시 — 세그먼트가 비발화에서 생기면 안 됨).
  - 판단 기준을 표로: weak_cut 클립에서 세그먼트 ≥1 확보 + 기존 발화 클립 세그먼트 수 유지 + 비발화 클립 세그먼트 0 유지.
  - **2차(1차로 안 되면, 별도 승인)**: speech FSM 신호를 detect처럼 `max(EMA, peak_hold)`로 바꾸는 코드 변경 — GD-031 계약 변경이라
    **이번 스코프에서는 제안만** 하고 착수하지 않는다(과설계 금지).
  - 채택값은 YAML `speech_fsm:` 섹션에 반영 + 주석으로 근거(sweep 결과 수치) 기록.

(B) 결함② ASR 재트리거 — TriggerActive 배선 방식.
  - 옵션 비교 후 택1(권장: b):
    a. detect 스테이지가 트리거 카테고리 상태를 노출(Detector 스냅샷 API) — detect 코어에 손대는 표면이 넓다.
    b. **app 레벨 관찰**: `collectEvent` 경로에서 트리거 카테고리의 `ClassEvent`를 관찰해 `atomic.Bool` 갱신
       (NewState가 ONSET/ACTIVE→true, DECAY/IDLE→false), `TriggerActive: func() bool { return b.Load() }`로 주입.
       detect 코어·큐 계약 불변, 소비자 추가 없음(이미 흐르는 event_output 관찰만). 동시성은 atomic으로.
  - EnableAsr일 때만 활성. Python 원본 `get_trigger_active` 의미(ClassFSM ACTIVE 여부)와의 대응을 명시.
  - **검증 클립**: `gen_speech_clips.py`에 **연속 다발화 클립**(cooldown(1.0s)보다 긴 연속 발화, 발화 사이 무음이 hangover보다 짧음) 추가
    → 현재 동작(asr_results=1)을 먼저 실측·기록한 뒤, 배선 후 ≥2가 됨을 기준선으로 증명(전후 diff가 곧 결함 수정 증거).

(B-2) ★사용자 요구: 연속 발화의 인식 **커버리지 갭 최소화**★ (재트리거 배선 후 이어서)
  - 배선만으로는 인식 사이에 공백이 남을 수 있다: PROCESSING 종료 → cooldown(1.0s) 대기 → 재진입은
    `BeginReentryFromRing(now - lookback 1.5s)`라 **lookback이 cooldown 공백을 되돌려 읽는다** — 이론상
    lookback(1.5) > cooldown(1.0)이면 오디오 커버리지 갭은 없어야 하나, collect/tail 타이밍에 따라 실제는 다를 수 있다.
  - **측정**: 연속 다발화 클립에서 asr_result들의 `[segment_start_ts, segment_end_ts]` 합집합 vs 실제 발화 구간을 비교해
    **미커버 구간(초)·중복 구간(초)**을 수치로 뽑는다(하네스 또는 JSONL 후처리 — 최소 구현, 과설계 금지).
  - **튜닝**: 갭이 있으면 YAML `asr:` 노브로 조인다 — `cooldown_seconds` ↓(예: 1.0→0.3~0.5) 및/또는 `lookback_seconds` 확인.
    트레이드오프 명시: cooldown을 줄이면 인식 빈도·CPU가 늘고, lookback>cooldown이면 같은 오디오가 **중복 인식**될 수 있다
    (KWS 분류라 중복은 대체로 무해하나 소비자 중복 처리 고려). 채택값과 근거(측정 수치)를 YAML 주석+history에 기록.
  - 목표(기준선으로 고정): 연속 발화 클립에서 **미커버 구간 ≈ 0**(발화 중 놓치는 오디오 없음), 중복은 허용 한도 명시.

(C) 기준선 갱신 범위.
  - ①로 speech_clips.yaml(세그먼트 수), ②로 신규 클립 항목이 바뀐다. 시드(비발화) 기준선은 **불변이어야 함**(변하면 회귀).
  - 재생성은 항목별로 의도 명시 + history에 전후 표.

승인받은 (A)~(C)를 decisions.md에 GD-072부터 추가(요약표+상세 둘 다).

## 3) 구현 (승인 후)
1. (B-검증클립) 연속 다발화 클립 생성기 확장 → 현재 asr_results=1 실측 고정(결함 재현 기준선).
2. (A) sweep 실행 → 결과표 → 값 채택 → YAML 반영 → speech_clips 기준선 재생성(diff 리뷰). 비발화 오탐 0 확인.
3. (B) app에 atomic 관찰 + TriggerActive 주입(EnableAsr 시). 연속 다발화 클립 기준선 재생성(≥2 증명).
4. 전체 게이트 + 시드 기준선 불변 확인.

## 4) 테스트 (tag-free, -race)
- (B) 단위: 합성 ClassEvent 시퀀스로 atomic 상태 전이(ONSET→true, IDLE→false), EnableAsr=false면 비활성.
  파이프라인 테스트: 연속 트리거 시나리오에서 asr_results ≥2(현재는 1 — 테스트가 결함을 먼저 재현하고 수정을 증명하는 순서 권장).
- (A)는 코드 변경이 없으므로 하네스 기준선이 곧 테스트. sweep 결과표는 history에.
- 기존 speech/asr/app/detect 테스트·골든 전부 green. -tags onnx/live/zmq 빌드 불변.

## 5) 검증 게이트 (변경 전/후 필수, 전부 green)
```
cd go_port
go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...
# 하네스(자산 있으면): evaluate --manifest testdata/eval/seed_clips.yaml → 불변 PASS
#                     evaluate --manifest testdata/eval/speech_clips.yaml → 의도 변경만 diff
```

## 6) 기록 — CLAUDE.md 규칙
- decisions.md GD-072~. **docs/history/016_speech_quality.md** 신규(전후 표: weak_cut 세그먼트 0→N, 연속발화 asr_results 1→N 포함).
- impl_history 인덱스 + handoff "현재 상태" 갱신 + **Review_Improve §3 로드맵 갱신**(미배정 후보 해소 표시, 남은 것=P4 조건부·크로스컴파일·RKNN).
- Python/src/ 불변.

## 7) 커밋 (슬라이스)
- 논리 슬라이스(①재현 클립+기준선(결함 실측), ②sweep 채택+YAML+기준선, ③TriggerActive 배선+테스트+기준선, ④문서). 각각 게이트 green 자족.
- history 016 + 인덱스 + handoff + Review_Improve 갱신 포함. 무관 파일 미스테이징. 커밋 후 해시 보고.

## 절대 규칙 재확인
- detect 코어/parity/골든 불변. speech FSM **코드**는 이번 스코프에서 불변(설정만) — 신호 변경(2차)은 제안까지만.
- 기준선 규율: 실측 후 고정, 의도 변경만 재생성+diff 리뷰, 조용히 덮어쓰기 금지. 비발화 시드 기준선은 불변이어야 한다.
- 기본 빌드 CGO-free. 과설계 금지. 불확실하면 진행 전 확인(특히 (A) 2차 코드 변경 여부·(B) 옵션 선택).
````
