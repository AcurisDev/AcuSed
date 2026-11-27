//go:build compass && cgo

package compass

// libcompass(compass_audio) 연결부 — C를 부르는 곳은 여기뿐이다. 청크는 Go 메모리로 복사하고 바로 release한다
// (C 메모리를 Go가 붙잡지 않는다). 콜백 없음: Go가 acquire로 꺼내 가는 방식이라 C → Go 호출이 없다.
// 라이브러리 스레드는 모든 시그널을 막는다(compass.h) → Go 런타임의 SIGTERM 처리와 부딪히지 않는다.
//
// 링크: platforms/ambarella/assets/lib/libcompass.so(.1) — git 제외 자산(ASSETS.md). 실행 시 위치는 rpath(build.sh).

/*
#cgo CFLAGS: -I${SRCDIR}/include
#cgo LDFLAGS: -L${SRCDIR}/../assets/lib -lcompass
#include <stdlib.h>
#include <string.h>
#include "compass_audio.h"

// 헤더 값과 compass.go의 Go 상수가 같은지 컴파일 때 확인한다(다르면 배열 크기가 음수가 되어 빌드 실패).
#define ACU_CHECK(name, cond) typedef char acu_check_##name[(cond) ? 1 : -1]
ACU_CHECK(timeout, COMPASS_E_TIMEOUT == -3);
ACU_CHECK(not_connected, COMPASS_E_NOT_CONNECTED == -4);
ACU_CHECK(suspended, COMPASS_E_SUSPENDED == -5);
ACU_CHECK(version, COMPASS_E_VERSION == -8);
ACU_CHECK(full, COMPASS_E_FULL == -12);
ACU_CHECK(refused, COMPASS_E_REFUSED == -13);
ACU_CHECK(pcm, COMPASS_AUDIO_PCM == 0x1);
ACU_CHECK(mono_left, COMPASS_AUDIO_MONO_LEFT == 1);
ACU_CHECK(mono_mix, COMPASS_AUDIO_MONO_MIX == 2);
ACU_CHECK(gap, COMPASS_AUDIO_GAP == 0x1);
ACU_CHECK(queue_max, COMPASS_AUDIO_QUEUE_MAX == 256);

static int acu_audio_open(compass_audio_t **out, const char *name, uint32_t rate, uint32_t mono, uint32_t queue) {
	compass_audio_opts_t o;
	memset(&o, 0, sizeof(o));
	o.struct_size = sizeof(o);
	o.name = name;
	o.want = COMPASS_AUDIO_PCM;
	o.sample_rate = rate;
	o.source = 0;
	o.queue = queue;
	o.mono = mono;
	return compass_audio_open(out, &o);
}

static int acu_audio_acquire(compass_audio_t *a, compass_audio_frame_t *f, int timeout_ms) {
	memset(f, 0, sizeof(*f));
	f->struct_size = sizeof(*f);
	return compass_audio_acquire(a, f, timeout_ms);
}

static int acu_audio_info(compass_audio_t *a, compass_audio_info_t *in) {
	memset(in, 0, sizeof(*in));
	in->struct_size = sizeof(*in);
	return compass_audio_get_info(a, in);
}
*/
import "C"

import "unsafe"

type cClient struct {
	h    *C.compass_audio_t
	name *C.char // open 동안 라이브러리가 들고 있을 수 있어 close 뒤에 푼다
}

func openClient(o openOpts) (client, error) {
	name := C.CString(o.name)
	var h *C.compass_audio_t
	if rc := C.acu_audio_open(&h, name, C.uint32_t(o.rate), C.uint32_t(o.mono), C.uint32_t(o.queue)); rc != C.COMPASS_OK {
		C.free(unsafe.Pointer(name))
		return nil, cError(rc)
	}
	return &cClient{h: h, name: name}, nil
}

func cError(rc C.int) *Error {
	return &Error{Code: int(rc), Msg: C.GoString(C.compass_strerror(rc))}
}

func (c *cClient) acquire(timeoutMs int, buf []int16) (chunk, error) {
	var f C.compass_audio_frame_t
	if rc := C.acu_audio_acquire(c.h, &f, C.int(timeoutMs)); rc != C.COMPASS_OK {
		return chunk{}, cError(rc)
	}
	defer C.compass_audio_release(c.h, &f)
	if f.kind != C.COMPASS_AUDIO_PCM || f.channels == 0 {
		return chunk{}, &Error{Code: codeSystem, Msg: "PCM이 아닌 청크"}
	}
	n := int(f.size) / 2 // S16LE
	if want := int(f.frames) * int(f.channels); want < n {
		n = want
	}
	if cap(buf) < n {
		buf = make([]int16, n)
	}
	buf = buf[:n]
	if n > 0 {
		copy(buf, unsafe.Slice((*int16)(unsafe.Pointer(f.data)), n))
	}
	return chunk{
		pcm:        buf,
		frames:     n / int(f.channels),
		rate:       int(f.sample_rate),
		channels:   int(f.channels),
		seq:        uint32(f.seq),
		flags:      uint32(f.flags),
		generation: uint32(f.generation),
		tsMonoNs:   uint64(f.ts_mono_ns),
	}, nil
}

func (c *cClient) info() (info, error) {
	var in C.compass_audio_info_t
	if rc := C.acu_audio_info(c.h, &in); rc != C.COMPASS_OK {
		return info{}, cError(rc)
	}
	return info{
		deviceRate: int(in.device_rate),
		sampleRate: int(in.sample_rate),
		rates:      uint32(in.rates),
		input:      int(in.input),
		connErr:    int(in.conn_error),
	}, nil
}

func (c *cClient) close() {
	C.compass_audio_close(c.h)
	C.free(unsafe.Pointer(c.name))
	c.h, c.name = nil, nil
}
