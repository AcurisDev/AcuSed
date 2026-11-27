package app

import (
	"sync"

	"github.com/acurisdev/acused/internal/msg"
)

// triggerActiveTracker는 ASR 트리거 카테고리의 ClassFSM 활성 여부를 추적한다(GD-072).
//
// **왜 필요한가**: `asr.StageParams.TriggerActive`가 nil이면 ASR의 **재진입 경로가 죽는다**
// (asr/stage.go). detect는 class_event를 **상태 전이에만** 발행하므로, 연속 발화 중에는
// 시작 시점의 ONSET/ACTIVE 이후 새 트리거가 오지 않는다 → 쿨다운이 끝나고 큐가 비면
// ASR은 "음성이 끝났다"고 보고 IDLE로 남는다. 실측: 연속 3발화에서 asr_result가 **1**뿐.
// 이 훅이 있으면 큐가 비어도 "카테고리가 아직 활성"이면 링 최신 지점에서 재수집한다.
//
// **왜 detect가 아니라 app에서 관찰하는가**: `event_output`이 이미 `collectEvent`로 흐르므로
// **관찰만** 추가하면 된다 — detect 코어·큐 계약·소비자 수가 전부 불변이다. Detector에
// 스냅샷 API를 뚫는 대안은 parity 경로의 표면을 넓힌다.
//
// **왜 단일 bool이 아닌 라벨별 집합인가**: Python `is_category_active`는
// "그 카테고리의 **어느 한 클래스라도** ONSET/ACTIVE"다(event_detection.py:826).
// 한 카테고리에 여러 클래스가 있으므로(human_speech = Speech/Conversation/…),
// 단일 bool로 마지막 이벤트만 반영하면 `Speech:ACTIVE` 뒤에 오는 `Conversation:IDLE`이
// 활성 상태를 **거짓으로 꺼버린다**.
type triggerActiveTracker struct {
	category string

	mu     sync.Mutex
	active map[string]bool // 라벨 → ONSET/ACTIVE 여부(비-활성 라벨은 삭제)
}

func newTriggerActiveTracker(category string) *triggerActiveTracker {
	return &triggerActiveTracker{category: category, active: map[string]bool{}}
}

// observe는 이벤트 스트림에서 트리거 카테고리의 class_event만 골라 상태를 갱신한다.
// collectEvent에서 호출된다(직렬화 보장, GD-066). 다른 타입·카테고리는 무시한다.
func (t *triggerActiveTracker) observe(m msg.Message) {
	ce, ok := m.(msg.ClassEvent)
	if !ok || ce.Category != t.category || ce.Label == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	switch ce.NewState {
	case "ONSET", "ACTIVE":
		t.active[ce.Label] = true
	default: // DECAY / IDLE — Python도 ONSET/ACTIVE만 활성으로 본다.
		delete(t.active, ce.Label)
	}
}

// isActive는 카테고리에 활성(ONSET/ACTIVE) 클래스가 하나라도 있는지 반환한다.
// ASR goroutine에서 호출되므로 goroutine-safe여야 한다(폴링 주기라 락 비용은 무시 가능).
func (t *triggerActiveTracker) isActive() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.active) > 0
}
