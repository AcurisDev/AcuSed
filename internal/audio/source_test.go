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

// NewFileSourceFromWAV: sr≠target이면 **적응**한다(GD-068이 GD-019의 에러 반환을 supersede).
// 이 테스트가 P1 튜닝 하네스의 착수 조건이다 — 시드 클립이 전부 44.1k/48k 스테레오다.
func TestFileSourceResamplesNonMatchingRate(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/a.wav"
	// 8000Hz 1초 mono → 16k로 적응되면 ~16000 샘플.
	src8k := make([]int16, 8000)
	for i := range src8k {
		src8k[i] = int16(8000 * math.Sin(2*math.Pi*440*float64(i)/8000))
	}
	if err := os.WriteFile(path, wavInt16(src8k, 1, 8000), 0o644); err != nil {
		t.Fatal(err)
	}
	src, err := NewFileSourceFromWAV(path, 16000, 1024)
	if err != nil {
		t.Fatalf("sr 불일치는 이제 적응돼야 한다: %v", err)
	}
	if src.sampleRate != 16000 {
		t.Fatalf("적응 후 sampleRate = %d, want 16000", src.sampleRate)
	}
	if n := len(src.samples); n < 15990 || n > 16010 {
		t.Fatalf("적응 후 샘플 수 %d, want ~16000", n)
	}
	// DurationSeconds/stream_ts는 적응 후 16k 기준으로 일관돼야 한다.
	if d := src.DurationSeconds(); math.Abs(d-1.0) > 0.01 {
		t.Fatalf("DurationSeconds = %v, want ~1.0", d)
	}
	// 엔진 고정 포맷(16k) 외 목적지는 지원하지 않는다.
	if _, err := NewFileSourceFromWAV(path, 22050, 1024); err == nil {
		t.Fatal("16k 아닌 target으로의 리샘플은 에러여야 한다")
	}
}

// 16k 입력은 **바이트 동일** 패스스루여야 한다(`ident`).
// 기존 골든(detect·sed_onnx·sed_logmel·logmel·asr_*)이 전부 16k 입력이므로, 이것이 깨지면
// 그 골든들이 함께 깨진다. 여기서 국소적으로 잠가 원인을 즉시 특정할 수 있게 한다.
func TestFileSource16kIsBytewisePassthrough(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/a.wav"
	in := make([]int16, 4096)
	for i := range in {
		in[i] = int16(12000 * math.Sin(2*math.Pi*997*float64(i)/16000))
	}
	if err := os.WriteFile(path, wavInt16(in, 1, 16000), 0o644); err != nil {
		t.Fatal(err)
	}
	src, err := NewFileSourceFromWAV(path, 16000, 1024)
	if err != nil {
		t.Fatal(err)
	}
	want := make([]float32, len(in))
	for i, v := range in {
		want[i] = float32(v) / 32768.0
	}
	if len(src.samples) != len(want) {
		t.Fatalf("16k 패스스루 길이 %d != %d", len(src.samples), len(want))
	}
	for i := range want {
		if src.samples[i] != want[i] { // 비트 동일
			t.Fatalf("16k 패스스루가 샘플 %d을 바꿨다: %v != %v", i, src.samples[i], want[i])
		}
	}
}

// 스테레오 48k(= sample_sound/scream_*.wav의 실제 포맷) → downmix + 16k 적응.
func TestFileSourceStereo48kAdaptation(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/s.wav"
	const n = 48000
	inter := make([]int16, n*2)
	for i := 0; i < n; i++ {
		v := int16(9000 * math.Sin(2*math.Pi*300*float64(i)/48000))
		inter[2*i], inter[2*i+1] = v, v // L=R
	}
	if err := os.WriteFile(path, wavInt16(inter, 2, 48000), 0o644); err != nil {
		t.Fatal(err)
	}
	src, err := NewFileSourceFromWAV(path, 16000, 1024)
	if err != nil {
		t.Fatal(err)
	}
	if src.sampleRate != 16000 {
		t.Fatalf("sampleRate = %d, want 16000", src.sampleRate)
	}
	if got := len(src.samples); got < 15990 || got > 16010 {
		t.Fatalf("샘플 수 %d, want ~16000", got)
	}
	// 300Hz는 통과대역 → 진폭 보존(9000/32768 = 0.2747, RMS = amp/√2).
	wantRMS := (9000.0 / 32768.0) / math.Sqrt2
	if got := rmsTail(src.samples, len(src.samples)/4); math.Abs(got-wantRMS)/wantRMS > 0.01 {
		t.Fatalf("적응 후 RMS %.5f, want ~%.5f", got, wantRMS)
	}
}

// 적응 결과는 블록 분할 방식과 무관해야 한다(리샘플러 history가 블록 경계를 넘어 유지된다).
func TestAdaptToEngineRateBlockInvariant(t *testing.T) {
	in := sineAt(48000, 1234, 0.4, 48000)
	a, err := adaptToEngineRate(in, 48000, 1024)
	if err != nil {
		t.Fatal(err)
	}
	b, err := adaptToEngineRate(in, 48000, 337) // 다른(비정렬) 블록 크기
	if err != nil {
		t.Fatal(err)
	}
	if len(a) != len(b) {
		t.Fatalf("블록 크기에 따라 길이가 다르다: %d vs %d", len(a), len(b))
	}
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("블록 크기에 따라 샘플 %d이 다르다: %v vs %v", i, a[i], b[i])
		}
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

// wavExtensibleInt32는 WAVE_FORMAT_EXTENSIBLE(0xFFFE) + SubFormat=PCM + 32bit WAV를 만든다.
// macOS/Windows 녹음 도구가 흔히 내보내는 형식이다(017에서 실기 녹음이 이 형식이었다).
func wavExtensibleInt32(samples []int32, channels, sr int, subFormat uint16) []byte {
	var b bytes.Buffer
	dataSize := len(samples) * 4
	b.WriteString("RIFF")
	binary.Write(&b, binary.LittleEndian, uint32(60+dataSize))
	b.WriteString("WAVE")
	b.WriteString("fmt ")
	binary.Write(&b, binary.LittleEndian, uint32(40)) // 확장 fmt
	binary.Write(&b, binary.LittleEndian, uint16(0xFFFE))
	binary.Write(&b, binary.LittleEndian, uint16(channels))
	binary.Write(&b, binary.LittleEndian, uint32(sr))
	binary.Write(&b, binary.LittleEndian, uint32(sr*channels*4))
	binary.Write(&b, binary.LittleEndian, uint16(channels*4))
	binary.Write(&b, binary.LittleEndian, uint16(32))
	binary.Write(&b, binary.LittleEndian, uint16(22)) // cbSize
	binary.Write(&b, binary.LittleEndian, uint16(32)) // validBits
	binary.Write(&b, binary.LittleEndian, uint32(3))  // channelMask
	binary.Write(&b, binary.LittleEndian, subFormat)  // SubFormat GUID 첫 2바이트
	b.Write(make([]byte, 14))                         // GUID 나머지
	b.WriteString("data")
	binary.Write(&b, binary.LittleEndian, uint32(dataSize))
	for _, s := range samples {
		binary.Write(&b, binary.LittleEndian, s)
	}
	return b.Bytes()
}

// EXTENSIBLE + int32 PCM: SubFormat GUID를 읽어 실제 포맷으로 환원해야 한다(017/GD-073).
// 이걸 못 읽으면 실기 녹음을 **아예 열지 못한다**(수정 전: "unsupported WAV format=65534").
func TestParseWAVExtensibleInt32(t *testing.T) {
	const maxI32 = 2147483647
	// 스테레오: L=+full, R=0 → mono 평균 ≈ 0.5.
	raw := wavExtensibleInt32([]int32{maxI32, 0, -maxI32, 0}, 2, 16000, 1)
	mono, sr, err := ParseWAVMono(raw)
	if err != nil {
		t.Fatalf("EXTENSIBLE+PCM32 파싱 실패: %v", err)
	}
	if sr != 16000 || len(mono) != 2 {
		t.Fatalf("sr=%d len=%d, want 16000/2", sr, len(mono))
	}
	if mono[0] < 0.49 || mono[0] > 0.51 {
		t.Fatalf("mono[0] = %v, want ~0.5 (L=+1, R=0 평균)", mono[0])
	}
	if mono[1] > -0.49 || mono[1] < -0.51 {
		t.Fatalf("mono[1] = %v, want ~-0.5", mono[1])
	}
}

// ★ SubFormat을 무시하면 int32 PCM을 float32로 오독한다 — 값이 조용히 쓰레기가 된다.
// int32 최대값의 비트열을 float32로 읽으면 1.0이 아니라 극단값이 나오므로, 범위로 고정한다.
func TestParseWAVExtensibleInt32IsNotReadAsFloat(t *testing.T) {
	const maxI32 = 2147483647
	raw := wavExtensibleInt32([]int32{maxI32, maxI32}, 1, 16000, 1)
	mono, _, err := ParseWAVMono(raw)
	if err != nil {
		t.Fatal(err)
	}
	for i, v := range mono {
		if v < 0.99 || v > 1.01 {
			t.Fatalf("mono[%d] = %v, want ~1.0 (int32 스케일). float32 오독이면 범위를 벗어난다", i, v)
		}
	}
}

// EXTENSIBLE인데 fmt가 짧아 SubFormat이 없으면 명확한 에러여야 한다(조용한 오독 금지).
func TestParseWAVExtensibleWithoutSubFormatErrors(t *testing.T) {
	raw := wavInt16([]int16{1, 2}, 1, 16000)
	// wFormatTag만 0xFFFE로 바꾸고 fmt 크기는 16으로 둔다.
	raw[20] = 0xFE
	raw[21] = 0xFF
	if _, _, err := ParseWAVMono(raw); err == nil {
		t.Fatal("SubFormat 없는 EXTENSIBLE은 에러여야 한다")
	}
}
