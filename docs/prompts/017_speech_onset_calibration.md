아래 코드블록 하나를 VS Code Claude Code에 그대로 붙여넣으면 된다. (콜드 스타트 전제 자기완결형)

````text
# 작업: 실기 발화 onset 미탐 진단 + 근거 기반 임계값 캘리브레이션 (human_speech)

너는 PyToGo 리포에서 콜드 스타트로 시작한다. 대화 기억에 의존하지 말고, SSoT는 리포 안의 문서·코드다.

**배경**: 실기 마이크 검증에서 **실제 발화인데 detect human_speech FSM이 시작(ONSET)조차 못 하는 미탐**이 꽤 발생한다
(사용자 보고, 2026-07-22). 사용자는 YAMNet 성능을 의심하지만, 유력한 대안 가설이 둘 더 있다:
  (a) **임계값 과상향** — GD-067에서 과다 트리거를 잡으려 onset 0.35→0.60으로 올렸는데, 실환경 YAMNet Speech 점수가
      0.4~0.55에 몰려 있으면 모델이 아니라 문턱이 문제다.
  (b) **레벨 게이트** — `level_gate.min_rms_db_for_onset: -55` 이하면 점수와 무관하게 ONSET이 차단된다. 마이크가 멀거나
      게인이 낮으면 여기서 막힌다.
이 작업은 **추측을 실측으로 가리고**(분포+레벨), 그 근거로만 임계값을 움직인다. 도구는 전부 준비돼 있다(013 분포 모드·스윕·기준선).

## 0) 먼저 읽어 오리엔트
- docs/handoff.md, CLAUDE.md ← 현재 상태·절대 규칙·게이트·기록 규칙
- docs/decisions.md ← 최신 GD 확인(현재 GD-072까지 → 다음 GD-073부터). ★GD-067(onset 0.35→0.60의 경위 — 이번에 일부 되돌릴 수 있음, Superseded 여부 판단)★, GD-069(기준선 규율), GD-071/072
- docs/history/013_eval_harness.md ← distribution 모드(클래스별 raw 백분위, 모델 데코레이터로 전체 class_scores)
- go_port/cmd/acu-sed-eval/main.go ← `distribution --manifest m.yaml [--top 40]` 사용법
- go_port/configs/event_detection.yaml ← human_speech 클래스들(onset 0.60/active 0.75) + `level_gate:` 섹션
- go_port/testdata/eval/{seed_clips,speech_clips}.yaml ← 기준선(오탐 감시용으로 재사용)

## 1) ★사람 개입 게이트 — 클립이 없으면 여기서 멈추고 요청★
- 진단 소재: `go_port/testdata/eval/clips/missed/` 에 사용자가 녹음한 wav가 있는지 확인(포맷 무관 — 48k 스테레오도 OK, GD-068 적응).
- **없으면 구현을 시작하지 말고**, 사용자에게 다음 녹음을 요청하고 대기하라:
  - `missed_NN.wav` 4~8개: 미탐이 났던 방식의 발화(평소 거리·톤·짧은 발화 포함, 각 3~8초)
  - `control_NN.wav` 2~3개: 또렷하고 가까운 발화(대조군)
  - 가능하면 `ambient_NN.wav` 1~2개: 무발화 배경음(오탐 검증 보조)
  - 녹음 예: QuickTime 또는 `sox -d -c 1 missed_01.wav trim 0 6`. 저장 위치 고정(위 디렉터리, gitignore 자산).

## 2) 진단 (코드 변경 없이 측정만 — 결과를 표로 보고 후 3)으로)
1. missed/control 클립 매니페스트 작성 → `acu-sed-eval distribution`으로 **Speech·Conversation·Narration 등 evidence 라벨의
   raw 백분위(p50/p90/p95/max)**를 클립군별로 뽑는다.
2. **레벨 확인**: 같은 클립의 `rms_dbfs` 분포(sed_score에 이미 있음 — evaluate 실행 JSONL 또는 분포 도구 확장 최소로)를
   `min_rms_db_for_onset(-55)`·`weight_lmin/lmax(-65/-35)`와 대조. 특히 missed 클립이 -50dB 아래면 (b) 가설 유력.
3. **판정표**(보고 후 승인받고 진행):
   | 소견 | 진단 | 다음 |
   |---|---|---|
   | missed에서 Speech p90이 0.40~0.58, 레벨 정상(> -45dB) | (a) 임계값 과상향 | 3-A |
   | missed 레벨이 -50dB 이하(점수도 눌림) | (b) 레벨(마이크 게인/거리) | 3-B |
   | control조차 p90 < 0.30 | (c) 진짜 모델 한계 | 3-C |
   | 혼합 | 해당 조합 | 조합 대응 |

## 3) 대응 (판정에 따라 — 승인 후)
- **3-A (임계값)**: `acu-sed-eval sweep`으로 human_speech onset(예: 0.40~0.60 그리드, active는 onset+0.15 연동) 탐색.
  판단 기준: missed 클립들에서 class_event 발생(미탐 해소) + 시드 12클립·speech 6클립·ambient 오탐 불변/0.
  채택값을 YAML 반영(GD-067 관련값 변경이므로 새 GD에서 GD-067 부분 Supersede 명시). 기준선 재생성 + diff 리뷰.
  ※ onset을 내리면 ASR 과다 트리거(GD-067의 원래 문제)가 돌아올 수 있다 — ambient/일상음 오탐 결과를 근거로 균형점을 잡고,
    부족하면 "onset은 낮추되 ASR 트리거는 ACTIVE만 받기" 같은 대안도 **제안**(구현은 승인 후).
- **3-B (레벨)**: 코드/설정 변경보다 **운영 지침**이 먼저다(마이크 게인/거리 조정, acu-run 문서화). 필요 시에만
  `min_rms_db_for_onset` 완화를 검토(오탐 트레이드오프 명시, 시드 기준선 게이트).
- **3-C (모델 한계)**: 증거(분포 수치)를 history에 기록하고 **임계값을 억지로 내리지 마라**(오탐 폭증).
  후속 옵션 제안만: evidence 라벨 확장(예: "Male speech"/"Female speech"/"Child speech" 등 YAMNet 인접 라벨 —
  class map 확인), 캡처 게인 정규화, (장기) SED 모델 교체. 각각 트레이드오프와 함께.

## 4) 검증 게이트 (변경이 있었던 경우, 전부 green)
```
cd go_port
go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...
# 기준선: seed 12 + speech 6 (의도 변경만 diff, 조용히 덮어쓰기 금지)
```
임계값 변경 시 실기 재검증은 사용자 몫(마이크) — 보고서에 "사용자 확인 필요" 항목으로 명시.

## 5) 기록 — CLAUDE.md 규칙
- decisions.md GD-073~ (진단 결과·채택 근거·GD-067 Supersede 여부 포함, 요약표+상세).
- **docs/history/017_speech_onset_calibration.md** 신규: 클립군별 분포 표 / 레벨 표 / 판정 / 채택값(또는 3-C 증거) / 한계 / 다음.
- impl_history 인덱스 + handoff "현재 상태" 갱신. (Review_Improve는 이 작업이 P6 후속 실무라 §3에 한 줄이면 충분.)
- Python/src/ 불변. 클립은 gitignore 자산(매니페스트만 커밋).

## 6) 커밋 (슬라이스)
- ①진단(매니페스트+분포/레벨 결과 — 문서), ②(있다면) 임계값 변경+YAML+기준선, ③기록. 각각 게이트 green 자족.
- 무관 파일 미스테이징. 커밋 후 해시 보고.

## 절대 규칙 재확인
- **측정 전에 임계값을 움직이지 마라.** 판정표 보고 → 사용자 승인 → 대응. 3-C면 값 변경 없이 증거 기록만.
- detect 코어/parity/골든 불변. 기준선 규율(GD-069). 기본 빌드 CGO-free. 과설계 금지(분포 도구 확장은 rms 관측 최소한만).
- 클립이 없으면 1)에서 멈추고 사용자에게 녹음 요청(대신 만들어내지 말 것 — 합성 클립은 이 진단에 무효다).
````
