package audio

// 캡처 경계 적응 레이어(순수 Go, tag 무관 — LiveSource/합성 소스가 공유하는 핵심 자산).
// 디바이스 포맷(rate/channels/dtype)을 엔진 고정 포맷(16k mono float32)으로 흡수한다(GD-005/§C9).

// EngineSampleRate는 엔진 고정 샘플레이트다.
const EngineSampleRate = 16000

// CaptureConfig는 캡처(디바이스) 설정이다. 엔진 Settings와 **분리**(플랫폼별 교체, §C9).
type CaptureConfig struct {
	Device        string // 디바이스 id/이름(backend별 해석)
	CaptureRateHz int    // 디바이스 캡처 rate(예: 48000). 16000이면 리샘플 없음.
	Channels      int    // 디바이스 채널 수(예: 2)
	Dtype         string // "int16" | "float32"
	BlockSize     int    // 캡처 블록 프레임 수

	// 리샘플 품질(GD-026). 0이면 기본.
	ResampleTaps int     // phase당 탭 수(기본 32)
	ResampleBeta float64 // Kaiser beta(기본 8.6 ≈ -80dB)
}

// Int16ToFloat32는 int16 PCM을 float32 [-1,1)로 변환한다(/32768).
func Int16ToFloat32(in []int16, dst []float32) []float32 {
	for _, v := range in {
		dst = append(dst, float32(v)/32768.0)
	}
	return dst
}

// downmixInto는 interleaved float32(frames*channels)를 mono 평균으로 dst에 append한다.
func downmixInto(interleaved []float32, channels int, dst []float32) []float32 {
	if channels <= 1 {
		return append(dst, interleaved...)
	}
	frames := len(interleaved) / channels
	inv := float32(1.0) / float32(channels)
	for i := 0; i < frames; i++ {
		var s float32
		base := i * channels
		for c := 0; c < channels; c++ {
			s += interleaved[base+c]
		}
		dst = append(dst, s*inv)
	}
	return dst
}

// Adapter는 디바이스 블록 → 16k mono float32 적응기다(스트리밍, 리샘플 state 유지).
// **단일 goroutine** 전용(스크래치/리샘플러 공유).
type Adapter struct {
	channels int
	rs       *Resampler
	// 스크래치(재사용).
	f32Buf  []float32 // int16→float32 변환 임시
	monoBuf []float32
	outBuf  []float32
}

// NewCaptureAdapter는 captureRate/channels로 적응기를 만든다(목표 16000 mono).
func NewCaptureAdapter(cfg CaptureConfig) *Adapter {
	taps := cfg.ResampleTaps
	if taps <= 0 {
		taps = 32
	}
	beta := cfg.ResampleBeta
	if beta <= 0 {
		beta = 8.6
	}
	ch := cfg.Channels
	if ch <= 0 {
		ch = 1
	}
	rate := cfg.CaptureRateHz
	if rate <= 0 {
		rate = EngineSampleRate
	}
	return &Adapter{
		channels: ch,
		rs:       NewResampler(rate, EngineSampleRate, taps, beta),
	}
}

// ProcessFloat32는 interleaved float32 디바이스 블록을 16k mono float32로 적응한다.
// 반환 슬라이스는 내부 버퍼 재사용(다음 호출까지 유효).
func (a *Adapter) ProcessFloat32(interleaved []float32) []float32 {
	a.monoBuf = downmixInto(interleaved, a.channels, a.monoBuf[:0])
	a.outBuf = a.rs.Process(a.monoBuf, a.outBuf[:0])
	return a.outBuf
}

// ProcessInt16는 interleaved int16 디바이스 블록을 16k mono float32로 적응한다.
func (a *Adapter) ProcessInt16(interleaved []int16) []float32 {
	a.f32Buf = a.f32Buf[:0]
	for _, v := range interleaved {
		a.f32Buf = append(a.f32Buf, float32(v)/32768.0)
	}
	a.monoBuf = downmixInto(a.f32Buf, a.channels, a.monoBuf[:0])
	a.outBuf = a.rs.Process(a.monoBuf, a.outBuf[:0])
	return a.outBuf
}

// captureCore는 디바이스 블록 → 적응 → onBlock(16k mono, stream_ts=출력 샘플카운트/16000)을 공유한다.
// stream_ts를 **출력 샘플 카운트** 기반으로 주입해 wall-clock 드리프트/지터를 피하고 RingBuffer 타임라인과 정합(GD-026).
// LiveSource(tag live)와 합성 디바이스 소스(테스트)가 공유. 단일 goroutine(캡처 콜백) 전용.
type captureCore struct {
	adapter    *Adapter
	outSamples int64
}

func newCaptureCore(cfg CaptureConfig) *captureCore {
	return &captureCore{adapter: NewCaptureAdapter(cfg)}
}

// resetAdapter는 리샘플러/적응기 상태만 새로 만들고 outSamples(누적 stream_ts 카운터)는
// 그대로 둔다. 디바이스 reopen(예: USB 재열거) 후에도 stream_ts가 단조 증가하도록
// 유지하기 위함 — 다운타임을 벽시계 gap으로 채우지 않고, 불연속은 AUDIO_ERROR 이벤트로만
// 표시한다(GD-028).
func (c *captureCore) resetAdapter(cfg CaptureConfig) {
	c.adapter = NewCaptureAdapter(cfg)
}

// feedInt16은 int16 디바이스 블록을 적응해 onBlock으로 넘긴다.
func (c *captureCore) feedInt16(block []int16, onBlock func(pcm []float32, ts float64)) {
	c.emit(c.adapter.ProcessInt16(block), onBlock)
}

// feedFloat32는 float32 디바이스 블록을 적응해 onBlock으로 넘긴다.
func (c *captureCore) feedFloat32(block []float32, onBlock func(pcm []float32, ts float64)) {
	c.emit(c.adapter.ProcessFloat32(block), onBlock)
}

func (c *captureCore) emit(out []float32, onBlock func(pcm []float32, ts float64)) {
	if len(out) == 0 {
		return
	}
	ts := float64(c.outSamples) / float64(EngineSampleRate) // 블록 첫 샘플 시각
	onBlock(out, ts)                                        // out은 재사용 버퍼 — onBlock(RingBuffer.Append)이 복사
	c.outSamples += int64(len(out))
}
