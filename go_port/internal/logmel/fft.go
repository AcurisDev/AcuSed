package logmel

import "math"

// 순수 Go radix-2 DIT FFT(size 512, float64). numpy np.fft.rfft(pocketfft)에 대응.
// float64 내부 계산 후 magnitude를 float32로 캐스팅해 Python fft backend와 최대 근접(§C7 정밀도 주의).

const fftBits = 9 // 512 = 2^9

var (
	fftBitRev [FFTLength]int
	fftCos    [FFTLength / 2]float64
	fftSin    [FFTLength / 2]float64
)

func init() {
	for i := 0; i < FFTLength; i++ {
		r := 0
		for b := 0; b < fftBits; b++ {
			r |= ((i >> b) & 1) << (fftBits - 1 - b)
		}
		fftBitRev[i] = r
	}
	for k := 0; k < FFTLength/2; k++ {
		ang := -2.0 * math.Pi * float64(k) / float64(FFTLength)
		fftCos[k] = math.Cos(ang)
		fftSin[k] = math.Sin(ang)
	}
}

// fft512는 길이 512 복소 배열을 in-place FFT한다(re/im float64).
func fft512(re, im []float64) {
	// 비트 반전 재배열.
	for i := 0; i < FFTLength; i++ {
		j := fftBitRev[i]
		if j > i {
			re[i], re[j] = re[j], re[i]
			im[i], im[j] = im[j], im[i]
		}
	}
	// 버터플라이(radix-2 DIT).
	for size := 2; size <= FFTLength; size <<= 1 {
		half := size >> 1
		step := FFTLength / size
		for start := 0; start < FFTLength; start += size {
			k := 0
			for i := start; i < start+half; i++ {
				c := fftCos[k]
				s := fftSin[k]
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
