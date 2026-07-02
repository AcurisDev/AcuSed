package audio

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"testing"
)

// wavInt16는 interleaved int16 샘플로 PCM16 WAV 바이트를 만든다.
func wavInt16(samples []int16, channels, sr int) []byte {
	var b bytes.Buffer
	dataSize := len(samples) * 2
	b.WriteString("RIFF")
	binary.Write(&b, binary.LittleEndian, uint32(36+dataSize))
	b.WriteString("WAVE")
	b.WriteString("fmt ")
	binary.Write(&b, binary.LittleEndian, uint32(16))
	binary.Write(&b, binary.LittleEndian, uint16(1)) // PCM
	binary.Write(&b, binary.LittleEndian, uint16(channels))
	binary.Write(&b, binary.LittleEndian, uint32(sr))
	binary.Write(&b, binary.LittleEndian, uint32(sr*channels*2)) // byteRate
	binary.Write(&b, binary.LittleEndian, uint16(channels*2))    // blockAlign
	binary.Write(&b, binary.LittleEndian, uint16(16))            // bits
	b.WriteString("data")
	binary.Write(&b, binary.LittleEndian, uint32(dataSize))
	for _, s := range samples {
		binary.Write(&b, binary.LittleEndian, s)
	}
	return b.Bytes()
}

// wavFloat32는 interleaved float32 샘플로 IEEE-float WAV 바이트를 만든다.
func wavFloat32(samples []float32, channels, sr int) []byte {
	var b bytes.Buffer
	dataSize := len(samples) * 4
	b.WriteString("RIFF")
	binary.Write(&b, binary.LittleEndian, uint32(36+dataSize))
	b.WriteString("WAVE")
	b.WriteString("fmt ")
	binary.Write(&b, binary.LittleEndian, uint32(16))
	binary.Write(&b, binary.LittleEndian, uint16(3)) // IEEE float
	binary.Write(&b, binary.LittleEndian, uint16(channels))
	binary.Write(&b, binary.LittleEndian, uint32(sr))
	binary.Write(&b, binary.LittleEndian, uint32(sr*channels*4))
	binary.Write(&b, binary.LittleEndian, uint16(channels*4))
	binary.Write(&b, binary.LittleEndian, uint16(32))
	b.WriteString("data")
	binary.Write(&b, binary.LittleEndian, uint32(dataSize))
	for _, s := range samples {
		binary.Write(&b, binary.LittleEndian, math.Float32bits(s))
	}
	return b.Bytes()
}

func f32close(a, b float32) bool { return math.Abs(float64(a-b)) <= 1e-6 }

// PCM16 스테레오 → mono downmix + dtype 변환.
func TestParseWAVInt16StereoDownmix(t *testing.T) {
	// 프레임0 L=16384(0.5) R=8192(0.25) → mono 0.375; 프레임1 L=-32768(-1.0) R=0 → -0.5.
	raw := wavInt16([]int16{16384, 8192, -32768, 0}, 2, 16000)
	mono, sr, err := ParseWAVMono(raw)
	if err != nil {
		t.Fatal(err)
	}
	if sr != 16000 {
		t.Fatalf("sr = %d, want 16000", sr)
	}
	if len(mono) != 2 {
		t.Fatalf("frames = %d, want 2", len(mono))
	}
	if !f32close(mono[0], 0.375) || !f32close(mono[1], -0.5) {
		t.Fatalf("mono = %v, want [0.375 -0.5]", mono)
	}
}

// IEEE float32 mono passthrough.
func TestParseWAVFloat32Mono(t *testing.T) {
	raw := wavFloat32([]float32{0.5, -0.25, 0.0}, 1, 16000)
	mono, sr, err := ParseWAVMono(raw)
	if err != nil {
		t.Fatal(err)
	}
	if sr != 16000 || len(mono) != 3 {
		t.Fatalf("sr=%d frames=%d", sr, len(mono))
	}
	if !f32close(mono[0], 0.5) || !f32close(mono[1], -0.25) || !f32close(mono[2], 0) {
		t.Fatalf("mono = %v", mono)
	}
}

func TestParseWAVErrors(t *testing.T) {
	if _, _, err := ParseWAVMono([]byte("not a wav")); err == nil {
		t.Fatal("expected error for non-wav")
	}
	// 지원 안 하는 포맷(8-bit PCM).
	raw := wavInt16([]int16{1, 2}, 1, 16000)
	raw[34] = 8 // bitsPerSample = 8
	if _, _, err := ParseWAVMono(raw); err == nil {
		t.Fatal("expected error for unsupported bits")
	}
}

// NewFileSourceFromWAV: sample rate 불일치 → 에러(GD-019).
func TestFileSourceSampleRateMismatch(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/a.wav"
	if err := os.WriteFile(path, wavInt16([]int16{1, 2, 3, 4}, 1, 8000), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := NewFileSourceFromWAV(path, 16000, 1024); err == nil {
		t.Fatal("expected sample-rate mismatch error")
	}
	// 일치하면 OK.
	if _, err := NewFileSourceFromWAV(path, 8000, 1024); err != nil {
		t.Fatalf("match should succeed: %v", err)
	}
}

// FileSource 리플레이: block 경계 + stream_ts(누적 샘플수/sr).
func TestFileSourceReplayBlocks(t *testing.T) {
	src := NewFileSource([]float32{0.1, 0.2, 0.3, 0.4, 0.5}, 10, 2)
	type blk struct {
		vals []float32
		ts   float64
	}
	ch := make(chan blk, 8)
	if err := src.Start(func(pcm []float32, ts float64) {
		ch <- blk{append([]float32(nil), pcm...), ts}
	}); err != nil {
		t.Fatal(err)
	}
	// 3 블록을 채널로 수신(전달 완료 보장) 후 Stop.
	var got []blk
	for i := 0; i < 3; i++ {
		got = append(got, <-ch)
	}
	_ = src.Stop()

	if len(got) != 3 {
		t.Fatalf("blocks = %d, want 3", len(got))
	}
	// [0.1,0.2]@0.0, [0.3,0.4]@0.2, [0.5]@0.4
	wantTs := []float64{0.0, 0.2, 0.4}
	wantLen := []int{2, 2, 1}
	for i, b := range got {
		if len(b.vals) != wantLen[i] || math.Abs(b.ts-wantTs[i]) > 1e-9 {
			t.Fatalf("block[%d] len=%d ts=%v, want len=%d ts=%v", i, len(b.vals), b.ts, wantLen[i], wantTs[i])
		}
	}
	if !f32close(got[0].vals[0], 0.1) || !f32close(got[2].vals[0], 0.5) {
		t.Fatalf("values wrong: %+v", got)
	}
}
