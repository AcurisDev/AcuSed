package rt

import (
	"context"
	"sync"
)

// SupervisorAction은 정책 판단 결과다(Continue|Shutdown). PRD §6.8(graceful shutdown 판단).
// 재시작(restart)은 이번 슬라이스 범위 밖 — Runner에 재시작 기능이 없다(GD-039).
type SupervisorAction int

const (
	// ActionContinue: 비치명, 관측만 하고 계속.
	ActionContinue SupervisorAction = iota
	// ActionShutdown: 치명, graceful shutdown 트리거.
	ActionShutdown
)

// SupervisorConfig는 이벤트→액션 정책 파라미터다(순수 함수 Decide의 유일 입력, 부작용 없음).
// CriticalThreads: THREAD_DIED가 이 스레드에서 나면 Shutdown, 그 외 스레드면 Observe.
// KWS/segment 사이드 브랜치(speech_fsm/segment_extractor 등)의 사망이 메인 파이프라인을
// 내리지 않게 한다(PRD §8: KWS 지연/중단이 메인 파이프라인에 영향 없어야 함). GD-038.
type SupervisorConfig struct {
	CriticalThreads map[string]bool
}

// DefaultSupervisorConfig는 코어 파이프라인 스테이지를 치명 스레드로 둔다.
// audio_input/sed/event_detection 사망 = 파이프라인 열화(재시작 없음) → Shutdown.
// speech_fsm/segment_extractor/sed_score_tee/event_consumer 등은 비치명(Observe).
func DefaultSupervisorConfig() SupervisorConfig {
	return SupervisorConfig{
		CriticalThreads: map[string]bool{
			"audio_input":     true,
			"sed":             true,
			"event_detection": true,
		},
	}
}

// Decide는 이벤트 하나에 대한 액션을 반환하는 순수 함수다(부작용·상태 없음 → 단위 테스트 용이).
// 정책표(GD-038):
//   - AUDIO_FATAL   → Shutdown(회복 불가; 오디오 스레드가 backoff/retry 소진).
//   - THREAD_DIED   → 치명 스레드면 Shutdown, 아니면 Continue.
//   - QUEUE_FULL    → Continue(비치명 backpressure; 카운트/로그).
//   - AUDIO_ERROR   → Continue(비치명; 오디오 스레드가 backoff→AUDIO_FATAL 승격을 소유). GD-040: escalation 스코프 밖.
func (c SupervisorConfig) Decide(e SystemEvent) SupervisorAction {
	switch e.Kind {
	case AudioFatal:
		return ActionShutdown
	case ThreadDied:
		if c.CriticalThreads[e.ThreadName] {
			return ActionShutdown
		}
		return ActionContinue
	default: // AudioError, QueueFull, 미지 종류: 비치명
		return ActionContinue
	}
}

// SupervisorEventsKept는 Supervisor가 보관하는 최근 이벤트 수다. 무기한 라이브 실행에서 QUEUE_FULL 등이
// 끝없이 쌓여 메모리가 늘던 것을 막는다(history 035). 종류별 개수(Counts)는 전체를 센다.
const SupervisorEventsKept = 256

// SupervisorSnapshot은 관측 스냅샷이다(UI/집계/테스트용). 버스를 2차 소비하지 않고
// Supervisor가 처리한 이벤트를 여기서 노출한다(GD-041: 단일 소비자).
// Events는 최근 SupervisorEventsKept개(오래된 것부터), Counts는 처음부터의 전체 개수다.
type SupervisorSnapshot struct {
	Events            []SystemEvent
	Counts            map[SystemEventKind]int
	ShutdownTriggered bool
}

// Supervisor는 SystemBus의 유일 소비자로서 이벤트를 관측하고 정책을 적용한다(대응: PRD §6.8).
// 치명 이벤트면 주입받은 shutdown(= root context cancel)을 정확히 1회(idempotent) 호출해
// graceful shutdown을 트리거한다. os.Exit/panic/강제 종료 없음(GD-042). 트리거 후에도
// ctx.Done까지 계속 이벤트를 관측(배수)한다.
type Supervisor struct {
	cfg      SupervisorConfig
	shutdown func()

	mu        sync.Mutex
	events    []SystemEvent
	counts    map[SystemEventKind]int
	triggered bool
}

// NewSupervisor는 정책과 shutdown 트리거(보통 root ctx의 cancel)를 물고 만든다. shutdown은 nil 허용.
func NewSupervisor(cfg SupervisorConfig, shutdown func()) *Supervisor {
	return &Supervisor{cfg: cfg, shutdown: shutdown, counts: map[SystemEventKind]int{}}
}

// Run은 버스의 유일 소비자로서 select 폴링한다. 이벤트마다 observe→Decide→(치명이면) shutdown 트리거.
// ctx 취소 시 남은 이벤트를 non-blocking으로 배수한 뒤 ctx.Err()로 반환한다(graceful).
// detect/speech/segment.RunStage와 동일한 취소 관용구.
func (s *Supervisor) Run(ctx context.Context, bus *SystemBus) error {
	for {
		select {
		case <-ctx.Done():
			s.Drain(bus)
			return ctx.Err()
		case e := <-bus.C():
			s.observe(e)
		}
	}
}

// Drain은 버스에 남은 이벤트를 non-blocking으로 모두 관측한다(취소 후 잔여 배수용, idempotent).
func (s *Supervisor) Drain(bus *SystemBus) {
	for {
		e, ok := bus.TryGet()
		if !ok {
			return
		}
		s.observe(e)
	}
}

// observe는 이벤트 하나를 기록하고 정책을 적용한다. 치명이면 shutdown을 1회만 호출한다.
// shutdown 호출은 락 밖에서(재진입/데드락 회피).
func (s *Supervisor) observe(e SystemEvent) {
	s.mu.Lock()
	if len(s.events) >= SupervisorEventsKept {
		// 앞을 버리고 당겨 쓴다(백킹 배열을 재사용해 무한히 커지지 않게).
		n := copy(s.events, s.events[len(s.events)-SupervisorEventsKept+1:])
		s.events = s.events[:n]
	}
	s.events = append(s.events, e)
	s.counts[e.Kind]++
	trigger := s.cfg.Decide(e) == ActionShutdown && !s.triggered
	if trigger {
		s.triggered = true
	}
	s.mu.Unlock()

	if trigger && s.shutdown != nil {
		s.shutdown()
	}
}

// Snapshot은 지금까지 처리한 이벤트/카운트/트리거 여부의 사본을 반환한다(동시성 안전).
func (s *Supervisor) Snapshot() SupervisorSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	evs := make([]SystemEvent, len(s.events))
	copy(evs, s.events)
	counts := make(map[SystemEventKind]int, len(s.counts))
	for k, v := range s.counts {
		counts[k] = v
	}
	return SupervisorSnapshot{Events: evs, Counts: counts, ShutdownTriggered: s.triggered}
}
