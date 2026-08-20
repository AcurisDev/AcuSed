# 022 — `compare` 관측성: 프레임 타임라인 + YAMNet top 클래스

> 실행: 2026-08-20. [GD-079](../decisions.md#gd-079--compare-관측성-타임라인--yamnet-top-k).
> 021([history/021](021_head_effect_harness.md))이 집계 숫자만 내 "왜 그런 결과인지"를 못 봐서, **출력 가시성**을 올린 슬라이스.

## 한 일

`acu-sed-eval compare`에 **프레임 타임라인**(`--timeline`)과 **YAMNet top-K**(`--show-top`)를 추가했다. **산식·판정 로직은 불변**(FrameFlag가 021 지표와 동일 판정 재사용) — 이미 있는 데이터를 더 보여줄 뿐이다.

## 변경 파일

| 파일 | 내용 |
|---|---|
| `go_port/internal/eval/compare.go` | `ScoredLabel`·`FrameObs.YamnetTop`·`FrameFlag`·`GroupByClip`·`LongestFlaggedRun` |
| `go_port/internal/eval/compare_report.go` | `FormatTimeline`·`TimelineOpts`·클립 요약(연속 FA 구간) |
| `go_port/internal/eval/frame_recorder.go` | `TopK` 필드 + `topKLabels`(합성 라벨 제외) |
| `go_port/internal/eval/compare_timeline_test.go` | **신규** 단위 6종 |
| `go_port/cmd/acu-sed-eval/compare_onnx.go` | `--timeline`·`--show-top` 등 플래그(기본 off) |
| `docs/decisions.md` | GD-079 |

## 검증

```
cd go_port && go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...   # green
CGO_ENABLED=1 go build -tags onnx ./...   # green
```

- **기존 compare 단위 테스트 전부 green**(산식 불변의 증명). 미지정 시 021과 출력 동일.
- 신규 단위 6종: FrameFlag(FA/MISS/RECOVER)·LongestFlaggedRun·GroupByClip·top-K 합성 제외·OnlyFlagged·MaxRows.

## 사용 예시

```
CGO_ENABLED=1 go run -tags onnx ./cmd/acu-sed-eval compare \
  --manifest testdata/eval/seed_clips.yaml \
  --model ../Python/src/models/model_fixed_b1_15360.onnx \
  --class-map ../Python/src/models/yamnet_class_map.csv \
  --head ../tl_model/deploy/models/multilabel_head_v1.onnx \
  --collect-negatives <네거_디렉터리> \
  --timeline --show-top 4               # 프레임 궤적 + 그때 YAMNet top
# 새 네거 클립 진단: --collect-negatives <그 클립 dir> --timeline --timeline-only-flagged --show-top 3
```

## ★ 관측 결과 — 021 결론을 **뒷받침하면서 해석을 교정**한다

sample_4(싸우는 목소리, 49프레임) 타임라인 발췌(augment, thr 0.5):

```
  ts     yamnet   head   aug   flag        yamnet top
 0.00    0.000   0.648  0.648  ⚠FA        Silence 1.000 / Speech 0.001
 1.92    0.000   0.682  0.682  ⚠FA        Silence 1.000 / Speech 0.001
 3.36    0.000   0.007  0.007  ·          Speech 0.980 / Narration 0.025   ← 실제 발화: 헤드 낮음
 4.32    0.000   0.006  0.006  ·          Speech 0.997                     ← 실제 발화: 헤드 낮음
 6.24    0.000   0.652  0.652  ⚠FA        Silence 1.000
10.56    0.000   0.704  0.704  ⚠FA        Sigh 0.508 / Groan 0.359
11.52    0.000   0.597  0.597  ⚠FA        Silence 1.000
```

요약: **FA 18/49 (37%), 최장 연속 7프레임(0.00~2.88s = 3.4s)**. FA 프레임의 YAMNet top 집계: **18개 전부 Silence**(+ Sigh/Groan 1).

### 세 가지가 눈으로 확인됐다

1. **YAMNet은 FA 구간에서 전 구간 침묵**(scream 0.000). → 021의 **weighted-veto 전제가 확정**된다(YAMNet=0이라 평균/최소가 헤드를 확실히 끌어내림).
2. **헤드 오탐은 순간이 아니라 지속**(최장 3.4s 연속). → **FSM latch/hold로는 못 지운다**(latch는 짧은 튐만 완화).
3. **★해석 교정★**: 헤드 오탐은 **"싸우는/화난 말소리"가 아니라 "침묵(Silence 1.000)·한숨/신음(Sigh/Groan)" 프레임**에서 난다. **실제 발화 구간(Speech 0.98~1.0)에서는 헤드가 옳게 낮다(<0.04)**. 021/RUNTIME_FINDINGS가 "격앙 말소리 혼동"으로 본 것은 **클립-max 아티팩트**였다(max값이 하필 침묵 프레임에서 났다).

## 결정 / 근거

**[GD-079](../decisions.md#gd-079--compare-관측성-타임라인--yamnet-top-k)** — 타임라인/top-K 관측 설계(기본 off·산식 불변·클립 GT 플래그 규칙 021 재사용).

**v3 재학습 가이드 갱신**(RUNTIME_FINDINGS에 반영): 하드 네거티브의 최우선은 "싸우는 말소리"가 아니라 **침묵·저에너지·한숨/신음**이다. 헤드가 near-silent 임베딩에 scream 0.65를 내는 게 실제 오탐원이다. (싸움/고함도 후보로 유지하되, 이 클립의 실측 오탐은 침묵이었다.)

## 알려진 한계

- **여전히 데이터 얇음**: sample_4 단일 네거 클립의 관측이다. "침묵이 오탐원"은 이 클립에서 확인된 것 — 여러 네거로 재확인 필요.
- **타임라인 flag는 클립 GT** 기준(프레임 GT 아님). positive 클립의 조용한 프레임이 MISS로 표시될 수 있다(과대).
- 산식·지표는 021 그대로 — 이 슬라이스는 **관측만**.

## 다음 할 일

- **네거티브 확충** → "침묵 오탐"이 일반적인지 확인(여러 조용한/한숨 클립).
- **간단 검증**: 헤드가 순수 무음/저에너지에 얼마의 scream을 내는지 직접 측정(레벨 게이트로 걸러야 할 수도 — detect `min_rms_db_for_onset`이 이미 있음).
- **v3 재학습**(코워커): 침묵·한숨·신음 네거 최우선. compare `--timeline`으로 v2 대비 침묵 오탐 재측정.
- **[020] 연속오디오 FA/hour** — 배포 관문(변함없음).
