package logmel

import (
	"math"
	"testing"
)

// 결정적 스트림 생성: 길이 total의 사인+노이즈(seed 고정) mono.
func streamSignal(total int) []float32 {
	x := make([]float32, total)
	// 간단 LCG로 결정적 노이즈.
	var st uint32 = 12345
	for i := range x {
		st = st*1664525 + 1013904223
		nz := (float32(st>>8)/float32(1<<24) - 0.5) * 0.1
		x[i] = float32(0.3*math.Sin(2*math.Pi*300.0*float64(i)/16000.0)) + nz
	}
	return x
}

// 스트리밍(정렬 hop) 결과가 매번 full 계산과 동일해야 한다(같은 backend).
func TestStreamerMatchesFull(t *testing.T) {
	f, _ := New(BackendFFT)
	ff, _ := New(BackendFFT) // full 계산용(별도 scratch)
	st := f.NewStreamer(0.48)

	sr := SampleRate
	window := int(0.96 * float64(sr)) // 15360 (실 파이프라인 SED window)
	hop := int(0.48 * float64(sr))    // 7680
	sig := streamSignal(window + hop*10)

	fast := 0
	for start := 0; start+window <= len(sig); start += hop {
		win := sig[start : start+window]
		got := st.Compute(win, 1)
		want := ff.Compute(win, 1)
		if d := maxAbsDiff(got, want); d != 0 {
			// 스트리밍 재사용은 같은 backend의 full과 비트 동일해야 함(같은 프레임을 그대로 복사/재계산).
			t.Fatalf("start=%d streaming != full, max|Δ|=%.3e", start, d)
		}
		if st.Stats().LastMode == "fast" {
			fast++
		}
	}
	stats := st.Stats()
	if fast == 0 || stats.FastCalls == 0 {
		t.Fatalf("expected some fast-path reuse, stats=%+v", stats)
	}
	if stats.HopFrames != hop/FrameStep {
		t.Fatalf("hopFrames=%d, want %d", stats.HopFrames, hop/FrameStep)
	}
	t.Logf("streamer stats: %+v", stats)
}

// hop이 프레임 그리드(160)에 정렬 안 되면 항상 full(fast_rate 0).
func TestStreamerHopMisaligned(t *testing.T) {
	f, _ := New(BackendFFT)
	st := f.NewStreamer(0.5001) // 8001.6 → round 8002, 8002%160 != 0
	if st.hopFrames > 0 {
		t.Fatalf("expected misaligned hopFrames<=0, got %d", st.hopFrames)
	}
	win := make([]float32, 15360)
	for i := range win {
		win[i] = float32(0.1 * math.Sin(float64(i)*0.01))
	}
	st.Compute(win, 1)
	st.Compute(win, 1)
	if st.Stats().FastCalls != 0 {
		t.Fatalf("misaligned hop should never fast, stats=%+v", st.Stats())
	}
}

// 겹침 불일치(resync 등) → full fallback.
func TestStreamerOverlapMismatchFallback(t *testing.T) {
	f, _ := New(BackendFFT)
	st := f.NewStreamer(0.48)
	sig := streamSignal(15360 + 7680*3)
	// 정상 진행 2회(fast 유도).
	st.Compute(sig[0:15360], 1)
	st.Compute(sig[7680:7680+15360], 1)
	// 점프(겹침 깨짐) → full fallback.
	jump := streamSignal(15360)
	for i := range jump {
		jump[i] += 0.5 // 완전히 다른 신호
	}
	st.Compute(jump, 1)
	if st.Stats().LastMode != "full" || st.Stats().LastFallback != "overlap_mismatch" {
		t.Fatalf("expected overlap_mismatch full, stats=%+v", st.Stats())
	}
}

// 짧은 wave(pad) 스트리밍도 full과 동일(pad-affected tail 재계산).
func TestStreamerPadFrames(t *testing.T) {
	f, _ := New(BackendFFT)
	ff, _ := New(BackendFFT)
	st := f.NewStreamer(0.48)
	// window 12000(< patch 15600) → pad 발생. 겹침 유지하며 진행.
	window, hop := 12000, 7680
	sig := streamSignal(window + hop*4)
	for start := 0; start+window <= len(sig); start += hop {
		win := sig[start : start+window]
		got := st.Compute(win, 1)
		want := ff.Compute(win, 1)
		if d := maxAbsDiff(got, want); d != 0 {
			t.Fatalf("pad streaming != full at start=%d, max|Δ|=%.3e mode=%s", start, d, st.Stats().LastMode)
		}
	}
}
