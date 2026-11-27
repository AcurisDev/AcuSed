package audio

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"os"
	"sync"
)

// StreamWAVWriter는 mono float32 블록을 PCM16 WAV 파일로 **스트리밍** 기록한다(017/GD-074).
//
// `EncodeWAVMono`는 전체 샘플을 한 번에 인코딩하므로 길이가 미리 정해진 세그먼트용이다.
// 라이브 캡처 덤프는 언제 끝날지 모르므로(사용자가 Ctrl-C 할 때까지), 헤더를 placeholder로
// 먼저 쓰고 데이터를 append한 뒤 **Close에서 크기 필드를 되짚어 채운다**.
type StreamWAVWriter struct {
	mu         sync.Mutex
	f          *os.File
	bw         *bufio.Writer
	sampleRate int
	samples    int64
	closed     bool
	scratch    []byte
}

const wavHeaderBytes = 44

// NewStreamWAVWriter는 path에 WAV 파일을 만들고 헤더 자리를 잡아 둔다(mono PCM16).
func NewStreamWAVWriter(path string, sampleRate int) (*StreamWAVWriter, error) {
	if sampleRate <= 0 {
		return nil, fmt.Errorf("audio: invalid sample rate %d", sampleRate)
	}
	f, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	w := &StreamWAVWriter{f: f, bw: bufio.NewWriterSize(f, 64*1024), sampleRate: sampleRate}
	// 크기 필드는 0으로 두고 Close에서 되짚는다.
	if _, err := w.bw.Write(EncodeWAVMono(nil, sampleRate)); err != nil {
		f.Close()
		return nil, err
	}
	return w, nil
}

// Write는 mono float32 블록을 append한다. 캡처 콜백에서 호출되므로 bufio로 완충한다.
func (w *StreamWAVWriter) Write(samples []float32) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return nil // 종료 후 도착한 블록은 조용히 버린다(캡처 goroutine이 아직 살아 있을 수 있다)
	}
	w.scratch = w.scratch[:0]
	for _, x := range samples {
		w.scratch = binary.LittleEndian.AppendUint16(w.scratch, uint16(floatToInt16(x)))
	}
	if _, err := w.bw.Write(w.scratch); err != nil {
		return err
	}
	w.samples += int64(len(samples))
	return nil
}

// Samples는 지금까지 기록한 샘플 수다.
func (w *StreamWAVWriter) Samples() int64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.samples
}

// Close는 버퍼를 비우고 RIFF/data 크기 필드를 실제 길이로 채운 뒤 파일을 닫는다.
func (w *StreamWAVWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return nil
	}
	w.closed = true
	if err := w.bw.Flush(); err != nil {
		w.f.Close()
		return err
	}
	dataLen := uint32(w.samples * 2)
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], 36+dataLen)
	if _, err := w.f.WriteAt(b[:], 4); err != nil { // RIFF ChunkSize
		w.f.Close()
		return err
	}
	binary.LittleEndian.PutUint32(b[:], dataLen)
	if _, err := w.f.WriteAt(b[:], 40); err != nil { // data Subchunk2Size
		w.f.Close()
		return err
	}
	return w.f.Close()
}

// NewDumpSource는 Source를 감싸 **엔진에 전달되는 바로 그 블록**을 WAV로 남긴다(017/GD-074).
//
// **왜 이 지점인가**: 캡처 적응(디바이스 포맷 → 16k mono, GD-068) **이후**, RingBuffer에
// 들어가기 **직전**의 신호다. 즉 "detect가 실제로 본 소리"다 — 녹음 도구로 따로 딴 파일과
// 달리 AGC·다른 디바이스 설정이 끼어들 여지가 없어, 파일 경로와 라이브 경로를 직접 대조할 수 있다.
//
// **ErrSource 보존**: `RunInput`은 `src.(ErrSource)` 타입 단언으로 디바이스 중간 분리 복원을
// 켠다(GD-027/028). 그냥 감싸면 이 단언이 실패해 **복원 기능이 조용히 죽는다** — 그래서 내부
// 소스가 ErrSource면 그것도 구현하는 타입을 돌려준다.
func NewDumpSource(inner Source, w *StreamWAVWriter) Source {
	d := &dumpSource{inner: inner, w: w}
	if es, ok := inner.(ErrSource); ok {
		return &dumpErrSource{dumpSource: d, errSrc: es}
	}
	return d
}

type dumpSource struct {
	inner Source
	w     *StreamWAVWriter
}

func (d *dumpSource) Start(onBlock func(pcm []float32, ts float64)) error {
	return d.inner.Start(func(pcm []float32, ts float64) {
		// 덤프 실패는 캡처를 멈출 이유가 아니다(진단 보조) — 조용히 무시하고 전달을 계속한다.
		_ = d.w.Write(pcm)
		onBlock(pcm, ts)
	})
}

func (d *dumpSource) Stop() error { return d.inner.Stop() }

// dumpErrSource는 내부 소스의 Err()를 그대로 노출한다(GD-027 복원 경로 보존).
type dumpErrSource struct {
	*dumpSource
	errSrc ErrSource
}

func (d *dumpErrSource) Err() <-chan error { return d.errSrc.Err() }
