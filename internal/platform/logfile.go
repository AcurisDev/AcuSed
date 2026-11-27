package platform

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// rotatingFile은 크기 제한이 있는 로그 파일이다 — 넘으면 path → path.1로 옮기고(이전 .1은 지움) 새로 연다.
// 카메라 플러그인처럼 표준 출력이 버려지고(start-stop-daemon --background) 저장 공간이 작은 곳에서
// 무기한 실행할 때 쓴다(output.log_file). 디스크 사용은 최대 약 2 × max.
type rotatingFile struct {
	mu   sync.Mutex
	path string
	max  int64
	f    *os.File
	size int64
}

func openRotating(path string, max int64) (*rotatingFile, error) {
	if max <= 0 {
		return nil, fmt.Errorf("log file: 최대 크기 %d", max)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("log file: %w", err)
	}
	r := &rotatingFile{path: path, max: max}
	if err := r.open(); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *rotatingFile) open() error {
	f, err := os.OpenFile(r.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return fmt.Errorf("log file: %w", err)
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return fmt.Errorf("log file: %w", err)
	}
	r.f, r.size = f, st.Size()
	return nil
}

// Write는 한 번의 log 출력(한 줄)을 쓴다. 넘칠 것 같으면 먼저 회전한다. 회전 실패는 지금 파일에 계속 쓴다.
func (r *rotatingFile) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.f == nil {
		return 0, os.ErrClosed
	}
	if r.size > 0 && r.size+int64(len(p)) > r.max {
		_ = r.f.Close()
		_ = os.Rename(r.path, r.path+".1")
		if err := r.open(); err != nil {
			r.f = nil
			return 0, err
		}
	}
	n, err := r.f.Write(p)
	r.size += int64(n)
	return n, err
}

func (r *rotatingFile) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.f == nil {
		return nil
	}
	err := r.f.Close()
	r.f = nil
	return err
}
