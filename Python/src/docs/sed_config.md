# SED Event Detection Config 요약

**파일:** `configs/event_detection.yaml`
**카테고리:** 35개  |  **클래스:** 522개 (YAMNet 521 + synthetic 1)

## 전역 설정

### Level Gate (오탐 억제)
| 항목 | 값 |
|------|-----|
| min_rms_db_for_onset | -55.0 dB |
| silence_rms_db | -60.0 dB |
| weight_lmin_db / lmax_db | -55.0 / -25.0 dB |
| silence_decay_hold_scale | 0.5 |

### ClassSpec 기본값
| 항목 | 기본값 | 설명 |
|------|--------|------|
| ema_alpha | 0.3 | EMA 가중치 (높을수록 현재값 반영↑) |
| peak_hold_gamma | 0.85 | Peak-hold 감쇠 (높을수록 유지↑) |
| onset_threshold | 0.4 | IDLE→ONSET |
| active_threshold | 0.55 | ONSET→ACTIVE |
| decay_threshold | 0.3 | ACTIVE→DECAY |
| idle_threshold | 0.2 | DECAY→IDLE |
| onset_hold_steps | 1 (0.48s) | ONSET 최소 유지 |
| decay_hold_steps | 2 (0.96s) | DECAY 최소 유지 |
| recent_latch_steps | 10 (4.80s) | 최근 신호 유지 |

### Aggregate FSM (종합 severity)
| 방향 | NORMAL | ATTENTION | WARNING | EMERGENCY |
|------|--------|-----------|---------|-----------|
| 상승 (즉시) | - | ≥1.0 | ≥2.0 | ≥3.0 |
| 하강 (hold후) | <0.5 | <1.0 | <2.0 | - |

- hold_steps: 6 (2.88s)
- emergency_confirm_steps: 2
- score_influence: 0.3

---

## 카테고리 요약

| # | 카테고리 | weight | HARD/SOFT | 클래스 | esc | cooc | rpt | 용도 |
|---|----------|--------|-----------|--------|-----|------|-----|------|
| 1 | gunshot | 2.5 | HARD | 5 | Y | Y | - | 총기 위협 |
| 2 | explosion | 1.5 | HARD | 4 | Y | Y | - | 폭발 위협 |
| 3 | pyrotechnics | 1.0 | SOFT | 2 | - | Y | - | 불꽃놀이 |
| 4 | thunder | 1.0 | SOFT | 2 | - | - | - | 천둥/낙뢰 |
| 5 | glass_break_hard | 2.0 | HARD | 6 | Y | Y | - | 유리 파손 |
| 6 | wood_impact | 1.5 | HARD | 3 | - | Y | - | 목재 파괴 |
| 7 | physical_impact | 2.0 | HARD | 6 | Y | Y | - | 폭행/타격 |
| 8 | human_scream_shout | 2.5 | HARD | 5 | Y | - | - | 비명/고함 |
| 9 | human_crying_wailing | 2.5 | HARD | 3 | Y | - | - | 울음/통곡 |
| 10 | human_pain_groan | 2.5 | HARD | 3 | Y | - | - | 신음/고통 |
| 11 | human_respiratory | 2.5 | HARD | 5 | Y | - | - | 호흡 이상 |
| 12 | children_emergency | 2.5 | HARD | 2 | Y | - | - | 어린이 위급 |
| 13 | human_crowd | 2.0 | HARD | 5 | - | - | - | 군중 소란 |
| 14 | human_speech | 1.2 | SOFT | 5 | - | - | - | 대화/음성 |
| 15 | human_laughter | 1.1 | SOFT | 5 | - | - | - | 웃음 |
| 16 | human_singing | 1.1 | SOFT | 10 | - | - | - | 노래/음악적 음성 |
| 17 | children_normal | 1.5 | SOFT | 4 | - | - | - | 어린이 일반 |
| 18 | human_physiological | 1.2 | SOFT | 12 | - | - | - | 생리적 소리 |
| 19 | human_body_movement | 2.0 | HARD | 8 | - | - | - | 신체 동작 |
| 20 | animal_domestic | 1.5 | HARD | 14 | - | - | - | 반려동물 |
| 21 | animal_livestock | 1.5 | SOFT | 22 | - | - | - | 가축 |
| 22 | animal_wild | 1.0 | SOFT | 29 | - | - | - | 야생동물 |
| 23 | music_instrument | 1.0 | SOFT | 79 | - | - | - | 악기 |
| 24 | music_genre | 0.5 | SOFT | 66 | - | - | - | 음악 장르 |
| 25 | nature_weather | 1.1 | SOFT | 15 | - | - | - | 자연/날씨 |
| 26 | vehicle_transport | 1.5 | SOFT | 50 | - | - | - | 차량/교통 |
| 27 | door_indoor | 1.8 | SOFT | 34 | - | - | - | 실내 생활음 |
| 28 | telephone | 1.5 | HARD | 7 | - | - | - | 전화/통신 |
| 29 | mechanism_tools | 1.5 | SOFT | 24 | - | - | - | 기계/공구 |
| 30 | liquid | 1.1 | SOFT | 13 | - | - | - | 액체 |
| 31 | general_physical | 1.2 | SOFT | 35 | - | - | - | 물리/마찰음 |
| 32 | acoustic_environment | 0.5 | SOFT | 27 | - | - | - | 음향 환경 |
| 33 | siren | 2.5 | HARD | 6 | - | Y | Y | 사이렌 |
| 34 | alarm | 2.3 | HARD | 5 | - | Y | Y | 경보 알람 |
| 35 | loud_unknown | 2.3 | HARD | 1 | - | - | - | 미분류 큰소리 |

---

## 카테고리별 클래스 상세

### gunshot (weight: 2.5, HARD)
> 총기 위협

- **sustained_escalation:** 6steps→1.2x, 12steps→1.5x
- **cooccur_latch:** min_labels=2, latch=8steps

| label | ema_α | onset | active | decay | idle | hold_on | hold_dc | latch |
|-------|-------|-------|--------|-------|------|---------|---------|-------|
| Gunshot, gunfire * | 0.50 | 0.28 | 0.45 | 0.25 | 0.18 | 1 | 4 | 16 |
| Machine gun * | 0.50 | 0.28 | 0.45 | 0.25 | 0.18 | 1 | 5 | 20 |
| Artillery fire * | 0.50 | 0.28 | 0.45 | 0.25 | 0.18 | 1 | 5 | 20 |
| Fusillade * | 0.50 | 0.28 | 0.45 | 0.25 | 0.18 | 1 | 5 | 20 |
| Cap gun | 0.50 | 0.35 | 0.50 | 0.28 | 0.20 | 1 | 3 | 10 |

<details><summary>subpattern_bonus 설정</summary>

**Gunshot, gunfire** (cap=0.12):
- `Explosion, Burst, pop, Artillery fire` ≥0.15 → +0.07
- `Whoosh, swoosh, swish, Vehicle, Wind` ≥0.12 → +0.04

**Machine gun** (cap=0.12):
- `Explosion, Burst, pop, Artillery fire` ≥0.15 → +0.07
- `Whoosh, swoosh, swish, Vehicle, Wind` ≥0.12 → +0.04

**Artillery fire** (cap=0.12):
- `Explosion, Burst, pop, Artillery fire` ≥0.15 → +0.07
- `Whoosh, swoosh, swish, Vehicle, Wind` ≥0.12 → +0.04

**Fusillade** (cap=0.12):
- `Gunshot, gunfire, Machine gun, Explosion` ≥0.15 → +0.07
- `Whoosh, swoosh, swish, Vehicle, Wind` ≥0.12 → +0.04

</details>

### explosion (weight: 1.5, HARD)
> 폭발 위협

- **sustained_escalation:** 8steps→1.3x, 20steps→1.6x
- **cooccur_latch:** min_labels=2, latch=8steps

| label | ema_α | onset | active | decay | idle | hold_on | hold_dc | latch |
|-------|-------|-------|--------|-------|------|---------|---------|-------|
| Explosion * | 0.50 | 0.28 | 0.45 | 0.24 | 0.16 | 1 | 4 | 20 |
| Burst, pop * | 0.50 | 0.28 | 0.45 | 0.24 | 0.16 | 1 | 4 | 20 |
| Eruption * | 0.40 | 0.30 | 0.45 | 0.24 | 0.16 | 1 | 5 | 20 |
| Boom * | 0.50 | 0.28 | 0.45 | 0.24 | 0.16 | 1 | 4 | 16 |

<details><summary>subpattern_bonus 설정</summary>

**Explosion** (cap=0.12):
- `Gunshot, gunfire, Machine gun, Artillery fire` ≥0.15 → +0.07
- `Whoosh, swoosh, swish, Vehicle, Wind` ≥0.12 → +0.04

**Burst, pop** (cap=0.12):
- `Gunshot, gunfire, Machine gun, Artillery fire` ≥0.15 → +0.07
- `Whoosh, swoosh, swish, Vehicle, Wind` ≥0.12 → +0.04

**Eruption** (cap=0.12):
- `Explosion, Boom, Burst, pop` ≥0.15 → +0.07
- `Whoosh, swoosh, swish, Rumble` ≥0.12 → +0.04

**Boom** (cap=0.12):
- `Explosion, Gunshot, gunfire, Artillery fire` ≥0.15 → +0.07
- `Whoosh, swoosh, swish, Rumble` ≥0.12 → +0.04

</details>

### pyrotechnics (weight: 1.0, SOFT)
> 불꽃놀이

- **cooccur_latch:** min_labels=2, latch=6steps

| label | ema_α | onset | active | decay | idle | hold_on | hold_dc | latch |
|-------|-------|-------|--------|-------|------|---------|---------|-------|
| Fireworks * | 0.50 | 0.25 | 0.55 | 0.30 | 0.20 | 1 | 3 | 12 |
| Firecracker * | 0.50 | 0.25 | 0.55 | 0.30 | 0.20 | 1 | 3 | 12 |

<details><summary>subpattern_bonus 설정</summary>

**Fireworks** (cap=0.12):
- `Explosion, Burst, pop, Artillery fire` ≥0.15 → +0.07
- `Whoosh, swoosh, swish, Vehicle, Wind` ≥0.12 → +0.04

**Firecracker** (cap=0.12):
- `Explosion, Burst, pop, Artillery fire` ≥0.15 → +0.07
- `Whoosh, swoosh, swish, Vehicle, Wind` ≥0.12 → +0.04

</details>

### thunder (weight: 1.0, SOFT)
> 천둥/낙뢰

| label | ema_α | onset | active | decay | idle | hold_on | hold_dc | latch |
|-------|-------|-------|--------|-------|------|---------|---------|-------|
| Thunder * | 0.35 | 0.30 | 0.45 | 0.22 | 0.14 | 1 | 5 | 16 |
| Thunderstorm * | 0.22 | 0.28 | 0.42 | 0.20 | 0.12 | 2 | 6 | 20 |

<details><summary>subpattern_bonus 설정</summary>

**Thunder** (cap=0.1):
- `Thunderstorm, Rain, Wind` ≥0.12 → +0.06
- `Rain on surface, Raindrop` ≥0.1 → +0.03

**Thunderstorm** (cap=0.1):
- `Thunder, Rain, Wind` ≥0.12 → +0.06
- `Rain on surface, Raindrop` ≥0.1 → +0.03

</details>

### glass_break_hard (weight: 2.0, HARD)
> 유리 파손

- **sustained_escalation:** 8steps→1.3x, 20steps→1.6x
- **cooccur_latch:** min_labels=2, latch=8steps

| label | ema_α | onset | active | decay | idle | hold_on | hold_dc | latch |
|-------|-------|-------|--------|-------|------|---------|---------|-------|
| Glass | 0.50 | 0.30 | 0.45 | 0.25 | 0.18 | 1 | 4 | 16 |
| Shatter | 0.50 | 0.30 | 0.45 | 0.25 | 0.18 | 1 | 4 | 16 |
| Breaking | 0.50 | 0.30 | 0.45 | 0.25 | 0.18 | 1 | 4 | 16 |
| Crack | 0.50 | 0.30 | 0.45 | 0.25 | 0.18 | 1 | 3 | 12 |
| Smash, crash | 0.45 | 0.30 | 0.45 | 0.25 | 0.18 | 1 | 4 | 16 |
| Chink, clink | 0.40 | 0.35 | 0.50 | 0.28 | 0.20 | 1 | 3 | 10 |

### wood_impact (weight: 1.5, HARD)
> 목재 파괴

- **cooccur_latch:** min_labels=2, latch=6steps

| label | ema_α | onset | active | decay | idle | hold_on | hold_dc | latch |
|-------|-------|-------|--------|-------|------|---------|---------|-------|
| Wood * | 0.35 | 0.35 | 0.50 | 0.28 | 0.20 | 1 | 3 | 12 |
| Chop | 0.45 | 0.35 | 0.50 | 0.28 | 0.20 | 1 | 3 | 12 |
| Splinter | 0.40 | 0.35 | 0.50 | 0.28 | 0.20 | 1 | 3 | 12 |

<details><summary>subpattern_bonus 설정</summary>

**Wood** (cap=0.1):
- `Chop, Splinter, Breaking, Crack` ≥0.15 → +0.06
- `Smash, crash, Glass, Shatter` ≥0.12 → +0.04

</details>

### physical_impact (weight: 2.0, HARD)
> 폭행/타격

- **sustained_escalation:** 6steps→1.3x, 15steps→1.5x
- **cooccur_latch:** min_labels=2, latch=6steps

| label | ema_α | onset | active | decay | idle | hold_on | hold_dc | latch |
|-------|-------|-------|--------|-------|------|---------|---------|-------|
| Bang * | 0.50 | 0.35 | 0.50 | 0.28 | 0.20 | 1 | 3 | 12 |
| Thump, thud | 0.40 | 0.35 | 0.50 | 0.28 | 0.20 | 1 | 3 | 12 |
| Thunk | 0.40 | 0.35 | 0.50 | 0.28 | 0.20 | 1 | 3 | 12 |
| Slap, smack * | 0.50 | 0.35 | 0.50 | 0.28 | 0.20 | 1 | 3 | 14 |
| Whack, thwack * | 0.50 | 0.35 | 0.50 | 0.28 | 0.20 | 1 | 3 | 14 |
| Whip | 0.50 | 0.38 | 0.52 | 0.28 | 0.20 | 1 | 3 | 10 |

<details><summary>subpattern_bonus 설정</summary>

**Bang** (cap=0.1):
- `Screaming, Shout, Yell, Crying, sobbing` ≥0.15 → +0.07
- `Smash, crash, Breaking, Glass` ≥0.12 → +0.04

**Slap, smack** (cap=0.1):
- `Screaming, Shout, Yell, Crying, sobbing` ≥0.15 → +0.07
- `Whack, thwack, Bang, Thump, thud` ≥0.12 → +0.04

**Whack, thwack** (cap=0.1):
- `Screaming, Shout, Yell, Crying, sobbing` ≥0.15 → +0.07
- `Slap, smack, Bang, Thump, thud` ≥0.12 → +0.04

</details>

### human_scream_shout (weight: 2.5, HARD)
> 비명/고함

- **sustained_escalation:** 10steps→1.2x, 25steps→1.5x

| label | ema_α | onset | active | decay | idle | hold_on | hold_dc | latch |
|-------|-------|-------|--------|-------|------|---------|---------|-------|
| Screaming * | 0.45 | 0.34 | 0.45 | 0.24 | 0.16 | 1 | 4 | 20 |
| Shout * | 0.55 | 0.38 | 0.48 | 0.25 | 0.18 | 1 | 4 | 16 |
| Yell * | 0.51 | 0.38 | 0.48 | 0.25 | 0.18 | 1 | 4 | 16 |
| Bellow | 0.50 | 0.38 | 0.48 | 0.25 | 0.18 | 1 | 4 | 16 |
| Whoop | 0.50 | 0.38 | 0.48 | 0.25 | 0.18 | 1 | 3 | 12 |

<details><summary>subpattern_bonus 설정</summary>

**Screaming** (cap=0.1):
- `Groan, Grunt, Wail, moan, Crying, sobbing, Whimper` ≥0.16 → +0.06
- `Crowd, Sound effect, Sigh` ≥0.12 → +0.03

**Shout** (cap=0.1):
- `Groan, Grunt, Wail, moan, Crying, sobbing, Whimper` ≥0.16 → +0.06
- `Crowd, Sound effect, Sigh` ≥0.12 → +0.03

**Yell** (cap=0.1):
- `Groan, Grunt, Wail, moan, Crying, sobbing, Whimper` ≥0.16 → +0.06
- `Crowd, Sound effect, Sigh` ≥0.12 → +0.03

</details>

### human_crying_wailing (weight: 2.5, HARD)
> 울음/통곡

- **sustained_escalation:** 10steps→1.2x, 25steps→1.5x

| label | ema_α | onset | active | decay | idle | hold_on | hold_dc | latch |
|-------|-------|-------|--------|-------|------|---------|---------|-------|
| Crying, sobbing * | 0.40 | 0.33 | 0.45 | 0.25 | 0.18 | 2 | 5 | 24 |
| Wail, moan * | 0.25 | 0.33 | 0.45 | 0.25 | 0.18 | 2 | 5 | 24 |
| Whimper * | 0.25 | 0.33 | 0.45 | 0.25 | 0.18 | 2 | 5 | 24 |

<details><summary>subpattern_bonus 설정</summary>

**Crying, sobbing** (cap=0.1):
- `Screaming, Shout, Yell, Wail, moan, Whimper` ≥0.16 → +0.06
- `Groan, Grunt, Sigh` ≥0.12 → +0.03

**Wail, moan** (cap=0.1):
- `Screaming, Shout, Yell, Crying, sobbing, Whimper` ≥0.16 → +0.06
- `Groan, Grunt, Sigh` ≥0.12 → +0.03

**Whimper** (cap=0.1):
- `Screaming, Shout, Yell, Crying, sobbing, Wail, moan` ≥0.16 → +0.06
- `Groan, Grunt, Sigh` ≥0.12 → +0.03

</details>

### human_pain_groan (weight: 2.5, HARD)
> 신음/고통

- **sustained_escalation:** 6steps→1.2x, 10steps→1.5x

| label | ema_α | onset | active | decay | idle | hold_on | hold_dc | latch |
|-------|-------|-------|--------|-------|------|---------|---------|-------|
| Groan * | 0.45 | 0.33 | 0.48 | 0.25 | 0.18 | 2 | 5 | 24 |
| Grunt * | 0.28 | 0.35 | 0.48 | 0.25 | 0.18 | 2 | 4 | 20 |
| Sigh | 0.25 | 0.35 | 0.50 | 0.28 | 0.20 | 2 | 4 | 16 |

<details><summary>subpattern_bonus 설정</summary>

**Groan** (cap=0.1):
- `Screaming, Shout, Yell, Wail, moan` ≥0.16 → +0.06
- `Crying, sobbing, Sound effect, Sigh` ≥0.12 → +0.03

**Grunt** (cap=0.1):
- `Screaming, Shout, Yell, Wail, moan` ≥0.16 → +0.06
- `Crying, sobbing, Sound effect, Sigh` ≥0.12 → +0.03

</details>

### human_respiratory (weight: 2.5, HARD)
> 호흡 이상

- **sustained_escalation:** 12steps→1.2x, 30steps→1.5x

| label | ema_α | onset | active | decay | idle | hold_on | hold_dc | latch |
|-------|-------|-------|--------|-------|------|---------|---------|-------|
| Breathing * | 0.22 | 0.35 | 0.48 | 0.25 | 0.18 | 3 | 6 | 30 |
| Wheeze * | 0.22 | 0.33 | 0.48 | 0.25 | 0.18 | 3 | 6 | 30 |
| Gasp | 0.30 | 0.38 | 0.48 | 0.25 | 0.18 | 2 | 4 | 20 |
| Pant | 0.25 | 0.35 | 0.48 | 0.25 | 0.18 | 2 | 5 | 24 |
| Cough | 0.30 | 0.38 | 0.48 | 0.25 | 0.18 | 2 | 4 | 20 |

<details><summary>subpattern_bonus 설정</summary>

**Breathing** (cap=0.1):
- `Screaming, Shout, Yell, Wail, moan` ≥0.16 → +0.06
- `Crying, sobbing, Sound effect, Sigh` ≥0.12 → +0.03

**Wheeze** (cap=0.1):
- `Screaming, Shout, Yell, Wail, moan` ≥0.16 → +0.06
- `Crying, sobbing, Sound effect, Sigh` ≥0.12 → +0.03

</details>

### children_emergency (weight: 2.5, HARD)
> 어린이 위급

- **sustained_escalation:** 8steps→1.2x, 20steps→1.5x

| label | ema_α | onset | active | decay | idle | hold_on | hold_dc | latch |
|-------|-------|-------|--------|-------|------|---------|---------|-------|
| Children shouting * | 0.55 | 0.38 | 0.48 | 0.25 | 0.18 | 1 | 4 | 16 |
| Baby cry, infant cry * | 0.35 | 0.33 | 0.45 | 0.25 | 0.18 | 2 | 5 | 24 |

<details><summary>subpattern_bonus 설정</summary>

**Children shouting** (cap=0.1):
- `Screaming, Crying, sobbing, Wail, moan, Baby cry, infant cry` ≥0.16 → +0.06
- `Children playing, Child speech, kid speaking` ≥0.12 → +0.03

**Baby cry, infant cry** (cap=0.1):
- `Screaming, Crying, sobbing, Wail, moan, Children shouting` ≥0.16 → +0.06
- `Children playing, Child speech, kid speaking` ≥0.12 → +0.03

</details>

### human_crowd (weight: 2.0, HARD)
> 군중 소란

| label | ema_α | onset | active | decay | idle | hold_on | hold_dc | latch |
|-------|-------|-------|--------|-------|------|---------|---------|-------|
| Crowd | 0.25 | 0.33 | 0.45 | 0.25 | 0.18 | 1 | 5 | 14 |
| Hubbub, speech noise, speech babble | 0.25 | 0.33 | 0.45 | 0.25 | 0.18 | 1 | 5 | 14 |
| Chatter | 0.25 | 0.35 | 0.48 | 0.28 | 0.20 | 1 | 3 | 10 |
| Cheering | 0.30 | 0.35 | 0.48 | 0.28 | 0.20 | 1 | 3 | 10 |
| Applause | 0.30 | 0.35 | 0.48 | 0.28 | 0.20 | 1 | 3 | 10 |

### human_speech (weight: 1.2, SOFT)
> 대화/음성

| label | ema_α | onset | active | decay | idle | hold_on | hold_dc | latch |
|-------|-------|-------|--------|-------|------|---------|---------|-------|
| Speech | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 | 1 | 3 | 10 |
| Conversation | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 | 1 | 3 | 10 |
| Narration, monologue | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 | 1 | 3 | 10 |
| Babbling | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 | 1 | 3 | 10 |
| Whispering | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 | 1 | 3 | 10 |

### human_laughter (weight: 1.1, SOFT)
> 웃음

| label | ema_α | onset | active | decay | idle | hold_on | hold_dc | latch |
|-------|-------|-------|--------|-------|------|---------|---------|-------|
| Laughter | 0.30 | 0.35 | 0.55 | 0.30 | 0.20 | 1 | 3 | 10 |
| Giggle | 0.30 | 0.35 | 0.55 | 0.30 | 0.20 | 1 | 3 | 10 |
| Snicker | 0.30 | 0.35 | 0.55 | 0.30 | 0.20 | 1 | 3 | 10 |
| Belly laugh | 0.30 | 0.35 | 0.55 | 0.30 | 0.20 | 1 | 3 | 10 |
| Chuckle, chortle | 0.30 | 0.35 | 0.55 | 0.30 | 0.20 | 1 | 3 | 10 |

### human_singing (weight: 1.1, SOFT)
> 노래/음악적 음성

| label | ema_α | onset | active | decay | idle | hold_on | hold_dc | latch |
|-------|-------|-------|--------|-------|------|---------|---------|-------|
| Singing | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 | 1 | 3 | 10 |
| Humming | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 | 1 | 3 | 10 |
| Whistling | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 | 1 | 3 | 10 |
| Rapping | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 | 1 | 3 | 10 |
| Speech synthesizer | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 | 1 | 2 | 10 |
| Choir | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 | 1 | 2 | 10 |
| Yodeling | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 | 1 | 2 | 10 |
| Chant | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 | 1 | 2 | 10 |
| Mantra | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 | 1 | 2 | 10 |
| Synthetic singing | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 | 1 | 2 | 10 |

### children_normal (weight: 1.5, SOFT)
> 어린이 일반

| label | ema_α | onset | active | decay | idle | hold_on | hold_dc | latch |
|-------|-------|-------|--------|-------|------|---------|---------|-------|
| Child speech, kid speaking | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 | 1 | 3 | 10 |
| Baby laughter | 0.30 | 0.35 | 0.55 | 0.30 | 0.20 | 1 | 3 | 10 |
| Child singing | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 | 1 | 3 | 10 |
| Children playing | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 | 1 | 3 | 10 |

### human_physiological (weight: 1.2, SOFT)
> 생리적 소리

| label | ema_α | onset | active | decay | idle | hold_on | hold_dc | latch |
|-------|-------|-------|--------|-------|------|---------|---------|-------|
| Snoring | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 | 1 | 3 | 10 |
| Snort | 0.30 | 0.38 | 0.55 | 0.30 | 0.20 | 1 | 3 | 8 |
| Throat clearing | 0.30 | 0.38 | 0.55 | 0.30 | 0.20 | 1 | 3 | 8 |
| Sneeze | 0.35 | 0.38 | 0.55 | 0.30 | 0.20 | 1 | 3 | 8 |
| Sniff | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 | 1 | 3 | 8 |
| Chewing, mastication | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 | 1 | 3 | 8 |
| Biting | 0.25 | 0.38 | 0.55 | 0.30 | 0.20 | 1 | 3 | 8 |
| Gargling | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 | 1 | 3 | 8 |
| Stomach rumble | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 | 1 | 3 | 8 |
| Burping, eructation | 0.30 | 0.38 | 0.55 | 0.30 | 0.20 | 1 | 3 | 8 |
| Hiccup | 0.30 | 0.38 | 0.55 | 0.30 | 0.20 | 1 | 3 | 8 |
| Fart | 0.30 | 0.38 | 0.55 | 0.30 | 0.20 | 1 | 3 | 8 |

### human_body_movement (weight: 2.0, HARD)
> 신체 동작

| label | ema_α | onset | active | decay | idle | hold_on | hold_dc | latch |
|-------|-------|-------|--------|-------|------|---------|---------|-------|
| Run | 0.30 | 0.33 | 0.45 | 0.25 | 0.18 | 1 | 4 | 12 |
| Shuffle | 0.25 | 0.35 | 0.48 | 0.28 | 0.20 | 1 | 3 | 8 |
| Walk, footsteps | 0.25 | 0.33 | 0.45 | 0.25 | 0.18 | 1 | 4 | 12 |
| Hands | 0.25 | 0.35 | 0.48 | 0.28 | 0.20 | 1 | 3 | 8 |
| Finger snapping | 0.30 | 0.38 | 0.50 | 0.28 | 0.20 | 1 | 3 | 8 |
| Clapping | 0.30 | 0.33 | 0.45 | 0.25 | 0.18 | 1 | 4 | 12 |
| Heart sounds, heartbeat | 0.22 | 0.38 | 0.50 | 0.30 | 0.22 | 1 | 3 | 8 |
| Heart murmur | 0.22 | 0.38 | 0.50 | 0.30 | 0.22 | 1 | 3 | 8 |

### animal_domestic (weight: 1.5, HARD)
> 반려동물

| label | ema_α | onset | active | decay | idle | hold_on | hold_dc | latch |
|-------|-------|-------|--------|-------|------|---------|---------|-------|
| Animal | 0.30 | 0.35 | 0.48 | 0.28 | 0.20 | 1 | 3 | 10 |
| Domestic animals, pets | 0.30 | 0.35 | 0.48 | 0.28 | 0.20 | 1 | 3 | 10 |
| Dog | 0.30 | 0.35 | 0.48 | 0.28 | 0.20 | 1 | 3 | 10 |
| Bark | 0.35 | 0.33 | 0.45 | 0.25 | 0.18 | 1 | 4 | 14 |
| Yip | 0.35 | 0.35 | 0.48 | 0.28 | 0.20 | 1 | 3 | 10 |
| Howl | 0.25 | 0.33 | 0.45 | 0.25 | 0.18 | 1 | 5 | 16 |
| Bow-wow | 0.30 | 0.35 | 0.48 | 0.28 | 0.20 | 1 | 3 | 10 |
| Growling | 0.25 | 0.33 | 0.45 | 0.25 | 0.18 | 1 | 4 | 14 |
| Whimper (dog) | 0.30 | 0.35 | 0.45 | 0.25 | 0.18 | 1 | 4 | 14 |
| Cat | 0.30 | 0.35 | 0.48 | 0.28 | 0.20 | 1 | 3 | 10 |
| Purr | 0.22 | 0.35 | 0.48 | 0.28 | 0.20 | 1 | 3 | 8 |
| Meow | 0.30 | 0.35 | 0.48 | 0.28 | 0.20 | 1 | 3 | 10 |
| Hiss | 0.35 | 0.33 | 0.45 | 0.25 | 0.18 | 1 | 3 | 12 |
| Caterwaul | 0.25 | 0.33 | 0.45 | 0.25 | 0.18 | 1 | 5 | 16 |

### animal_livestock (weight: 1.5, SOFT)
> 가축

| label | ema_α | onset | active | decay | idle |
|-------|-------|-------|--------|-------|------|
| Livestock, farm animals, working animals | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Horse | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Clip-clop | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Neigh, whinny | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Cattle, bovinae | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Moo | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Cowbell | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Pig | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Oink | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Goat | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Bleat | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Sheep | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Fowl | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Chicken, rooster | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Cluck | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Crowing, cock-a-doodle-doo | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Turkey | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Gobble | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Duck | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Quack | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Goose | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Honk | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |

### animal_wild (weight: 1.0, SOFT)
> 야생동물

| label | ema_α | onset | active | decay | idle |
|-------|-------|-------|--------|-------|------|
| Wild animals | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Roaring cats (lions, tigers) | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Roar | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Bird | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Bird vocalization, bird call, bird song | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Chirp, tweet | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Squawk | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Pigeon, dove | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Coo | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Crow | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Caw | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Owl | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Hoot | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Bird flight, flapping wings | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Canidae, dogs, wolves | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Rodents, rats, mice | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Mouse | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Patter | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Insect | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Cricket | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Mosquito | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Fly, housefly | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Buzz | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Bee, wasp, etc. | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Frog | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Croak | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Snake | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Rattle | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Whale vocalization | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |

### music_instrument (weight: 1.0, SOFT)
> 악기

| label | ema_α | onset | active | decay | idle |
|-------|-------|-------|--------|-------|------|
| Music | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Musical instrument | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Plucked string instrument | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Guitar | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Electric guitar | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Bass guitar | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Acoustic guitar | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Steel guitar, slide guitar | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Tapping (guitar technique) | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Strum | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Banjo | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Sitar | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Mandolin | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Zither | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Ukulele | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Keyboard (musical) | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Piano | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Electric piano | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Organ | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Electronic organ | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Hammond organ | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Synthesizer | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Sampler | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Harpsichord | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Percussion | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Drum kit | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Drum machine | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Drum | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Snare drum | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Rimshot | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Drum roll | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Bass drum | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Timpani | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Tabla | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Cymbal | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Hi-hat | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Wood block | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Tambourine | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Rattle (instrument) | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Maraca | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Gong | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Tubular bells | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Mallet percussion | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Marimba, xylophone | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Glockenspiel | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Vibraphone | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Steelpan | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Orchestra | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Brass instrument | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| French horn | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Trumpet | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Trombone | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Bowed string instrument | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| String section | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Violin, fiddle | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Pizzicato | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Cello | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Double bass | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Wind instrument, woodwind instrument | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Flute | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Saxophone | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Clarinet | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Harp | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Bell | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Church bell | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Jingle bell | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Bicycle bell | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Tuning fork | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Chime | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Wind chime | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Change ringing (campanology) | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Harmonica | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Accordion | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Bagpipes | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Didgeridoo | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Shofar | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Theremin | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Singing bowl | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Scratching (performance technique) | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |

### music_genre (weight: 0.5, SOFT)
> 음악 장르

| label | ema_α | onset | active | decay | idle |
|-------|-------|-------|--------|-------|------|
| Pop music | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Hip hop music | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Beatboxing | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Rock music | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Heavy metal | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Punk rock | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Grunge | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Progressive rock | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Rock and roll | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Psychedelic rock | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Rhythm and blues | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Soul music | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Reggae | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Country | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Swing music | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Bluegrass | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Funk | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Folk music | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Middle Eastern music | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Jazz | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Disco | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Classical music | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Opera | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Electronic music | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| House music | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Techno | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Dubstep | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Drum and bass | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Electronica | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Electronic dance music | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Ambient music | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Trance music | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Music of Latin America | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Salsa music | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Flamenco | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Blues | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Music for children | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| New-age music | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Vocal music | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| A capella | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Music of Africa | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Afrobeat | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Christian music | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Gospel music | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Music of Asia | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Carnatic music | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Music of Bollywood | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Ska | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Traditional music | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Independent music | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Song | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Background music | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Theme music | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Jingle (music) | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Soundtrack music | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Lullaby | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Video game music | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Christmas music | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Dance music | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Wedding music | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Happy music | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Sad music | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Tender music | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Exciting music | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Angry music | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Scary music | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |

### nature_weather (weight: 1.1, SOFT)
> 자연/날씨

| label | ema_α | onset | active | decay | idle |
|-------|-------|-------|--------|-------|------|
| Wind | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Rustling leaves | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Wind noise (microphone) | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Water | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Rain | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Raindrop | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Rain on surface | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Stream | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Waterfall | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Ocean | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Waves, surf | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Steam | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Gurgling | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Fire | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Crackle | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |

### vehicle_transport (weight: 1.5, SOFT)
> 차량/교통

| label | ema_α | onset | active | decay | idle |
|-------|-------|-------|--------|-------|------|
| Vehicle | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Boat, Water vehicle | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Sailboat, sailing ship | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Rowboat, canoe, kayak | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Motorboat, speedboat | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Ship | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Motor vehicle (road) | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Car | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Vehicle horn, car horn, honking | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Toot | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Car alarm | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Power windows, electric windows | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Skidding | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Tire squeal | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Car passing by | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Race car, auto racing | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Truck | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Air brake | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Air horn, truck horn | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Reversing beeps | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Ice cream truck, ice cream van | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Bus | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Motorcycle | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Traffic noise, roadway noise | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Rail transport | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Train | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Train whistle | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Train horn | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Railroad car, train wagon | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Train wheels squealing | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Subway, metro, underground | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Aircraft | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Aircraft engine | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Jet engine | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Propeller, airscrew | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Helicopter | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Fixed-wing aircraft, airplane | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Bicycle | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Skateboard | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Engine | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Light engine (high frequency) | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Dental drill, dentist's drill | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Lawn mower | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Chainsaw | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Medium engine (mid frequency) | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Heavy engine (low frequency) | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Engine knocking | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Engine starting | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Idling | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Accelerating, revving, vroom | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |

### door_indoor (weight: 1.8, SOFT)
> 실내 생활음

| label | ema_α | onset | active | decay | idle |
|-------|-------|-------|--------|-------|------|
| Door | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Doorbell | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Ding-dong | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Sliding door | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Slam | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Knock | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Tap | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Squeak | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Cupboard open or close | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Drawer open or close | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Dishes, pots, and pans | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Cutlery, silverware | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Chopping (food) | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Frying (food) | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Microwave oven | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Blender | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Water tap, faucet | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Sink (filling or washing) | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Bathtub (filling or washing) | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Hair dryer | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Toilet flush | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Toothbrush | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Electric toothbrush | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Vacuum cleaner | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Zipper (clothing) | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Keys jangling | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Coin (dropping) | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Scissors | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Electric shaver, electric razor | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Shuffling cards | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Typing | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Typewriter | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Computer keyboard | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Writing | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |

### telephone (weight: 1.5, HARD)
> 전화/통신

| label | ema_α | onset | active | decay | idle | hold_on | hold_dc | latch |
|-------|-------|-------|--------|-------|------|---------|---------|-------|
| Telephone | 0.25 | 0.35 | 0.48 | 0.28 | 0.20 | 1 | 3 | 10 |
| Telephone bell ringing | 0.22 | 0.30 | 0.42 | 0.22 | 0.14 | 1 | 5 | 16 |
| Ringtone | 0.22 | 0.30 | 0.42 | 0.22 | 0.14 | 1 | 5 | 16 |
| Telephone dialing, DTMF | 0.25 | 0.35 | 0.48 | 0.28 | 0.20 | 1 | 3 | 10 |
| Dial tone | 0.22 | 0.32 | 0.45 | 0.25 | 0.18 | 1 | 4 | 12 |
| Busy signal | 0.22 | 0.32 | 0.45 | 0.25 | 0.18 | 1 | 4 | 12 |
| Alarm clock | 0.28 | 0.30 | 0.42 | 0.22 | 0.14 | 1 | 5 | 16 |

### mechanism_tools (weight: 1.5, SOFT)
> 기계/공구

| label | ema_α | onset | active | decay | idle |
|-------|-------|-------|--------|-------|------|
| Whistle | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Steam whistle | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Mechanisms | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Ratchet, pawl | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Clock | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Tick | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Tick-tock | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Gears | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Pulleys | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Sewing machine | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Mechanical fan | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Air conditioning | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Cash register | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Printer | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Camera | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Single-lens reflex camera | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Tools | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Hammer | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Jackhammer | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Sawing | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Filing (rasp) | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Sanding | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Power tool | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Drill | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |

### liquid (weight: 1.1, SOFT)
> 액체

| label | ema_α | onset | active | decay | idle |
|-------|-------|-------|--------|-------|------|
| Liquid | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Splash, splatter | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Slosh | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Squish | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Drip | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Pour | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Trickle, dribble | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Gush | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Fill (with liquid) | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Spray | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Pump (liquid) | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Stir | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Boiling | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |

### general_physical (weight: 1.2, SOFT)
> 물리/마찰음

| label | ema_α | onset | active | decay | idle |
|-------|-------|-------|--------|-------|------|
| Sonar | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Arrow | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Whoosh, swoosh, swish | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Electronic tuner | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Effects unit | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Chorus effect | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Basketball bounce | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Bouncing | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Flap | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Scratch | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Scrape | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Rub | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Roll | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Crushing | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Crumpling, crinkling | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Tearing | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Beep, bleep | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Ping | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Ding | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Clang | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Squeal | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Creak | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Rustle | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Whir | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Clatter | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Sizzle | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Clicking | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Clickety-clack | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Rumble | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Plop | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Jingle, tinkle | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Hum | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Zing | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Boing | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |
| Crunch | 0.25 | 0.35 | 0.55 | 0.30 | 0.20 |

### acoustic_environment (weight: 0.5, SOFT)
> 음향 환경

| label | ema_α | onset | active | decay | idle |
|-------|-------|-------|--------|-------|------|
| Silence | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Sine wave | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Harmonic | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Chirp tone | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Sound effect | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Pulse | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Inside, small room | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Inside, large room or hall | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Inside, public space | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Outside, urban or manmade | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Outside, rural or natural | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Reverberation | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Echo | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Noise | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Environmental noise | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Static | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Mains hum | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Distortion | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Sidetone | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Cacophony | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| White noise | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Pink noise | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Throbbing | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Vibration | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Television | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Radio | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |
| Field recording | 0.22 | 0.35 | 0.55 | 0.30 | 0.20 |

### siren (weight: 2.5, HARD)
> 사이렌

- **cooccur_latch:** min_labels=2, latch=10steps
- **repeat:** window=40steps, min_hits=2

| label | ema_α | onset | active | decay | idle | hold_on | hold_dc | latch |
|-------|-------|-------|--------|-------|------|---------|---------|-------|
| Siren * | 0.22 | 0.28 | 0.42 | 0.22 | 0.14 | 1 | 6 | 24 |
| Civil defense siren * | 0.20 | 0.25 | 0.40 | 0.20 | 0.12 | 2 | 8 | 30 |
| Police car (siren) * | 0.25 | 0.28 | 0.42 | 0.22 | 0.14 | 1 | 6 | 24 |
| Ambulance (siren) * | 0.25 | 0.28 | 0.42 | 0.22 | 0.14 | 1 | 6 | 24 |
| Fire engine, fire truck (siren) * | 0.25 | 0.28 | 0.42 | 0.22 | 0.14 | 1 | 6 | 24 |
| Emergency vehicle * | 0.25 | 0.30 | 0.45 | 0.24 | 0.16 | 1 | 5 | 20 |

<details><summary>subpattern_bonus 설정</summary>

**Siren** (cap=0.1):
- `Emergency vehicle, Civil defense siren, Police car (siren), Ambulance (siren)` ≥0.1 → +0.06
- `Vehicle, Traffic noise, roadway noise` ≥0.1 → +0.03

**Civil defense siren** (cap=0.1):
- `Siren, Emergency vehicle, Alarm` ≥0.1 → +0.06
- `Foghorn, Vehicle` ≥0.1 → +0.03

**Police car (siren)** (cap=0.1):
- `Siren, Emergency vehicle, Ambulance (siren), Fire engine, fire truck (siren)` ≥0.1 → +0.06
- `Vehicle, Traffic noise, roadway noise` ≥0.1 → +0.03

**Ambulance (siren)** (cap=0.1):
- `Siren, Emergency vehicle, Police car (siren), Fire engine, fire truck (siren)` ≥0.1 → +0.06
- `Vehicle, Traffic noise, roadway noise` ≥0.1 → +0.03

**Fire engine, fire truck (siren)** (cap=0.1):
- `Siren, Emergency vehicle, Police car (siren), Ambulance (siren)` ≥0.1 → +0.06
- `Vehicle, Traffic noise, roadway noise` ≥0.1 → +0.03

**Emergency vehicle** (cap=0.1):
- `Siren, Police car (siren), Ambulance (siren), Fire engine, fire truck (siren)` ≥0.1 → +0.06
- `Vehicle, Traffic noise, roadway noise` ≥0.1 → +0.03

</details>

### alarm (weight: 2.3, HARD)
> 경보 알람

- **cooccur_latch:** min_labels=2, latch=8steps
- **repeat:** window=40steps, min_hits=2

| label | ema_α | onset | active | decay | idle | hold_on | hold_dc | latch |
|-------|-------|-------|--------|-------|------|---------|---------|-------|
| Alarm * | 0.30 | 0.32 | 0.48 | 0.25 | 0.16 | 1 | 4 | 16 |
| Fire alarm * | 0.28 | 0.28 | 0.42 | 0.22 | 0.14 | 1 | 5 | 20 |
| Smoke detector, smoke alarm * | 0.30 | 0.30 | 0.45 | 0.24 | 0.16 | 1 | 4 | 16 |
| Buzzer | 0.35 | 0.32 | 0.48 | 0.25 | 0.16 | 1 | 3 | 12 |
| Foghorn | 0.22 | 0.30 | 0.45 | 0.24 | 0.16 | 2 | 6 | 20 |

<details><summary>subpattern_bonus 설정</summary>

**Alarm** (cap=0.08):
- `Fire alarm, Smoke detector, smoke alarm, Siren, Buzzer` ≥0.12 → +0.05
- `Beep, bleep, Alarm clock` ≥0.1 → +0.03

**Fire alarm** (cap=0.08):
- `Alarm, Smoke detector, smoke alarm, Siren, Buzzer` ≥0.12 → +0.05
- `Beep, bleep, Alarm clock` ≥0.1 → +0.03

**Smoke detector, smoke alarm** (cap=0.08):
- `Alarm, Fire alarm, Siren, Buzzer` ≥0.12 → +0.05
- `Beep, bleep, Alarm clock` ≥0.1 → +0.03

</details>

### loud_unknown (weight: 2.3, HARD)
> 미분류 큰소리

- **level_residual:** min_rms=-25.0dB, floor=-30.0dB, ceil=-8.0dB

| label | ema_α | onset | active | decay | idle | hold_on | hold_dc | latch |
|-------|-------|-------|--------|-------|------|---------|---------|-------|
| __loud_unknown__ | 0.45 | 0.45 | 0.55 | 0.30 | 0.20 | 2 | 3 | 8 |

---

## 통계

### severity_weight 분포

| weight | 카테고리 | 클래스 | HARD | SOFT | 비고 |
|--------|---------|--------|------|------|------|
| 2.5 | 7 | 29 | 7 | 0 | 위험 감지: gunshot, human_scream_shout, human_crying_wailing, human_pain_groan, human_respiratory, children_emergency, siren |
| 2.3 | 2 | 6 | 2 | 0 | 위험 감지: alarm, loud_unknown |
| 2.0 | 4 | 25 | 4 | 0 | 위험 감지: glass_break_hard, physical_impact, human_crowd, human_body_movement |
| 1.8 | 1 | 34 | 0 | 1 | 주의/보조: door_indoor |
| 1.5 | 8 | 128 | 4 | 4 | 주의/보조: explosion, wood_impact, children_normal, animal_domestic, animal_livestock, vehicle_transport, telephone, mechanism_tools |
| 1.2 | 3 | 52 | 0 | 3 | 주의/보조: human_speech, human_physiological, general_physical |
| 1.1 | 4 | 43 | 0 | 4 | 주의/보조: human_laughter, human_singing, nature_weather, liquid |
| 1.0 | 4 | 112 | 0 | 4 | 주의/보조: pyrotechnics, thunder, animal_wild, music_instrument |
| 0.5 | 2 | 93 | 0 | 2 | 존재 확인: music_genre, acoustic_environment |

### ema_alpha 분포

| ema_alpha | 클래스 수 | 비율 | 특성 |
|-----------|-----------|------|------|
| 0.20 | 1 | 0.2% | 지속형 (느린 반응) |
| 0.22 | 70 | 13.4% | 지속형 (느린 반응) |
| 0.25 | 379 | 72.6% | 지속형 (느린 반응) |
| 0.28 | 3 | 0.6% | 지속형 (느린 반응) |
| 0.30 | 27 | 5.2% | 중간형 |
| 0.35 | 8 | 1.5% | 중간형 |
| 0.40 | 6 | 1.1% | 중간형 |
| 0.45 | 5 | 1.0% | 충격형 (빠른 반응) |
| 0.50 | 20 | 3.8% | 충격형 (빠른 반응) |
| 0.51 | 1 | 0.2% | 충격형 (빠른 반응) |
| 0.55 | 2 | 0.4% | 충격형 (빠른 반응) |

### HARD/SOFT 분포

- **HARD** (no_confirm_alone=false): 17개 카테고리, 88개 클래스
  - gunshot, explosion, glass_break_hard, wood_impact, physical_impact, human_scream_shout, human_crying_wailing, human_pain_groan, human_respiratory, children_emergency, human_crowd, human_body_movement, animal_domestic, telephone, siren, alarm, loud_unknown
- **SOFT** (no_confirm_alone=true): 18개 카테고리, 434개 클래스
  - pyrotechnics, thunder, human_speech, human_laughter, human_singing, children_normal, human_physiological, animal_livestock, animal_wild, music_instrument, music_genre, nature_weather, vehicle_transport, door_indoor, mechanism_tools, liquid, general_physical, acoustic_environment
