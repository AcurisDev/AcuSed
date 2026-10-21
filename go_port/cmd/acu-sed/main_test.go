package main

import (
	"context"
	"net"
	"path/filepath"
	"strings"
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

// --web 포트가 이미 쓰이면 setup 오류(main이 exit 2 매핑) — 파이프라인을 띄우기 전에 실패한다.
func TestRunWebPortInUseIsSetupError(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	wavPath := filepath.Join(t.TempDir(), "silence.wav")
	if err := audio.WriteWAVMono(wavPath, make([]float32, 4000), 16000); err != nil {
		t.Fatalf("write wav: %v", err)
	}
	o, err := parseFlags([]string{"-source", "file", "-wav", wavPath, "-backend", "dummy", "-web", ln.Addr().String()})
	if err != nil {
		t.Fatalf("parseFlags: %v", err)
	}
	if _, rerr := run(context.Background(), o); rerr == nil || !strings.Contains(rerr.Error(), "web:") {
		t.Fatalf("run error = %v, want web: setup error", rerr)
	}
}

// --web을 켜도 파이프라인 수명주기(시그널 취소 → graceful, exit 0)는 그대로다.
func TestRunWithWebGracefulOnCancel(t *testing.T) {
	wavPath := filepath.Join(t.TempDir(), "silence.wav")
	if err := audio.WriteWAVMono(wavPath, make([]float32, 4000), 16000); err != nil {
		t.Fatalf("write wav: %v", err)
	}
	o, err := parseFlags([]string{"-source", "file", "-wav", wavPath, "-backend", "dummy", "-block-size", "256", "-web", "127.0.0.1:0", "-web-name", "CCTV-01"})
	if err != nil {
		t.Fatalf("parseFlags: %v", err)
	}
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
		if exitCode(res) != 0 {
			t.Fatalf("exit code = %d, want 0", exitCode(res))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("run with --web did not return after ctx cancel")
	}
}

func TestWebURLsAndMeta(t *testing.T) {
	if got := webURLs("192.168.0.7:8080"); len(got) != 1 || got[0] != "http://192.168.0.7:8080/" {
		t.Fatalf("specific host = %v", got)
	}
	all := webURLs("[::]:8080")
	if last := all[len(all)-1]; last != "http://127.0.0.1:8080/" {
		t.Fatalf("wildcard host last = %v", last)
	}
	m := webMeta(options{backend: "onnx", screamHead: "h.onnx", source: "live", enableAsr: true})
	if m != "On-device 분석 · AcuSed + 비명 AI · 마이크 · 음성 키워드" {
		t.Fatalf("meta = %q", m)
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

// --composite는 설정에 composite_events가 있어야 한다(없으면 setup 오류 = exit 2).
func TestRunCompositeNeedsConfig(t *testing.T) {
	wavPath := filepath.Join(t.TempDir(), "silence.wav")
	if err := audio.WriteWAVMono(wavPath, make([]float32, 4000), 16000); err != nil {
		t.Fatal(err)
	}
	o, _ := parseFlags([]string{"-source", "file", "-wav", wavPath, "-backend", "dummy", "-composite"})
	if _, err := run(context.Background(), o); err == nil {
		t.Fatal("--composite without --config succeeded, want setup error")
	}
}
