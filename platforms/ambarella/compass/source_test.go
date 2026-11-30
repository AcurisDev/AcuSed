package compass

import (
	"errors"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/acurisdev/acused/internal/audio"
)

// fakeClient는 libcompass 핸들 흉내다. 미리 넣은 결과를 차례로 돌려주고, 다 쓰면 timeout.
type fakeClient struct {
	mu     sync.Mutex
	steps  []step
	closed bool
	opts   openOpts
	t      *testing.T
}

type step struct {
	c   chunk
	err error
}

func (f *fakeClient) acquire(timeoutMs int, buf []int16) (chunk, error) {
	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		f.t.Errorf("close한 핸들로 acquire") // SDK 규칙 위반
		return chunk{}, codeError(codeInval)
	}
	if len(f.steps) == 0 {
		f.mu.Unlock()
		time.Sleep(time.Duration(timeoutMs) * time.Millisecond / 20) // 시험은 빨리
		return chunk{}, codeError(codeTimeout)
	}
	s := f.steps[0]
	f.steps = f.steps[1:]
	f.mu.Unlock()
	if s.err != nil {
		return chunk{}, s.err
	}
	c := s.c
	buf = append(buf[:0], c.pcm...) // 실제 client처럼 buf에 복사
	c.pcm = buf
	return c, nil
}

func (f *fakeClient) info() (info, error) {
	return info{deviceRate: 48000, sampleRate: f.opts.rate, rates: 0x7, input: 1}, nil
}

func (f *fakeClient) close() {
	f.mu.Lock()
	f.closed = true
	f.mu.Unlock()
}

func (f *fakeClient) isClosed() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.closed
}

// fakeOpener는 열 때마다 다음 fakeClient를 준다.
type fakeOpener struct {
	mu      sync.Mutex
	clients []*fakeClient
	opened  []openOpts
}

func (o *fakeOpener) open(op openOpts) (client, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.opened = append(o.opened, op)
	if len(o.clients) == 0 {
		return nil, errors.New("no more fake clients")
	}
	c := o.clients[0]
	o.clients = o.clients[1:]
	c.opts = op
	return c, nil
}

// pcmChunk는 값 v로 채운 청크다(rate Hz, 100 ms).
func pcmChunk(rate, channels int, seq, gen uint32, v int16) chunk {
	frames := rate / 10
	p := make([]int16, frames*channels)
	for i := range p {
		p[i] = v
	}
	return chunk{pcm: p, frames: frames, rate: rate, channels: channels, seq: seq, generation: gen}
}

// collector는 onBlock 결과를 모은다.
type collector struct {
	mu  sync.Mutex
	pcm []float32
	ts  []float64
	n   []int
}

func (c *collector) onBlock(p []float32, ts float64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pcm = append(c.pcm, p...)
	c.ts = append(c.ts, ts)
	c.n = append(c.n, len(p))
}

func (c *collector) samples() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.pcm)
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	end := time.Now().Add(3 * time.Second)
	for time.Now().Before(end) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("기다림 초과: %s", what)
}

func testSource(t *testing.T, cfg Config, clients ...*fakeClient) (*Source, *fakeOpener) {
	t.Helper()
	for _, c := range clients {
		c.t = t
	}
	if cfg.Rate == 0 {
		cfg.Rate = 16000 // 플랫폼 설정 기본값(internal/platform Defaults)과 같게
	}
	op := &fakeOpener{clients: clients}
	s, err := newSource(cfg, op.open)
	if err != nil {
		t.Fatal(err)
	}
	return s, op
}

// 16k mono 청크는 리샘플 없이 그대로(int16/32768) 들어가고 stream_ts는 0.1초씩 단조 증가한다.
func TestStream16kMonoPassThrough(t *testing.T) {
	fc := &fakeClient{steps: []step{
		{c: pcmChunk(16000, 1, 1, 7, 1000)},
		{c: pcmChunk(16000, 1, 2, 7, -2000)},
		{c: pcmChunk(16000, 1, 3, 7, 16384)},
	}}
	s, op := testSource(t, Config{}, fc)
	col := &collector{}
	if err := s.Start(col.onBlock); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "4800 샘플", func() bool { return col.samples() >= 4800 })
	if err := s.Stop(); err != nil {
		t.Fatal(err)
	}
	if !fc.isClosed() {
		t.Fatal("Stop 뒤 핸들이 닫히지 않았다")
	}
	if got := op.opened[0]; got.rate != 16000 || got.mono != monoMix || got.name != "acused" {
		t.Fatalf("open 옵션 %+v", got)
	}
	if len(col.pcm) != 4800 {
		t.Fatalf("샘플 %d, want 4800", len(col.pcm))
	}
	for i, want := range []float32{1000.0 / 32768, -2000.0 / 32768, 0.5} {
		if got := col.pcm[i*1600+800]; math.Abs(float64(got-want)) > 1e-7 {
			t.Fatalf("청크 %d 값 %v, want %v", i, got, want)
		}
	}
	for i, ts := range col.ts {
		if want := float64(i) * 0.1; math.Abs(ts-want) > 1e-9 {
			t.Fatalf("stream_ts[%d]=%v, want %v", i, ts, want)
		}
	}
}

// seq가 건너뛰면 빠진 만큼 무음을 채워 stream_ts가 실제 시간과 맞는다. 최대 MaxGapFill까지만.
func TestStreamGapFillsSilence(t *testing.T) {
	gap := pcmChunk(16000, 1, 5, 1, 3000) // seq 2,3,4 빠짐
	gap.flags = flagGap
	big := pcmChunk(16000, 1, 100, 1, 3000) // seq 6..99 빠짐(94개) → 최대 3초(30개)만
	big.flags = flagGap
	fc := &fakeClient{steps: []step{{c: pcmChunk(16000, 1, 1, 1, 3000)}, {c: gap}, {c: big}}}
	s, _ := testSource(t, Config{}, fc)
	col := &collector{}
	if err := s.Start(col.onBlock); err != nil {
		t.Fatal(err)
	}
	want := 1600 * (1 + 3 + 1 + 30 + 1)
	waitFor(t, "무음 포함 샘플", func() bool { return col.samples() >= want })
	_ = s.Stop()
	if len(col.pcm) != want {
		t.Fatalf("샘플 %d, want %d", len(col.pcm), want)
	}
	// 1번 청크 다음 3개 청크(4800 샘플)는 무음, 그다음은 소리.
	for i := 1600; i < 1600*4; i++ {
		if col.pcm[i] != 0 {
			t.Fatalf("무음 구간 %d = %v", i, col.pcm[i])
		}
	}
	if col.pcm[1600*4] == 0 {
		t.Fatal("seq 5 청크가 무음으로 덮였다")
	}
	st := s.st.stats
	if st.gapChunks != 3+94 || st.filledChunks != 3+30 || st.gapFlags != 2 {
		t.Fatalf("통계 %+v", st)
	}
}

// generation이 바뀌면(카메라 오디오 설정 변경) 무음 없이 이어 붙이고, 속도가 바뀌어도 16k로 맞춘다.
func TestStreamGenerationChangeResets(t *testing.T) {
	fc := &fakeClient{steps: []step{
		{c: pcmChunk(16000, 1, 10, 1, 1000)},
		{err: codeError(codeSuspended)},
		{c: pcmChunk(48000, 1, 1, 2, 1000)}, // 새 generation, seq 처음부터, 48k
		{c: pcmChunk(48000, 1, 2, 2, 1000)},
	}}
	s, _ := testSource(t, Config{}, fc)
	col := &collector{}
	if err := s.Start(col.onBlock); err != nil {
		t.Fatal(err)
	}
	// 48k 100ms 두 청크 → 16k 약 3200(리샘플 지연만큼 조금 적을 수 있다)
	waitFor(t, "리샘플된 샘플", func() bool { return col.samples() >= 1600+3000 })
	_ = s.Stop()
	if st := s.st.stats; st.resets != 1 || st.gapChunks != 0 || st.filledChunks != 0 {
		t.Fatalf("통계 %+v", st)
	}
	n := len(col.pcm)
	if n < 1600+3000 || n > 1600+3200 {
		t.Fatalf("샘플 %d (16k 1600 + 48k→16k 약 3200)", n)
	}
	for i := 1; i < len(col.ts); i++ {
		if col.ts[i] <= col.ts[i-1] {
			t.Fatalf("stream_ts 역행: %v → %v", col.ts[i-1], col.ts[i])
		}
	}
}

// 스테레오(mono off)는 엔진 쪽 적응기가 평균으로 다운믹스한다.
func TestStreamStereoDownmix(t *testing.T) {
	c := pcmChunk(16000, 2, 1, 1, 0)
	for i := 0; i < len(c.pcm); i += 2 {
		c.pcm[i], c.pcm[i+1] = 8192, 0 // L 0.25, R 0 → 0.125
	}
	fc := &fakeClient{steps: []step{{c: c}}}
	s, op := testSource(t, Config{Mono: "off"}, fc)
	col := &collector{}
	if err := s.Start(col.onBlock); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "1600 샘플", func() bool { return col.samples() >= 1600 })
	_ = s.Stop()
	if op.opened[0].mono != monoOff {
		t.Fatalf("mono %d", op.opened[0].mono)
	}
	if got := col.pcm[800]; math.Abs(float64(got)-0.125) > 1e-7 {
		t.Fatalf("다운믹스 %v, want 0.125", got)
	}
}

// 첫 청크가 FirstChunkTimeout 안에 안 오면 Err()로 알리고 핸들을 닫는다.
func TestFirstChunkTimeoutReportsErr(t *testing.T) {
	fc := &fakeClient{steps: []step{{err: codeError(codeNotConnected)}}}
	s, _ := testSource(t, Config{FirstChunkTimeout: 50 * time.Millisecond}, fc)
	if err := s.Start(func([]float32, float64) {}); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-s.Err():
		if !strings.Contains(err.Error(), "첫 청크 없음") {
			t.Fatalf("오류 %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Err()가 오지 않았다")
	}
	waitFor(t, "핸들 닫힘", fc.isClosed)
	_ = s.Stop()
}

// 청크가 오다가 StallTimeout 동안 끊기면 Err().
func TestStallReportsErr(t *testing.T) {
	fc := &fakeClient{steps: []step{{c: pcmChunk(16000, 1, 1, 1, 100)}}}
	s, _ := testSource(t, Config{StallTimeout: 50 * time.Millisecond}, fc)
	if err := s.Start(func([]float32, float64) {}); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-s.Err():
		if !strings.Contains(err.Error(), "청크 없음") || strings.Contains(err.Error(), "첫 청크") {
			t.Fatalf("오류 %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Err()가 오지 않았다")
	}
	_ = s.Stop()
}

// 16k가 거부되면(카메라가 그 속도를 안 줌) 카메라 캡처 속도(rate 0)로 다시 열고, 다음 Start에도 유지한다.
func TestRefusedFallsBackToCaptureRate(t *testing.T) {
	first := &fakeClient{steps: []step{{err: codeError(codeRefused)}}}
	second := &fakeClient{steps: []step{{c: pcmChunk(48000, 1, 1, 1, 500)}}}
	third := &fakeClient{}
	s, op := testSource(t, Config{}, first, second, third)
	col := &collector{}
	if err := s.Start(col.onBlock); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "리샘플된 샘플", func() bool { return col.samples() >= 1400 })
	_ = s.Stop()
	if !first.isClosed() || !second.isClosed() {
		t.Fatal("핸들이 닫히지 않았다")
	}
	if err := s.Start(col.onBlock); err != nil {
		t.Fatal(err)
	}
	_ = s.Stop()
	if len(op.opened) != 3 || op.opened[0].rate != 16000 || op.opened[1].rate != 0 || op.opened[2].rate != 0 {
		t.Fatalf("open 순서 %+v", op.opened)
	}
}

// 펌웨어와 SDK 버전이 안 맞으면 기다리지 않고 바로 Err().
func TestVersionErrorIsImmediate(t *testing.T) {
	fc := &fakeClient{steps: []step{{err: codeError(codeVersion)}}}
	s, _ := testSource(t, Config{FirstChunkTimeout: time.Hour}, fc)
	if err := s.Start(func([]float32, float64) {}); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-s.Err():
		if !strings.Contains(err.Error(), "펌웨어") {
			t.Fatalf("오류 %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Err()가 오지 않았다")
	}
	_ = s.Stop()
}

// Stop→Start(재시도 경로)해도 stream_ts가 이어지고, 새 핸들의 seq는 빠짐으로 보지 않는다(GD-028).
func TestRestartKeepsTimeline(t *testing.T) {
	a := &fakeClient{steps: []step{{c: pcmChunk(16000, 1, 40, 3, 100)}, {c: pcmChunk(16000, 1, 41, 3, 100)}}}
	b := &fakeClient{steps: []step{{c: pcmChunk(16000, 1, 1, 3, 100)}}}
	s, _ := testSource(t, Config{}, a, b)
	col := &collector{}
	if err := s.Start(col.onBlock); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "3200", func() bool { return col.samples() >= 3200 })
	if err := s.Start(col.onBlock); err == nil {
		t.Fatal("두 번 Start가 통과했다")
	}
	_ = s.Stop()
	_ = s.Stop() // 두 번 Stop은 무해
	if err := s.Start(col.onBlock); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "4800", func() bool { return col.samples() >= 4800 })
	_ = s.Stop()
	if len(col.pcm) != 4800 || s.st.stats.gapChunks != 0 {
		t.Fatalf("샘플 %d, 빠짐 %d", len(col.pcm), s.st.stats.gapChunks)
	}
	for i, ts := range col.ts {
		if want := float64(i) * 0.1; math.Abs(ts-want) > 1e-9 {
			t.Fatalf("stream_ts[%d]=%v, want %v", i, ts, want)
		}
	}
}

func TestConfigValidation(t *testing.T) {
	for _, c := range []Config{{Rate: 44100}, {Mono: "right"}, {Queue: 257}, {Queue: -1}} {
		if _, err := newSource(c, nil); err == nil {
			t.Fatalf("%+v 통과", c)
		}
	}
}

// 태그 없는 빌드의 New는 만들어지지만 Start가 "빌드에 없다"로 실패한다.
func TestStubBuildFailsOnStart(t *testing.T) {
	s, err := New(Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Start(func([]float32, float64) {}); err == nil || !strings.Contains(err.Error(), "compass") {
		t.Fatalf("Start 오류 %v", err)
	}
}

// SetRawTap은 SDK가 준 청크를 게인·변환 전 그대로 넘긴다(엔진에는 게인이 걸린 값).
func TestRawTapGetsChunkAsReceived(t *testing.T) {
	fc := &fakeClient{steps: []step{{c: pcmChunk(16000, 1, 3, 2, 1000)}}}
	s, _ := testSource(t, Config{Gain: 4}, fc)
	var mu sync.Mutex
	var got []audio.RawChunk
	s.SetRawTap(func(c audio.RawChunk) {
		mu.Lock()
		defer mu.Unlock()
		c.PCM = append([]int16(nil), c.PCM...) // tap 규칙: 붙잡으려면 복사
		got = append(got, c)
	})
	col := &collector{}
	if err := s.Start(col.onBlock); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "1600 샘플", func() bool { return col.samples() >= 1600 })
	_ = s.Stop()
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 {
		t.Fatalf("tap %d번", len(got))
	}
	c := got[0]
	if c.Rate != 16000 || c.Channels != 1 || c.Frames != 1600 || c.Seq != 3 || c.Generation != 2 || len(c.PCM) != 1600 || c.PCM[0] != 1000 {
		t.Fatalf("tap 청크 %+v", c)
	}
	if want := float32(4000.0 / 32768); math.Abs(float64(col.pcm[0]-want)) > 1e-6 { // 엔진 쪽은 게인 ×4
		t.Fatalf("엔진 값 %v, want %v", col.pcm[0], want)
	}
	s.SetRawTap(nil) // 끄기도 된다
}
