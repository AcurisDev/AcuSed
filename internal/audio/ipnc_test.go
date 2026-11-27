package audio

import (
	"encoding/binary"
	"math"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// G.711 µ-law 표 기준값(ITU-T G.711): 0x00=-32124, 0x80=+32124, 0xFF·0x7F=0.
func TestUlawTable(t *testing.T) {
	cases := map[byte]int16{0x00: -32124, 0x80: 32124, 0xFF: 0, 0x7F: 0, 0xF0: 120, 0x70: -120}
	for u, want := range cases {
		if got := ulawTable[u]; got != want {
			t.Errorf("ulaw 0x%02x = %d, want %d", u, got, want)
		}
	}
	// 부호 대칭: u와 u^0x80은 크기가 같고 부호가 반대.
	for i := 0; i < 128; i++ {
		if ulawTable[i] != -ulawTable[i|0x80] {
			t.Fatalf("ulaw 대칭 깨짐: 0x%02x=%d 0x%02x=%d", i, ulawTable[i], i|0x80, ulawTable[i|0x80])
		}
	}
}

// linearToUlaw는 시험용 µ-law 인코더(표에서 가장 가까운 코드).
func linearToUlaw(x int16) byte {
	best, bd := byte(0xFF), math.MaxInt32
	for i := 0; i < 256; i++ {
		d := int(ulawTable[i]) - int(x)
		if d < 0 {
			d = -d
		}
		if d < bd {
			best, bd = byte(i), d
		}
	}
	return best
}

// ipncPacket은 실측 형식대로 패킷을 만든다(소리 패킷은 3664바이트로 0 채움).
func ipncPacket(payload []byte, rate, bits uint32) []byte {
	size := ipncHeaderSize
	if payload != nil {
		size = 3664
	}
	b := make([]byte, size)
	put := func(i int, v uint32) { binary.LittleEndian.PutUint32(b[i*4:], v) }
	put(0, uint32(size))
	if payload == nil { // 접속 직후 안내 패킷(실측 값)
		put(5, 2)
		put(6, 1)
		put(8, 10)
		return b
	}
	put(5, 0xbb8)
	put(6, 4)
	put(7, uint32(len(payload)))
	put(8, uint32(len(payload)))
	put(9, rate)
	put(11, bits)
	copy(b[ipncHeaderSize:], payload)
	return b
}

// fakeIpnc는 접속마다 serve를 실행하는 루프백 서버다.
func fakeIpnc(t *testing.T, serve func(c net.Conn, n int)) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for n := 0; ; n++ {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(n int) { defer c.Close(); serve(c, n) }(n)
		}
	}()
	return ln.Addr().String()
}

type collector struct {
	mu  sync.Mutex
	pcm []float32
	ts  []float64
}

func (c *collector) onBlock(p []float32, ts float64) {
	c.mu.Lock()
	c.pcm = append(c.pcm, p...)
	c.ts = append(c.ts, ts)
	c.mu.Unlock()
}

func (c *collector) samples() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.pcm)
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("시간 초과")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// 1kHz 사인을 8k µ-law로 10패킷(1초) 보내면 16k로 약 16000샘플, 진폭·주파수가 보존된다.
func TestIpncSourceStreamsUlaw8k(t *testing.T) {
	const packets, per = 10, 800
	addr := fakeIpnc(t, func(c net.Conn, _ int) {
		c.Write(ipncPacket(nil, 0, 0))
		for p := 0; p < packets; p++ {
			pay := make([]byte, per)
			for i := range pay {
				n := p*per + i
				pay[i] = linearToUlaw(int16(16000 * math.Sin(2*math.Pi*1000*float64(n)/8000)))
			}
			c.Write(ipncPacket(pay, 8000, 8))
		}
		time.Sleep(time.Second)
	})
	src := NewIpncSource(IpncConfig{Addr: addr})
	var col collector
	if err := src.Start(col.onBlock); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return col.samples() >= packets*per*2-200 })
	if err := src.Stop(); err != nil {
		t.Fatal(err)
	}

	col.mu.Lock()
	defer col.mu.Unlock()
	if d := len(col.pcm) - packets*per*2; d < -200 || d > 0 {
		t.Fatalf("16k 샘플 수 %d (기대 ≈%d)", len(col.pcm), packets*per*2)
	}
	for i := 1; i < len(col.ts); i++ { // stream_ts 단조 증가
		if col.ts[i] <= col.ts[i-1] {
			t.Fatalf("stream_ts 역행: %v → %v", col.ts[i-1], col.ts[i])
		}
	}
	// 필터 지연 이후 구간: 진폭 ≈ 16000/32768, 영교차로 본 주파수 ≈ 1kHz.
	seg := col.pcm[2000:14000]
	var peak float64
	cross := 0
	for i, v := range seg {
		peak = math.Max(peak, math.Abs(float64(v)))
		if i > 0 && (seg[i-1] < 0) != (v < 0) {
			cross++
		}
	}
	if want := 16000.0 / 32768; math.Abs(peak-want) > 0.03 {
		t.Errorf("진폭 %.3f, 기대 %.3f", peak, want)
	}
	if f := float64(cross) / 2 / (float64(len(seg)) / 16000); math.Abs(f-1000) > 10 {
		t.Errorf("주파수 %.1fHz, 기대 1000", f)
	}
}

// AAC(bits=32)면 Err()로 웹 설정 안내를 보낸다.
func TestIpncSourceRejectsAAC(t *testing.T) {
	addr := fakeIpnc(t, func(c net.Conn, _ int) {
		c.Write(ipncPacket(nil, 0, 0))
		c.Write(ipncPacket(make([]byte, 516), 16000, 32))
		time.Sleep(time.Second)
	})
	src := NewIpncSource(IpncConfig{Addr: addr})
	var col collector
	if err := src.Start(col.onBlock); err != nil {
		t.Fatal(err)
	}
	defer src.Stop()
	select {
	case err := <-src.Err():
		if !strings.Contains(err.Error(), "G.711") {
			t.Fatalf("오류 메시지: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("AAC를 거부하지 않음")
	}
	if col.samples() != 0 {
		t.Fatal("AAC 패킷을 소리로 넘김")
	}
}

// 소리가 ReadTimeout 동안 없으면(ipnc 멈춤) Err(), 서버가 끊으면 Err().
func TestIpncSourceStallAndDisconnect(t *testing.T) {
	stall := fakeIpnc(t, func(c net.Conn, _ int) {
		c.Write(ipncPacket(nil, 0, 0))
		time.Sleep(2 * time.Second)
	})
	src := NewIpncSource(IpncConfig{Addr: stall, ReadTimeout: 200 * time.Millisecond})
	if err := src.Start(func([]float32, float64) {}); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-src.Err():
		if !strings.Contains(err.Error(), "오디오 없음") {
			t.Fatalf("멈춤 오류: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("멈춤을 감지하지 못함")
	}
	src.Stop()

	closed := fakeIpnc(t, func(c net.Conn, _ int) { c.Write(ipncPacket(nil, 0, 0)) })
	src = NewIpncSource(IpncConfig{Addr: closed})
	if err := src.Start(func([]float32, float64) {}); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-src.Err():
		if !strings.Contains(err.Error(), "끊김") {
			t.Fatalf("끊김 오류: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("끊김을 감지하지 못함")
	}
	src.Stop()
}

// 접속할 곳이 없으면 Start가 error(RunInput이 backoff 재시도).
func TestIpncSourceDialFail(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ln.Addr().String()
	ln.Close()
	if err := NewIpncSource(IpncConfig{Addr: addr, DialTimeout: 500 * time.Millisecond}).Start(func([]float32, float64) {}); err == nil {
		t.Fatal("접속 실패인데 error 없음")
	}
}

// 재접속(Stop→Start)해도 stream_ts가 이어진다(GD-028).
func TestIpncSourceReconnectKeepsTimeline(t *testing.T) {
	addr := fakeIpnc(t, func(c net.Conn, _ int) {
		c.Write(ipncPacket(nil, 0, 0))
		for p := 0; p < 5; p++ {
			c.Write(ipncPacket(make([]byte, 800), 8000, 8))
		}
		time.Sleep(time.Second)
	})
	src := NewIpncSource(IpncConfig{Addr: addr})
	var col collector
	for round := 0; round < 2; round++ {
		before := col.samples()
		if err := src.Start(col.onBlock); err != nil {
			t.Fatal(err)
		}
		waitFor(t, func() bool { return col.samples() >= before+7000 })
		src.Stop()
	}
	col.mu.Lock()
	defer col.mu.Unlock()
	for i := 1; i < len(col.ts); i++ {
		if col.ts[i] <= col.ts[i-1] {
			t.Fatalf("재접속 후 stream_ts 역행: %v → %v", col.ts[i-1], col.ts[i])
		}
	}
}
