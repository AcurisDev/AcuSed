// Package logmel — YAMNet log-mel 프론트엔드(순수 Go, CGO 없음).
// 대응: Python acu_sed/logmel_frontend.py (yamnet_log_mel_from_waveform, YamnetLogMelStreamer).
//
// FFT가 그래프 내부인 waveform 모델(GD-011) 대신, log-mel 선처리를 CPU(Go)에서 계산해
// CNN-only ONNX(model_logmel_in_96x64, NPU 친화)에 넣는 경로의 선처리다. log-mel 유예의 부분 해제.
//
// 정밀도(§C7): float32 FFT 라운딩은 라이브러리마다 달라 bit-exact 불가 → tolerance 기반(GD-024).
// 상수(window/mel_weights)는 npz에서 추출한 커밋 자산(assets/, sha256은 PROVENANCE.txt).
package logmel

import (
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

//go:embed assets/window.bin
var windowBin []byte

//go:embed assets/mel_weights.bin
var melBin []byte

// 파라미터(npz/YamnetFrontendConfig에서 확정). patch=15600(0.975s)은 SED window 15360(0.96s)과 다르며,
// 프론트엔드가 내부에서 15600으로 pad/trim한다.
const (
	SampleRate   = 16000
	PatchSamples = 15600
	FrameLength  = 400
	FrameStep    = 160
	FFTLength    = 512
	MelBins      = 64
	NumFrames    = 96 // 1 + (15600-400)/160
	RFFTBins     = 257
	LogEpsilon   = 1e-3
)

// Backend는 스펙트럼 계산 방식이다.
type Backend int

const (
	// BackendFFT: 순수 Go radix-2 FFT(float64). 기본·고성능. Python fft backend(pocketfft) 참조.
	BackendFFT Backend = iota
	// BackendMatmul: float32 rfft_const_t matmul. ONNX 그래프(=RKNN ground truth) 참조. 느림.
	// rfft_const_t(~1MB)는 미커밋이라 WithRFFTConstT로 주입해야 한다(parity/디버그 전용).
	BackendMatmul
)

// Frontend는 log-mel 프론트엔드다. scratch 버퍼를 재사용하므로 **단일 goroutine** 전용이다.
type Frontend struct {
	backend Backend
	window  []float32 // 400
	mel     []float32 // 257*64 row-major (mel[k*64+j])
	rfftT   []float32 // 2*512*257 (matmul 전용): [0]=real(512,257), [1]=imag(512,257)

	// 희소 mel 필터뱅크(mel_weights는 ~97% 0인 삼각 필터). mel bin j의 nonzero 탭만 순회한다.
	// k 오름차순 유지 → dense matmul과 **비트 동일**(0 항 스킵은 부동소수 no-op), mel 단계 ~36× 절감.
	melTapOff []int32   // len MelBins+1
	melTapK   []int32   // nonzero freq index (k asc per bin)
	melTapW   []float32 // 대응 weight

	// scratch(단일 goroutine).
	patchBuf   []float32 // PatchSamples
	monoBuf    []float32 // downmix용(다채널)
	reBuf      []float64 // FFTLength (fft backend)
	imBuf      []float64 // FFTLength
	frame512   []float32 // FFTLength (matmul backend)
	magScratch []float32 // RFFTBins
}

// Option은 New 옵션이다.
type Option func(*Frontend)

// WithRFFTConstT는 matmul backend용 rfft_const_t(2*512*257 float32, row-major)를 주입한다.
func WithRFFTConstT(t []float32) Option {
	return func(f *Frontend) { f.rfftT = t }
}

// New는 프론트엔드를 만든다(window/mel은 embed 자산에서 로드).
func New(backend Backend, opts ...Option) (*Frontend, error) {
	w, err := loadF32(windowBin, FrameLength)
	if err != nil {
		return nil, fmt.Errorf("logmel: window asset: %w", err)
	}
	mel, err := loadF32(melBin, RFFTBins*MelBins)
	if err != nil {
		return nil, fmt.Errorf("logmel: mel asset: %w", err)
	}
	f := &Frontend{
		backend:    backend,
		window:     w,
		mel:        mel,
		patchBuf:   make([]float32, PatchSamples),
		reBuf:      make([]float64, FFTLength),
		imBuf:      make([]float64, FFTLength),
		frame512:   make([]float32, FFTLength),
		magScratch: make([]float32, RFFTBins),
	}
	f.buildMelTaps()
	for _, o := range opts {
		o(f)
	}
	if backend == BackendMatmul {
		if len(f.rfftT) != 2*FFTLength*RFFTBins {
			return nil, errors.New("logmel: matmul backend requires WithRFFTConstT(2*512*257) — rfft_const_t는 미커밋")
		}
	}
	return f, nil
}

func loadF32(b []byte, n int) ([]float32, error) {
	if len(b) != n*4 {
		return nil, fmt.Errorf("expected %d bytes, got %d", n*4, len(b))
	}
	out := make([]float32, n)
	for i := 0; i < n; i++ {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
	}
	return out, nil
}

// Compute는 mono/다채널 PCM에서 log-mel (96*64, row-major flat)을 계산해 새 슬라이스로 반환한다.
// 대응: yamnet_log_mel_from_waveform. 채널>1이면 평균 downmix(엔진 밖 적응).
func (f *Frontend) Compute(pcm []float32, channels int) []float32 {
	out := make([]float32, NumFrames*MelBins)
	patch := f.extractPatch(pcm, channels)
	f.computeFramesInto(patch, 0, NumFrames, out)
	return out
}

// extractPatch는 최근 PatchSamples를 뽑는다(짧으면 뒤 0-pad). patchBuf를 재사용해 반환.
func (f *Frontend) extractPatch(pcm []float32, channels int) []float32 {
	mono := f.toMono(pcm, channels)
	p := f.patchBuf
	n := len(mono)
	if n >= PatchSamples {
		copy(p, mono[n-PatchSamples:])
	} else {
		copy(p, mono)
		for i := n; i < PatchSamples; i++ {
			p[i] = 0
		}
	}
	return p
}

// toMono는 interleaved PCM을 mono float32로 만든다(channels<=1이면 그대로).
func (f *Frontend) toMono(pcm []float32, channels int) []float32 {
	if channels <= 1 {
		return pcm
	}
	frames := len(pcm) / channels
	if cap(f.monoBuf) < frames {
		f.monoBuf = make([]float32, frames)
	}
	mono := f.monoBuf[:frames]
	inv := float32(1.0) / float32(channels)
	for i := 0; i < frames; i++ {
		var s float32
		base := i * channels
		for c := 0; c < channels; c++ {
			s += pcm[base+c]
		}
		mono[i] = s * inv
	}
	return mono
}

// computeFramesInto는 patch의 [startFrame, startFrame+numFrames) 프레임의 log-mel을 out(numFrames*64)에 쓴다.
func (f *Frontend) computeFramesInto(patch []float32, startFrame, numFrames int, out []float32) {
	mag := f.magScratch
	for i := 0; i < numFrames; i++ {
		f.frameMag(patch, startFrame+i, mag)
		f.melAndLog(mag, out[i*MelBins:(i+1)*MelBins])
	}
}

// frameMag는 프레임 하나의 magnitude 스펙트럼(257)을 계산한다.
func (f *Frontend) frameMag(patch []float32, frameIdx int, mag []float32) {
	start := frameIdx * FrameStep
	if f.backend == BackendMatmul {
		fr := f.frame512
		for j := 0; j < FrameLength; j++ {
			fr[j] = patch[start+j] * f.window[j]
		}
		for j := FrameLength; j < FFTLength; j++ {
			fr[j] = 0
		}
		rt0 := f.rfftT[:FFTLength*RFFTBins]
		rt1 := f.rfftT[FFTLength*RFFTBins:]
		for k := 0; k < RFFTBins; k++ {
			var re, im float32
			for j := 0; j < FFTLength; j++ {
				v := fr[j]
				re += v * rt0[j*RFFTBins+k]
				im += v * rt1[j*RFFTBins+k]
			}
			mag[k] = float32(math.Sqrt(float64(re*re + im*im)))
		}
		return
	}
	// fft backend(float64).
	re := f.reBuf
	im := f.imBuf
	for j := 0; j < FrameLength; j++ {
		re[j] = float64(patch[start+j]) * float64(f.window[j])
	}
	for j := FrameLength; j < FFTLength; j++ {
		re[j] = 0
	}
	for j := 0; j < FFTLength; j++ {
		im[j] = 0
	}
	fft512(re, im)
	for k := 0; k < RFFTBins; k++ {
		mag[k] = float32(math.Sqrt(re[k]*re[k] + im[k]*im[k]))
	}
}

// buildMelTaps는 mel_weights의 nonzero 항만 mel bin별(k 오름차순) 평탄 배열로 미리 뽑는다.
func (f *Frontend) buildMelTaps() {
	f.melTapOff = make([]int32, MelBins+1)
	f.melTapK = f.melTapK[:0]
	f.melTapW = f.melTapW[:0]
	for j := 0; j < MelBins; j++ {
		f.melTapOff[j] = int32(len(f.melTapK))
		for k := 0; k < RFFTBins; k++ { // k 오름차순 → dense와 동일 누적 순서
			w := f.mel[k*MelBins+j]
			if w != 0 {
				f.melTapK = append(f.melTapK, int32(k))
				f.melTapW = append(f.melTapW, w)
			}
		}
	}
	f.melTapOff[MelBins] = int32(len(f.melTapK))
}

// melAndLog는 magnitude(257)에 희소 mel matmul + log(mel+eps)를 적용해 outRow(64)에 쓴다.
// 0 weight를 건너뛰므로 dense 결과와 비트 동일하다(0 항은 부동소수 no-op, k 오름차순 유지).
func (f *Frontend) melAndLog(mag []float32, outRow []float32) {
	for j := 0; j < MelBins; j++ {
		var acc float32
		for t := f.melTapOff[j]; t < f.melTapOff[j+1]; t++ {
			acc += mag[f.melTapK[t]] * f.melTapW[t]
		}
		outRow[j] = float32(math.Log(float64(acc + float32(LogEpsilon))))
	}
}
