package asr

import (
	_ "embed"
	"encoding/binary"
	"fmt"
	"math"
)

// mel feature 추출(순수 Go, CGO 없음). 대응: Python acu_sed/asr_model._compute_mel_features
// (torchaudio 경로, GD-056). 파이프라인: pre-emphasis → center reflect pad → hann(320, 대칭) 윈도우를
// n_fft=512 프레임 offset 96에 배치 → rfft512 → power(|·|²) → slaney mel(257×64) → log(mel+2⁻²⁴)
// → per-frequency z-score → feats[1,64,T]. numpy/torch 대응은 float64 누산, 최종 float32(GD-058).
//
// 상수(hann window·slaney filterbank)는 torchaudio에서 추출한 커밋 자산(assets/, sha256=PROVENANCE.txt).
// 이 슬라이스(3a)는 mel 계산까지만 — ONNX 세션/softmax/라벨(008)은 별도.

//go:embed assets/asr_hann_320.bin
var melHannBin []byte

//go:embed assets/asr_mel_fb_257x64.bin
var melFbBin []byte

const (
	melPreemph   = 0.97
	melWinLength = 320 // 20ms @ 16kHz
	melHopLength = 160 // 10ms @ 16kHz
	melNMels     = 64
	melWinOffset = (melNFFT - melWinLength) / 2 // 96: 대칭 hann을 512 프레임 중앙에 배치
	melStdEps    = 1e-5
)

// melLogZeroGuard = 2^-24. log guard + z-score std clamp에 공용(torch _LOG_ZERO_GUARD).
var melLogZeroGuard = math.Ldexp(1, -24)

// 자산은 float64로 한 번 로드해 재사용(불변, goroutine 안전).
var (
	melHann []float64 // [320]
	melFb   []float64 // [257*64] row-major [freq*64 + mel]
)

func init() {
	var err error
	melHann, err = loadMelF32(melHannBin, melWinLength)
	if err != nil {
		panic("asr: hann asset: " + err.Error())
	}
	melFb, err = loadMelF32(melFbBin, melRFFTBins*melNMels)
	if err != nil {
		panic("asr: mel filterbank asset: " + err.Error())
	}
}

// loadMelF32는 float32 LE 바이트를 []float64로 로드한다(자산은 float32, 계산은 float64).
func loadMelF32(b []byte, n int) ([]float64, error) {
	if len(b) != n*4 {
		return nil, fmt.Errorf("expected %d bytes, got %d", n*4, len(b))
	}
	out := make([]float64, n)
	for i := 0; i < n; i++ {
		out[i] = float64(math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:])))
	}
	return out, nil
}

// ComputeMel은 mono float32 웨이브폼에서 log-mel feature(z-score)를 계산한다.
// 반환: feats(row-major [mel*T + t], 길이 nMels*T, [1,64,T]에서 배치 제거)·nMels(64)·T·err.
// 입력이 ≤256 샘플이면 center reflect pad(256)가 불가하므로 error(원본 torchaudio도 이 구간 crash,
// 계약 밖 — 실사용은 min_segment로 가드). sr는 자산이 16k 고정이라 참조만(계약 유지).
func ComputeMel(wav []float32, sr int) (feats []float32, nMels, T int, err error) {
	n := len(wav)
	pad := melNFFT / 2 // 256
	if n <= pad {
		return nil, 0, 0, fmt.Errorf("asr: input too short for mel: %d samples (need > %d)", n, pad)
	}

	// 1. pre-emphasis: y[0] 보존, y[i] = wav[i] - 0.97*wav[i-1]. float64.
	y := make([]float64, n)
	y[0] = float64(wav[0])
	for i := 1; i < n; i++ {
		y[i] = float64(wav[i]) - melPreemph*float64(wav[i-1])
	}

	// 2. center reflect pad(256) — torch.stft center=True, pad_mode="reflect".
	//    padded[pad+i]=y[i]; 좌: padded[j]=y[pad-j](j<pad); 우: padded[pad+n-1+m]=y[n-1-m].
	padded := make([]float64, n+melNFFT)
	copy(padded[pad:pad+n], y)
	for j := 0; j < pad; j++ {
		padded[j] = y[pad-j] // j=pad-1→y[1], j=0→y[pad]
	}
	for m := 1; m <= pad; m++ {
		padded[pad+n-1+m] = y[n-1-m]
	}

	T = 1 + n/melHopLength

	re := make([]float64, melNFFT)
	im := make([]float64, melNFFT)
	// logmelRows[m][t] — z-score 전 log-mel. row-major [mel*T + t].
	rows := make([]float64, melNMels*T)

	for t := 0; t < T; t++ {
		base := t * melHopLength
		// 3. 윈도우 프레임: frame=padded[base:base+512], 대칭 hann(320)을 offset 96에 배치.
		for j := 0; j < melNFFT; j++ {
			re[j] = 0
			im[j] = 0
		}
		for j := 0; j < melWinLength; j++ {
			re[melWinOffset+j] = padded[base+melWinOffset+j] * melHann[j]
		}
		// 4. rfft512 → power(|·|²).
		fft512(re, im)
		// 5. slaney mel matmul: mel[m] = Σ_k power[k]*fb[k*64+m]. 6. log(mel+guard).
		for m := 0; m < melNMels; m++ {
			var acc float64
			for k := 0; k < melRFFTBins; k++ {
				w := melFb[k*melNMels+m]
				if w != 0 {
					power := re[k]*re[k] + im[k]*im[k]
					acc += power * w
				}
			}
			rows[m*T+t] = math.Log(acc + melLogZeroGuard)
		}
	}

	// 7. per-frequency(mel row) z-score over time(torch: sum→mean, ss clamp→div→sqrt).
	denom := float64(T - 1)
	if denom < 1 {
		denom = 1
	}
	out := make([]float32, melNMels*T)
	for m := 0; m < melNMels; m++ {
		row := rows[m*T : m*T+T]
		var sum float64
		for _, v := range row {
			sum += v
		}
		mean := sum / float64(T)
		var ss float64
		for _, v := range row {
			d := v - mean
			ss += d * d
		}
		if ss < melLogZeroGuard {
			ss = melLogZeroGuard
		}
		std := math.Sqrt(ss / denom)
		inv := std + melStdEps
		for t := 0; t < T; t++ {
			out[m*T+t] = float32((row[t] - mean) / inv)
		}
	}

	return out, melNMels, T, nil
}
