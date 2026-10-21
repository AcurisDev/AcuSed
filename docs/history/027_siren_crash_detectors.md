# 027 — 학습 없는 보완 검출기 2종: 사이렌 음높이 패턴 + 복합 사건(차량 사고)

> 실행: 2026-10-21. [GD-084](../decisions.md)·[GD-085](../decisions.md). 신규 설계(Python 원본 없음). 프롬프트 파일 없이 대화에서 진행(`docs/prompts/027_*` 없음).
> 계기: 웹 모니터(026)로 실시간 관찰하던 사용자가 ① 사이렌이 음악으로 잡히고 ② 차량 사고음이 여러 생활음으로 흩어져 위험으로 안 오르는 것을 발견. 사용자가 소리를 틀고 엔진이 녹음해 원인을 실측한 뒤 구현.

## 한 일

YAMNet은 0.96초 조각을 따로 본다. 두 문제 모두 **정체가 수 초 패턴에 있는 소리**를 조각 단위로만 봐서 생긴다. 모델 재학습 대신, 모델 옆에서 수 초를 보는 검출기를 붙였다. 둘 다 SED 모델을 감싸는 래퍼로 합성 클래스를 주입하고(비명 헤드·`__loud_unknown__`과 같은 자리), detect 코어는 건드리지 않는다. 각각 플래그로 켜며 끄면 기존과 같다.

1. **사이렌 패턴**(`internal/siren`, `--siren-dsp` → `__siren_dsp__`): 32ms마다 주 음높이·배음 순도, 최근 4초 궤적에서 미끄러짐·주기 반복·지속음·단속음.
2. **복합 사건**(`internal/composite`, `composite_events:`, `--composite` → `__vehicle_crash__`): 최근 3.84초 안에 차량 + 유리/충격/파편 성분이 함께 나오면 "차량 사고"(가중치 3.0, 단독 긴급).

부수: `audio.LoadWAVEngine`(오프라인 도구용), `acu-sed-eval siren`(WAV에 검출기만 돌려 패턴별 발화율·CSV), 모니터에 "사이렌 [패턴]" 막대·"차량 사고" 램프(총성 램프와 교체), `acu-run.sh web`에서 둘 다 기본 켬(`SIREN_DSP=0`·`COMPOSITE=0`으로 끔).

## 데이터 (실녹음, `sample_data/` — wav는 gitignore)

| 파일 | 길이 | 내용 |
|---|---|---|
| `siren_live_2026-10-21.wav` / `_b.wav` | 112s / 168s | 사용자가 튼 경보·사이렌 모음(전 구간 경보, 164s 키보드 제외). 같은 이름 `.jsonl` = 당시 엔진 판단 |
| `crash_live_2026-10-21.wav` | 206s | 차량 사고음 모음 |
| `confuser_live_2026-10-21.wav` | 241s | 0–45s 사고음 · 45–143s 유리창 깨짐 · 143–196s 문 여닫기 · 196s– 주방 소리 |

모두 맥 내장 마이크로 스피커 재생음을 받은 것(음량 −40~−48dB 수준, 실제 현장보다 작음).

## 측정

**사이렌**(프레임 단위)

| | 1차 경보 녹음 | 2차 경보 녹음 |
|---|---|---|
| YAMNet 1위가 경보·사이렌 | 36% | 30% |
| 검출기 단독 | 30% | 36% |
| **합집합** | **52%** | **51%** |

- 2차 구간별: 1028Hz 삑삑 17/17(YAMNet은 전부 Music) · 경찰차 20/22 · 1.7kHz 주기음 8/9 · 느린 wail 2/16(YAMNet이 잡음) · 민방위형 지속음 2/25 · 350Hz 저음 0/17.
- 합성 5종(wail·yelp·hi-lo·스피커 wail·순음 wail) 전부 발화. 음성 21클립 중 비명 2·말싸움 1에서 소수 프레임(onset_hold 2로 이벤트화 차단).
- 비용: hop당 0.107ms(M1, BenchmarkHop). 라이브 30초 전체 CPU 차이는 측정 오차 이내.

**복합 사건 — 성분 설계 근거**(상위 4개 중 0.1↑ 프레임 비율)

| | 유리 | 충격 | 파편 | 차량 |
|---|---|---|---|---|
| 사고음 | 15% | 1% | 29% | **16%** |
| 유리창 | 6% | 0% | 10% | 3% |
| 문 | 3% | 5% | 17% | 1% |
| 주방 | 19% | 0% | 37% | **0%** |

→ 유리·파편은 주방에도 많다. **차량 성분이 구분자.** 규칙 변형 비교에서 "차량 + 1종↑, min_score 0.15"가 사고 42%·주방/문/경보 0%로 최선(아무 2종이면 주방 49% 오탐).

**복합 사건 — 엔진 실측**(`--composite`, 위험 단계 분포 끔 → 켬)

| 구간 | 차량사고 켜짐 | 긴급 비율 |
|---|---|---|
| 사고음 206초 | 28%, 7회 | 1% → **10%** |
| 사고 2차 0–45초 | 23%, 2회 | 0% → **11%** |
| 유리창 | 1%, 1회 | 0% → 1% |
| 문 / 주방 | **0%** | 변화 없음 |

기존 클립 22개(seed·발화·말싸움·경보 녹음) 중 `Explosion_1`만 "차량 사고"로 켜짐(폭발음 속 차량 계열 라벨, 위험 등급은 원래 높음).

## 검증

```
cd go_port && go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...   # green (siren 6, composite 5, cmd +1 등)
CGO_ENABLED=1 go build -tags 'onnx live zmq' ./...                                   # green
acu-sed-eval evaluate seed_clips.yaml → PASS 12/12 · speech_clips.yaml → PASS 6/6     # 플래그 없이 불변
./acu-run.sh build-arm64                                                              # 보드용 green
```

## 알려진 한계

- **실제 음악 오탐 미측정**(사이렌 지속음·단속음 패턴이 길게 끄는 악기·반복 리프에 반응할 수 있음) — 가장 중요한 빈칸.
- 사이렌: 민방위형 지속음·저음 경보 미검출. 4초 창 → 6~8초 실험은 음악 측정 후.
- 사고: 표본 2건, 스피커 재생이라 **충격 성분이 거의 안 나옴**. 도로변처럼 차 소리가 늘 있는 곳은 구분자가 약해져 음량 급변(충격 에너지) 조건이 필요. "Bicycle"이 성분에 든 것은 실측 근거(파편·체인류 오인 추정).
- 보드(Ambarella) 미검증. 엔진 전체는 맥 라이브에서 코어 하나의 ~26%(폴링 포함) — 보드에서 첫 확인 대상.

## 다음 할 일

- 음악 몇 곡 녹음 → 사이렌·사고 오탐 측정.
- 사고: 충격 에너지 조건, 크게 튼 재생/실환경 녹음으로 재측정. 데이터가 쌓이면 학습형(몇 초 분포 → 로지스틱/K프레임 헤드)과 비교.
- 기존 계획: positive 확충 → **028** and_gate detect 연결 → 020 FA/hour.

---

## 강화 방법 플레이북 (다음 세션이 그대로 따라 하기 위한 절차)

> 사용자 합의(2026-10-21): 중요한 이벤트를 **하나씩** 이 방식으로 강화해 쌓고, 구조 정리는 나중에 한 번에 한다(아래 §9).

### 1. 언제 쓰나 — 증상
- 모니터(`./acu-run.sh web`)에서 위험 소리가 **엉뚱한 라벨**로 나온다(사이렌 → Music) → **단일 소리의 시간 패턴** 문제 → §5-A 신호 검출기.
- 위험 사건이 **여러 생활음 라벨로 흩어져** 위험 등급이 안 오른다(사고 → 동전·가위·자전거) → **여러 소리의 조합** 문제 → §5-B 복합 사건(설정만으로 추가).
- 한 조각 안의 **음색 미세 차이**가 문제다(비명 vs 격앙 말소리) → 규칙으로는 어렵다 → 학습형 헤드(018~025).

### 2. 진단 — 엔진이 실제로 무엇을 들었나
```bash
node tools/eval/ws_collect.mjs ws://127.0.0.1:8080/ws 25   # 실행 중인 모니터에 붙어 최근 기록 + 25초 요약
```
상위 라벨 빈도·이벤트 카테고리·위험 단계 변화가 나온다. 흩어짐/오인을 바로 확인한다.

### 3. 데이터 수집 — 사용자가 틀고 엔진이 녹음
- 모니터는 그대로 두고 **녹음 전용 엔진을 병렬로**(맥은 마이크 공유 가능, 모델 불필요):
  ```bash
  go_port/bin/acu-sed-full --source live --backend dummy \
    --capture-dump sample_data/<대상>_live_<YYYY-MM-DD>.wav --timeout 15m     # 끝나면 pkill -INT -f '<파일명>'
  ```
- 한 녹음 = 한 종류가 이상적. 섞이면 사용자가 바꿀 때마다 알려 달라고 하고 **경과 초를 기록**(시작 시각 기준). 목소리 안내도 도움이 된다. 구간이 불확실하면 그 구간의 라벨 빈도를 보여 주고 사용자에게 확인(이번 0~45초 사고음 사례).
- **양성(그 소리)과 음성(헷갈리는 소리)을 같이** 모은다. 음성이 없으면 오탐을 못 잰다. 예: 사고 ↔ 주방 그릇·문·유리병.
- 녹음은 `sample_data/`(wav는 gitignore). 모델 판단은 오프라인 재생으로 같은 이름 `.jsonl`에 남긴다:
  ```bash
  source ./acu-run.sh; M=Python/src/models
  go_port/bin/acu-sed-full --source file --wav sample_data/X.wav --backend onnx --model $M/model_fixed_b1_15360.onnx \
    --class-map $M/yamnet_class_map.csv --config go_port/configs/event_detection.yaml --expected-num-samples 15360 \
    --force-batch-dim --aggregation max --ring-buffer-seconds 400 --timeout 30s --out sample_data/X.jsonl
  ```
- ⚠️ 스피커 재생음은 실제보다 작다(이번 −40~−48dB). 충격·음량 조건은 크게 튼 녹음/실환경으로 재검증.

### 4. 원인 분석
- 라벨 쪽: `.jsonl`의 `yamnet_scores`로 구간별 1위 라벨·카테고리 비율을 본다. "경보를 Music으로 52%", "사고를 생활음으로 분산"처럼 수치화.
- 신호 쪽(음조성 소리): 32ms FFT로 주 음높이 궤적을 0.125초 간격으로 찍어 모양을 본다(미끄러짐·유지·교대·단속). 이번 사이렌 분석에서 "유지·교대 구간만 Music"을 이걸로 찾았다.

### 5. 설계 패턴 (둘 다 detect 코어 불변, 모델 래퍼 + 합성 라벨)
**A. 신호 검출기**(예: `internal/siren`) — 코드 필요
1. 패키지: `Detector.Push(pcm)` / `Score()` (32ms 프레임, 최근 N초 링, 결정적·입력 분할 무관 테스트).
2. `WrapModel(inner sed.Model, cfg, hopSamples)`: 첫 창은 통째로, 이후 **뒤쪽 hop만** 밀어 넣기. 결과 맵 복사 후 `__이름__` 주입. **`Close()`는 inner로 위임**(GD-074 ORT 종료 abort 방지).
3. 측정 모드: `acu-sed-eval siren`처럼 WAV에 검출기만 돌리는 서브커맨드(모델 불필요) — 패턴별 발화율 + CSV.

**B. 복합 사건**(`internal/composite`) — **새 사건은 설정만으로 추가**
1. `go_port/configs/event_detection.yaml`의 `composite_events:`에 항목 추가: `name`·`label`(`__x__`)·`window_seconds`·`min_score`·`min_components`·`required_any`(구분자 성분)·`components`(성분→라벨들).
2. 같은 파일 `categories:`에 그 label을 클래스로 갖는 카테고리 추가(가중치, `soft_policy.no_confirm_alone: false`면 단독 확정 가능, 점수는 충족 시 0.6+ / 미충족 <0.4이므로 onset 0.5·active 0.6, `onset_hold_steps: 2`).
3. 라벨 철자 검증(YAMNet 클래스 맵과 정확히 일치해야 한다):
   ```bash
   python3 -c "import csv,re;n={r['display_name'] for r in csv.DictReader(open('Python/src/models/yamnet_class_map.csv'))};t=open('go_port/configs/event_detection.yaml').read().split('composite_events:')[1];print([l for l in re.findall(r'\"([^\"]+)\"',t) if l not in n and not l.startswith('__')])"
   ```
4. 성분·구분자 고르기: 양성/음성 구간별 **성분 출현 비율**을 비교해 음성에 거의 없는 성분을 `required_any`로(이번: 차량 16% vs 주방 0%). 탐침으로 변형 비교:
   ```bash
   python3 tools/eval/composite_probe.py --config go_port/configs/event_detection.yaml --event vehicle_crash \
     --seg 사고음=sample_data/crash_live_2026-10-21.jsonl --seg 주방=sample_data/confuser_live_2026-10-21.jsonl@196-9999
   ```

### 6. 측정 기준 (규칙 하나마다)
- **양성 인식**: 프레임 단위(검출기 단독·YAMNet 단독·합집합) + 엔진 실측 **위험 단계 분포 끔→켬**(긴급 비율). 같은 녹음을 플래그 on/off로 두 번 재생해 비교.
- **오탐**: 헷갈리는 소리 녹음 + 기존 클립 전부 0이 목표 — `Python/src/sample_sound/*.wav`·`go_port/testdata/eval/clips/*.wav`·`sample_data/neg_fight_[123].wav`·다른 규칙의 양성 녹음(경보↔사고 교차).
- **회귀(필수)**: 플래그 없이 `acu-sed-eval evaluate` seed_clips **12/12**·speech_clips **6/6** 불변(설정에 클래스/카테고리를 추가해도 점수가 안 오면 IDLE).
- 비용: `go test -bench` 로 hop당 시간(사이렌 0.107ms).

### 7. 엔진 연결 체크리스트
1. `cmd/acu-sed/main.go`: 플래그 추가, `app.NewModel` 직후·**Closer 검사보다 먼저** 래핑, `webMeta`에 표기 추가.
2. `internal/web/static/index.html`: `CAT_KR`(카테고리 한글명)·`HAZARD_CATS`·`LAMP_GROUPS`(6칸 행 유지)·`LABEL_INFO`(합성 라벨 한글명)·막대 `패턴` 태그.
3. `acu-run.sh web`(로컬, 미추적): 기본 켬 + 끄는 환경변수(`SIREN_DSP=0`·`COMPOSITE=0` 관례).
4. 빌드: `./acu-run.sh build`(맥) · `./acu-run.sh build-arm64`(보드). 사용자가 띄운 모니터는 **재시작 + 새로고침**해야 반영.
5. 게이트: `gofmt -l ./`(커밋 **전에** 확인 — 027에서 한 번 놓쳐 amend) · `go vet` · `go test -race ./...` · 태그 빌드.
6. 기록: GD 요약표+상세, history, impl_history, handoff.

### 8. 함정
- 모니터 JSONL의 `yamnet_scores`는 **상위 8개**뿐 → 탐침 수치는 엔진(521개 전체)보다 약간 낮을 수 있다.
- 신호 검출기는 창(4초)이 찰 때까지 점수가 낮다(합성 클립 첫 2초 미발화는 정상).
- 음높이 추적은 **옥타브 튐**이 흔하다 → 보정·중앙값 평활 없으면 미끄러짐이 "점프"로 끊긴다.
- 단발 프레임 오탐(비명·말싸움)은 카테고리 `onset_hold_steps: 2`로 막는다.
- 실녹음 구간 표시가 틀릴 수 있다(사용자가 말하기 전에 이미 바꿨을 수 있음) → 라벨 빈도로 경계를 재확인.

### 9. 나중 구조 정리 백로그 (사용자 합의: 쌓은 뒤 한 번에)
1. 보조 검출기(siren·composite·scream head) 래퍼를 공통 틀로 통합.
2. 새 카테고리와 관련 카테고리의 **점수 이중 계산** → `aggregate_groups`(GD-070)로 묶기(예: vehicle_crash ↔ glass_break_hard).
3. 규칙마다 양성·음성 녹음을 회귀 매니페스트로 고정(`testdata/eval/*.yaml`).
4. 음악·TV·일상음 **FA/hour**(020) 측정.
5. 규칙 판정 + 녹음을 학습형 헤드(몇 초 분포 → 로지스틱/K프레임) 데이터로 전환.
