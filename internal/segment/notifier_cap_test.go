package segment

import "testing"

// 라이브 기본 notifier: 파일 목록은 최근 CollectorKept개만, Count는 전체(history 035).
func TestCollectorNotifierKeepsRecentOnly(t *testing.T) {
	var c CollectorNotifier
	const total = CollectorKept*2 + 5
	for i := 0; i < total; i++ {
		_ = c.Notify(SegmentFile{StartTs: float64(i)})
	}
	files := c.Files()
	if len(files) != CollectorKept || c.Count() != total {
		t.Fatalf("files=%d count=%d, want %d/%d", len(files), c.Count(), CollectorKept, total)
	}
	if files[0].StartTs != float64(total-CollectorKept) || files[len(files)-1].StartTs != float64(total-1) {
		t.Fatalf("최근 것이 순서대로 남아야 함: %v .. %v", files[0].StartTs, files[len(files)-1].StartTs)
	}
	if cap(c.files) > 2*CollectorKept {
		t.Fatalf("백킹 배열이 계속 커짐: cap=%d", cap(c.files))
	}
}
