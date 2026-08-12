# 019 — Scream 헤드 detect 연결 + 하네스 실측

> 실행: 2026-08-12. [GD-077](../decisions.md#gd-077--scream-헤드-detect-연결-__scream_head__--human_scream_shout). [018](018_scream_head.md)(배선)의 후속.
> 범위: detect 연결 + 실측. 배포 관문(연속오디오 FA/hour)은 020.

## 한 일

018이 생성한 `__scream_head__` 스코어를 detect FSM에 연결하고, 013 하네스로 head off→on 델타를 실측했다.

**연결 방식(사용자 결정 GD-076 준수)**: `human_scream_shout` 카테고리에 `__scream_head__`를 **추가 클래스**로 넣었다(YAMNet Screaming/Shout는 그대로 — 카테고리 내부 MAX). INTEGRATION.md §3의 "YAMNet 신호 교체"가 아니라 "2차 합성 클래스" 방식이다.

## 변경 파일

| 파일 | 내용 |
|---|---|
| `go_port/configs/event_detection.yaml` | `human_scream_shout`에 `__scream_head__` 클래스(§3 임계값) |
| `go_port/cmd/acu-sed-eval/main.go` | `--scream-head` 배선(하네스로 헤드 경로 실측) |
| `go_port/testdata/eval/seed_clips_scream_head.yaml` | **신규** head-on 기준선 |
| `docs/decisions.md` | GD-077 |

## 착수 전 실측: 헤드 분리도 (12클립)

detect 연결 **전에** 헤드가 비명/비-비명을 실제로 분리하는지 확인:

| 클립 | head max | ≥0.915 프레임 | YAMNet human_scream_shout 점화 |
|---|---|---|---|
| scream_1 | 0.997 | 5 | 예 |
| **scream_2** | **0.989** | 2 | **아니오** ← YAMNet 미검출 |
| scream_3 | 0.997 | 8 | 예 |
| scream_4 | 1.000 | 11 | 예 |
| scream_5 | 0.998 | 11 | 예 |
| Explosion_1 | 0.061 | 0 | 아니오 |
| Explosion_2 | 0.058 | 0 | 아니오 |
| Explosion_3 | 0.000 | 0 | 아니오 |
| glass_1~4 | 0.000~0.321 | 0 | 아니오 |

**깨끗한 분리**: scream 0.98~1.0 / non-scream ≤0.32(gap ~0.66). 결정적 발견: **scream_2는 YAMNet human_scream_shout가 미점화인데 헤드가 0.989로 잡는다** — 014가 "민감도 손실"로 기록한 바로 그 클립이다.

## 검증

```
cd go_port && go build ./... && go vet ./... && gofmt -l ./ && go test -race ./...   # 기본(detect 골든 포함) green
```

- **기본 게이트 green** — detect 골든은 이 config를 안 쓰므로 불변.
- **head OFF(새 config) = 014 기준선과 12/12 동일** — `__scream_head__` 클래스가 스코어 없으면 IDLE이라 무해(opt-in 회귀 안전).
- **head ON = seed_clips_scream_head.yaml 12/12 PASS**.

### head off→on 델타 (12클립 중 2건만 변화)

| 클립 | final | max | agg |
|---|---|---|---|
| **scream_2** | ATTENTION→**WARNING** | ATTENTION→**WARNING** | 1.151→**3.078** |
| scream_4 | EMERGENCY→WARNING | EMERGENCY→EMERGENCY(유지) | 4.158→3.806 |
| 나머지 10 | 불변 | 불변 | 불변 |

- **scream_2 = 핵심 성과**: 헤드가 YAMNet이 놓친 비명을 잡아 human_scream_shout 점화 → **014 민감도 손실 회복**(ATTENTION→WARNING).
- **scream_4**: max EMERGENCY **유지**(검출 보존). final이 클립 끝 디케이로 WARNING, agg 소폭 하락(4.158→3.806)은 강한 비명 → `loud_unknown` residual_max 억제(GD-070) 부수효과 — 잔차 이중계상만 줄어 더 정확.
- **non-scream 6클립 전부 불변**(head max ≤0.321 < onset 0.824) — 새 오탐 없음.

## 결정 / 근거

**[GD-077](../decisions.md#gd-077--scream-헤드-detect-연결-__scream_head__--human_scream_shout)**.

- **augment(추가 클래스) vs 교체**: 사용자 결정(GD-076)대로 augment. **함의**: 카테고리 내부 MAX라 헤드가 YAMNet **오탐을 억제하진 못하고**(더 높은 상태를 취함), YAMNet이 **놓친 것을 추가 검출**한다. 시드셋 이득이 정확히 후자(scream_2).
- **기준선 2개**: opt-in이라 head-off(`seed_clips.yaml`, 불변)·head-on(`seed_clips_scream_head.yaml`, 델타 고정) 분리.

## 알려진 한계

- **★FA 감소 미측정★**: 헤드의 헤드라인 가치(정밀도)는 시드셋에서 못 잰다 — **YAMNet이 비명으로 오탐하는 클립이 시드셋에 없다**(non-scream 6클립 모두 human_scream_shout 미점화). augment-MAX라 오탐 억제도 구조적으로 불가. → **020 연속오디오/네거 데이터**가 진짜 관문.
- **§3 임계값(0.915 등)은 시작점**이지 확정 아님 — 클립 5%FA 프록시, FA/hour 아님(INTEGRATION.md §5).
- **scream_4 final 디케이**: max는 보존이나 final EMERGENCY→WARNING. 알림 트리거는 max 기준이면 무해하나, final 기반 소비자가 있으면 확인 필요.
- **Explosion_1 head 0.807 순간 프레임**(018 관찰): 시드셋에선 human_scream_shout 미점화로 무해했으나, 020에서 발성 고혼동 네거 오탐 주시 대상.

## 다음 할 일

- **[020] 연속오디오 FA/hour** — 배포 관문. 연속 녹음 데이터 도착 후. Explosion류·발성 네거(아이 고함·환호·TV 비명·아기 울음, INTEGRATION.md §5-2) 오탐 측정.
- **RKNN**(후속): `.rknn` output_1 확인 + 헤드 INT16 변환.
- **일상음/무음 클립 추가** — FA 측정 실효화(013·019 공통 한계).
