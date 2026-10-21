# 021 — 전이학습 헤드 효과 측정 하네스 (`acu-sed-eval compare`)

> 실행: 2026-08-20. [GD-078](../decisions.md#gd-078--헤드-효과-측정-하네스-compare--멀티라벨-계약).
> 목적(사용자 확정): **특정 모델 배포가 아니라** "전이학습 헤드를 추가하면 우리 시스템의 미탐/오탐이 실제로 줄어드는가"라는 **접근법 검증**. 데이터가 얇아 절대 성능이 아니라 **방향성·메커니즘**을 본다.

## 한 일

019는 severity 델타(클립 최종/최대 심각도)로 헤드 효과를 봤는데 그건 대리지표다. 021은 detect FSM을 거치지 않고 **프레임 레벨에서 YAMNet-scream vs 헤드-scream을 직접 비교**하는 `compare` 서브커맨드를 만들고, 결합 방식 4종(augment/replace/gate/weighted)의 트레이드오프를 실측했다.

## 변경 파일

| 파일 | 내용 |
|---|---|
| `go_port/internal/eval/compare.go` | **신규** FrameObs·CombineMode 4종·2×2 혼동표·recall/fa_proxy·스윕·ClipTruth |
| `go_port/internal/eval/compare_report.go` | **신규** 혼동표/결합표/스윕/클립max 포맷 |
| `go_port/internal/eval/compare_test.go` | **신규** 단위 8종(결합 산식·혼동 분류·gate<augment FA·스윕 단조·GT 판정) |
| `go_port/internal/eval/frame_recorder.go` | **신규** sed.Model 데코레이터(프레임별 관측, tag 밖) |
| `go_port/internal/sed/onnx/{scream_head,config,model_onnx}.go` | `Logits`(멀티라벨) + `HeadClasses` + `__head_<class>__` 주입(binary 불변) |
| `go_port/cmd/acu-sed-eval/{main,compare_stub,compare_onnx}.go` | `compare` 서브커맨드(-tags onnx) + 네거티브 자동수집 |
| `tl_model/deploy/**` | 멀티라벨 v2 계약 도입 + binary v1 → `backup/scream_binary_v1/` 복원 |
| `docs/decisions.md` | GD-078 |

## 검증

```
cd go_port && go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...   # green
CGO_ENABLED=1 go build -tags onnx ./...   # green
```

- **기존 골든·기준선 전부 green**(오프라인 소비자 불변). 019 binary head-on 기준선 **12/12**(멀티라벨 추가가 binary 안 깸).
- compare 순수 로직 단위 8종 green.

## ★ 실측 결과 (멀티라벨 헤드, seed 4 positive + 네거 3: Explosion/glass/sample_4)

관측 111 프레임(positive 44 = scream_1/3/4/5, negative 67 = Explosion_1·glass_1·**sample_4(싸우는 목소리)**), skip 8.

### 클립별 max (핵심)

| 클립 | truth | yamnet_max | head_max |
|---|---|---|---|
| scream_1/3/4/5 | positive | 0.54~0.83 | **0.995~0.998** |
| Explosion_1 | negative | 0.001 | 0.203 |
| glass_1 | negative | 0.000 | 0.022 |
| **sample_4 (싸움)** | negative | **0.011** | **0.952** |

→ 헤드는 진짜 비명에 0.99+, 폭발/유리엔 낮게. **문제는 싸우는 목소리**: YAMNet은 0.011로 옳게 침묵하는데 **헤드가 0.952로 오탐**한다.

### 2×2 혼동표 (yThr=hThr=0.5)

| truth | both | headOnly | yamOnly | neither |
|---|---|---|---|---|
| positive | 9 | **32** | **0** | 3 |
| negative | 0 | **18** | 0 | 49 |

- positive **headOnly 32 / yamOnly 0** → 헤드가 YAMNet 놓친 32프레임 회복, 잃은 건 0.
- negative **headOnly 18** → 헤드가 새로 낸 오탐 18프레임(**전부 sample_4**).

### 결합 방식 트레이드오프 (스윕)

| 방식 | thr 0.5 | 최적점 | 기전 |
|---|---|---|---|
| **augment**(019 현행) | r93% / **fa27%** | thr0.7: r84/fa4 | max — 헤드 오탐 그대로 통과 |
| **replace** | r93% / fa27% | — | 헤드만 → 오탐 동일 |
| **gate**(min) | r20% / fa0% | — | 과교정(YAMNet 약해 recall 붕괴) |
| **weighted**(α0.5) | r73% / **fa0%** | **thr0.4: r84 / fa1** | **YAMNet이 헤드 오탐을 veto** |

## 결론 — 3문항 답

- **(a) 미탐 감소?** ✅ **그렇다.** 헤드가 YAMNet 놓친 32프레임 회복, 손실 0. recall **20%→93%**(YAMNet 단독 → augment). ※ 44는 positive **프레임 수**이지 recall이 아니다(혼동표 재계산: YAMNet 단독 = (both 9 + yamOnly 0)/44 = 20%).
- **(b) 오탐 감소?** ⚠️ **방식에 달렸다.** augment/replace는 **오탐을 오히려 늘린다**(sample_4에서 +18프레임, 헤드 0.952). **그러나** YAMNet은 싸움에 0.011로 침묵하므로, **weighted/gate로 결합하면 YAMNet이 헤드 오탐을 veto**해 fa를 0~1%로 눌러준다.
- **(c) 최선 방식?** 목표에 따라: 미탐 최소면 **augment**(recall 최고, FA 감수), 균형이면 **weighted**(α0.5, thr0.4에서 **recall 84% @ fa 1%** — augment의 fa 27%를 1%로). gate는 과교정.

**핵심 통찰**: 019가 못 풀던 헤드 오탐(싸우는 목소리)을 **결합 방식(weighted/gate)으로 완화 가능**하다 — YAMNet-scream이 그 케이스에 near-zero라 평균/최소가 헤드를 끌어내리기 때문. 019의 augment(max)는 구조적으로 이걸 못 했다.

## 결정 / 근거

**[GD-078](../decisions.md#gd-078--헤드-효과-측정-하네스-compare--멀티라벨-계약)** — compare 하네스 설계(프레임 레벨·클립 GT proxy·결합 4종·네거 자동수집) + 멀티라벨 계약 도입 + binary 계약 backup 복원.

## 알려진 한계

- **데이터 얇음**: positive 44 / negative 67 프레임, 네거의 대부분이 **sample_4 단일 클립**. "weighted가 오탐을 veto한다"는 **방향성**이지, YAMNet이 모든 격앙 말소리에 침묵한다는 보장은 아니다(더 많은 네거 필요).
- **클립 GT**: `scream_2`(약한 비명)는 매니페스트가 human_scream_shout positive로 라벨 안 해(YAMNet이 원래 못 잡아서) **positive 집계에서 빠졌다** — recall_proxy가 과소평가될 수 있다.
- **FA/hour 아님**: `_proxy`는 프레임 비율. 배포 판정은 020 연속오디오 관문.
- **얇은 클래스**(pain/crying/gasp recall 0.26~0.67)는 관측만, detect 미연결.

## 다음 할 일

- **네거티브 확충** → weighted-veto가 격앙 말소리 전반에 성립하는지 확인. sample_4류(싸움/고함) 여러 개.
- **weighted/gate를 detect에 실제 연결**할지 결정(019 augment 대체 후보). 연결 시 seed 기준선 재생성.
- **v3 재학습**(코워커): 싸우는/화난 말소리를 하드 네거로. compare로 v2 대비 분리도 재측정.
- **[020] 연속오디오 FA/hour** — 배포 관문(변함없음).
