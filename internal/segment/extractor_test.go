package segment

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/acurisdev/acused/internal/audio"
	"github.com/acurisdev/acused/internal/msg"
)

const testSR = 16000

// fillRamp는 링에 [0,durSec) 구간을 int16 격자 램프로 채운다(WAV round-trip 무손실 보장).
// 반환은 채워 넣은 전체 mono 샘플(참조용).
func fillRamp(rb *audio.RingBuffer, durSec float64) []float32 {
	n := int(durSec * testSR)
	all := make([]float32, n)
	for i := range all {
		k := int16((i % 65536) - 32768)
		all[i] = float32(k) / 32768.0
	}
	// 블록 단위 append(실제 캡처 흉내). streamTs는 첫 append만 기준.
	const block = 1600
	for off := 0; off < n; off += block {
		end := off + block
		if end > n {
			end = n
		}
		rb.Append(all[off:end], end-off, float64(off)/testSR)
	}
	return all
}

func testConfig(dir string) Config {
	c := DefaultConfig()
	c.OutputDir = dir
	c.SampleRateHz = testSR
	c.MaxFutureWaitSeconds = 0 // 대기 비활성(별도 테스트에서 검증)
	return c
}

func newRing() *audio.RingBuffer {
	return audio.NewRingBuffer(audio.AudioFormat{SampleRateHz: testSR, Channels: 1}, 10.0)
}

// TestExtractNominal은 정상 구간 추출: 프레임 수·경계 정확 + WAV round-trip 일치를 검증한다.
func TestExtractNominal(t *testing.T) {
	rb := newRing()
	all := fillRamp(rb, 3.0)
	dir := t.TempDir()

	startTs, endTs := 1.0, 2.0
	sf, err := Extract(context.Background(), msg.SegmentCmd{StartTs: startTs, EndTs: endTs}, rb, testConfig(dir))
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}

	// 파일 존재 + .tmp 없음.
	if _, err := os.Stat(sf.Path); err != nil {
		t.Fatalf("output file: %v", err)
	}
	if entries, _ := filepath.Glob(filepath.Join(dir, "*.tmp")); len(entries) != 0 {
		t.Fatalf(".tmp leaked: %v", entries)
	}

	// 파일명 스킴: seg_<startMs>_<endMs>.wav.
	if base := filepath.Base(sf.Path); !strings.HasPrefix(base, "seg_000001000_") {
		t.Fatalf("filename = %q, want prefix seg_000001000_", base)
	}

	// 경계·duration.
	wantFrames := int((endTs - startTs) * testSR)
	if got := int(sf.DurationS * testSR); got != wantFrames {
		t.Fatalf("frames = %d, want %d", got, wantFrames)
	}

	// round-trip: 저장한 오디오가 링 원본 [1.0,2.0)와 일치.
	data, _ := os.ReadFile(sf.Path)
	got, sr, err := audio.ParseWAVMono(data)
	if err != nil {
		t.Fatalf("ParseWAVMono: %v", err)
	}
	if sr != testSR {
		t.Fatalf("sr = %d", sr)
	}
	want := all[testSR : 2*testSR]
	if len(got) != len(want) {
		t.Fatalf("len = %d, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("sample[%d] = %v, want %v", i, got[i], want[i])
		}
	}
}

// TestExtractPartialOld는 요청 시작이 링 용량 밖(과거)으로 덮여쓰였을 때 교집합만 저장함을 검증한다(C-1).
func TestExtractPartialOld(t *testing.T) {
	// 용량 1초 링에 3초를 흘려 앞 2초는 덮여쓰이게 한다.
	rb := audio.NewRingBuffer(audio.AudioFormat{SampleRateHz: testSR, Channels: 1}, 1.0)
	fillRamp(rb, 3.0)
	oldest, newest, ok := rb.AvailableWindow()
	if !ok {
		t.Fatal("no window")
	}

	// [oldest-0.5, newest] 요청 → 앞 0.5초는 유실, 교집합만 저장.
	sf, err := Extract(context.Background(), msg.SegmentCmd{StartTs: oldest - 0.5, EndTs: newest}, rb, testConfig(t.TempDir()))
	if err != nil {
		t.Fatalf("Extract partial: %v", err)
	}
	// effStart는 available oldest로 clamp돼야 한다.
	if sf.StartTs < oldest-1e-9 {
		t.Fatalf("effStart = %v, want >= oldest %v", sf.StartTs, oldest)
	}
	if sf.DurationS > (newest-oldest)+1e-6 {
		t.Fatalf("duration %v exceeds available %v", sf.DurationS, newest-oldest)
	}
}

// TestExtractFullyOld는 구간이 완전히 과거로 덮여쓰였을 때 저장 스킵(ErrNoAudioAvailable)임을 검증한다.
func TestExtractFullyOld(t *testing.T) {
	rb := audio.NewRingBuffer(audio.AudioFormat{SampleRateHz: testSR, Channels: 1}, 1.0)
	fillRamp(rb, 3.0)

	// 아주 오래된 구간 [0.0,0.2] — 이미 전부 덮여쓰임.
	_, err := Extract(context.Background(), msg.SegmentCmd{StartTs: 0.0, EndTs: 0.2}, rb, testConfig(t.TempDir()))
	if err == nil || !isNoAudio(err) {
		t.Fatalf("err = %v, want ErrNoAudioAvailable", err)
	}
}

// TestExtractFutureClamp는 EndTs가 미래여도 무한 대기 없이 available로 clamp해 저장함을 검증한다(C-2).
func TestExtractFutureClamp(t *testing.T) {
	rb := newRing()
	fillRamp(rb, 2.0) // newest ~= 2.0
	cfg := testConfig(t.TempDir())
	cfg.MaxFutureWaitSeconds = 0.05 // 짧게만 대기 후 clamp
	cfg.FuturePollSeconds = 0.01

	sf, err := Extract(context.Background(), msg.SegmentCmd{StartTs: 1.0, EndTs: 5.0}, rb, cfg)
	if err != nil {
		t.Fatalf("Extract future: %v", err)
	}
	// 저장 구간은 available(≈1.0초)로 clamp → 5초짜리가 아니어야 한다.
	if sf.DurationS > 1.5 {
		t.Fatalf("duration = %v, want clamped ~1.0", sf.DurationS)
	}
}

// TestExtractEmptyRange는 역전/빈 구간에서 저장하지 않음을 검증한다.
func TestExtractEmptyRange(t *testing.T) {
	rb := newRing()
	fillRamp(rb, 2.0)
	_, err := Extract(context.Background(), msg.SegmentCmd{StartTs: 1.5, EndTs: 1.0}, rb, testConfig(t.TempDir()))
	if err == nil || !isNoAudio(err) {
		t.Fatalf("inverted range err = %v, want ErrNoAudioAvailable", err)
	}
}

// TestExtractContextCancelDuringWait는 ctx 취소 시 미래 대기가 즉시 끝나고 available를 저장함을 검증한다.
func TestExtractContextCancelDuringWait(t *testing.T) {
	rb := newRing()
	fillRamp(rb, 2.0)
	cfg := testConfig(t.TempDir())
	cfg.MaxFutureWaitSeconds = 10.0 // 크게 잡아도 ctx 취소가 이겨야 한다
	cfg.FuturePollSeconds = 0.01

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // 이미 취소된 ctx
	sf, err := Extract(ctx, msg.SegmentCmd{StartTs: 1.0, EndTs: 100.0}, rb, cfg)
	if err != nil {
		t.Fatalf("Extract with canceled ctx: %v", err)
	}
	if sf.DurationS > 1.5 {
		t.Fatalf("duration = %v, want clamped (no long wait)", sf.DurationS)
	}
}

func isNoAudio(err error) bool {
	return err != nil && err.Error() == ErrNoAudioAvailable.Error()
}
