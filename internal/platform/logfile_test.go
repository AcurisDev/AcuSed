package platform

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 넘치면 path.1로 옮기고 새로 쓴다 — 디스크는 최대 약 2 × max, 마지막 줄은 항상 path에 있다.
func TestRotatingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "logs", "acused.log") // 없는 폴더도 만든다
	r, err := openRotating(path, 100)
	if err != nil {
		t.Fatal(err)
	}
	line := strings.Repeat("x", 39) + "\n" // 40바이트
	for i := 0; i < 7; i++ {
		if _, err := r.Write([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	cur, _ := os.ReadFile(path)
	old, _ := os.ReadFile(path + ".1")
	if len(cur) == 0 || len(cur) > 100 || len(old) == 0 || len(old) > 100 {
		t.Fatalf("크기 cur=%d old=%d (각각 1..100)", len(cur), len(old))
	}
	if len(cur)%40 != 0 || len(old)%40 != 0 {
		t.Fatalf("줄이 잘렸다 cur=%d old=%d", len(cur), len(old))
	}
	// 다시 열면 이어 쓴다(재시작해도 지우지 않음).
	r, err = openRotating(path, 100)
	if err != nil {
		t.Fatal(err)
	}
	if r.size != int64(len(cur)) {
		t.Fatalf("이어 쓰기 크기 %d, want %d", r.size, len(cur))
	}
	_ = r.Close()
	if _, err := r.Write([]byte("x")); err == nil {
		t.Fatal("닫은 뒤 Write가 통과했다")
	}
}

func TestRotatingFileRejectsZero(t *testing.T) {
	if _, err := openRotating(filepath.Join(t.TempDir(), "a.log"), 0); err == nil {
		t.Fatal("max 0 통과")
	}
}
