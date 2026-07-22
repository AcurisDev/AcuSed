# 이벤트 분류·FSM 리뷰 및 개선 방향 (Review & Improvement Plan)

> 작성: 2026-07-13 (CPU 기준선 완성 + 실기 마이크 튜닝 착수 시점).
> 개정: 2026-07-20 — 코드 대조 결과 **P0(캡처 적응 경로 정합)** 신설, 프롬프트 번호 012~016으로 재매핑. P0은 handoff의 "미해결 최우선 결함"(리샘플러)과 동일 코드이며 **P1의 하드 선행**이다.
> 목적: SED의 핵심인 **이벤트 분류 + FSM 구성**의 전체 리뷰 결과와, 이후 Claude Code가 슬라이스로 실행할 **개선 방향의 정본**.
> 각 개선 항목은 CLAUDE.md "작업 기록·커밋·프롬프트 규칙"대로 별도 프롬프트(`docs/prompts/NNN_*.md`)로 잘라 진행한다.
> 원칙: **엔진 코어 로직(parity 잠김)은 건드리지 않는다** — 병목은 로직이 아니라 튜닝 인프라·설정 체계다.

---

## 1. 리뷰 요약 (현 설계 판단)

### 1.1 구조 (3층, `internal/detect`)

```
per-class:  raw score → EMA(α) + peak-hold(γ) → 4-state FSM (IDLE/ONSET/ACTIVE/DECAY)
             ├ 히스테리시스: onset>idle, active>decay 갭
             ├ hold: onset_hold_steps / decay_hold_steps(×silence scale)
             ├ latch: recent_latch_steps (조기 IDLE 복귀 방지)
             ├ level gate: min_rms_db_for_onset(-55) / silence(-60) / weight ramp(-65..-35)
             └ subpattern bonus: 동반 클래스 증거 가산 (예: 총성+폭발)
category:   클래스 중 best state = MAX by rank(ACTIVE 3 > DECAY 2 > ONSET 1 > IDLE 0)
             기여 = severity_weight × state_multiplier(IDLE 0 / ONSET 0.5 / ACTIVE 1.0 / DECAY 0.25)
             + repeat tracker(주기 패턴) + sustained escalation + soft_policy(cap) + cooccur latch
aggregate:  Σ(카테고리 기여) → severity FSM (NORMAL→ATTENTION(1.0)→WARNING(2.0)→EMERGENCY(3.0))
             상승 즉시 / 하강 hold_steps(6=2.88s) + down 임계 분리 / EMERGENCY confirm steps
```

- 운영 YAML: **35 카테고리, 522 클래스 매핑**(YAMNet 521 클래스의 도메인 분류). weight 0.5(음악)~2.8(비명·아동).
- Speech 분기: `internal/speech` FSM(컷팅 목적)이 detect와 **별도로** sed_score를 소비(GD-029 tee).

### 1.2 강점 (유지할 것)

| 항목 | 평가 |
|---|---|
| 전층 히스테리시스 + 상승즉시/하강hold 비대칭 | 안전 모니터링 요구(놓치지 않되 안정)와 정확히 부합. chattering 방지 견고 |
| EMA+peak-hold 이중 평활 | 지속음(사이렌)과 트랜지언트(총성) 모두 커버 |
| latch / level gate / subpattern / repeat / sustained / confirm | 도메인 지식이 메커니즘으로 잘 녹음. 과설계 아님 |
| 카테고리 내 MAX | 동일 카테고리 내 상관 클래스(Speech/Conversation/…) 중복 계상 방지 — 올바름 |
| weight 체계 | 비명·아동 2.8 최고, 음악 0.5. 단독 2.8 < EMERGENCY 3.0이라 반복/동반 증거 요구 — 의도적 설계 |
| 골든 parity(GD-009) | 포팅 정확성 잠김(±1e-4, 전이 프레임 일치). **개선 작업 시 절대 회귀 금지 게이트** |

### 1.3 약점 (개선 대상)

| # | 문제 | 증상/리스크 |
|---|---|---|
| **P0** | **캡처 적응 경로 결함(추가, 2026-07-20)** | ① `NewFileSourceFromWAV`가 sr≠16k를 **에러 반환**(GD-019) → P1 시드 클립(`sample_sound/`=48k·44.1k 2ch)을 **재생조차 못 함**. ② 리샘플러 안티앨리어싱 부실(`ResampleTaps` 32) — 48k→16k는 L=1·M=3이라 프로토타입 필터가 **총 32탭**뿐 → 10kHz가 6kHz로 -22dB 누출(torchaudio -45dB), `Hiss`/`White noise` 1.4배 부풀림. ③ 이 경로를 **어떤 골든도 통과하지 않는다**(16k 파일이면 `ident` 패스스루) |
| P1 | 튜닝 워크플로우 부재 | 마이크로 돌려보며 손으로 임계값 수정(GD-067) — 522클래스 스케일 불가, 재현·회귀 없음 |
| P2 | Speech 임계값 이원화 | detect human_speech(0.60/0.75, YAML)와 speech FSM(0.35/0.20, **코드**)이 같은 evidence를 다른 값으로 → 세그먼트는 잘리는데 ASR은 안 도는 비대칭 |
| P3 | Speech/ASR 설정 코드 고정 | speech·asr 튜닝마다 재빌드. YAML은 detect만 |
| P4 | 클래스별 설정 중복 | 카테고리 안 동일값 복붙(human_speech 5클래스 = 같은 5벌). 522클래스 유지보수 부담 |
| P5 | 상관 **카테고리 간** SUM 인플레이션 | 비명 1건 → scream(2.8)+crying(2.8)+children(2.8) 동시 ACTIVE = 8.4 → EMERGENCY(3.0) 단숨 관통 가능 |
| P6 | 점수 무캘리브레이션 | YAMNet 클래스별 점수 스케일 상이(0.3을 못 넘는 클래스 존재) — 고정 임계값의 한계 |

---

## 2. 개선 방향 (Claude Code 실행 지침)

> 공통 제약(모든 항목):
> - `Python/src/` 불변(참조 전용). detect 골든 parity(±1e-4·전이 프레임 일치) **절대 유지** — 기존 `go test -race ./...` 및 골든 테스트 green이 게이트.
> - 새 결정은 GD-xxx로 decisions.md(요약표+상세 둘 다). history/impl_history/handoff 3종 기록. 슬라이스 커밋.
> - 기본 빌드 CGO-free 유지. 기본 동작(플래그/설정 안 주면 오늘과 동일) 불변.

### P0. 캡처 적응 경로 정합 (FileSource resample + 안티앨리어싱 + parity 골든) — ✅ **완료(2026-07-20, [GD-068](decisions.md))**

> 2026-07-20 추가. 최초 리뷰(07-13)에서 누락 — 코드 대조 중 **P1이 현 코드로 착수 즉시 막힌다**는 것이 드러나 신설.
> **완료**: 상세 [history/012_resample_fidelity.md](history/012_resample_fidelity.md). 탭 32→128(10kHz -21.9→-119.9dB), FileSource가 라이브와 동일 `Adapter` 경유, parity 골든 13종 신설. 시드 클립 12종 전부 리플레이 확인 → **P1 착수 조건 충족**.
> 실행 중 추가로 드러난 것: 32탭은 앨리어싱뿐 아니라 **7kHz 통과대역까지 -2.5dB 깎고 있었다**(리뷰에 없던 결함).

**목표**: 파일 리플레이가 실제 디바이스와 **같은 적응 경로**를 타게 하고, 그 경로를 골든으로 잠근다.

**왜 P1보다 먼저인가**:
- P1 시드 클립 `Python/src/sample_sound/`는 실측 **48kHz/44.1kHz 스테레오** — [source.go:75-77](../go_port/internal/audio/source.go#L75-L77)이 에러로 거부한다. P1은 이 파일을 열 수 없다.
- 리샘플러를 고치지 않은 채 P1으로 임계값을 튜닝하면, **결함이 섞인 스펙트럼 위에서 얻은 값을 운영 상수로 박아넣게 된다**(특히 고주파 클래스: Hiss/White noise/glass).
- 역으로 FileSource에 적응 경로를 붙이면 handoff가 지적한 "리샘플러를 **골든이 전혀 커버 못 한다**"가 자동 해소된다 — 48k 파일 리플레이가 곧 리샘플러 회귀 테스트가 된다.

**설계 방향**:
- `NewFileSourceFromWAV`가 sr≠16k일 때 에러 대신 기존 `audio.Adapter`(downmix+resample, [capture.go](../go_port/internal/audio/capture.go))를 경유해 16k mono로 적응. **Adapter는 이미 완성되어 있고 LiveSource만 쓰고 있다 — 배선만 없다.** 16k 입력은 오늘과 **바이트 동일**(`ident` 패스스루 유지 → 기존 골든 전부 불변).
- `ResampleTaps` 기본 32 → 상향. 48k→16k는 gcd로 L=1·M=3이 되어 `designPolyphase`의 프로토타입 길이 `n = p*l = p` — **phase당 탭 수가 곧 총 필터 길이**다. 스톱밴드를 torchaudio 수준으로 끌어올리려면 여기가 지렛대.
- **리샘플러 parity 골든 신설**(`testdata/resample/`): torchaudio 대조. 이 항목의 핵심 산출물이며, P0을 "탭 수 상향" 이상으로 만드는 부분이다.
- GD-019는 **Superseded** 처리(조용히 수정 금지) — 새 GD로 파일 리플레이 적응 정책을 확정.

**하지 말 것**: detect/sed/logmel 코어 수정. 16k 경로 동작 변경(기존 골든이 게이트).

### P1. 리플레이 기반 튜닝 하네스 — ✅ **완료(2026-07-20, [GD-069](decisions.md))**

> 상세 [history/013_eval_harness.md](history/013_eval_harness.md). `cmd/acu-sed-eval` 3모드 + `internal/eval` 순수 판정 + 12클립 실측 기준선(`go_port/testdata/eval/seed_clips.yaml`). **P6는 여기에 흡수 완료**(521클래스 전수 분포 수집).

**목표**: 임계값 튜닝을 "마이크 재실행 반복"에서 "녹음 클립 + 기대치 선언 + 자동 평가"로 전환. 동시에 **행동 회귀 스위트**(감지 품질 회귀 방지)가 된다.

**설계 방향**:
- 새 도구 `go_port/cmd/acu-sed-eval` (또는 `tools/eval/` + Go 러너 재사용):
  - 입력: **클립 매니페스트**(YAML/JSON): `[{wav, expect: {final_severity, min_class_events?, must_include_categories?, must_not_trigger?}}]`.
  - 각 클립을 FileSource 리플레이(bounded, `app.Run` 재사용) → 결과(JSONL/Result)와 기대치 비교 → PASS/FAIL 표 + 요약(정탐/오탐/미탐).
  - 시드 클립: `Python/src/sample_sound/`(scream→EMERGENCY, glass→WARNING↑, explosion→…) + 무음/일상음(무반응 기대). 클립은 gitignore 유지, 매니페스트만 커밋.
- **임계값 스윕 모드**: 지정 카테고리의 onset/active(또는 weight)를 그리드로 바꿔가며 위 평가를 반복 → 카테고리별 최적 구간 표 출력. config는 메모리에서 패치(YAML 파일 수정 아님 — `detect.EventDetectionConfig` 로드 후 필드 수정).
- **점수 분포 수집 모드**(P6 대응): 클립(또는 마이크 녹음본)을 돌려 클래스별 raw/EMA 점수 히스토그램·백분위 덤프 → "이 환경에서 Speech는 p95=0.42" 같은 근거로 임계값 산출.
- 검증: 도구 자체 단위 테스트(매니페스트 파싱·판정 로직) + 시드 매니페스트가 현 운영 YAML로 PASS하는지(=행동 회귀 기준선 확립).

**하지 말 것**: detect 코어 수정, 실시간 경로 변경. 이 도구는 순수 오프라인 소비자다.

### P2+P3. Speech/ASR 설정 YAML 외부화 + 임계값 단일 소스화 — ✅ **완료(2026-07-22, [GD-071](decisions.md))**

> 상세 [history/015_runtime_yaml.md](history/015_runtime_yaml.md). `speech_fsm:`/`asr:` 확장 섹션 + 소비자 패키지 로더(공용 `internal/config`는 **순환이라 불가능**) + cmd 3종 `--config` 배선 + **발화 기준선 5클립**.
> **★P2 진단이 부정확했다**: "같은 evidence를 다른 값(0.60 vs 0.35)으로"가 아니라 **다른 신호를 다른 값과** 비교한다 — detect는 `max(EMA, peak_hold)`, speech FSM은 **EMA만**. 그래서 0.35가 관대해 보여도 컷팅이 더 늦다.
> **★실측 발견**: detect가 발화로 잡는 **10건 중 1건**을 speech FSM이 못 자른다(EMA가 enter를 넘은 뒤 `candidate_hold` 2스텝 전에 떨어져 CANDIDATE→IDLE). 기준선 `speech_weak_cut`에 0으로 **고정**(고친 게 아니라 잠금) → 튜닝 슬라이스 몫.

**목표**: 재빌드 없이 speech·asr 튜닝. detect↔speech 임계값을 한 파일에서 의도적으로 관리.

**설계 방향**:
- `go_port/configs/event_detection.yaml`(Go 정본, GD-067)에 **Go 확장 섹션** 추가:
  ```yaml
  # --- Go 확장(Python 원본에 없음, Go 로더만 읽음) ---
  speech_fsm:
    evidence_labels: [Speech, Conversation, "Narration, monologue", Babbling, Whispering]
    ema_alpha: 0.25
    enter_threshold: 0.35   # ← detect human_speech onset과의 관계를 주석으로 명시
    exit_threshold: 0.20
    candidate_hold_steps: 2
    silence_hangover_steps: 6
    lookback_seconds: 0.5
    lookahead_seconds: 0.2
  asr:
    trigger_category: human_speech
    lookback_seconds: 1.5
    tail_margin_seconds: 0.5
    max_audio_seconds: 2.5
    min_segment_seconds: 0.5
    collect_timeout_seconds: 2.5
    cooldown_seconds: 1.0
    preprocess: { trim_silence: true, trim_threshold_db: -45.0, trim_margin_s: 0.3, ... }
  ```
- 로더: `internal/detect/yaml.go`는 건드리지 않고(파리티 경로), **별도 로더**(예: `internal/config/runtime_yaml.go` 또는 speech/asr 각자 `LoadFromYAML`)가 같은 파일의 확장 섹션만 읽는다. 섹션 없으면 기존 `DefaultConfig()` — 하위호환.
- cmd 배선: `--config` 하나로 detect+speech+asr 모두 로드(러너에서 speech.Config/asr.Config 주입 지점은 이미 존재: `app.Options.SpeechCfg/AsrConfig/AsrPreprocessConfig`).
- **단일 소스화**: YAML 주석으로 detect human_speech 임계값과 speech_fsm enter/exit의 의도적 관계(왜 다른지: 컷팅은 관대하게, 이벤트/ASR 트리거는 엄격하게)를 문서화. 값 자체의 정합 검토는 P1 하네스로.
- Python 원본 YAML은 불변. Go 정본에만 확장(이미 GD-067로 사본 분기됨).

### P4. 카테고리 레벨 기본값 + 클래스 override (설정 표면 축소)

**목표**: 522클래스 복붙 제거. 카테고리에서 한 번 정의, 클래스는 다를 때만 override.

> **⚠️ 전제 재검토 필요(2026-07-20 코드 대조)**: **top-level `defaults:` 메커니즘이 이미 존재하고 운영 YAML이 실제로 쓰고 있다** — [yaml.go](../go_port/internal/detect/yaml.go)의 `categoryFromDictWithDefaults`/`deepMerge`(Python `_category_spec_from_dict_with_defaults` 포팅)가 전역 defaults를 카테고리·클래스에 deep-merge하고, `configs/event_detection.yaml:35`에 `defaults:` 블록이 있다.
> 따라서 없는 것은 "defaults 자체"가 아니라 **카테고리 단위 defaults**다(전역 → 카테고리 → 클래스 3단 중 가운데 단이 빔).
> **착수 전 반드시 실측할 것**: 현 운영 YAML에서 전역 defaults로 이미 흡수되지 않은 **실제 중복이 얼마나 되는지**. 리뷰가 예로 든 `human_speech` 5클래스가 정말 5벌 복붙인지 확인하고, 중복이 미미하면 **P4는 착수하지 않는다**(과설계 금지 — P5와 동일한 조건부 원칙).

**설계 방향**:
- YAML 스키마 확장(Go 로더만): 카테고리에 `class_defaults:` 허용:
  ```yaml
  - name: human_speech
    severity_weight: 1.2
    class_defaults: { ema_alpha: 0.25, onset_threshold: 0.60, active_threshold: 0.75,
                      decay_hold_steps: 3, recent_latch_steps: 10 }
    classes:
      - label: "Speech"          # defaults 그대로
      - label: "Whispering"
        onset_threshold: 0.50    # 이 필드만 override
  ```
- **로더에서 전개(normalize)**: 파싱 직후 defaults를 각 클래스에 머지해 기존 `EventDetectionConfig` 구조(클래스별 완전값)로 만든다 → **Detector·골든·parity 무영향**(전개 결과가 기존과 동일하면 됨).
- 검증: "전개 후 config == 기존 풀명시 config" 동등성 테스트(현 운영 YAML을 defaults 스타일로 리팩터한 버전과 원본을 로드해 DeepEqual). 골든 테스트 green.
- 기존 풀명시 YAML도 계속 유효(스키마는 추가만, 제거 없음).

### P5. 상관 카테고리 그룹 (SUM 인플레이션 완화) — ✅ **완료(2026-07-20, [GD-070](decisions.md))**

> 상세 [history/014_aggregate_groups.md](history/014_aggregate_groups.md). 비명 클립 max_agg **6.1~9.4 → 3.5~5.6**(EMERGENCY 유지). 스케치의 순수 MAX는 **과교정**이라 `secondary_weight` 0.25를 도입했고, `loud_unknown`은 **대수적 항등식**임이 드러나 `residual_max` 전용 모드로 처리했다.

**목표**: 한 사건이 상관 카테고리 여러 개를 동시 점화해 severity가 과도 상승하는 것을 제어.

**착수 조건 — 충족됨(2026-07-20, 013 실측)**: EMERGENCY 임계 **3.0** 대비 실측 aggregate는 **6.1~9.4**다.

| 클립 | 최대 동시 점화 | max aggregate | 동시 점화 카테고리 |
|---|---|---|---|
| scream_3 | 4 | **8.12** | human_crying_wailing + human_pain_groan + human_scream_shout (+loud_unknown) |
| scream_5 | 6 | **9.37** | alarm + siren + animal_domestic + human_pain_groan + human_scream_shout + loud_unknown |
| scream_4 | 5 | **7.35** | children_emergency + human_crowd + human_speech + human_scream_shout + loud_unknown |
| scream_1 | 4 | **6.14** | alarm + human_pain_groan + human_scream_shout + loud_unknown |

`scream_3`이 이 절이 예측한 시나리오 그대로다 — **비명 1건이 상관 카테고리 3개를 동시 ACTIVE로 점화**해 1.9초 만에 EMERGENCY를 관통한다. §1.2의 설계 의도("단독 2.8 < 3.0이라 반복/동반 증거 요구")가 **SUM으로 우회**되고 있다.

**판단**: 레벨 자체는 EMERGENCY가 맞는 케이스라(비명은 실제 응급) 이 실측만으로 "오탐"이라 단정하지 않는다. 문제는 **마진 소실** — 3.0 대비 7~9면 어떤 임계값 조정도 무의미해진다. → **착수 권고**([`docs/prompts/014_aggregate_groups.md`](prompts/014_aggregate_groups.md) 작성됨).

**선행 결정 — `loud_unknown`은 다른 카테고리와 종류가 다르다(2026-07-20 코드 대조)**: [detector.go](../go_port/internal/detect/detector.go)의 level-residual 블록은 `weighted[__loud_unknown__] = levelFactor × (1 − maxKnown)`로 합성 점수를 만든다 — 즉 **알려진 클래스의 여집합**이고 구조적으로 탐지와 **음의 상관**을 갖는다(scream 0.83이면 residual은 0.17 언저리). 운영 config는 weight **2.3** + `recent_latch_steps: 8`(≈**3.84초**).
→ 비명과의 "동시" 점화는 같은 순간의 중복 증거가 아니라 **latch가 끌고 온 시간적 아티팩트**일 가능성이 있다. 그렇다면 그룹 MAX는 오답(의미 축이 다름)이고 latch/weight 쪽이 맞다. **014에서 하네스로 확인 후 결정.** 아울러 weight 2.3은 ACTIVE 하나로 EMERGENCY 임계의 **77%**라 그 자체가 검토 대상이다.

**설계 방향(착수 시)**:
- YAML에 옵션 그룹(없으면 현행 SUM 그대로 — 하위호환·parity 유지):
  ```yaml
  aggregate_groups:            # Go 확장. 선언된 카테고리만 그룹 MAX, 나머지는 기존 SUM
    - name: human_distress
      mode: max                # 그룹 내 기여 최댓값만 반영
      categories: [human_scream_shout, human_crying_wailing, human_pain_groan, children_emergency]
  ```
- 구현: `computeAggregateScore`에서 그룹 소속 카테고리는 그룹별 max 후 합산. **그룹 미선언 시 코드 경로가 기존과 비트 동일**해야 함(골든 green이 증명).
- 검증: 그룹 on/off 각각 단위 테스트 + 골든(off) green + P1 하네스로 scream 클립 전후 비교.

### P6. 점수 캘리브레이션 (P1에 흡수) — ✅ **완료(P1과 함께)**

별도 슬라이스로 만들지 않는다. P1의 "점수 분포 수집 모드"가 산출하는 클래스별 백분위를 근거로 임계값을 잡는 **운영 절차**로 해결. 필요해지면 후속 GD로 자동 캘리브레이션(백분위→임계값 제안) 모드를 P1 도구에 추가.

---

## 3. 우선순위·의존관계·프롬프트 매핑

```
P0 캡처 적응 정합     ── ✅ 완료(2026-07-20, GD-068). P1 선행조건 해소
P1 튜닝 하네스        ── ✅ 완료(2026-07-20, GD-069). P6 흡수 + P5 판단 근거 확보
P5 aggregate_groups   ── ✅ 완료(2026-07-20, GD-070). 014
P2+P3 YAML 외부화     ── ✅ 완료(2026-07-22, GD-071). 015 + 발화 기준선 5클립
P4 class_defaults     ── 016. **조건부**: 전역 defaults가 이미 있어 실제 중복 실측 후 판단
016 speech 품질       ── ✅ 완료(2026-07-22, GD-072). weak_cut 미탐 + ASR 재트리거 갭 해소
남은 튜닝            ── scream_2 민감도·loud_unknown weight(014) · 폭발/유리 오분류
017 실기 미탐 진단    ── ✅ 측정 완료(GD-073). P6 후속 실무 — 세 가설 반증, 임계값 변경 없음. 라이브 경로 진단이 다음
P6 캘리브레이션        ── ✅ P1에 흡수 완료(521클래스 전수 백분위)
```

**번호 재정렬**: `docs/prompts/`는 010까지, `docs/history/`는 011까지 차 있어 한 칸 어긋나 있었다(011 관측성 작업은 프롬프트 파일 없이 진행). CLAUDE.md의 "프롬프트 번호 = history 번호" 불변식을 우선해 **011을 건너뛰고 012부터** 매긴다.

| 프롬프트(예정) | 내용 | 선행 |
|---|---|---|
| [`docs/prompts/012_resample_fidelity.md`](prompts/012_resample_fidelity.md) **✅완료** | **P0**: FileSource 적응 배선 + 탭 상향 + 리샘플러 parity 골든 (GD-019 supersede → [GD-068](decisions.md)) | — |
| [`docs/prompts/013_eval_harness.md`](prompts/013_eval_harness.md) **✅완료** | P1(+P6): acu-sed-eval(매니페스트 평가 + 스윕 + 분포 수집) → [GD-069](decisions.md) | 012 |
| [`docs/prompts/014_aggregate_groups.md`](prompts/014_aggregate_groups.md) ✅작성됨 | **P5**: 상관 그룹 MAX (013 실측이 우려 확인: agg 7~9.4 vs 임계 3.0) | 013 ✅ |
| [`docs/prompts/015_runtime_yaml.md`](prompts/015_runtime_yaml.md) **✅완료** | P2+P3: speech/asr YAML 확장 섹션 + 로더 + cmd 배선 → [GD-071](decisions.md) | — |
| (조건부) `016_class_defaults.md` | P4: 카테고리 단위 defaults — **중복 실측 후 착수 여부 결정**(전역 defaults는 이미 존재) | 015 |

> **P5를 앞당긴 이유**(2026-07-20): 013 실측으로 P5는 정당화가 끝났고 검증 수단(하네스)도 준비됐다. 반면 P2+P3는 **현 시드 클립에 발화 클립이 하나도 없어**(폭발·유리·비명뿐) 임계값 정합을 판단할 근거 데이터가 없다 — 클립 확충 후가 낫다.
> 이에 따라 번호가 밀렸다: P5 **016→014**, P2+P3 **014→015**, P4 **015→016**. "프롬프트 번호 = history 번호" 불변식(다음 history가 014)을 지키기 위한 재매핑이다.

**추가 후보(미배정)** — ✅ **해소됨(2026-07-22, 016/[GD-072](decisions.md))**: `asr.StageParams.TriggerActive`가 nil이라 연속 발화 시 첫 ASR 결과 이후 재트리거가 안 되던 갭. app 레벨 관찰로 배선했고, 같은 슬라이스에서 015가 잠가둔 `speech_weak_cut` 미탐도 해소했다. 상세 [history/016_speech_quality.md](history/016_speech_quality.md).

- 진행 중인 실기 마이크 검증(V3~V6)·GD-067 임계값 튜닝은 P1 완성 전까지 현행 방식 유지.
- 크로스컴파일/배포는 이 개선들과 독립 — 병행 또는 후행 모두 가능(RKNN은 맨 마지막, 사용자 지시).

## 4. 명시적 비개선(하지 않기로 판단한 것)

- **detect 코어 FSM/집계 알고리즘 변경**: parity 잠김 + 설계 자체가 건전. 손대지 않는다.
- **hop 0.48s 단축(반응 지연 개선)**: 연산량·모델 계약(0.96s window)과 얽힘. 현 지연(~1초+confirm)은 트레이드오프로 수용, 문서화로 충분.
- **거리/방향 기반 레벨 게이트 고도화**(먼 TV vs 근접 발화 구분): 단일 마이크 입력으로는 불가. 범위 밖.
- **Speech FSM을 detect human_speech FSM으로 통합**: PRD가 컷팅(경계)과 해석(이벤트)을 분리 설계로 명시. 임계값 단일 소스화(P2)로 충분.
