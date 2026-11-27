// Package compass는 CPRO CCTV 카메라 플러그인 SDK(Compass, libcompass 1.3)를 AcuSed에 잇는다(GD-099).
//
// 지금은 compass_audio(마이크 PCM) 입력만 있다. 카메라 앱(ipnc)이 마이크를 독점하고, 플러그인에는 요청한
// 속도(8k·16k·48k)의 PCM16을 100 ms 청크로 나눠 준다. 엔진 고정 형식(16 kHz mono)과 같은 16k를 요청하면
// 리샘플 없이 그대로 들어간다.
//
// 구성:
//   - compass.go(이 파일), stream.go, source.go: 순수 Go — 청크 → 16k mono float32, GAP 무음 채움,
//     generation 변경 리셋, stall 감지, REFUSED 대체. 보드 없이 가짜 client로 시험한다.
//   - client_cgo.go(-tags compass, cgo): libcompass 호출만 하는 얇은 연결부. 청크를 Go 메모리로 복사하고
//     바로 release한다.
//   - client_stub.go(태그 없음): compass를 열면 "빌드에 없다" 오류. 태그 없는 빌드가 CGO 없이 통과하게.
//
// 헤더는 include/(SDK v1.3.0 원본 그대로), 라이브러리 libcompass.so.1은 platforms/ambarella/assets/lib/
// (git 제외, ASSETS.md). 실행 파일은 rpath로 같은 묶음의 lib을 찾는다(build.sh).
package compass

import "fmt"

// compass.h · compass_audio.h의 값(libcompass 1.3.0). 순수 Go 쪽(시험 포함)이 C 없이 쓰도록 옮겨 둔다.
// client_cgo.go의 컴파일 시 검사가 헤더 값과 같은지 확인한다.
const (
	codeOK           = 0
	codeInval        = -1
	codeNoMem        = -2
	codeTimeout      = -3
	codeNotConnected = -4
	codeSuspended    = -5
	codeStale        = -6
	codeSize         = -7
	codeVersion      = -8
	codeSystem       = -9
	codeBusy         = -10
	codeNotSupported = -11
	codeFull         = -12
	codeRefused      = -13
	codeLimit        = -14

	kindPCM = 0x1 // COMPASS_AUDIO_PCM: S16LE interleaved

	monoOff  = 0 // COMPASS_AUDIO_MONO_OFF
	monoLeft = 1 // COMPASS_AUDIO_MONO_LEFT
	monoMix  = 2 // COMPASS_AUDIO_MONO_MIX

	flagGap = 0x1 // COMPASS_AUDIO_GAP

	queueMax = 256 // COMPASS_AUDIO_QUEUE_MAX
)

// Error는 libcompass가 돌려준 COMPASS_E_* 코드다.
type Error struct {
	Code int
	Msg  string // compass_strerror(cgo) 또는 아래 이름
}

func (e *Error) Error() string { return fmt.Sprintf("compass: %s (%d)", e.Msg, e.Code) }

// codeError는 코드로 Error를 만든다(cgo 쪽은 compass_strerror 문구를 쓴다).
func codeError(code int) *Error { return &Error{Code: code, Msg: codeName(code)} }

func codeName(code int) string {
	switch code {
	case codeInval:
		return "invalid argument"
	case codeNoMem:
		return "out of memory"
	case codeTimeout:
		return "timeout"
	case codeNotConnected:
		return "ipnc not connected"
	case codeSuspended:
		return "capture suspended"
	case codeStale:
		return "stale"
	case codeSize:
		return "buffer too small"
	case codeVersion:
		return "incompatible ipnc protocol version"
	case codeSystem:
		return "system error"
	case codeBusy:
		return "busy"
	case codeNotSupported:
		return "not supported by this ipnc"
	case codeFull:
		return "too many audio handles (16 for all plug-ins)"
	case codeRefused:
		return "refused by ipnc"
	case codeLimit:
		return "limit exceeded"
	default:
		return "unknown error"
	}
}

// errCode는 err가 Error면 코드를, 아니면 codeSystem을 준다.
func errCode(err error) int {
	if e, ok := err.(*Error); ok {
		return e.Code
	}
	return codeSystem
}

// openOpts는 compass_audio_open에 넘기는 값이다(PCM만 받는다).
type openOpts struct {
	name  string // ipnc 로그에 보이는 플러그인 이름
	rate  int    // 0 = 카메라 캡처 속도
	mono  int    // monoOff | monoLeft | monoMix
	queue int    // 0 = SDK 기본(32)
}

// chunk는 PCM 청크 하나다. pcm은 client가 Go 메모리로 복사한 interleaved S16LE(frames*channels).
type chunk struct {
	pcm        []int16
	frames     int
	rate       int
	channels   int
	seq        uint32 // ipnc가 낸 청크 번호(건너뛰면 그만큼 빠졌다)
	flags      uint32 // flagGap
	generation uint32 // 캡처가 다시 시작되면 바뀐다(카메라 오디오 설정 변경)
	tsMonoNs   uint64 // 첫 샘플의 CLOCK_MONOTONIC(ipnc 시계)
}

// info는 compass_audio_get_info의 필요한 부분이다(로그용).
type info struct {
	deviceRate int    // 카메라 캡처 속도(0 = 아직 모름)
	sampleRate int    // 이 핸들이 받는 속도
	rates      uint32 // 카메라가 주는 속도 비트: 0x1 8k · 0x2 16k · 0x4 48k
	input      int    // 1 DMIC · 2 아날로그 마이크 · 3 라인
	connErr    int    // 연결이 끊긴 이유(0 = 연결됨)
}

// client는 compass_audio 핸들 하나다. 한 goroutine(Source의 루프)만 쓰고, close 뒤에는 부르지 않는다.
type client interface {
	// acquire는 다음 청크를 기다린다(timeoutMs). 받으면 pcm을 buf에 복사(필요하면 키움)하고 바로
	// release한 뒤 돌려준다. 못 받으면 *Error(timeout·suspended·연결 오류).
	acquire(timeoutMs int, buf []int16) (chunk, error)
	info() (info, error)
	close()
}

// opener는 핸들을 연다(비차단 — 연결은 라이브러리가 뒤에서 한다). 시험은 가짜를 넣는다.
type opener func(o openOpts) (client, error)

func inputName(in int) string {
	switch in {
	case 1:
		return "DMIC"
	case 2:
		return "analog mic"
	case 3:
		return "line in"
	default:
		return "unknown"
	}
}

func ratesString(r uint32) string {
	s := ""
	for _, x := range []struct {
		bit  uint32
		name string
	}{{0x1, "8k"}, {0x2, "16k"}, {0x4, "48k"}} {
		if r&x.bit != 0 {
			if s != "" {
				s += ","
			}
			s += x.name
		}
	}
	if s == "" {
		return "?"
	}
	return s
}
