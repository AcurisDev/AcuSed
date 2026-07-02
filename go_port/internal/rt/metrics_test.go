package rt

import "testing"

// 기본 카운트: 큐 이름별로 drop_new/old가 독립 집계된다.
func TestMetricsCounts(t *testing.T) {
	m := NewMetricsRegistry()
	m.IncDropNew("a")
	m.IncDropNew("a")
	m.IncDropOld("a")
	m.IncDropOld("b")

	snap := m.Snapshot()
	if d := snap["a"]; d.DroppedNew != 2 || d.DroppedOld != 1 {
		t.Fatalf("a = %+v, want {New:2 Old:1}", d)
	}
	if d := snap["b"]; d.DroppedNew != 0 || d.DroppedOld != 1 {
		t.Fatalf("b = %+v, want {New:0 Old:1}", d)
	}
}

// Snapshot 격리: 반환 map을 변경하거나 이후 inc를 해도 서로 영향이 없다.
func TestSnapshotIsolation(t *testing.T) {
	m := NewMetricsRegistry()
	m.IncDropNew("q")

	snap1 := m.Snapshot()
	// 반환된 복사본을 변경해도 레지스트리 내부에 영향 없어야 한다.
	snap1["q"] = DropMetrics{DroppedNew: 999, DroppedOld: 999}

	m.IncDropNew("q") // 이제 내부는 2

	snap2 := m.Snapshot()
	if d := snap2["q"]; d.DroppedNew != 2 {
		t.Fatalf("snap2[q].DroppedNew = %d, want 2 (snap1 mutation must not leak)", d.DroppedNew)
	}
	// snap1은 여전히 우리가 넣은 값이어야 한다(별개의 map).
	if d := snap1["q"]; d.DroppedNew != 999 {
		t.Fatalf("snap1[q].DroppedNew = %d, want 999 (independent copy)", d.DroppedNew)
	}
}
