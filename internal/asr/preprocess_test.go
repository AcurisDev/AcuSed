package asr

import (
	"math"
	"testing"
)

// 경계 단위 테스트: golden과 별개로 asr_preprocess.py 함수별 경계 계산을 직접 고정한다.

// rmsEnergyFrames: num_frames=0(n<frame_length)이면 전체 단일 RMS 1개.
func TestRmsEnergyFramesSubFrame(t *testing.T) {
	pcm := []float32{0.5, 0.5, 0.5, 0.5} // n=4 < frame_length=512 → num_frames=0
	energies := rmsEnergyFrames(pcm, 512)
	if len(energies) != 1 {
		t.Fatalf("len = %d, want 1 (num_frames=0 path)", len(energies))
	}
	if math.Abs(energies[0]-0.5) > 1e-12 {
		t.Fatalf("rms = %.12g, want 0.5", energies[0])
	}
}

// rmsEnergyFrames: 꼬리 샘플(num_frames*fl 이후)은 에너지 계산에서 버려진다.
func TestRmsEnergyFramesTailDiscarded(t *testing.T) {
	// frame_length=2, n=5 → num_frames=2, 꼬리 1샘플은 반환 프레임 수에 안 들어감.
	pcm := []float32{1, 1, 0, 0, 9}
	energies := rmsEnergyFrames(pcm, 2)
	if len(energies) != 2 {
		t.Fatalf("len = %d, want 2 (tail sample discarded)", len(energies))
	}
	if math.Abs(energies[0]-1.0) > 1e-12 || math.Abs(energies[1]-0.0) > 1e-12 {
		t.Fatalf("energies = %v, want [1 0]", energies)
	}
}

// trimSilence: 전부 묵음이면 원본(동일 슬라이스) 그대로 반환(길이 불변, 값 불변).
func TestTrimSilenceAllSilenceReturnsOriginal(t *testing.T) {
	pcm := make([]float32, 2048)
	for i := range pcm {
		pcm[i] = 1e-5 // ~ -100 dBFS, 임계 -45 아래
	}
	out := trimSilence(pcm, 16000, -45.0, 0.3, 512)
	if len(out) != len(pcm) {
		t.Fatalf("len = %d, want %d (all silence → original)", len(out), len(pcm))
	}
	for i := range out {
		if out[i] != pcm[i] {
			t.Fatalf("sample[%d] changed: %g", i, out[i])
		}
	}
}

// trimSilence: margin이 start를 0 미만으로 밀면 0으로, end를 len 초과로 밀면 len으로 clamp.
func TestTrimSilenceMarginClamp(t *testing.T) {
	// frame_length=4, sr=100, margin_s=0.5 → margin_samples=50(신호 길이보다 큼) → 항상 clamp.
	// 프레임 1개(index0)만 above가 되게: [loud x4][silent x4].
	pcm := []float32{0.5, 0.5, 0.5, 0.5, 0, 0, 0, 0}
	out := trimSilence(pcm, 100, -45.0, 0.5, 4)
	// first=last=0. start=max(0, 0*4-50)=0, end=min(8, 1*4+50)=8 → 전체.
	if len(out) != 8 {
		t.Fatalf("len = %d, want 8 (margin clamps both ends)", len(out))
	}
}

// trimSilence: margin=0에서 정확한 프레임 경계 슬라이스.
func TestTrimSilenceExactBoundary(t *testing.T) {
	// frame_length=4. 프레임: [0]silent [1]loud [2]loud [3]silent. margin=0.
	pcm := []float32{
		0, 0, 0, 0,
		0.5, 0.5, 0.5, 0.5,
		0.5, 0.5, 0.5, 0.5,
		0, 0, 0, 0,
	}
	out := trimSilence(pcm, 16000, -45.0, 0.0, 4)
	// first=1,last=2 → start=1*4=4, end=(2+1)*4=12 → len 8.
	if len(out) != 8 {
		t.Fatalf("len = %d, want 8 (frames 1..2, no margin)", len(out))
	}
	for i := range out {
		if out[i] != 0.5 {
			t.Fatalf("sample[%d] = %g, want 0.5", i, out[i])
		}
	}
}

// normalizePeak: peak<1e-10이면 무변환(동일 슬라이스 반환).
func TestNormalizePeakBelowEpsilon(t *testing.T) {
	pcm := []float32{1e-12, -1e-12, 0}
	out := normalizePeak(pcm)
	for i := range out {
		if out[i] != pcm[i] {
			t.Fatalf("sample[%d] changed: %g != %g (peak<1e-10 → no-op)", i, out[i], pcm[i])
		}
	}
}

// normalizePeak: peak>=1e-10이면 pcm/peak(peak→1.0).
func TestNormalizePeakScales(t *testing.T) {
	pcm := []float32{0.25, -0.5, 0.1}
	out := normalizePeak(pcm)
	want := []float32{0.25 / 0.5, -0.5 / 0.5, 0.1 / 0.5}
	for i := range out {
		if out[i] != want[i] {
			t.Fatalf("sample[%d] = %g, want %g", i, out[i], want[i])
		}
	}
}

// noiseGate: 프레임별 zeroing + 꼬리 프레임 zeroing.
func TestNoiseGateFramesAndTail(t *testing.T) {
	// frame_length=4. [loud][silent] + 꼬리 silent(2). num_frames=2, tail=2.
	pcm := []float32{
		0.5, 0.5, 0.5, 0.5, // frame0 loud → 유지
		0, 0, 0, 0, // frame1 silent → 0
		0, 0, // tail silent → 0
	}
	out := noiseGate(pcm, -30.0, 4)
	if len(out) != len(pcm) {
		t.Fatalf("len = %d, want %d", len(out), len(pcm))
	}
	// frame0 유지.
	for i := 0; i < 4; i++ {
		if out[i] != 0.5 {
			t.Fatalf("frame0 sample[%d] = %g, want 0.5", i, out[i])
		}
	}
	// frame1 + tail은 0(이미 0이었지만 zeroing 경로 확인 위해 loud tail도 별도 검증).
	for i := 4; i < len(out); i++ {
		if out[i] != 0 {
			t.Fatalf("sample[%d] = %g, want 0", i, out[i])
		}
	}
}

// noiseGate: 꼬리 프레임이 loud면 유지(zeroing 안 함).
func TestNoiseGateTailKept(t *testing.T) {
	pcm := []float32{
		0, 0, 0, 0, // frame0 silent → 0
		0.5, 0.5, // tail loud → 유지
	}
	out := noiseGate(pcm, -30.0, 4)
	for i := 0; i < 4; i++ {
		if out[i] != 0 {
			t.Fatalf("frame0 sample[%d] = %g, want 0", i, out[i])
		}
	}
	if out[4] != 0.5 || out[5] != 0.5 {
		t.Fatalf("tail = [%g %g], want [0.5 0.5] (loud tail kept)", out[4], out[5])
	}
}

// noiseGate: num_frames=0(n<frame_length)이면 전체 판정 — silent면 전량 0.
func TestNoiseGateSubFrameSilent(t *testing.T) {
	pcm := []float32{1e-5, 1e-5, 1e-5} // n=3 < 4, ~ -100 dBFS
	out := noiseGate(pcm, -30.0, 4)
	for i := range out {
		if out[i] != 0 {
			t.Fatalf("sample[%d] = %g, want 0 (sub-frame silent → all zero)", i, out[i])
		}
	}
}

// StandardPreprocessor: 모든 단계 off면 입력 복사본 그대로(불변 + 별개 슬라이스).
func TestStandardPreprocessorAllOff(t *testing.T) {
	pcm := []float32{0.1, 0.2, 0.3}
	cfg := PreprocessConfig{TrimFrameLength: 512} // 전부 off
	out, err := StandardPreprocessor{}.Process(pcm, 16000, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 3 || out[0] != 0.1 || out[1] != 0.2 || out[2] != 0.3 {
		t.Fatalf("out = %v, want [0.1 0.2 0.3]", out)
	}
	// 별개 슬라이스여야(입력 재사용 안전).
	out[0] = 9
	if pcm[0] != 0.1 {
		t.Fatalf("input mutated: pcm[0]=%g", pcm[0])
	}
}
