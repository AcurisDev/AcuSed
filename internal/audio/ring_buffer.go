// Package audio — PCM 링버퍼(single-writer/multi-reader, stream_ts, overwrite) + (후속) 오디오 레벨·입력 소스.
// 대응: Python acu_sed/ring_buffer.py (+ 후속 audio_levels.py, audio_source.py, threads/audio_input_thread.py).
//
// 설계(GD-005·006): 저장은 float32 고정. RingBuffer는 공유 메모리 + RWMutex 구조를 유지한다
// (lock-free/goroutine-owned 링은 배제 — 과설계). 절대 샘플 카운터로 stream_ts range를 매핑한다.
package audio

import (
	"math"
	"sync"
)

// AudioFormat은 링버퍼가 담는 PCM 포맷이다. dtype는 float32 고정이라 필드로 두지 않는다(GD-005).
// 대응: Python ring_buffer.py AudioFormat.
type AudioFormat struct {
	SampleRateHz int
	Channels     int
}

// RingBuffer는 single-writer/multi-reader PCM 링버퍼다(DEC-001 stream_ts).
// 저장은 interleaved []float32(길이 capacitySamples*channels) + stride(=Channels).
// 오디오는 Queue가 아니라 이 버퍼로만 공유하며 overwrite를 허용한다.
type RingBuffer struct {
	fmt             AudioFormat
	capacitySamples int       // 프레임 단위 용량
	buf             []float32 // interleaved, 길이 = capacitySamples*Channels
	mu              sync.RWMutex
	totalWritten    int64   // 절대 샘플(프레임) 카운터
	streamStartTs   float64 // 첫 Append에 고정
	started         bool
}

// NewRingBuffer는 capacitySeconds 분량 버퍼를 만든다. capacitySamples = round(capacitySeconds*sr),
// 단 최소 1초(sr)는 보장한다. 잘못된 인자는 panic(생성 시 프로그래머 오류; Python은 ValueError).
func NewRingBuffer(format AudioFormat, capacitySeconds float64) *RingBuffer {
	if format.SampleRateHz <= 0 {
		panic("audio: sample_rate_hz must be positive")
	}
	if format.Channels <= 0 {
		panic("audio: channels must be positive")
	}
	if capacitySeconds <= 0 {
		panic("audio: capacity_seconds must be positive")
	}
	capSamples := int(math.Round(capacitySeconds * float64(format.SampleRateHz)))
	if capSamples < format.SampleRateHz {
		// 최소 1초 분량 보장(sanity).
		capSamples = format.SampleRateHz
	}
	return &RingBuffer{
		fmt:             format,
		capacitySamples: capSamples,
		buf:             make([]float32, capSamples*format.Channels),
	}
}

// AudioFormat은 버퍼 포맷을 반환한다.
func (rb *RingBuffer) AudioFormat() AudioFormat { return rb.fmt }

// CapacitySamples는 프레임 단위 용량이다.
func (rb *RingBuffer) CapacitySamples() int { return rb.capacitySamples }

// tsToAbs: ts → 절대 샘플 인덱스. int(round((ts-start)*sr)) (plan §C3; math.Round 사용 — 지시대로).
// 주의: math.Round는 half-away-from-zero라 Python round()의 banker's rounding과 정확히 x.5에서만
// 다르나, ts는 샘플 카운트에서 유도돼 x.5가 사실상 발생하지 않는다(무해).
func (rb *RingBuffer) tsToAbs(ts float64) int64 {
	rel := ts - rb.streamStartTs
	return int64(math.Round(rel * float64(rb.fmt.SampleRateHz)))
}

// absToTs: 절대 샘플 인덱스 → ts. start + abs/sr.
func (rb *RingBuffer) absToTs(abs int64) float64 {
	return rb.streamStartTs + float64(abs)/float64(rb.fmt.SampleRateHz)
}

// AvailableWindow는 현재 사용 가능한 (oldestTs, newestTs)를 반환한다. 비어 있으면 ok=false.
func (rb *RingBuffer) AvailableWindow() (oldestTs, newestTs float64, ok bool) {
	rb.mu.RLock()
	defer rb.mu.RUnlock()
	if !rb.started || rb.totalWritten == 0 {
		return 0, 0, false
	}
	newest := rb.totalWritten
	oldest := newest - int64(rb.capacitySamples)
	if oldest < 0 {
		oldest = 0
	}
	return rb.absToTs(oldest), rb.absToTs(newest), true
}

// Append는 interleaved PCM 블록(frames*channels)을 붙인다. streamTs는 pcm[0] 시작 시각.
// frames<=0이면 no-op. pcm 길이가 frames*channels보다 짧으면 panic(shape 오류; Python ValueError 대응).
// 오디오 입력 콜백에서 호출되므로 빠르게 유지한다.
func (rb *RingBuffer) Append(pcm []float32, frames int, streamTs float64) {
	if frames <= 0 {
		return
	}
	ch := rb.fmt.Channels
	if len(pcm) < frames*ch {
		panic("audio: pcm shorter than frames*channels")
	}

	rb.mu.Lock()
	defer rb.mu.Unlock()

	if !rb.started {
		// 첫 write가 stream 시작 매핑을 정의한다(DEC-001).
		rb.streamStartTs = streamTs
		rb.started = true
	}

	capS := rb.capacitySamples
	writeStart := rb.totalWritten
	writeEnd := writeStart + int64(frames)
	startIdx := int(writeStart % int64(capS))
	endIdx := int(writeEnd % int64(capS))

	switch {
	case startIdx < endIdx && frames <= capS:
		// 연속 구간.
		copy(rb.buf[startIdx*ch:endIdx*ch], pcm[:frames*ch])
	case frames >= capS:
		// oversized write: 마지막 capacity만 정렬 보존.
		tail := pcm[(frames-capS)*ch : frames*ch]
		tailStartAbs := writeEnd - int64(capS)
		tailStartIdx := int(tailStartAbs % int64(capS))
		tailEndIdx := int(writeEnd % int64(capS))
		if tailStartIdx < tailEndIdx {
			copy(rb.buf[tailStartIdx*ch:tailEndIdx*ch], tail)
		} else {
			first := capS - tailStartIdx
			copy(rb.buf[tailStartIdx*ch:], tail[:first*ch])
			copy(rb.buf[:tailEndIdx*ch], tail[first*ch:])
		}
	default:
		// wrap(frames<capS): 2구간 copy.
		first := capS - startIdx
		copy(rb.buf[startIdx*ch:], pcm[:first*ch])
		copy(rb.buf[:endIdx*ch], pcm[first*ch:frames*ch])
	}

	rb.totalWritten = writeEnd
}

// resolveRangeLocked는 [startTs,endTs) 요청을 절대 샘플 범위 [rs,re)로 해석한다.
// 데이터가 없거나(allow_partial=false에서 범위 이탈, true에서 교집합이 빔) ok=false.
// 호출자는 mu를 (R)Lock한 상태여야 한다.
func (rb *RingBuffer) resolveRangeLocked(startTs, endTs float64, allowPartial bool) (rs, re int64, ok bool) {
	if !rb.started || rb.totalWritten == 0 {
		return 0, 0, false
	}
	newest := rb.totalWritten
	oldest := newest - int64(rb.capacitySamples)
	if oldest < 0 {
		oldest = 0
	}
	reqStart := rb.tsToAbs(startTs)
	reqEnd := rb.tsToAbs(endTs)

	if !allowPartial {
		if reqStart < oldest || reqEnd > newest {
			return 0, 0, false
		}
		return reqStart, reqEnd, true
	}
	// 교집합.
	rs, re = reqStart, reqEnd
	if oldest > rs {
		rs = oldest
	}
	if newest < re {
		re = newest
	}
	if re <= rs {
		return 0, 0, false
	}
	return rs, re, true
}

// copyOutLocked는 절대 범위 [rs,re)를 dst에 복사하고 복사한 프레임 수를 반환한다.
// maxFrames(=len(dst)/ch)까지만 복사한다. 호출자는 mu를 (R)Lock한 상태여야 한다.
//
// frames >= capacity(실사용상 == capacity, full window)면 Python read_range와 동일하게
// **물리 버퍼 순서 그대로**(buf[:]) 복사한다 — 논리적 oldest-first가 아님(원본 quirk 보존).
func (rb *RingBuffer) copyOutLocked(dst []float32, rs, re int64, maxFrames int) int {
	ch := rb.fmt.Channels
	capS := rb.capacitySamples
	frames := int(re - rs)
	startIdx := int(rs % int64(capS))
	endIdx := int(re % int64(capS))

	n := frames
	if n > maxFrames {
		n = maxFrames
	}
	if n <= 0 {
		return 0
	}

	switch {
	case startIdx < endIdx && frames <= capS:
		copy(dst[:n*ch], rb.buf[startIdx*ch:(startIdx+n)*ch])
	case frames >= capS:
		// 전체 버퍼 복사(물리 순서). 소스는 capacity 프레임뿐이라 n을 clamp(방어).
		if n > capS {
			n = capS
		}
		copy(dst[:n*ch], rb.buf[:n*ch])
	default:
		// wrap: buf[startIdx:] ++ buf[:endIdx].
		firstFrames := capS - startIdx
		if firstFrames >= n {
			copy(dst[:n*ch], rb.buf[startIdx*ch:(startIdx+n)*ch])
		} else {
			copy(dst[:firstFrames*ch], rb.buf[startIdx*ch:])
			copy(dst[firstFrames*ch:n*ch], rb.buf[:(n-firstFrames)*ch])
		}
	}
	return n
}

// outFrames는 범위 [rs,re)가 실제로 산출할 프레임 수다(oversized면 capacity로 clamp).
func (rb *RingBuffer) outFrames(rs, re int64) int {
	frames := int(re - rs)
	if frames > rb.capacitySamples {
		return rb.capacitySamples
	}
	return frames
}

// ReadRange는 [startTs,endTs) 구간의 PCM 복사본을 반환한다(리더 격리).
//   - endTs<=startTs: 빈 슬라이스 + true.
//   - 데이터 없음 / allow_partial=false에서 범위 이탈: (nil, false).
//   - allow_partial=true: 사용 가능 구간과의 교집합(비면 (nil,false)).
//
// 대응: Python ring_buffer.py read_range.
func (rb *RingBuffer) ReadRange(startTs, endTs float64, allowPartial bool) ([]float32, bool) {
	if endTs <= startTs {
		return []float32{}, true
	}
	rb.mu.RLock()
	defer rb.mu.RUnlock()

	rs, re, ok := rb.resolveRangeLocked(startTs, endTs, allowPartial)
	if !ok {
		return nil, false
	}
	out := make([]float32, rb.outFrames(rs, re)*rb.fmt.Channels)
	rb.copyOutLocked(out, rs, re, rb.outFrames(rs, re))
	return out, true
}

// ReadInto는 ReadRange와 동일 규칙으로 dst에 복사하되 할당을 피한다(GD-006 hot-path 최적화).
// 반환 n은 복사한 프레임 수(= min(가용 프레임, len(dst)/channels)). ok는 ReadRange의 성공 여부와 동일.
//   - endTs<=startTs: (0, true).
//   - 데이터 없음: (0, false).
//   - dst가 작으면 들어가는 만큼만 복사하고 n을 그만큼 반환(ok=true).
func (rb *RingBuffer) ReadInto(dst []float32, startTs, endTs float64, allowPartial bool) (int, bool) {
	if endTs <= startTs {
		return 0, true
	}
	rb.mu.RLock()
	defer rb.mu.RUnlock()

	rs, re, ok := rb.resolveRangeLocked(startTs, endTs, allowPartial)
	if !ok {
		return 0, false
	}
	maxFrames := len(dst) / rb.fmt.Channels
	return rb.copyOutLocked(dst, rs, re, maxFrames), true
}
