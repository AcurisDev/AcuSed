package impulse

import "math"

// 순수 Go radix-2 DIT FFT(size 512). siren·logmel·asr와 같은 관례로 패키지 안에 둔다.

const (
	fftLen  = 512 // 32ms @ 16kHz
	fftBits = 9
)

var (
	fftBitRev [fftLen]int
	fftCos    [fftLen / 2]float64
	fftSin    [fftLen / 2]float64
)

func init() {
	for i := 0; i < fftLen; i++ {
		r := 0
		for b := 0; b < fftBits; b++ {
			r |= ((i >> b) & 1) << (fftBits - 1 - b)
		}
		fftBitRev[i] = r
	}
	for k := 0; k < fftLen/2; k++ {
		ang := -2.0 * math.Pi * float64(k) / float64(fftLen)
		fftCos[k] = math.Cos(ang)
		fftSin[k] = math.Sin(ang)
	}
}

func fft512(re, im []float64) {
	for i := 0; i < fftLen; i++ {
		j := fftBitRev[i]
		if j > i {
			re[i], re[j] = re[j], re[i]
			im[i], im[j] = im[j], im[i]
		}
	}
	for size := 2; size <= fftLen; size <<= 1 {
		half := size >> 1
		step := fftLen / size
		for start := 0; start < fftLen; start += size {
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
