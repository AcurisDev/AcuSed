package audio

import (
	"math"
	"testing"
)

// TestEncodeWAVMonoRoundTrip은 int16 격자 샘플이 EncodeWAVMono→ParseWAVMono로 정확히 복원됨을 증명한다.
func TestEncodeWAVMonoRoundTrip(t *testing.T) {
	const sr = 16000
	// int16 격자(k/32768)로 램프+사인 생성 → 무손실 round-trip 기대.
	src := make([]float32, 400)
	for i := range src {
		k := int16((i*137)%65536 - 32768) // -32768..32767 순회
		src[i] = float32(k) / 32768.0
	}
	// 경계값 명시 포함.
	src[0] = 0
	src[1] = float32(32767) / 32768.0
	src[2] = -1.0 // -32768/32768

	data := EncodeWAVMono(src, sr)
	got, gotSR, err := ParseWAVMono(data)
	if err != nil {
		t.Fatalf("ParseWAVMono: %v", err)
	}
	if gotSR != sr {
		t.Fatalf("sampleRate = %d, want %d", gotSR, sr)
	}
	if len(got) != len(src) {
		t.Fatalf("len = %d, want %d", len(got), len(src))
	}
	for i := range src {
		if got[i] != src[i] {
			t.Fatalf("sample[%d] = %v, want %v (int16-grid must be exact)", i, got[i], src[i])
		}
	}
}

// TestEncodeWAVMonoClipAndQuantize는 격자 밖 값의 포화·양자화 오차가 1/32768 이내임을 확인한다.
func TestEncodeWAVMonoClipAndQuantize(t *testing.T) {
	src := []float32{1.0, 1.5, -1.5, 0.123456, -0.777}
	data := EncodeWAVMono(src, 16000)
	got, _, err := ParseWAVMono(data)
	if err != nil {
		t.Fatalf("ParseWAVMono: %v", err)
	}
	// 1.0/1.5는 32767로 포화 → 32767/32768.
	wantMax := float32(32767) / 32768.0
	if got[0] != wantMax || got[1] != wantMax {
		t.Fatalf("clip high: got[0]=%v got[1]=%v want %v", got[0], got[1], wantMax)
	}
	if got[2] != -1.0 {
		t.Fatalf("clip low: got[2]=%v want -1.0", got[2])
	}
	for i := 3; i < len(src); i++ {
		if d := math.Abs(float64(got[i] - src[i])); d > 1.0/32768.0 {
			t.Fatalf("quantize error sample[%d] = %v > 1/32768", i, d)
		}
	}
}

// TestEncodeWAVMonoEmpty은 빈 입력이 유효한(데이터 0바이트) WAV로 인코딩됨을 확인한다.
func TestEncodeWAVMonoEmpty(t *testing.T) {
	data := EncodeWAVMono(nil, 16000)
	got, _, err := ParseWAVMono(data)
	if err != nil {
		t.Fatalf("ParseWAVMono empty: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("len = %d, want 0", len(got))
	}
}
