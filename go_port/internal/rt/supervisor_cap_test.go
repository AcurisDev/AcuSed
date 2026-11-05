package rt

import "testing"

// 무기한 실행에서 이벤트 목록은 최근 SupervisorEventsKept개만, 개수는 전체를 센다(history 035).
func TestSupervisorKeepsRecentEventsOnly(t *testing.T) {
	s := NewSupervisor(DefaultSupervisorConfig(), nil)
	const total = SupervisorEventsKept*3 + 7
	for i := 0; i < total; i++ {
		s.observe(SystemEvent{Kind: QueueFull, StreamTs: float64(i)})
	}
	snap := s.Snapshot()
	if len(snap.Events) != SupervisorEventsKept {
		t.Fatalf("보관 이벤트 %d, want %d", len(snap.Events), SupervisorEventsKept)
	}
	if snap.Counts[QueueFull] != total {
		t.Fatalf("개수 %d, want %d", snap.Counts[QueueFull], total)
	}
	if first, last := snap.Events[0].StreamTs, snap.Events[len(snap.Events)-1].StreamTs; first != float64(total-SupervisorEventsKept) || last != float64(total-1) {
		t.Fatalf("최근 것이 순서대로 남아야 함: first=%v last=%v", first, last)
	}
	if cap(s.events) > 2*SupervisorEventsKept {
		t.Fatalf("백킹 배열이 계속 커짐: cap=%d", cap(s.events))
	}
}
