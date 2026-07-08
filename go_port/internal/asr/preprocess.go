package asr

import "math"

// Preprocessor는 RingBuffer 원시 PCM → ASR 모델 입력용 전처리 인터페이스다.
// 대응: Python preprocess_for_asr. 006에서 StandardPreprocessor(exact 파이프라인)를 이 인터페이스
// 뒤로 추가했고, IdentityPreprocessor는 테스트/폴백용으로 유지한다.
type Preprocessor interface {
	Process(pcm []float32, sampleRateHz int, cfg PreprocessConfig) ([]float32, error)
}

// IdentityPreprocessor는 입력을 그대로 반환한다(무변환). 테스트/폴백용.
// (005 골격 기본. 006부터 app/러너 기본은 StandardPreprocessor로 교체.)
type IdentityPreprocessor struct{}

// Process는 pcm을 변형 없이 반환한다.
func (IdentityPreprocessor) Process(pcm []float32, sampleRateHz int, cfg PreprocessConfig) ([]float32, error) {
	return pcm, nil
}

// StandardPreprocessor는 Python preprocess_for_asr의 exact 포팅이다.
// 파이프라인: copy → (noise_gate_enabled) noiseGate → (trim_silence) trimSilence → (normalize_peak) normalizePeak.
// FFT 없음(RMS·dBFS·슬라이싱). numpy 대응은 float64로 계산하고 PCM 입출력은 float32 유지(GD-009: 샘플
// ±1e-6, 트리밍 길이/인덱스 정확일치). 엔진은 mono float32 고정(GD-005)이라 Python의 (frames,channels)
// 분기는 mono 경로만 옮긴다(계약은 동등).
type StandardPreprocessor struct{}

// Process는 preprocess_for_asr 파이프라인을 그대로 수행한다. 입력 슬라이스는 변형하지 않는다(Python은
// 시작에서 pcm.copy()).
func (StandardPreprocessor) Process(pcm []float32, sampleRateHz int, cfg PreprocessConfig) ([]float32, error) {
	result := make([]float32, len(pcm))
	copy(result, pcm)

	// 1. Noise gate (원본 레벨에서 소음 프레임 제거).
	if cfg.NoiseGateEnabled {
		result = noiseGate(result, cfg.NoiseGateThresholdDb, cfg.TrimFrameLength)
	}
	// 2. Trim silence (앞뒤 묵음 트리밍).
	if cfg.TrimSilence {
		result = trimSilence(result, sampleRateHz, cfg.TrimThresholdDb, cfg.TrimMarginS, cfg.TrimFrameLength)
	}
	// 3. Peak normalization (깨끗한 신호만 정규화).
	if cfg.NormalizePeak {
		result = normalizePeak(result)
	}
	return result, nil
}

// rmsSlice는 np.sqrt(np.mean(x**2))에 대응한다(float64 누산). 빈 슬라이스는 0(호출부에서 발생 안 함).
func rmsSlice(x []float32) float64 {
	n := len(x)
	if n == 0 {
		return 0
	}
	var sum float64
	for _, v := range x {
		d := float64(v)
		sum += d * d
	}
	return math.Sqrt(sum / float64(n))
}

// linearToDbfs는 20*log10(max(linear, 1e-10))에 대응한다(0 dBFS = 1.0).
func linearToDbfs(linear float64) float64 {
	return 20.0 * math.Log10(math.Max(linear, 1e-10))
}

// rmsEnergyFrames는 _rms_energy_frames 대응: frame_length 단위 프레임별 RMS(float64).
// num_frames=0이면 전체 mono의 단일 RMS 1개(꼬리는 이 경로에서만 전량 사용). 아니면
// num_frames*frame_length까지만 프레임화(꼬리 샘플은 여기서 버려짐).
func rmsEnergyFrames(mono []float32, frameLength int) []float64 {
	n := len(mono)
	numFrames := n / frameLength
	if numFrames == 0 {
		return []float64{rmsSlice(mono)}
	}
	out := make([]float64, numFrames)
	for i := 0; i < numFrames; i++ {
		start := i * frameLength
		out[i] = rmsSlice(mono[start : start+frameLength])
	}
	return out
}

// normalizePeak는 _normalize_peak 대응: peak=max(abs); peak<1e-10이면 그대로, 아니면 pcm/peak.
// peak·나눗셈 모두 float32(numpy float32 array/scalar와 동일).
func normalizePeak(pcm []float32) []float32 {
	if len(pcm) == 0 {
		return pcm
	}
	var peak float32
	for _, v := range pcm {
		a := v
		if a < 0 {
			a = -a
		}
		if a > peak {
			peak = a
		}
	}
	if float64(peak) < 1e-10 {
		return pcm
	}
	out := make([]float32, len(pcm))
	for i, v := range pcm {
		out[i] = v / peak
	}
	return out
}

// noiseGate는 _noise_gate 대응: 프레임별 RMS<임계면 0으로. 꼬리 프레임(tail_start<n)은 별도 판정·zeroing.
// num_frames=0이면 전체 단일 RMS로 판정해 전량 0 또는 원본 반환.
func noiseGate(pcm []float32, thresholdDb float64, frameLength int) []float32 {
	n := len(pcm)
	numFrames := n / frameLength
	if numFrames == 0 {
		if linearToDbfs(rmsSlice(pcm)) < thresholdDb {
			return make([]float32, n) // zeros_like
		}
		return pcm // Python은 이 경로에서 원본(전달된 copy) 그대로 반환.
	}

	result := make([]float32, n)
	copy(result, pcm)

	for i := 0; i < numFrames; i++ {
		start := i * frameLength
		end := start + frameLength
		if linearToDbfs(rmsSlice(pcm[start:end])) < thresholdDb {
			for j := start; j < end; j++ {
				result[j] = 0
			}
		}
	}

	// 남은 꼬리 프레임 처리.
	tailStart := numFrames * frameLength
	if tailStart < n {
		if linearToDbfs(rmsSlice(pcm[tailStart:])) < thresholdDb {
			for j := tailStart; j < n; j++ {
				result[j] = 0
			}
		}
	}
	return result
}

// trimSilence는 _trim_silence 대응: dBFS>=threshold인 프레임 범위를 margin 포함해 슬라이스.
// above가 없으면(전부 묵음) 원본 그대로 반환. margin_samples=int(margin_s*sr)(0 방향 절단),
// start=max(0, first*fl - margin), end=min(len, (last+1)*fl + margin).
func trimSilence(pcm []float32, sampleRateHz int, thresholdDb, marginS float64, frameLength int) []float32 {
	energies := rmsEnergyFrames(pcm, frameLength)

	firstFrame, lastFrame := -1, -1
	for i, e := range energies {
		if linearToDbfs(e) >= thresholdDb {
			if firstFrame < 0 {
				firstFrame = i
			}
			lastFrame = i
		}
	}
	if firstFrame < 0 {
		// 전부 묵음 → 원본 반환(ASR 모델이 판단하도록).
		return pcm
	}

	marginSamples := int(marginS * float64(sampleRateHz))
	startSample := firstFrame*frameLength - marginSamples
	if startSample < 0 {
		startSample = 0
	}
	endSample := (lastFrame+1)*frameLength + marginSamples
	if endSample > len(pcm) {
		endSample = len(pcm)
	}
	out := make([]float32, endSample-startSample)
	copy(out, pcm[startSample:endSample])
	return out
}
