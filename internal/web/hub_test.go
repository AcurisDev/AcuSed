package web

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/acurisdev/acused/internal/msg"
	"github.com/acurisdev/acused/internal/segment"
)

func decodeArray(t *testing.T, b []byte) []map[string]any {
	t.Helper()
	var out []map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("snapshot is not a JSON array: %v (%s)", err, b)
	}
	return out
}

// 엔진 메시지는 JSON 그대로 나간다(웹 쪽에서 필드를 바꾸지 않는다).
func TestPublishKeepsEngineJSON(t *testing.T) {
	h := NewHub("CCTV-01", "meta")
	c, _ := h.subscribe()
	ce := msg.NewClassEvent(1.44, msg.ClassEvent{Label: "Speech", Category: "human_speech", PrevState: "IDLE", NewState: "ONSET", SmoothedScore: 0.2, RawScore: 0.8})
	h.Publish(ce)
	got := <-c.ch
	want, _ := json.Marshal(ce)
	if string(got) != string(want) {
		t.Fatalf("frame = %s, want %s", got, want)
	}
}

// 브라우저가 읽지 않아도 Publish는 블록하지 않고, 큐에는 가장 최근 clientBuffer개가 남는다(DROP_OLD).
func TestPublishNeverBlocksDropOld(t *testing.T) {
	h := NewHub("d", "")
	c, _ := h.subscribe()
	const n = clientBuffer * 4
	done := make(chan struct{})
	go func() {
		for i := 0; i < n; i++ {
			h.Publish(NewAudioLevel(msg.SedScore{Base: msg.Base{StreamTs: float64(i)}, RmsDbfs: -40}))
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Publish blocked with a non-reading client")
	}
	if len(c.ch) != clientBuffer {
		t.Fatalf("queued = %d, want %d", len(c.ch), clientBuffer)
	}
	if got, want := h.Dropped(), uint64(n-clientBuffer); got != want {
		t.Fatalf("dropped = %d, want %d", got, want)
	}
	var first AudioLevel
	_ = json.Unmarshal(<-c.ch, &first)
	if first.StreamTs != float64(n-clientBuffer) {
		t.Fatalf("oldest kept ts = %v, want %v (oldest frames dropped)", first.StreamTs, n-clientBuffer)
	}
}

// 새 브라우저는 hello → 음량 기록 → 이벤트 기록 → 최신 status·scores 순으로 첫 화면을 받는다.
func TestSubscribeSnapshotOrderAndCaps(t *testing.T) {
	h := NewHub("CCTV-01 · 거실", "On-device")
	h.now = func() time.Time { return time.UnixMilli(1_700_000_000_000) }
	for i := 0; i < historyLevels+10; i++ {
		h.Publish(NewAudioLevel(msg.SedScore{Base: msg.Base{StreamTs: float64(i) * 0.48}, RmsDbfs: -50}))
	}
	for i := 0; i < historyEvents+5; i++ {
		h.Publish(msg.NewClassEvent(float64(i), msg.ClassEvent{Label: "X", Category: "c", PrevState: "IDLE", NewState: "ONSET"}))
	}
	h.Publish(msg.NewSeverityStatus(300, msg.SeverityStatus{Level: "WARNING", AggregateScore: 2.4}))
	h.Publish(msg.NewYamnetScores(300, msg.YamnetScores{}))
	h.Publish(msg.NewSedScore(301, msg.SedScore{})) // 원본 sed_score는 화면 대상이 아니다 → 무시

	_, snap := h.subscribe()
	frames := decodeArray(t, snap)
	if len(frames) != 1+historyLevels+historyEvents+2 {
		t.Fatalf("snapshot frames = %d, want %d", len(frames), 1+historyLevels+historyEvents+2)
	}
	hello := frames[0]
	if hello["type"] != TypeHello || hello["device"] != "CCTV-01 · 거실" || hello["wall_ms"].(float64) != 1_700_000_000_000 {
		t.Fatalf("hello = %v", hello)
	}
	if hello["stream_ts"].(float64) != 300 {
		t.Fatalf("hello stream_ts = %v, want latest 300 (sed_score ignored)", hello["stream_ts"])
	}
	if frames[1]["type"] != TypeAudioLevel || frames[1+historyLevels]["type"] != "class_event" {
		t.Fatalf("order wrong: %v / %v", frames[1]["type"], frames[1+historyLevels]["type"])
	}
	if ts := frames[1+historyLevels]["stream_ts"].(float64); ts != 5 { // 오래된 5개는 잘렸다
		t.Fatalf("oldest kept event ts = %v, want 5", ts)
	}
	if frames[len(frames)-2]["type"] != "severity_status" || frames[len(frames)-1]["type"] != "yamnet_scores" {
		t.Fatalf("tail = %v, %v", frames[len(frames)-2]["type"], frames[len(frames)-1]["type"])
	}
}

// NORMAL로 내려가면 낡은 severity_status를 새 브라우저에 다시 보내지 않는다.
func TestNormalClearsStaleStatus(t *testing.T) {
	h := NewHub("d", "")
	h.Publish(msg.NewSeverityStatus(1, msg.SeverityStatus{Level: "WARNING", AggregateScore: 2.2}))
	h.Publish(msg.NewSeverityChange(2, msg.SeverityChange{PrevLevel: "ATTENTION", NewLevel: "NORMAL", AggregateScore: 0.3}))
	_, snap := h.subscribe()
	for _, f := range decodeArray(t, snap) {
		if f["type"] == "severity_status" {
			t.Fatalf("stale severity_status replayed after NORMAL: %v", f)
		}
	}
}

type countNotifier struct{ n int }

func (c *countNotifier) Notify(segment.SegmentFile) error { c.n++; return nil }
func (c *countNotifier) Close() error                     { return nil }

// SegmentNotifier는 기존 Notifier(ZeroMQ 등)에 먼저 알리고 화면에도 보낸다. 오디오 URL은 켰을 때만.
func TestSegmentNotifierTees(t *testing.T) {
	for _, serve := range []bool{false, true} {
		h := NewHub("d", "")
		c, _ := h.subscribe()
		inner := &countNotifier{}
		n := NewSegmentNotifier(inner, h, serve)
		if err := n.Notify(segment.SegmentFile{Path: "/tmp/x/seg_000001420_000005000.wav", StartTs: 1.42, EndTs: 5, DurationS: 3.58}); err != nil {
			t.Fatal(err)
		}
		var s Segment
		_ = json.Unmarshal(<-c.ch, &s)
		if inner.n != 1 || s.Type != TypeSegment || s.File != "seg_000001420_000005000.wav" || s.StreamTs != 5 {
			t.Fatalf("serve=%v inner=%d seg=%+v", serve, inner.n, s)
		}
		if (s.AudioURL != "") != serve {
			t.Fatalf("serve=%v audio_url=%q", serve, s.AudioURL)
		}
	}
}

// 자원 사용량은 주기적으로 나가고, 새 브라우저 스냅샷에는 마지막 값만 다시 보낸다.
func TestRunStatsPublishesAndSnapshotKeepsLast(t *testing.T) {
	h := NewHub("d", "")
	c, _ := h.subscribe()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { RunStats(ctx, h, 20*time.Millisecond); close(done) }()
	var s SysStats
	select {
	case b := <-c.ch:
		_ = json.Unmarshal(b, &s)
	case <-time.After(2 * time.Second):
		t.Fatal("no sys_stats within 2s")
	}
	cancel()
	<-done
	if s.Type != TypeSysStats || s.Cores < 1 || s.CPUPercent < 0 || s.RSSMB <= 0 {
		t.Fatalf("sys_stats = %+v", s)
	}
	_, snap := h.subscribe()
	frames := decodeArray(t, snap)
	if last := frames[len(frames)-1]; last["type"] != TypeSysStats {
		t.Fatalf("snapshot tail = %v, want sys_stats", last["type"])
	}
}
