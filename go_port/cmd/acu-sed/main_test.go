package main

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/acuris/pytogo/internal/app"
	"github.com/acuris/pytogo/internal/audio"
)

// exitCode 매핑(GD-044): 치명 shutdown=1, 그 외=0.
func TestExitCode(t *testing.T) {
	if got := exitCode(app.Result{ShutdownTriggered: false}); got != 0 {
		t.Fatalf("clean/signal exit = %d, want 0", got)
	}
	if got := exitCode(app.Result{ShutdownTriggered: true}); got != 1 {
		t.Fatalf("fatal shutdown exit = %d, want 1", got)
	}
}

// 정상 수명주기: root ctx 취소(시그널 모사)로 unbounded 러너가 graceful 종료 → 행 없음,
// 치명 없음(ShutdownTriggered=false → exit 0).
func TestRunGracefulOnCancel(t *testing.T) {
	// 짧은 무음 WAV를 써서 file source로 구동(dummy backend → 이벤트/치명 없음).
	wavPath := filepath.Join(t.TempDir(), "silence.wav")
	if err := audio.WriteWAVMono(wavPath, make([]float32, 4000), 16000); err != nil {
		t.Fatalf("write wav: %v", err)
	}

	o, err := parseFlags([]string{"-source", "file", "-wav", wavPath, "-backend", "dummy", "-block-size", "256"})
	if err != nil {
		t.Fatalf("parseFlags: %v", err)
	}

	// ctx 타임아웃 = 시그널 취소 모사(unbounded 러너를 외부에서 접음).
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()

	done := make(chan app.Result, 1)
	go func() {
		res, rerr := run(ctx, o)
		if rerr != nil {
			t.Errorf("run error: %v", rerr)
		}
		done <- res
	}()

	select {
	case res := <-done:
		if res.ShutdownTriggered {
			t.Fatalf("ShutdownTriggered = true on clean cancel, want false")
		}
		if got := exitCode(res); got != 0 {
			t.Fatalf("exit code = %d, want 0", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("run did not return after ctx cancel (hang/leak)")
	}
}

// setup 오류: source=file인데 --wav 누락 → 명확한 error(강제 종료 아님, main이 exit 2 매핑).
func TestRunSetupErrorNoWav(t *testing.T) {
	o, err := parseFlags([]string{"-source", "file", "-backend", "dummy"})
	if err != nil {
		t.Fatalf("parseFlags: %v", err)
	}
	_, rerr := run(context.Background(), o)
	if rerr == nil {
		t.Fatal("expected setup error for missing -wav, got nil")
	}
}
