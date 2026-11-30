package compass

import (
	"github.com/acurisdev/acused/internal/audio"
)

// stream은 compass 청크를 엔진 블록(16k mono float32, stream_ts)으로 바꾼다. 순수 로직, 단일 goroutine.
//
// 시간축(GD-026/028): stream_ts는 audio.Capture의 출력 샘플 카운트다.
//   - 늦어서 빠진 청크(seq가 건너뜀, 보통 GAP 플래그와 함께): 빠진 만큼 무음을 넣어 실제 시간과 맞춘다
//     (SDK 안내: "fill the hole with silence"). 단 maxGapChunks까지만 — 그보다 길면 끊긴 것으로 본다.
//   - generation 변경(카메라 오디오 설정이 바뀌어 캡처가 다시 시작): 적응기만 새로 만들고 무음은 넣지 않는다
//     (재접속과 같은 취급, GD-028).
//   - 속도·채널이 바뀌어도 적응기를 새로 만든다(stream_ts는 이어 간다).
type stream struct {
	cond         audio.CaptureConfig // 게인 단계 설정(Gain·HighpassHz·Limiter)만 쓴다
	maxGapChunks int

	cap      *audio.Capture
	rate     int
	channels int
	gen      uint32
	lastSeq  uint32
	haveSeq  bool
	zeros    []int16

	stats streamStats
}

// streamStats는 누적 통계다(로그·시험용).
type streamStats struct {
	chunks       uint64 // 받은 청크
	gapChunks    uint64 // seq로 본 빠진 청크
	filledChunks uint64 // 무음으로 채운 청크(gapChunks 중 maxGapChunks 이내)
	gapFlags     uint64 // GAP 플래그가 붙어 온 청크
	resets       uint64 // generation·형식 변경으로 적응기를 새로 만든 횟수
}

func newStream(cond audio.CaptureConfig, maxGapChunks int) *stream {
	return &stream{cond: cond, maxGapChunks: maxGapChunks}
}

// event는 push가 알려 주는 일(로그용). 없으면 빈 값.
type streamEvent struct {
	first  bool   // 첫 청크
	reset  bool   // generation·형식 변경
	oldGen uint32 // reset일 때 이전 generation
	missed uint32 // seq로 본 빠진 청크 수
	filled int    // 그중 무음으로 채운 청크 수
}

// push는 청크 하나를 엔진으로 넘긴다.
func (s *stream) push(c chunk, onBlock func(pcm []float32, ts float64)) streamEvent {
	var ev streamEvent
	s.stats.chunks++
	if c.flags&flagGap != 0 {
		s.stats.gapFlags++
	}
	switch {
	case s.cap == nil:
		ev.first = true
		s.cap = audio.NewCapture(s.captureConfig(c))
		s.setFormat(c)
	case c.generation != s.gen || c.rate != s.rate || c.channels != s.channels:
		ev.reset, ev.oldGen = true, s.gen
		s.stats.resets++
		s.cap.Reset(s.captureConfig(c))
		s.setFormat(c)
	case s.haveSeq:
		if missed := c.seq - s.lastSeq - 1; missed > 0 && missed < 1<<31 { // uint32 감김 허용, 역행은 무시
			ev.missed = missed
			s.stats.gapChunks += uint64(missed)
			n := int(missed)
			if n > s.maxGapChunks {
				n = s.maxGapChunks
			}
			if n > 0 {
				s.fillSilence(n*c.frames*c.channels, onBlock)
				s.stats.filledChunks += uint64(n)
			}
			ev.filled = n
		}
	}
	s.lastSeq, s.haveSeq = c.seq, true
	s.cap.FeedInt16(c.pcm[:c.frames*c.channels], onBlock)
	return ev
}

func (s *stream) setFormat(c chunk) {
	s.rate, s.channels, s.gen = c.rate, c.channels, c.generation
}

func (s *stream) captureConfig(c chunk) audio.CaptureConfig {
	return audio.CaptureConfig{CaptureRateHz: c.rate, Channels: c.channels, Dtype: "int16",
		Gain: s.cond.Gain, HighpassHz: s.cond.HighpassHz, Limiter: s.cond.Limiter}
}

// fillSilence는 장치 형식의 무음 n샘플(interleaved)을 넣는다 — 리샘플 상태가 이어지도록 적응기를 거친다.
func (s *stream) fillSilence(n int, onBlock func(pcm []float32, ts float64)) {
	if cap(s.zeros) < n {
		s.zeros = make([]int16, n)
	}
	s.cap.FeedInt16(s.zeros[:n], onBlock)
}

// newHandle은 핸들을 새로 열었을 때 부른다(Source 재시작) — seq는 핸들마다 새로 세므로 잊는다.
// 적응기·stream_ts는 그대로(GD-028). 다음 청크의 형식이 같으면 리셋 없이 이어 붙는다.
func (s *stream) newHandle() { s.haveSeq = false }

// streamTS는 다음 블록의 stream_ts다(첫 청크 전이면 0).
func (s *stream) streamTS() float64 {
	if s.cap == nil {
		return 0
	}
	return s.cap.StreamTS()
}
