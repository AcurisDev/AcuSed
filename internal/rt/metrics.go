package rt

import "sync"

// DropMetrics는 큐 하나의 드롭 카운트다. 대응: Python acu_sed/metrics.py DropMetrics.
type DropMetrics struct {
	DroppedNew int64
	DroppedOld int64
}

// MetricsRegistry는 큐 이름별 드롭 카운트를 집계한다(스레드 안전).
// 대응: Python acu_sed/metrics.py MetricsRegistry.
type MetricsRegistry struct {
	mu    sync.Mutex
	drops map[string]*DropMetrics
}

func NewMetricsRegistry() *MetricsRegistry {
	return &MetricsRegistry{drops: make(map[string]*DropMetrics)}
}

func (m *MetricsRegistry) get(name string) *DropMetrics {
	d := m.drops[name]
	if d == nil {
		d = &DropMetrics{}
		m.drops[name] = d
	}
	return d
}

// IncDropNew는 name 큐의 dropped_new를 1 증가시킨다.
func (m *MetricsRegistry) IncDropNew(name string) {
	m.mu.Lock()
	m.get(name).DroppedNew++
	m.mu.Unlock()
}

// IncDropOld는 name 큐의 dropped_old를 1 증가시킨다.
func (m *MetricsRegistry) IncDropOld(name string) {
	m.mu.Lock()
	m.get(name).DroppedOld++
	m.mu.Unlock()
}

// Snapshot은 현재 카운트의 복사본을 반환한다(반환값 변경이 내부에 영향 없음).
func (m *MetricsRegistry) Snapshot() map[string]DropMetrics {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]DropMetrics, len(m.drops))
	for k, v := range m.drops {
		out[k] = *v
	}
	return out
}
