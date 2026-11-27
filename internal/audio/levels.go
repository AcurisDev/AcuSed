package audio

import "math"

// Levels는 PCM window의 peak/RMS 레벨이다. 대응: Python audio_levels.py AudioLevels.
type Levels struct {
	Peak     float64
	Rms      float64
	PeakDbfs float64
	RmsDbfs  float64
}

const (
	dbfsFloor = -120.0
	dbfsEps   = 1e-12
)

// dbfs는 선형 full-scale 진폭 → dBFS다(대응: audio_levels._dbfs).
// v<=0이면 floor. db = 20*log10(|v|+eps)를 float64로, floor로 clip.
func dbfs(x float64) float64 {
	v := math.Abs(x)
	if v <= 0.0 {
		return dbfsFloor
	}
	db := 20.0 * math.Log10(v+dbfsEps)
	if db < dbfsFloor {
		return dbfsFloor
	}
	return db
}

// ComputeLevels는 interleaved PCM(frames*channels)의 레벨을 계산한다.
// 대응: Python audio_levels.compute_audio_levels.
//   - 다채널이면 프레임별 채널 평균으로 mono collapse(float32).
//   - peak = max|mono|, rms = sqrt(mean(mono^2)) (둘 다 float32 연산 후 float64로 확장).
//   - 빈 입력이면 {0,0,-120,-120}.
func ComputeLevels(pcm []float32, channels int) Levels {
	if len(pcm) == 0 || channels <= 0 {
		return Levels{Peak: 0.0, Rms: 0.0, PeakDbfs: dbfsFloor, RmsDbfs: dbfsFloor}
	}

	frames := len(pcm) / channels

	// 채널 collapse(mono). channels==1이면 그대로.
	var mono []float32
	if channels == 1 {
		mono = pcm[:frames]
	} else {
		mono = make([]float32, frames)
		invCh := float32(1.0) / float32(channels)
		for i := 0; i < frames; i++ {
			var sum float32
			base := i * channels
			for c := 0; c < channels; c++ {
				sum += pcm[base+c]
			}
			mono[i] = sum * invCh
		}
	}

	// peak/rms를 float32로 누적(numpy float32 연산에 대응).
	var peak float32
	var sumSq float32
	for _, v := range mono {
		a := v
		if a < 0 {
			a = -a
		}
		if a > peak {
			peak = a
		}
		sumSq += v * v
	}
	meanSq := sumSq / float32(frames)
	rms := float32(math.Sqrt(float64(meanSq)))

	peak64 := float64(peak)
	rms64 := float64(rms)
	return Levels{
		Peak:     peak64,
		Rms:      rms64,
		PeakDbfs: dbfs(peak64),
		RmsDbfs:  dbfs(rms64),
	}
}
