package platform

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/acurisdev/acused"
	"github.com/acurisdev/acused/internal/audio"
	"github.com/acurisdev/acused/source"
)

// 시험용 플랫폼: file 입력만 허용.
func fileOnly(c Config) (acused.Source, error) {
	if c.Audio.Source != "file" {
		return nil, NoSource("test", c.Audio.Source)
	}
	return source.File(c.Path(c.Audio.File.Path), c.Audio.File.Block)
}

// writeConfig는 dummy 백엔드·file 입력 설정과 1초 무음 WAV를 만든다. extra는 설정 끝에 덧붙인다.
func writeConfig(t *testing.T, extra string) string {
	t.Helper()
	dir := t.TempDir()
	if err := audio.WriteWAVMono(filepath.Join(dir, "silence.wav"), make([]float32, 16000), 16000); err != nil {
		t.Fatal(err)
	}
	rules, _ := filepath.Abs("../../configs/engine")
	cfg := "platform: test\nrules: " + rules + "\n" +
		"audio:\n  source: file\n  file:\n    path: silence.wav\n    block: 256\n" +
		"backend:\n  type: dummy\n" +
		"speech:\n  enabled: false\nasr:\n  enabled: false\n" + extra
	p := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(p, []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// 정상 실행 → --timeout으로 끝나면 종료 코드 0(치명 아님), 멈추지 않고 돌아온다.
func TestRunGracefulTimeout(t *testing.T) {
	p := writeConfig(t, "output:\n  log_events: false\n")
	done := make(chan int, 1)
	go func() { done <- Run([]string{"--config", p, "--timeout", "300ms"}, "test", fileOnly) }()
	select {
	case code := <-done:
		if code != ExitOK {
			t.Fatalf("exit=%d, want %d", code, ExitOK)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timeout 뒤에도 돌아오지 않음(멈춤/누수)")
	}
}

// 웹 모니터를 켜고도 정상 종료.
func TestRunWithWebGraceful(t *testing.T) {
	p := writeConfig(t, "output:\n  log_events: false\n  web:\n    addr: 127.0.0.1:0\n    name: CCTV-01\n")
	if code := Run([]string{"--config", p, "--timeout", "300ms"}, "test", fileOnly); code != ExitOK {
		t.Fatalf("exit=%d, want %d", code, ExitOK)
	}
}

// 웹 포트가 이미 쓰이면 준비 오류(2).
func TestRunWebPortInUseIsSetupError(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	p := writeConfig(t, "output:\n  web:\n    addr: "+ln.Addr().String()+"\n")
	if code := Run([]string{"--config", p, "--timeout", "300ms"}, "test", fileOnly); code != ExitSetup {
		t.Fatalf("exit=%d, want %d", code, ExitSetup)
	}
}

// 설정 오류는 모두 준비 오류(2): 모르는 키, 지원하지 않는 입력, 발화 없이 ASR, 없는 파일.
func TestRunSetupErrors(t *testing.T) {
	cases := map[string][]string{
		"모르는 키":      {"--config", writeConfig(t, "bogus_key: 1\n")},
		"플랫폼 미지원 입력": {"--config", writeConfig(t, ""), "--source", "ipnc"},
		"발화 없이 ASR":  {"--config", writeConfig(t, "asr:\n  enabled: true\n")},
		"없는 설정 파일":   {"--config", filepath.Join(t.TempDir(), "nope.yaml")},
		"없는 WAV":     {"--config", writeConfig(t, ""), "--wav", filepath.Join(t.TempDir(), "nope.wav")},
	}
	for name, args := range cases {
		if code := Run(append(args, "--timeout", "200ms"), "test", fileOnly); code != ExitSetup {
			t.Errorf("%s: exit=%d, want %d", name, code, ExitSetup)
		}
	}
}

// 상대 경로는 설정 파일 기준, 절대 경로·빈 값은 그대로. --print-config는 종료 코드 0.
func TestConfigPathsAndPrint(t *testing.T) {
	p := writeConfig(t, "")
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Path("silence.wav"); got != filepath.Join(filepath.Dir(p), "silence.wav") {
		t.Fatalf("상대 경로 %s", got)
	}
	if c.Path("/abs/x") != "/abs/x" || c.Path("") != "" {
		t.Fatal("절대 경로·빈 값은 그대로여야 함")
	}
	// 없는 키는 기본값: features 전부 켬, ort_library 비어 있음
	if !c.Features.Normalize || !c.Features.Composite || c.Backend.OrtLibrary != "" {
		t.Fatalf("기본값이 아님: %+v", c.Features)
	}
	if code := Run([]string{"--config", p, "--print-config"}, "test", fileOnly); code != ExitOK {
		t.Fatalf("print-config exit=%d", code)
	}
	if !strings.Contains(c.YAML(), "source: file") {
		t.Fatal("YAML 출력에 설정이 없다")
	}
}
