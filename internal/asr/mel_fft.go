package asr

import "math"

// 순수 Go radix-2 DIT FFT(size 512, float64). numpy np.fft.rfft(pocketfft)/torch.stft에 대응.
// ASR mel의 n_fft=512 전용. internal/logmel의 동형 구현과 같은 성질(float64 내부, rfft 하위 257 bin
// 사용)이나 패키지 결합을 피하려 asr 전용으로 자체 포함한다(logmel fft512는 unexported·YAMNet 상수 결합).

const (
	melNFFT     = 512
	melRFFTBins = melNFFT/2 + 1 // 257
	melFFTBits  = 9             // 512 = 2^9
)

var (
	melFFTBitRev [melNFFT]int
	melFFTCos    [melNFFT / 2]float64
	melFFTSin    [melNFFT / 2]float64
)

func init() {
	for i := 0; i < melNFFT; i++ {
		r := 0
		for b := 0; b < melFFTBits; b++ {
			r |= ((i >> b) & 1) << (melFFTBits - 1 - b)
		}
		melFFTBitRev[i] = r
	}
	for k := 0; k < melNFFT/2; k++ {
		ang := -2.0 * math.Pi * float64(k) / float64(melNFFT)
		melFFTCos[k] = math.Cos(ang)
		melFFTSin[k] = math.Sin(ang)
	}
}

// fft512 는 길이 512 복소 배열을 in-place FFT한다(re/im float64).
func fft512(re, im []float64) {
	for i := 0; i < melNFFT; i++ {
		j := melFFTBitRev[i]
		if j > i {
			re[i], re[j] = re[j], re[i]
			im[i], im[j] = im[j], im[i]
		}
	}
	for size := 2; size <= melNFFT; size <<= 1 {
		half := size >> 1
		step := melNFFT / size
		for start := 0; start < melNFFT; start += size {
			k := 0
			for i := start; i < start+half; i++ {
				c := melFFTCos[k]
				s := melFFTSin[k]
				jr := re[i+half]
				ji := im[i+half]
				tre := jr*c - ji*s
				tim := jr*s + ji*c
				re[i+half] = re[i] - tre
				im[i+half] = im[i] - tim
				re[i] += tre
				im[i] += tim
				k += step
			}
		}
	}
}
