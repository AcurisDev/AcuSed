package app

import (
	"testing"

	"github.com/acurisdev/acused/internal/msg"
)

func ce(label, category, state string) msg.ClassEvent {
	return msg.ClassEvent{Label: label, Category: category, NewState: state}
}

func TestTriggerActiveTracksOnsetAndActive(t *testing.T) {
	tr := newTriggerActiveTracker("human_speech")
	if tr.isActive() {
		t.Fatal("초기 상태는 비활성이어야 한다")
	}
	tr.observe(ce("Speech", "human_speech", "ONSET"))
	if !tr.isActive() {
		t.Fatal("ONSET → 활성")
	}
	tr.observe(ce("Speech", "human_speech", "ACTIVE"))
	if !tr.isActive() {
		t.Fatal("ACTIVE → 활성 유지")
	}
	tr.observe(ce("Speech", "human_speech", "DECAY"))
	if tr.isActive() {
		t.Fatal("DECAY → 비활성(Python은 ONSET/ACTIVE만 활성으로 본다)")
	}
	tr.observe(ce("Speech", "human_speech", "ACTIVE"))
	tr.observe(ce("Speech", "human_speech", "IDLE"))
	if tr.isActive() {
		t.Fatal("IDLE → 비활성")
	}
}

// ★ 단일 bool로 구현하면 깨지는 케이스. Python `is_category_active`는 카테고리 안
// **어느 한 클래스라도** ONSET/ACTIVE면 참이다(event_detection.py:826).
func TestTriggerActiveIsPerLabelNotLastEvent(t *testing.T) {
	tr := newTriggerActiveTracker("human_speech")
	tr.observe(ce("Speech", "human_speech", "ACTIVE"))
	tr.observe(ce("Conversation", "human_speech", "IDLE"))
	if !tr.isActive() {
		t.Fatal("Speech가 아직 ACTIVE인데 Conversation의 IDLE이 활성을 꺼버렸다")
	}
	tr.observe(ce("Speech", "human_speech", "IDLE"))
	if tr.isActive() {
		t.Fatal("모든 라벨이 비활성이면 비활성")
	}
}

func TestTriggerActiveIgnoresOtherCategoriesAndTypes(t *testing.T) {
	tr := newTriggerActiveTracker("human_speech")
	tr.observe(ce("Screaming", "human_scream_shout", "ACTIVE")) // 다른 카테고리
	if tr.isActive() {
		t.Fatal("다른 카테고리 이벤트에 반응하면 안 된다")
	}
	tr.observe(msg.SeverityChange{NewLevel: "WARNING"}) // 다른 메시지 타입
	if tr.isActive() {
		t.Fatal("class_event가 아닌 메시지에 반응하면 안 된다")
	}
	tr.observe(ce("", "human_speech", "ACTIVE")) // 라벨 없음
	if tr.isActive() {
		t.Fatal("라벨 없는 이벤트는 무시해야 한다")
	}
}
