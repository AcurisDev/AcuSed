package siren

import "math"

// 순수 Go radix-2 DIT FFT(size 512, float64). logmel·asr와 같은 관례로 패키지 안에 둔다(패키지 간 의존 없음).

const (
	frameLen = 512 // 32ms @ 16kHz
	fftBits  = 9
)

var (
	fftBitRev [frameLen]int
	fftCos    [frameLen / 2]float64
	fftSin    [frameLen / 2]float64
	hann      [frameLen]float64
)

func init() {
	for i := 0; i < frameLen; i++ {
		r := 0
		for b := 0; b < fftBits; b++ {
			r |= ((i >> b) & 1) << (fftBits - 1 - b)
		}
		fftBitRev[i] = r
		hann[i] = 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(frameLen))
	}
	for k := 0; k < frameLen/2; k++ {
		ang := -2.0 * math.Pi * float64(k) / float64(frameLen)
		fftCos[k] = math.Cos(ang)
		fftSin[k] = math.Sin(ang)
	}
}

func fft512(re, im []float64) {
	for i := 0; i < frameLen; i++ {
		j := fftBitRev[i]
		if j > i {
			re[i], re[j] = re[j], re[i]
			im[i], im[j] = im[j], im[i]
		}
	}
	for size := 2; size <= frameLen; size <<= 1 {
		half := size >> 1
		step := frameLen / size
		for start := 0; start < frameLen; start += size {
			k := 0
			for i := start; i < start+half; i++ {
				c, s := fftCos[k], fftSin[k]
				jr, ji := re[i+half], im[i+half]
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
