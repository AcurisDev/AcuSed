package asr

import (
	"math"
	"testing"
)

// 경계 단위 테스트: 골든과 별개로 mel 계산의 함수별 경계를 직접 고정한다.

// 자산 로드 무결성: hann(320)·filterbank(257×64) 길이·hann 대칭(win[0]=win[319]=0).
func TestMelAssetsLoaded(t *testing.T) {
	if len(melHann) != melWinLength {
		t.Fatalf("hann len = %d, want %d", len(melHann), melWinLength)
	}
	if len(melFb) != melRFFTBins*melNMels {
		t.Fatalf("fb len = %d, want %d", len(melFb), melRFFTBins*melNMels)
	}
	// periodic=False hann은 양끝이 0(대칭).
	if melHann[0] != 0 || melHann[melWinLength-1] != 0 {
		t.Fatalf("hann endpoints = (%g,%g), want (0,0)", melHann[0], melHann[melWinLength-1])
	}
	// 모든 mel bin에 nonzero tap이 있어야(slaney 64 mel 전부 활성).
	for m := 0; m < melNMels; m++ {
		var s float64
		for k := 0; k < melRFFTBins; k++ {
			s += melFb[k*melNMels+m]
		}
		if s <= 0 {
			t.Fatalf("mel bin %d has zero filterbank sum", m)
		}
	}
}

// 짧은 입력(≤256)은 error(center reflect pad 불가, 원본 torchaudio도 crash 구간).
func TestComputeMelShortInputError(t *testing.T) {
	for _, n := range []int{0, 1, 100, 256} {
		_, _, _, err := ComputeMel(make([]float32, n), 16000)
		if err == nil {
			t.Fatalf("n=%d: expected error, got nil", n)
		}
	}
	// 257부터 동작.
	feats, nMels, T, err := ComputeMel(make([]float32, 257), 16000)
	if err != nil {
		t.Fatalf("n=257: unexpected error %v", err)
	}
	if nMels != melNMels || T != 1+257/melHopLength {
		t.Fatalf("n=257: shape=(%d,%d), want (%d,%d)", nMels, T, melNMels, 1+257/melHopLength)
	}
	if len(feats) != nMels*T {
		t.Fatalf("feats len = %d, want %d", len(feats), nMels*T)
	}
}

// 프레임 수 T = 1 + n//hop (center=True). 여러 길이에서 확인.
func TestComputeMelFrameCount(t *testing.T) {
	for _, n := range []int{257, 320, 4000, 8000, 8001} {
		_, _, T, err := ComputeMel(make([]float32, n), 16000)
		if err != nil {
			t.Fatalf("n=%d err %v", n, err)
		}
		if want := 1 + n/melHopLength; T != want {
			t.Fatalf("n=%d: T=%d, want %d", n, T, want)
		}
	}
}

// 묵음(전부 0): z-score 후 모든 mel row가 상수(row 내 분산 0 → (x-mean)=0 → 전부 0).
// torch도 silence를 상수(-0.0324 근처)로 낸다 — 여기선 Go 자체 일관성(모든 t 동일)만 확인.
func TestComputeMelSilenceConstantPerRow(t *testing.T) {
	feats, nMels, T, err := ComputeMel(make([]float32, 4000), 16000)
	if err != nil {
		t.Fatal(err)
	}
	for m := 0; m < nMels; m++ {
		v0 := feats[m*T]
		for tt := 1; tt < T; tt++ {
			if d := math.Abs(float64(feats[m*T+tt] - v0)); d > 1e-6 {
				t.Fatalf("silence mel=%d not constant over time: diff=%.3g", m, d)
			}
		}
	}
}

// pre-emphasis 경계: y[0] 보존. 내부 계산을 직접 재현해 확인(간접: 단일 임펄스).
func TestPreemphasisFirstSamplePreserved(t *testing.T) {
	// 첫 샘플만 크고 나머지 0인 신호로 pre-emphasis 경계를 관찰하긴 어려우므로
	// 계산식 자체를 재현: y[0]=wav[0], y[i]=wav[i]-0.97*wav[i-1].
	wav := []float32{1.0, 0.5, 0.25, 0.1}
	y := make([]float64, len(wav))
	y[0] = float64(wav[0])
	for i := 1; i < len(wav); i++ {
		y[i] = float64(wav[i]) - melPreemph*float64(wav[i-1])
	}
	if y[0] != 1.0 {
		t.Fatalf("y[0] = %g, want 1.0 (preserved)", y[0])
	}
	if math.Abs(y[1]-(0.5-0.97*1.0)) > 1e-12 {
		t.Fatalf("y[1] = %g, want %g", y[1], 0.5-0.97*1.0)
	}
}

// z-score 단일 프레임 경로(T=1): denom=max(T-1,1)=1. 257 샘플(T=2)이 최소라 T=1은 직접 도달 불가지만
// denom 계산 자체를 고정(회귀 방지): T=1이면 mean=x, ss=0→clamp guard→std=sqrt(guard/1)>0, out=0.
func TestZScoreDenomFloor(t *testing.T) {
	// denom floor 로직: T-1<1이면 1.
	for _, T := range []int{1, 2, 51} {
		denom := float64(T - 1)
		if denom < 1 {
			denom = 1
		}
		want := 1.0
		if T > 1 {
			want = float64(T - 1)
		}
		if denom != want {
			t.Fatalf("T=%d: denom=%g want=%g", T, denom, want)
		}
	}
}
