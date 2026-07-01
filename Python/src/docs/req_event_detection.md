🔊 YAMNet 기반 비상상황 판단 시스템

0. 기본 전제
	•	YAMNet 출력
	•	window = 0.96s, hop = 0.48s
	•	frame 단위 class score (0~1)
	•	추가 피처
	•	peak (pk), RMS
	•	pk_db, rms_db (dBFS)
	•	핵심 목표
	•	단일 프레임으로 판단하지 않음
	•	시간 흐름 + 에너지 + 조합 기반 FSM 등 종합적으로 판단

⸻

1. 전체 구조 (2계층 FSM)

(1) Event FSM (소리 종류별)
	•	Explosion, Glass, Distress, Alarm, Machine 등 개별 이벤트 판단
	•	EMA, peak, hold, recent 로 안정화

(2) Situation FSM (상황 FSM)
	•	여러 Event FSM 결과를 조합하여
	•	NORMAL → SUSPICIOUS → CONFIRMED → EMERGENCY 판단

⸻

2. 공통 신호 처리 로직

입력 점수 보정

level_weight = clamp((rms_db - Lmin)/(Lmax-Lmin), 0..1)
x = class_score * level_weight

	•	권장:
	•	Lmin = -55 dBFS
	•	Lmax = -18 dBFS

상태 변수
	•	m : EMA(x, τ)
	•	p : peak hold (p = max(x, p_prev * γ))
	•	recent : ACTIVE 종료 후 일정 시간 유지

⸻

3. 소리 전개 형태별 TYPE 분류 (핵심)

🔴 TYPE A — 순간 임펄스형

예: Glass 단발, Gunshot, 단발 Crack
	•	특징: 1프레임 peak → 급락
	•	판단: peak 중심

대표 파라미터
	•	τ = 0.2~0.3s
	•	P_on ≈ 0.55
	•	hold ≈ 1~1.5s
	•	recent ≈ 3~5s

⸻

🔴 TYPE B — 임펄스 + 잔향형

예: Explosion 반복, Glass debris, Car crash
	•	특징: 강한 시작 + 잔향 지속
	•	판단: peak + EMA 혼합

대표 파라미터
	•	τ = 0.35~0.7s
	•	P_on ≈ 0.5
	•	hold = 2~6s (peak count / area로 연장)
	•	recent ≈ 5~8s

⸻

🔴 TYPE C — 지속 고통/위험형

예: Screaming, Groaning, Crying, Choking
	•	특징: 지속 / 끊겼다 재개 / 라벨 흔들림
	•	판단: EMA 중심 + 끊김 허용

대표 파라미터
	•	τ = 1.0~1.5s
	•	T_on ≈ 0.45
	•	hold_gap = 1~2s
	•	recent ≈ 5~10s

⸻

🔴 TYPE D — 반복 경보형

예: Siren, Alarm, Smoke detector
	•	특징: 반복 패턴 / 단독으론 비상 아닐 수도
	•	판단: repeat + recent

대표 파라미터
	•	τ = 2~3s
	•	repeat_window = 10~20s
	•	repeat_count ≥ 2 → 확정
	•	recent ≈ 10~20s

⸻

🔴 TYPE E — 이상 상태 지속형

예: Gas leak, Machine abnormal, Metal grinding
	•	특징: baseline 대비 변화 / 갑작스런 정지
	•	판단: baseline 대비 변화량

대표 파라미터
	•	baseline EMA = 5~15s
	•	Δ ≈ 0.15~0.25
	•	sudden silence = rms_db 급락
	•	recent ≈ 10~30s

⸻

🔴 TYPE F — 조합형 (상황 판단용)

단일 이벤트 아니고 / 이벤트 조합으로

대표 조합
	•	Glass + Footsteps → 침입
	•	Scream + Running → 폭행
	•	Explosion + Alarm → 재난
	•	Impact + Silence → 사고
	•	Machine noise → sudden silence → 산업사고



4. 대략 정의한 “비상상황 9대 분류”와 매핑

네 분류	적용 TYPE
인간 비명/고통	TYPE C (+ 짧으면 A)
파손/충격	TYPE A / B
폭발/폭음	TYPE A / B
화재/경보	TYPE D
가스/누출	TYPE E
침입/범죄	A/B + F
교통/산업	B/E + F
자연재난	A/B/E
특수 복합	TYPE F

⸻

	•	카테고리(패밀리)로 묶고
	•	각 클래스에 EMA + onset threshold를 주고
	•	상위에서 aggregate severity로 올리는 구조

Event FSM(병렬) + Situation FSM(상위) 방향으로

- 클래스 정의는 defaults를 먼저 두고 각 클래스별 아이템으로 오버라이딩 하도록 한다

Default class 예:
    defaults:
        active_threshold: 0.55
        decay_threshold: 0.30
        idle_threshold: 0.20
        onset_hold_steps: 1
        decay_hold_steps: 2
        ema_alpha: 0.30

