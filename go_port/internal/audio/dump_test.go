package audio

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

// 스트리밍으로 쓴 WAV가 ParseWAVMono로 정확히 다시 읽혀야 한다(크기 필드 되짚기 검증).
func TestStreamWAVWriterRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dump.wav")
	w, err := NewStreamWAVWriter(path, 16000)
	if err != nil {
		t.Fatal(err)
	}
	// 여러 블록으로 나눠 쓴다(라이브 캡처와 같은 방식).
	want := []float32{0, 0.5, -0.5, 0.25}
	if err := w.Write(want[:2]); err != nil {
		t.Fatal(err)
	}
	if err := w.Write(want[2:]); err != nil {
		t.Fatal(err)
	}
	if got := w.Samples(); got != 4 {
		t.Fatalf("Samples = %d, want 4", got)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	mono, sr, err := ParseWAVMono(raw)
	if err != nil {
		t.Fatalf("스트리밍 WAV를 되읽지 못했다: %v", err)
	}
	if sr != 16000 || len(mono) != len(want) {
		t.Fatalf("sr=%d len=%d, want 16000/%d", sr, len(mono), len(want))
	}
	for i := range want {
		if math.Abs(float64(mono[i]-want[i])) > 1.0/32768.0 {
			t.Fatalf("sample[%d] = %v, want %v", i, mono[i], want[i])
		}
	}
}

// 아무것도 쓰지 않고 닫아도 유효한 빈 WAV여야 한다(캡처가 즉시 실패한 경우).
func TestStreamWAVWriterEmpty(t *testing.T) {
	path := filepath.Join(t.TempDir(), "empty.wav")
	w, err := NewStreamWAVWriter(path, 16000)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) != wavHeaderBytes {
		t.Fatalf("빈 WAV 크기 = %d, want %d", len(raw), wavHeaderBytes)
	}
	mono, _, err := ParseWAVMono(raw)
	if err != nil || len(mono) != 0 {
		t.Fatalf("빈 WAV 파싱 실패: mono=%d err=%v", len(mono), err)
	}
}

// Close 후 도착한 블록은 조용히 버린다(캡처 goroutine이 아직 살아 있을 수 있다).
func TestStreamWAVWriterWriteAfterClose(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.wav")
	w, _ := NewStreamWAVWriter(path, 16000)
	_ = w.Close()
	if err := w.Write([]float32{0.5}); err != nil {
		t.Fatalf("Close 후 Write는 조용히 무시해야 한다: %v", err)
	}
}

// DumpSource는 블록을 그대로 전달하면서 사본을 남긴다.
func TestDumpSourcePassesThroughAndRecords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "d.wav")
	w, err := NewStreamWAVWriter(path, 16000)
	if err != nil {
		t.Fatal(err)
	}
	samples := []float32{0.1, 0.2, 0.3, 0.4}
	inner := NewFileSource(samples, 16000, 2)
	src := NewDumpSource(inner, w)

	var got []float32
	done := make(chan struct{})
	if err := src.Start(func(pcm []float32, ts float64) {
		got = append(got, pcm...)
		if len(got) == len(samples) {
			close(done)
		}
	}); err != nil {
		t.Fatal(err)
	}
	<-done
	_ = src.Stop()
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	if len(got) != len(samples) {
		t.Fatalf("전달된 샘플 = %d, want %d", len(got), len(samples))
	}
	raw, _ := os.ReadFile(path)
	mono, _, err := ParseWAVMono(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(mono) != len(samples) {
		t.Fatalf("기록된 샘플 = %d, want %d", len(mono), len(samples))
	}
}

// ★ ErrSource를 구현한 소스를 감싸면 **그것도 ErrSource여야 한다**.
// RunInput은 `src.(ErrSource)` 타입 단언으로 디바이스 중간 분리 복원을 켜므로(GD-027/028),
// 여기서 인터페이스가 사라지면 복원 기능이 **조용히 죽는다**.
func TestDumpSourcePreservesErrSource(t *testing.T) {
	path := filepath.Join(t.TempDir(), "e.wav")
	w, _ := NewStreamWAVWriter(path, 16000)
	defer w.Close()

	inner := &fakeErrSource{ch: make(chan error, 1)}
	src := NewDumpSource(inner, w)
	es, ok := src.(ErrSource)
	if !ok {
		t.Fatal("ErrSource 소스를 감쌌는데 ErrSource가 아니다 — 디바이스 복원이 죽는다")
	}
	inner.ch <- os.ErrClosed
	if err := <-es.Err(); err != os.ErrClosed {
		t.Fatal("Err() 채널이 내부 소스의 것과 연결돼 있지 않다")
	}

	// 반대로 ErrSource가 아닌 소스는 승격되면 안 된다.
	plain := NewDumpSource(NewFileSource(nil, 16000, 64), w)
	if _, ok := plain.(ErrSource); ok {
		t.Fatal("ErrSource가 아닌 소스를 감쌌는데 ErrSource가 됐다")
	}
}

type fakeErrSource struct{ ch chan error }

func (f *fakeErrSource) Start(func(pcm []float32, ts float64)) error { return nil }
func (f *fakeErrSource) Stop() error                                 { return nil }
func (f *fakeErrSource) Err() <-chan error                           { return f.ch }
