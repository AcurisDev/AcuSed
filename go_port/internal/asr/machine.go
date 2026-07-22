package asr

import (
	"math"
	"time"
)

// State는 ASR 상태기계 상태다. 대응: Python asr_thread._AsrState.
type State int

const (
	Idle State = iota
	Collecting
	Preprocessing
	Processing
)

func (s State) String() string {
	switch s {
	case Idle:
		return "IDLE"
	case Collecting:
		return "COLLECTING"
	case Preprocessing:
		return "PREPROCESSING"
	case Processing:
		return "PROCESSING"
	default:
		return "UNKNOWN"
	}
}

// IdleOutcome은 IDLE에서 트리거를 처리한 결과다.
type IdleOutcome int

const (
	IdleIgnore     IdleOutcome = iota // new_state가 ONSET/ACTIVE 아님 → 무시.
	IdleCooldown                      // 쿨다운 중 → 무시.
	IdleCollecting                    // COLLECTING 진입.
)

// acceptTrigger는 new_state가 수집을 시작하는 상태(ONSET/ACTIVE)인지 판정한다.
// 대응: Python `new_state in ("ONSET", "ACTIVE")`.
func acceptTrigger(newState string) bool {
	return newState == "ONSET" || newState == "ACTIVE"
}

// defaultClock은 monotonic 초 시계를 만든다(time.Since는 monotonic reading 사용).
func defaultClock() func() float64 {
	start := time.Now()
	return func() float64 { return time.Since(start).Seconds() }
}

// Machine은 ASR 상태기계의 순수 로직이다(부작용 없음, monotonic 시계 주입 → 결정적 테스트).
// I/O(큐/링/sleep/transcribe)는 스테이지가 담당하고, Machine은 상태 전이·구간 경계·쿨다운만 판단한다.
// 대응: asr_thread.py의 상태 변수(segment_start_ts/segment_latest_ts/collect_start_mono/
// last_asr_end_mono/_pending_reentry)와 전이 규칙.
type Machine struct {
	cfg Config
	now func() float64 // monotonic 초.

	state          State
	segStartTs     float64 // 구간 시작 stream_ts.
	segLatestTs    float64 // 마지막 이벤트 stream_ts(구간 종료 추정).
	collectStart   float64 // COLLECTING 진입 monotonic.
	lastAsrEnd     float64 // 마지막 ASR 종료 monotonic(쿨다운 기준).
	pendingReentry bool    // PROCESSING 후 재진입 보류 플래그.
	// lastProcessedEndTs는 마지막으로 처리한 구간의 끝(stream_ts)이다 — 재진입 전진 가드용(GD-075).
	// 음수 초기값 = "아직 처리한 구간 없음".
	lastProcessedEndTs float64
}

// NewMachine은 상태기계를 만든다. now가 nil이면 monotonic 기본 시계를 쓴다(테스트는 fake 주입).
// lastAsrEnd는 큰 음수로 초기화한다: Python은 last_asr_end_mono=0에 time.monotonic()(큰 값)을 빼
// 초기 쿨다운이 항상 지난 상태다. 우리 시계는 0 근처에서 시작하므로 같은 효과를 내려면 음수 초기값이 필요.
func NewMachine(cfg Config, now func() float64) *Machine {
	if now == nil {
		now = defaultClock()
	}
	return &Machine{cfg: cfg, now: now, state: Idle, lastAsrEnd: -1e9, lastProcessedEndTs: -1e9}
}

func (m *Machine) State() State                     { return m.state }
func (m *Machine) Segment() (start, latest float64) { return m.segStartTs, m.segLatestTs }
func (m *Machine) PendingReentry() bool             { return m.pendingReentry }

// CooldownRemaining은 쿨다운 잔여 시간(초)이다. >0이면 아직 쿨다운 중.
// 대응: Python `config.cooldown_seconds - (now - last_asr_end_mono)`.
func (m *Machine) CooldownRemaining() float64 {
	return m.cfg.CooldownSeconds - (m.now() - m.lastAsrEnd)
}

// beginCollect는 onset_ts로 COLLECTING을 시작한다. 대응: asr_thread IDLE→COLLECTING.
func (m *Machine) beginCollect(onsetTs float64) {
	m.segStartTs = math.Max(0.0, onsetTs-m.cfg.LookbackSeconds)
	m.segLatestTs = onsetTs
	m.collectStart = m.now()
	m.state = Collecting
}

// HandleIdleTrigger는 IDLE에서 받은 트리거(new_state, onset_ts)를 처리한다(일반 경로, 재진입 아님).
// 대응: asr_thread IDLE 브랜치의 accept 필터 + 쿨다운 체크 + COLLECTING 진입.
func (m *Machine) HandleIdleTrigger(newState string, onsetTs float64) IdleOutcome {
	if !acceptTrigger(newState) {
		return IdleIgnore
	}
	if m.CooldownRemaining() > 0 {
		return IdleCooldown
	}
	m.beginCollect(onsetTs)
	return IdleCollecting
}

// ShouldReenterFromRing은 링 최신 지점이 **직전에 처리한 구간을 충분히 지났는지** 판정한다(GD-075).
//
// **왜 필요한가**: 재진입은 "링 최신 지점"에서 다시 수집하는데, 링이 그만큼 나아갔는지 보지
// 않으면 **같은 오디오를 반복 인식**한다. 실측(017): 파일 리플레이에서 오디오가 끝나 링이
// 멈추자 동일 구간 `[32.21,33.71]`을 **16번** 연속 인식했다. 라이브에서도 말을 멈춘 뒤
// latch(4.8초) 동안 침묵을 1초마다 반복 인식하고, 말하는 중에도 구간이 크게 겹친다.
//
// 기준은 `min_segment_seconds`다 — 그보다 적게 전진했다면 어차피 새로 인식할 만한 분량이 없다.
// (Python 원본에는 이 가드가 없다 — 재진입 경로를 살리자 드러난 rough edge라 Go에서 개선했다.)
func (m *Machine) ShouldReenterFromRing(nowStream float64) bool {
	return nowStream-m.lastProcessedEndTs >= m.cfg.MinSegmentSeconds
}

// BeginReentryFromRing은 쿨다운 후 큐가 비었으나 ClassFSM이 아직 ACTIVE일 때 링 최신 지점으로 재진입한다.
// 대응: asr_thread IDLE 재진입 브랜치의 get_trigger_active 경로(now_stream 기반).
func (m *Machine) BeginReentryFromRing(nowStream float64) {
	m.segStartTs = math.Max(0.0, nowStream-m.cfg.LookbackSeconds)
	m.segLatestTs = nowStream
	m.collectStart = m.now()
	m.state = Collecting
}

// ConsumeReentry는 pendingReentry 플래그를 소비(clear)하고 이전 값을 반환한다.
func (m *Machine) ConsumeReentry() bool {
	r := m.pendingReentry
	m.pendingReentry = false
	return r
}

// HandleCollectingEvent는 COLLECTING에서 추가 이벤트를 처리한다.
// DECAY/IDLE → PREPROCESSING 전환(구간 확정), ACTIVE → 구간 연장. 대응: asr_thread COLLECTING 브랜치.
func (m *Machine) HandleCollectingEvent(newState string, eventTs float64) {
	switch newState {
	case "DECAY", "IDLE":
		if eventTs > m.segLatestTs {
			m.segLatestTs = eventTs
		}
		m.state = Preprocessing
	case "ACTIVE":
		if eventTs > m.segLatestTs {
			m.segLatestTs = eventTs
		}
	}
}

// CheckCollectingTimeouts는 collect_timeout / max_audio 도달 시 PREPROCESSING으로 전환한다.
// 전환했으면 true. 대응: asr_thread COLLECTING의 타임아웃·최대구간 체크.
func (m *Machine) CheckCollectingTimeouts() bool {
	if m.state != Collecting {
		return false
	}
	elapsed := m.now() - m.collectStart
	if elapsed >= m.cfg.CollectTimeoutSeconds {
		m.state = Preprocessing
		return true
	}
	if m.segLatestTs-m.segStartTs >= m.cfg.MaxAudioSeconds {
		m.state = Preprocessing
		return true
	}
	return false
}

// SegmentEnd는 종료 경계를 계산한다: min(buffer_newest, start + max_audio). 대응: asr_thread PREPROCESSING.
func (m *Machine) SegmentEnd(bufferNewest float64) float64 {
	return math.Min(bufferNewest, m.segStartTs+m.cfg.MaxAudioSeconds)
}

// MinSegmentOK는 실제 음성 구간(segment_latest - segment_start)이 최소 길이 이상인지 판정한다.
// 대응: asr_thread PREPROCESSING의 `actual_speech < min_segment_seconds` 스킵 조건의 반대.
func (m *Machine) MinSegmentOK() bool {
	return m.segLatestTs-m.segStartTs >= m.cfg.MinSegmentSeconds
}

// ToIdle는 (스킵 등으로) IDLE로 되돌린다.
func (m *Machine) ToIdle() { m.state = Idle }

// ToProcessing은 PREPROCESSING 완료 후 PROCESSING으로 전환한다.
func (m *Machine) ToProcessing() { m.state = Processing }

// RecordDone은 PROCESSING 종료 시 쿨다운 시각 갱신 + 재진입 보류 + IDLE 복귀를 기록한다.
// 대응: asr_thread PROCESSING 종료부(last_asr_end_mono/_pending_reentry/state=IDLE).
// segmentEndTs는 방금 처리한 구간의 끝(stream_ts) — 재진입 전진 가드가 쓴다(GD-075).
func (m *Machine) RecordDone(segmentEndTs float64) {
	if segmentEndTs > m.lastProcessedEndTs {
		m.lastProcessedEndTs = segmentEndTs
	}
	m.lastAsrEnd = m.now()
	m.pendingReentry = true
	m.state = Idle
}
