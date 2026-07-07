package segment

import "sync"

// SegmentFile은 저장된 세그먼트 파일 + 메타데이터다. Notifier로 전달된다(ZeroMQ는 경로/메타만 보내고
// 오디오 데이터 자체는 전송하지 않는다 — PRD §6.7).
type SegmentFile struct {
	Path      string  `json:"path"`
	StartTs   float64 `json:"start_ts"`
	EndTs     float64 `json:"end_ts"`
	DurationS float64 `json:"duration_s"`
	Reason    string  `json:"reason,omitempty"`
}

// Notifier는 세그먼트 파일 생성 알림 추상화다(GD-033). Segment Extractor는 구체 ZeroMQ가 아니라
// 이 인터페이스에만 의존한다 → 추출 로직은 tag-free·CGO-free로 -race 전면 테스트 가능.
// ZeroMQ PUSH는 이 인터페이스의 한 구현(notifier_zmq.go, //go:build zmq)이다.
type Notifier interface {
	// Notify는 파일 생성 알림을 전달한다. blocking을 오래 하지 않아야 한다(스테이지가 호출).
	Notify(SegmentFile) error
	// Close는 리소스(소켓 등)를 정리한다. no-op 구현은 nil 반환.
	Close() error
}

// NoopNotifier는 아무것도 하지 않는다(기본 러너·ZeroMQ 비활성 시).
type NoopNotifier struct{}

func (NoopNotifier) Notify(SegmentFile) error { return nil }
func (NoopNotifier) Close() error             { return nil }

// CollectorNotifier는 알림을 메모리에 수집한다(테스트·smoke 집계용). 동시성 안전.
type CollectorNotifier struct {
	mu    sync.Mutex
	files []SegmentFile
}

func (c *CollectorNotifier) Notify(f SegmentFile) error {
	c.mu.Lock()
	c.files = append(c.files, f)
	c.mu.Unlock()
	return nil
}

func (c *CollectorNotifier) Close() error { return nil }

// Count는 수집한 알림 수를 반환한다.
func (c *CollectorNotifier) Count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.files)
}

// Files는 수집한 파일 목록의 복사본을 반환한다(리더 격리).
func (c *CollectorNotifier) Files() []SegmentFile {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]SegmentFile, len(c.files))
	copy(out, c.files)
	return out
}
