package logmel

import "math"

// Streamer는 연속 윈도우 간 겹침을 재사용하는 스트리밍 log-mel이다.
// 대응: YamnetLogMelStreamer. hop이 프레임 그리드(160)에 정렬되고 이전 호출과 정확히 hop만큼
// 떨어져 있으면(겹침 일치) head 프레임을 재사용하고 새 tail만 재계산한다(hop=0.48s → ~2× 절감).
// scratch/더블버퍼 재사용으로 hot-path 무할당. **단일 goroutine** 전용(Frontend scratch 공유).
type Streamer struct {
	f          *Frontend
	hopSamples int
	hopFrames  int // <=0: 미정렬(항상 full)

	have       bool
	prevWave   []float32 // 이전 unpadded mono(겹침 검증용)
	prevLogmel []float32 // 96*64
	scratchLM  []float32 // 96*64 (더블버퍼)

	// stats
	calls, fastCalls, fullCalls int
	lastMode                    string
	lastFallback                string
}

// StreamerStats는 재사용 통계다.
type StreamerStats struct {
	Backend      string
	Calls        int
	FastCalls    int
	FullCalls    int
	FastRate     float64
	LastMode     string
	LastFallback string
	HopSamples   int
	HopFrames    int
}

// NewStreamer는 hopSeconds 기준 스트리머를 만든다.
func (f *Frontend) NewStreamer(hopSeconds float64) *Streamer {
	hopSamples := int(math.Round(hopSeconds * float64(SampleRate)))
	hopFrames := -1
	if hopSamples > 0 && hopSamples%FrameStep == 0 {
		hopFrames = hopSamples / FrameStep
	}
	return &Streamer{
		f:          f,
		hopSamples: hopSamples,
		hopFrames:  hopFrames,
		prevLogmel: make([]float32, NumFrames*MelBins),
		scratchLM:  make([]float32, NumFrames*MelBins),
		lastMode:   "init",
	}
}

// Reset는 스트리밍 상태를 비운다.
func (s *Streamer) Reset() {
	s.have = false
	s.calls, s.fastCalls, s.fullCalls = 0, 0, 0
	s.lastMode = "init"
	s.lastFallback = ""
}

// Stats는 현재 통계를 반환한다.
func (s *Streamer) Stats() StreamerStats {
	rate := 0.0
	if s.calls > 0 {
		rate = float64(s.fastCalls) / float64(s.calls)
	}
	be := "fft"
	if s.f.backend == BackendMatmul {
		be = "matmul"
	}
	return StreamerStats{
		Backend: be, Calls: s.calls, FastCalls: s.fastCalls, FullCalls: s.fullCalls,
		FastRate: rate, LastMode: s.lastMode, LastFallback: s.lastFallback,
		HopSamples: s.hopSamples, HopFrames: s.hopFrames,
	}
}

// Compute는 한 윈도우의 log-mel(96*64 flat)을 반환한다.
// 반환 슬라이스는 **다음 Compute 호출까지만 유효**(내부 버퍼 재사용) — 보관하려면 복사할 것.
func (s *Streamer) Compute(pcm []float32, channels int) []float32 {
	s.calls++
	wave := s.f.toMono(pcm, channels)

	// full 재계산 경로.
	full := func(reason string) []float32 {
		patch := s.f.extractPatch(wave, 1)
		s.f.computeFramesInto(patch, 0, NumFrames, s.scratchLM)
		s.prevLogmel, s.scratchLM = s.scratchLM, s.prevLogmel
		s.storeWave(wave)
		s.have = true
		s.fullCalls++
		s.lastMode = "full"
		s.lastFallback = reason
		return s.prevLogmel
	}

	if !s.have {
		return full("cold_start")
	}
	if s.hopFrames <= 0 || s.hopFrames >= NumFrames {
		return full("hop_not_aligned")
	}
	if len(s.prevWave) != len(wave) {
		s.have = false
		return full("shape_mismatch")
	}
	hs := s.hopSamples
	if hs <= 0 || hs >= PatchSamples {
		return full("invalid_hop_samples")
	}
	// 겹침 검증은 **unpadded waveform**에서(패치는 pad로 hop만큼 안 밀림).
	if !(hs < len(wave) && overlapEqual(s.prevWave[hs:], wave[:len(wave)-hs])) {
		return full("overlap_mismatch")
	}

	// fast: head 재사용 + tail(+pad 영향 프레임) 재계산.
	waveLen := len(wave)
	padFrames := 0
	if PatchSamples > waveLen {
		firstBad := 0
		if waveLen > FrameLength {
			firstBad = (waveLen-FrameLength)/FrameStep + 1
		}
		padFrames = NumFrames - firstBad
		if padFrames < 0 {
			padFrames = 0
		}
	}
	headLen := NumFrames - s.hopFrames
	extra := padFrames
	if extra > headLen {
		extra = headLen
	}
	startRecompute := headLen - extra

	patch := s.f.extractPatch(wave, 1)
	out := s.scratchLM
	if startRecompute > 0 {
		// new[0:startRecompute] = prev[hopFrames : hopFrames+startRecompute]
		copy(out[:startRecompute*MelBins], s.prevLogmel[s.hopFrames*MelBins:(s.hopFrames+startRecompute)*MelBins])
	}
	numRecompute := NumFrames - startRecompute
	s.f.computeFramesInto(patch, startRecompute, numRecompute, out[startRecompute*MelBins:])

	s.prevLogmel, s.scratchLM = s.scratchLM, s.prevLogmel
	s.storeWave(wave)
	s.fastCalls++
	s.lastMode = "fast"
	s.lastFallback = ""
	return s.prevLogmel
}

// storeWave는 wave 복사본을 prevWave에 보관한다(버퍼 재사용).
func (s *Streamer) storeWave(wave []float32) {
	if cap(s.prevWave) < len(wave) {
		s.prevWave = make([]float32, len(wave))
	}
	s.prevWave = s.prevWave[:len(wave)]
	copy(s.prevWave, wave)
}

// overlapEqual은 정확 일치 우선, 실패 시 atol 1e-7 근사 일치(Python array_equal→allclose 대응).
func overlapEqual(a, b []float32) bool {
	if len(a) != len(b) {
		return false
	}
	exact := true
	for i := range a {
		if a[i] != b[i] {
			exact = false
			break
		}
	}
	if exact {
		return true
	}
	for i := range a {
		if math.Abs(float64(a[i]-b[i])) > 1e-7 {
			return false
		}
	}
	return true
}
