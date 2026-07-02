package audio

import (
	"sync"
	"testing"
)

// seqPCM은 interleaved PCM을 만든다: 프레임 f, 채널 c의 값 = base + f*channels + c.
// (프레임/채널별로 값이 유일해 위치 검증이 쉽다.)
func seqPCM(base, frames, channels int) []float32 {
	out := make([]float32, frames*channels)
	for f := 0; f < frames; f++ {
		for c := 0; c < channels; c++ {
			out[f*channels+c] = float32(base + f*channels + c)
		}
	}
	return out
}

func equalF32(a, b []float32) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// mono: 값 base+f 인 프레임 슬라이스.
func monoSeq(base, frames int) []float32 {
	out := make([]float32, frames)
	for i := range out {
		out[i] = float32(base + i)
	}
	return out
}

func TestNewRingBufferMinOneSecond(t *testing.T) {
	// capacity_seconds가 매우 작아도 최소 1초(sr) 보장.
	rb := NewRingBuffer(AudioFormat{SampleRateHz: 100, Channels: 1}, 0.1)
	if rb.CapacitySamples() != 100 {
		t.Fatalf("capacitySamples = %d, want 100 (min 1s)", rb.CapacitySamples())
	}
	// round(capacity*sr): 2.5s*4 = 10.
	rb2 := NewRingBuffer(AudioFormat{SampleRateHz: 4, Channels: 1}, 2.5)
	if rb2.CapacitySamples() != 10 {
		t.Fatalf("capacitySamples = %d, want 10", rb2.CapacitySamples())
	}
}

func TestNewRingBufferInvalidArgsPanic(t *testing.T) {
	cases := []struct {
		name string
		fn   func()
	}{
		{"sr<=0", func() { NewRingBuffer(AudioFormat{SampleRateHz: 0, Channels: 1}, 1) }},
		{"ch<=0", func() { NewRingBuffer(AudioFormat{SampleRateHz: 8, Channels: 0}, 1) }},
		{"cap<=0", func() { NewRingBuffer(AudioFormat{SampleRateHz: 8, Channels: 1}, 0) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("expected panic")
				}
			}()
			tc.fn()
		})
	}
}

func TestAppendReadRoundtrip(t *testing.T) {
	rb := NewRingBuffer(AudioFormat{SampleRateHz: 4, Channels: 1}, 2) // cap 8 frames
	rb.Append(monoSeq(0, 4), 4, 0.0)                                  // abs 0..3, ts 0..1.0

	old, new, ok := rb.AvailableWindow()
	if !ok || old != 0.0 || new != 1.0 {
		t.Fatalf("window = (%v,%v,%v), want (0,1,true)", old, new, ok)
	}
	got, ok := rb.ReadRange(0.0, 1.0, false)
	if !ok || !equalF32(got, []float32{0, 1, 2, 3}) {
		t.Fatalf("read = %v ok=%v, want [0 1 2 3]", got, ok)
	}
	// 부분 구간 [0.25,0.75) = abs[1,3) = [1,2].
	got, ok = rb.ReadRange(0.25, 0.75, false)
	if !ok || !equalF32(got, []float32{1, 2}) {
		t.Fatalf("subrange = %v, want [1 2]", got)
	}
}

func TestEmptyRange(t *testing.T) {
	rb := NewRingBuffer(AudioFormat{SampleRateHz: 8, Channels: 1}, 1)
	rb.Append(monoSeq(0, 4), 4, 0.0)
	got, ok := rb.ReadRange(0.5, 0.5, false) // endTs<=startTs
	if !ok || len(got) != 0 {
		t.Fatalf("empty range = %v ok=%v, want ([], true)", got, ok)
	}
	got, ok = rb.ReadRange(0.5, 0.4, false)
	if !ok || len(got) != 0 {
		t.Fatalf("reversed range = %v ok=%v, want ([], true)", got, ok)
	}
}

func TestReadEmptyBuffer(t *testing.T) {
	rb := NewRingBuffer(AudioFormat{SampleRateHz: 8, Channels: 1}, 1)
	if _, _, ok := rb.AvailableWindow(); ok {
		t.Fatal("empty buffer AvailableWindow ok=true, want false")
	}
	if got, ok := rb.ReadRange(0, 1, false); ok || got != nil {
		t.Fatalf("read empty = %v ok=%v, want (nil,false)", got, ok)
	}
	if got, ok := rb.ReadRange(0, 1, true); ok || got != nil {
		t.Fatalf("read empty partial = %v ok=%v, want (nil,false)", got, ok)
	}
}

func TestAppendNoop(t *testing.T) {
	rb := NewRingBuffer(AudioFormat{SampleRateHz: 8, Channels: 1}, 1)
	rb.Append(monoSeq(0, 4), 0, 0.0) // frames<=0 → no-op, stream 시작도 안 잡힘
	rb.Append(nil, -1, 0.0)          // no-op
	if _, _, ok := rb.AvailableWindow(); ok {
		t.Fatal("after no-op appends, window ok=true, want false")
	}
}

func TestWrapBoundary(t *testing.T) {
	rb := NewRingBuffer(AudioFormat{SampleRateHz: 8, Channels: 1}, 1) // cap 8
	rb.Append(monoSeq(0, 6), 6, 0.0)                                  // abs 0..5
	rb.Append(monoSeq(6, 4), 4, 6.0/8.0)                              // abs 6..9, wrap: idx6..7 then 0..1

	// 이제 totalWritten=10, oldest=2, newest=10.
	old, new, ok := rb.AvailableWindow()
	if !ok || old != 2.0/8.0 || new != 10.0/8.0 {
		t.Fatalf("window = (%v,%v), want (0.25,1.25)", old, new)
	}
	// 최신 4 프레임 abs[6,10) = 값 [6,7,8,9], wrap concat.
	got, ok := rb.ReadRange(6.0/8.0, 10.0/8.0, false)
	if !ok || !equalF32(got, []float32{6, 7, 8, 9}) {
		t.Fatalf("wrap read = %v, want [6 7 8 9]", got)
	}
	// 축출된 과거 abs[0,2)는 allow_partial=false에서 nil.
	if got, ok := rb.ReadRange(0.0, 2.0/8.0, false); ok || got != nil {
		t.Fatalf("overwritten past = %v ok=%v, want (nil,false)", got, ok)
	}
}

func TestOversizedWrite(t *testing.T) {
	rb := NewRingBuffer(AudioFormat{SampleRateHz: 8, Channels: 1}, 1) // cap 8
	// 12 프레임(값 100..111) 한 번에 → 마지막 8(값 104..111)만 정렬 보존.
	rb.Append(monoSeq(100, 12), 12, 0.0)

	// totalWritten=12, oldest=4, newest=12.
	if old, new, _ := rb.AvailableWindow(); old != 4.0/8.0 || new != 12.0/8.0 {
		t.Fatalf("window = (%v,%v), want (0.5,1.5)", old, new)
	}
	// 최신 4 프레임 abs[8,12) = 값 [108,109,110,111] (연속, idx0..3).
	got, ok := rb.ReadRange(8.0/8.0, 12.0/8.0, false)
	if !ok || !equalF32(got, []float32{108, 109, 110, 111}) {
		t.Fatalf("newest4 = %v, want [108 109 110 111]", got)
	}
	// abs[4,8) = 값 [104,105,106,107] (idx4..7).
	got, ok = rb.ReadRange(4.0/8.0, 8.0/8.0, false)
	if !ok || !equalF32(got, []float32{104, 105, 106, 107}) {
		t.Fatalf("mid4 = %v, want [104 105 106 107]", got)
	}
	// full window abs[4,12), frames==cap==8 → 물리 버퍼 순서 그대로(quirk 보존).
	// 물리 buf = [108,109,110,111,104,105,106,107].
	got, ok = rb.ReadRange(4.0/8.0, 12.0/8.0, false)
	if !ok || !equalF32(got, []float32{108, 109, 110, 111, 104, 105, 106, 107}) {
		t.Fatalf("full-window(quirk) = %v, want physical order [108..111,104..107]", got)
	}
}

func TestReadRangeAllowPartial(t *testing.T) {
	rb := NewRingBuffer(AudioFormat{SampleRateHz: 8, Channels: 1}, 1) // cap 8
	rb.Append(monoSeq(0, 4), 4, 0.0)                                  // abs 0..3, oldest 0 newest 4

	// 요청 [-0.25, 0.75) → 교집합 [0,0.375) = abs[0,3) = [0,1,2].
	got, ok := rb.ReadRange(-0.25, 3.0/8.0, true)
	if !ok || !equalF32(got, []float32{0, 1, 2}) {
		t.Fatalf("partial head = %v, want [0 1 2]", got)
	}
	// 요청 [0.25, 2.0) → 교집합 [0.25, 0.5) = abs[2,4) = [2,3].
	got, ok = rb.ReadRange(2.0/8.0, 2.0, true)
	if !ok || !equalF32(got, []float32{2, 3}) {
		t.Fatalf("partial tail = %v, want [2 3]", got)
	}
	// 완전히 미래(교집합 없음) → nil,false.
	if got, ok := rb.ReadRange(10.0, 11.0, true); ok || got != nil {
		t.Fatalf("no-intersection = %v ok=%v, want (nil,false)", got, ok)
	}
	// allow_partial=false에서 살짝 벗어나면 nil.
	if got, ok := rb.ReadRange(-0.25, 0.5, false); ok || got != nil {
		t.Fatalf("partial-but-false = %v ok=%v, want (nil,false)", got, ok)
	}
}

func TestReturnedCopyIsolated(t *testing.T) {
	rb := NewRingBuffer(AudioFormat{SampleRateHz: 4, Channels: 1}, 2)
	src := monoSeq(0, 4)
	rb.Append(src, 4, 0.0)
	// append 후 소스 변경은 버퍼에 영향 없어야 한다(Append가 copy).
	src[0] = 999

	got, _ := rb.ReadRange(0.0, 1.0, false)
	if got[0] != 0 {
		t.Fatalf("buffer affected by source mutation: got[0]=%v, want 0", got[0])
	}
	// 반환 슬라이스 변경도 버퍼에 영향 없어야 한다.
	got[1] = -1
	again, _ := rb.ReadRange(0.0, 1.0, false)
	if again[1] != 1 {
		t.Fatalf("buffer affected by returned-slice mutation: again[1]=%v, want 1", again[1])
	}
}

func TestMultiChannelStride(t *testing.T) {
	rb := NewRingBuffer(AudioFormat{SampleRateHz: 4, Channels: 2}, 1) // cap 4 frames, stride 2
	rb.Append(seqPCM(0, 3, 2), 3, 0.0)                                // 프레임0=[0,1],1=[2,3],2=[4,5]
	got, ok := rb.ReadRange(0.0, 3.0/4.0, false)                      // abs[0,3), 3 프레임 = 6 값
	if !ok || !equalF32(got, []float32{0, 1, 2, 3, 4, 5}) {
		t.Fatalf("stereo read = %v, want [0..5]", got)
	}
	// wrap도 stride 유지: 5 프레임 더 붙여 wrap.
	rb.Append(seqPCM(100, 5, 2), 5, 3.0/4.0) // abs 3..7
	// newest 4 프레임 abs[4,8) → 값 base 100 기준: 프레임 abs4=append의 2번째 → [102,103]...
	got, ok = rb.ReadRange(4.0/4.0, 8.0/4.0, false)
	want := []float32{102, 103, 104, 105, 106, 107, 108, 109}
	if !ok || !equalF32(got, want) {
		t.Fatalf("stereo wrap = %v, want %v", got, want)
	}
}

func TestReadIntoEquivalence(t *testing.T) {
	rb := NewRingBuffer(AudioFormat{SampleRateHz: 8, Channels: 1}, 1) // cap 8
	rb.Append(monoSeq(0, 6), 6, 0.0)
	rb.Append(monoSeq(6, 4), 4, 6.0/8.0) // wrap, oldest 2 newest 10

	ranges := []struct{ s, e float64 }{
		{6.0 / 8.0, 10.0 / 8.0}, // wrap 구간
		{2.0 / 8.0, 6.0 / 8.0},  // 연속
		{2.0 / 8.0, 10.0 / 8.0}, // full window (quirk 경로)
		{0.5, 0.5},              // 빈 구간
	}
	for _, r := range ranges {
		want, wok := rb.ReadRange(r.s, r.e, false)
		dst := make([]float32, rb.CapacitySamples()*rb.AudioFormat().Channels)
		n, iok := rb.ReadInto(dst, r.s, r.e, false)
		if wok != iok {
			t.Fatalf("range %v: ok mismatch ReadRange=%v ReadInto=%v", r, wok, iok)
		}
		if !wok {
			continue
		}
		if !equalF32(dst[:n], want) {
			t.Fatalf("range %v: ReadInto %v != ReadRange %v", r, dst[:n], want)
		}
	}

	// dst가 작으면 들어가는 만큼만(n<가용) 복사, ok=true.
	small := make([]float32, 2)
	n, ok := rb.ReadInto(small, 6.0/8.0, 10.0/8.0, false) // 가용 4, dst 2
	if !ok || n != 2 || !equalF32(small[:n], []float32{6, 7}) {
		t.Fatalf("small dst = %v n=%d ok=%v, want [6 7] n=2", small[:n], n, ok)
	}
}

func TestTsRoundingUsesMathRound(t *testing.T) {
	// sr=2: ts=0.25 → 0.25*2=0.5 → math.Round=1(half-away-from-zero, 지시대로).
	rb := NewRingBuffer(AudioFormat{SampleRateHz: 2, Channels: 1}, 5)
	if got := rb.tsToAbs(0.25); got != 1 {
		t.Fatalf("tsToAbs(0.25) = %d, want 1 (math.Round(0.5)=1)", got)
	}
	if got := rb.tsToAbs(0.24); got != 0 { // 0.48 → 0
		t.Fatalf("tsToAbs(0.24) = %d, want 0", got)
	}
	if got := rb.tsToAbs(0.26); got != 1 { // 0.52 → 1
		t.Fatalf("tsToAbs(0.26) = %d, want 1", got)
	}
	// absToTs 왕복.
	if got := rb.absToTs(3); got != 1.5 {
		t.Fatalf("absToTs(3) = %v, want 1.5", got)
	}
}

// stream_start_ts는 0이 아닌 첫 append ts에 고정되고 이후 ts 매핑의 원점이 된다.
func TestStreamStartOffset(t *testing.T) {
	rb := NewRingBuffer(AudioFormat{SampleRateHz: 4, Channels: 1}, 2)
	rb.Append(monoSeq(0, 4), 4, 10.0) // 첫 append ts=10.0 → 원점
	old, new, ok := rb.AvailableWindow()
	if !ok || old != 10.0 || new != 11.0 {
		t.Fatalf("window = (%v,%v), want (10,11)", old, new)
	}
	got, ok := rb.ReadRange(10.0, 11.0, false)
	if !ok || !equalF32(got, []float32{0, 1, 2, 3}) {
		t.Fatalf("offset read = %v, want [0 1 2 3]", got)
	}
}

// 1 writer × N reader 동시성(-race). 리더는 데이터를 읽거나 (nil,false)만 받으면 되고,
// 절대 panic/OOB가 없어야 한다.
func TestConcurrentReaders(t *testing.T) {
	sr := 1000
	rb := NewRingBuffer(AudioFormat{SampleRateHz: sr, Channels: 1}, 1) // cap 1000
	const readers = 6

	var wg sync.WaitGroup
	stop := make(chan struct{})

	// writer: 64프레임씩 반복 append.
	wg.Add(1)
	go func() {
		defer wg.Done()
		block := make([]float32, 64)
		for i := range block {
			block[i] = float32(i)
		}
		ts := 0.0
		for {
			select {
			case <-stop:
				return
			default:
				rb.Append(block, 64, ts)
				ts += 64.0 / float64(sr)
			}
		}
	}()

	for r := 0; r < readers; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			dst := make([]float32, rb.CapacitySamples())
			for {
				select {
				case <-stop:
					return
				default:
					if o, n, ok := rb.AvailableWindow(); ok {
						// 최신 0.05초 구간을 두 방식으로 읽는다.
						start := n - 0.05
						if start < o {
							start = o
						}
						rb.ReadRange(start, n, true)
						rb.ReadInto(dst, start, n, true)
					}
				}
			}
		}()
	}

	// 잠깐 돌린다(고정 반복 수로 wall-clock 의존 최소화).
	for i := 0; i < 2000; i++ {
		if _, _, ok := rb.AvailableWindow(); ok {
			_, _ = rb.ReadRange(0, 1, true)
		}
	}
	close(stop)
	wg.Wait()
}
