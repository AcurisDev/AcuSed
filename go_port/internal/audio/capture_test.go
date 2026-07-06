package audio

import (
	"context"
	"math"
	"testing"
	"time"
)

func TestInt16ToFloat32(t *testing.T) {
	got := Int16ToFloat32([]int16{0, 16384, -32768, 32767}, nil)
	want := []float32{0, 0.5, -1.0, 32767.0 / 32768.0}
	for i := range want {
		if math.Abs(float64(got[i]-want[i])) > 1e-7 {
			t.Fatalf("[%d] = %v, want %v", i, got[i], want[i])
		}
	}
}

func TestDownmix(t *testing.T) {
	// 스테레오 [L,R] 평균.
	got := downmixInto([]float32{0.4, 0.6, -0.2, 0.2}, 2, nil)
	if len(got) != 2 || math.Abs(float64(got[0]-0.5)) > 1e-6 || math.Abs(float64(got[1]-0.0)) > 1e-6 {
		t.Fatalf("downmix = %v, want [0.5 0]", got)
	}
	// mono 통과.
	if g := downmixInto([]float32{0.1, 0.2}, 1, nil); g[0] != 0.1 || g[1] != 0.2 {
		t.Fatalf("mono passthrough = %v", g)
	}
}

// 48k 스테레오 int16 → 16k mono float32 전체 체인.
func TestAdapter48kStereoInt16(t *testing.T) {
	a := NewCaptureAdapter(CaptureConfig{CaptureRateHz: 48000, Channels: 2, Dtype: "int16"})
	// 1초: L=1kHz, R=1kHz(같은 위상) 진폭 0.5 → int16.
	const rate, n = 48000, 48000
	inter := make([]int16, n*2)
	for i := 0; i < n; i++ {
		v := int16(0.5 * 32768 * math.Sin(2*math.Pi*1000*float64(i)/rate))
		inter[i*2] = v
		inter[i*2+1] = v
	}
	out := a.ProcessInt16(inter)
	// 출력 길이 ≈ 16000.
	if math.Abs(float64(len(out)-16000)) > 2 {
		t.Fatalf("out len %d, want ~16000", len(out))
	}
	// 통과대역 진폭 ≈ 0.5(RMS 0.5/√2).
	if r := rmsTail(out, 100); math.Abs(r-0.5/math.Sqrt2)/(0.5/math.Sqrt2) > 0.06 {
		t.Fatalf("adapted RMS = %.4f, want ~%.4f", r, 0.5/math.Sqrt2)
	}
}

// stream_ts는 출력 샘플카운트/16000로 단조 증가(블록 경계 정합).
func TestCaptureCoreStreamTs(t *testing.T) {
	c := newCaptureCore(CaptureConfig{CaptureRateHz: 48000, Channels: 2, Dtype: "int16"})
	blockFrames := 4800 // 0.1s @48k
	mk := func() []int16 {
		b := make([]int16, blockFrames*2)
		for i := range b {
			b[i] = 100
		}
		return b
	}
	var tss []float64
	var total int
	onBlock := func(pcm []float32, ts float64) {
		tss = append(tss, ts)
		total += len(pcm)
	}
	c.feedInt16(mk(), onBlock)
	firstOut := total
	c.feedInt16(mk(), onBlock)

	if len(tss) != 2 {
		t.Fatalf("blocks = %d, want 2", len(tss))
	}
	if tss[0] != 0.0 {
		t.Fatalf("first ts = %v, want 0", tss[0])
	}
	// 두 번째 블록 ts = 첫 블록 출력수/16000.
	wantTs := float64(firstOut) / 16000.0
	if math.Abs(tss[1]-wantTs) > 1e-9 {
		t.Fatalf("second ts = %v, want %v", tss[1], wantTs)
	}
}

// resetAdapter는 리샘플러 상태만 새로 만들고 stream_ts 누적 카운터(outSamples)는 보존해야
// 한다 — 디바이스 reopen(언플러그→재연결) 후에도 stream_ts가 0으로 되돌아가지 않고 단조
// 증가해야 한다(GD-028).
func TestCaptureCoreResetAdapterPreservesStreamTs(t *testing.T) {
	cfg := CaptureConfig{CaptureRateHz: 48000, Channels: 2, Dtype: "int16"}
	c := newCaptureCore(cfg)
	blockFrames := 4800 // 0.1s @48k
	mk := func() []int16 {
		b := make([]int16, blockFrames*2)
		for i := range b {
			b[i] = 100
		}
		return b
	}

	var tss []float64
	onBlock := func(pcm []float32, ts float64) { tss = append(tss, ts) }

	c.feedInt16(mk(), onBlock) // 세션1 블록1
	c.feedInt16(mk(), onBlock) // 세션1 블록2
	beforeReopen := c.outSamples

	c.resetAdapter(cfg) // 디바이스 reopen 시뮬레이션(리샘플러 상태만 새로)
	if c.outSamples != beforeReopen {
		t.Fatalf("resetAdapter가 outSamples를 리셋함: got %d, want %d(보존)", c.outSamples, beforeReopen)
	}

	c.feedInt16(mk(), onBlock) // reopen 이후 블록

	if len(tss) != 3 {
		t.Fatalf("blocks = %d, want 3", len(tss))
	}
	for i := 1; i < len(tss); i++ {
		if tss[i] <= tss[i-1] {
			t.Fatalf("stream_ts not monotonic across reopen: %v", tss)
		}
	}
	wantTs := float64(beforeReopen) / float64(EngineSampleRate)
	if math.Abs(tss[2]-wantTs) > 1e-9 {
		t.Fatalf("post-reopen ts = %v, want %v (continuity, not reset to 0)", tss[2], wantTs)
	}
}

// 합성 디바이스 소스(하드웨어 없음): 48k 스테레오 int16 → RunInput → RingBuffer(16k mono).
type syntheticCaptureSource struct {
	core   *captureCore
	frames int
	blocks int
	stop   chan struct{}
	done   chan struct{}
}

func (s *syntheticCaptureSource) Start(onBlock func(pcm []float32, ts float64)) error {
	s.stop = make(chan struct{})
	s.done = make(chan struct{})
	go func() {
		defer close(s.done)
		for b := 0; b < s.blocks; b++ {
			select {
			case <-s.stop:
				return
			default:
			}
			blk := make([]int16, s.frames*2)
			for i := 0; i < s.frames; i++ {
				v := int16(0.3 * 32768 * math.Sin(2*math.Pi*440*float64(b*s.frames+i)/48000))
				blk[i*2] = v
				blk[i*2+1] = v
			}
			s.core.feedInt16(blk, onBlock)
			time.Sleep(time.Millisecond)
		}
		<-s.stop
	}()
	return nil
}
func (s *syntheticCaptureSource) Stop() error {
	if s.stop != nil {
		close(s.stop)
		<-s.done
	}
	return nil
}

func TestLiveCapturePathIntegration(t *testing.T) {
	rb := NewRingBuffer(AudioFormat{SampleRateHz: EngineSampleRate, Channels: 1}, 5)
	src := &syntheticCaptureSource{
		core:   newCaptureCore(CaptureConfig{CaptureRateHz: 48000, Channels: 2, Dtype: "int16"}),
		frames: 4800, blocks: 10, // 1초 상당
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan struct{})
	go func() { _ = RunInput(ctx, rb, src, nil, DefaultRetryPolicy(), "live"); close(done) }()

	// RingBuffer가 16k mono로 ~0.5s 이상 적재될 때까지 대기.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, newest, ok := rb.AvailableWindow(); ok && newest >= 0.5 {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	_, newest, ok := rb.AvailableWindow()
	if !ok || newest < 0.5 {
		t.Fatalf("ring not filled: newest=%v ok=%v", newest, ok)
	}
	// 16k mono 데이터가 실제로 들어왔는지(비-영, 정상 범위).
	got, ok := rb.ReadRange(0.1, 0.3, false)
	if !ok || len(got) != int(0.2*EngineSampleRate) {
		t.Fatalf("read len %d ok=%v", len(got), ok)
	}
	var peak float32
	for _, v := range got {
		if a := float32(math.Abs(float64(v))); a > peak {
			peak = a
		}
	}
	if peak < 0.1 || peak > 0.5 {
		t.Fatalf("adapted peak = %v, want ~0.3 range", peak)
	}
	cancel()
	<-done
}
