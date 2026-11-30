package audio

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"sync"
)

// Source는 오디오 입력 소스 추상화다(대응: audio_source.py AudioSource).
// Start는 onBlock으로 (pcm mono float32, stream_ts) 블록을 전달하고 즉시 반환한다(비차단).
// Stop은 전달을 멈춘다. onBlock은 빠르고 non-blocking이어야 한다.
type Source interface {
	Start(onBlock func(pcm []float32, ts float64)) error
	Stop() error
}

// ErrSource는 Start() 성공 이후에도 비동기로 실패할 수 있는 소스를 위한 선택적 확장이다
// (예: 캡처 도중 USB 마이크 분리, GD-027). 소스가 이를 구현하면 RunInput은 실행 중에도
// Err() 채널을 함께 select해, 전달된 오류를 Start() 실패와 **동일한 경로**(AUDIO_ERROR·
// backoff·Start() 재호출로 reopen)로 흡수한다. 구현하지 않는 소스(FileSource 등)는
// 기존과 동일하게 ctx 취소까지만 실행된다.
type ErrSource interface {
	Source
	// Err는 현재 Start() 세션에 대한 채널을 반환한다. 소스가 스스로(Stop() 호출이 아니게)
	// 멈추면 채널로 오류를 최대 1회 전달한다. Start()가 성공할 때마다 새 채널이어야 한다.
	Err() <-chan error
}

// FileSource는 WAV 리플레이 소스다(순수 Go, 결정적 — 테스트/개발 주력).
// 캡처 경계에서 downmix(→mono) + dtype(int16/float32→float32 [-1,1]) 적응을 마친
// mono 샘플을 blockSize 청크로 전달한다. stream_ts는 누적 샘플수/sr(샘플카운트 기반, 결정적).
type FileSource struct {
	samples    []float32 // mono float32 [-1,1]
	sampleRate int
	blockSize  int

	mu      sync.Mutex
	started bool
	stop    chan struct{}
	done    chan struct{}
}

// NewFileSource는 이미 mono float32로 적응된 샘플로 FileSource를 만든다(테스트/직접 조립용).
func NewFileSource(monoSamples []float32, sampleRate, blockSize int) *FileSource {
	if blockSize <= 0 {
		blockSize = 1024
	}
	return &FileSource{samples: monoSamples, sampleRate: sampleRate, blockSize: blockSize}
}

// DurationSeconds는 소스 오디오 길이(초)다.
// FileSource는 realtime 페이싱이 없어 즉시 전달하므로, RingBuffer 용량이 이보다 작으면
// 링이 overwrite되어 SED가 뒤처져 resync·윈도우 스킵이 생긴다(파일 리플레이는 ring>=길이 권장).
func (s *FileSource) DurationSeconds() float64 {
	if s.sampleRate <= 0 {
		return 0
	}
	return float64(len(s.samples)) / float64(s.sampleRate)
}

// NewFileSourceFromWAV는 WAV를 파싱·적응(downmix/dtype/resample)해 FileSource를 만든다.
// sr이 targetSampleRate와 달라도 캡처 경계 적응기(Adapter)를 경유해 16k mono로 변환한다
// (GD-068이 GD-019의 "일치 요구"를 supersede).
//
// **라이브와 같은 코드를 태운다**: 리샘플을 직접 호출하지 않고 `Adapter`(= LiveSource가 쓰는
// 바로 그 적응기)를 `Channels: 1`로 쓴다. ParseWAVMono가 이미 downmix를 마쳤으므로 downmixInto는
// 무비용 패스스루가 되고, 리샘플 경로는 라이브 캡처와 **동일 코드**가 된다.
// 이것이 이 배선의 핵심 목적이다 — 48k 파일 리플레이가 곧 라이브 리샘플러의 회귀 테스트가 된다
// (기존 골든은 전부 16k 입력이라 `ident` 패스스루로 빠져나가 리샘플러를 한 줄도 통과하지 않았다).
func NewFileSourceFromWAV(path string, targetSampleRate, blockSize int) (*FileSource, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	mono, sr, err := ParseWAVMono(raw)
	if err != nil {
		return nil, err
	}
	if sr == targetSampleRate {
		return NewFileSource(mono, sr, blockSize), nil
	}
	// 엔진 고정 포맷은 16k(GD-005). 적응 목적지가 그 외면 지원하지 않는다.
	if targetSampleRate != EngineSampleRate {
		return nil, fmt.Errorf("audio: WAV sample rate %d != target %d, and resample targets only %d Hz",
			sr, targetSampleRate, EngineSampleRate)
	}
	adapted, err := adaptToEngineRate(mono, sr, blockSize)
	if err != nil {
		return nil, err
	}
	return NewFileSource(adapted, EngineSampleRate, blockSize), nil
}

// adaptToEngineRate는 mono 샘플을 캡처 Adapter로 16k mono에 맞춘다.
// 라이브와 동일하게 **블록 단위 스트리밍**으로 밀어넣어(리샘플러 history 유지) 파일/라이브의
// 출력이 같은 상태 전이를 거치게 한다.
// LoadWAVEngine은 WAV를 엔진 포맷(16k mono float32)으로 읽는다 — FileSource와 같은 적응 경로(GD-068).
// 오프라인 도구(acu-sed-eval siren 등)가 파이프라인 없이 샘플만 필요할 때 쓴다.
func LoadWAVEngine(path string) ([]float32, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	mono, sr, err := ParseWAVMono(raw)
	if err != nil {
		return nil, err
	}
	if sr == EngineSampleRate {
		return mono, nil
	}
	return adaptToEngineRate(mono, sr, 1024)
}

func adaptToEngineRate(mono []float32, srcRate, blockSize int) ([]float32, error) {
	if srcRate <= 0 {
		return nil, fmt.Errorf("audio: invalid WAV sample rate %d", srcRate)
	}
	if blockSize <= 0 {
		blockSize = 1024
	}
	ad := NewCaptureAdapter(CaptureConfig{
		CaptureRateHz: srcRate,
		Channels:      1, // ParseWAVMono가 이미 downmix 완료
		Dtype:         "float32",
		BlockSize:     blockSize,
	})
	// 출력 길이 예상치로 1회 할당(비율 기반, 여유분 포함).
	out := make([]float32, 0, len(mono)*EngineSampleRate/srcRate+blockSize)
	for off := 0; off < len(mono); off += blockSize {
		end := off + blockSize
		if end > len(mono) {
			end = len(mono)
		}
		// ProcessFloat32는 재사용 버퍼를 돌려주므로 즉시 복사해 누적한다.
		out = append(out, ad.ProcessFloat32(mono[off:end])...)
	}
	return out, nil
}

// Start는 전달 goroutine을 띄우고 즉시 반환한다. EOF 또는 Stop에서 종료한다.
func (s *FileSource) Start(onBlock func(pcm []float32, ts float64)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started {
		return errors.New("audio: FileSource already started")
	}
	s.stop = make(chan struct{})
	s.done = make(chan struct{})
	s.started = true

	stop := s.stop
	done := s.done
	go func() {
		defer close(done)
		total := 0
		for off := 0; off < len(s.samples); off += s.blockSize {
			select {
			case <-stop:
				return
			default:
			}
			end := off + s.blockSize
			if end > len(s.samples) {
				end = len(s.samples)
			}
			block := s.samples[off:end]
			ts := float64(total) / float64(s.sampleRate) // 블록 첫 샘플의 stream_ts
			onBlock(block, ts)
			total += len(block)
		}
	}()
	return nil
}

// Stop은 전달을 멈추고 goroutine 종료를 기다린다.
func (s *FileSource) Stop() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.started {
		return nil
	}
	close(s.stop)
	<-s.done
	s.started = false
	return nil
}

// wavFormatExtensible은 WAVE_FORMAT_EXTENSIBLE(0xFFFE)이다.
// 실제 포맷은 fmt 청크 확장부의 SubFormat GUID 첫 2바이트에 들어 있다 — macOS/Windows 녹음
// 도구가 흔히 내보내는 형식이라, 이걸 모르면 실기 녹음을 **아예 읽지 못한다**(GD-073).
const wavFormatExtensible = 0xFFFE

// ParseWAVMono는 WAV 바이트를 파싱해 mono float32([-1,1])와 sample_rate를 반환한다.
// PCM int16/int32(format 1)과 IEEE float32(format 3, 32bit)를 지원하고, 다채널은 평균으로 downmix한다.
// WAVE_FORMAT_EXTENSIBLE은 SubFormat GUID를 읽어 위 포맷으로 환원한다.
func ParseWAVMono(data []byte) ([]float32, int, error) {
	if len(data) < 12 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		return nil, 0, errors.New("audio: not a RIFF/WAVE file")
	}

	var (
		audioFormat   uint16
		numChannels   uint16
		sampleRate    uint32
		bitsPerSample uint16
		haveFmt       bool
		dataBytes     []byte
	)

	pos := 12
	for pos+8 <= len(data) {
		id := string(data[pos : pos+4])
		size := int(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
		body := pos + 8
		if body+size > len(data) {
			size = len(data) - body // 방어: 잘린 파일
		}
		switch id {
		case "fmt ":
			if size < 16 {
				return nil, 0, errors.New("audio: fmt chunk too small")
			}
			audioFormat = binary.LittleEndian.Uint16(data[body : body+2])
			numChannels = binary.LittleEndian.Uint16(data[body+2 : body+4])
			sampleRate = binary.LittleEndian.Uint32(data[body+4 : body+8])
			bitsPerSample = binary.LittleEndian.Uint16(data[body+14 : body+16])
			// EXTENSIBLE이면 실제 포맷은 SubFormat GUID 첫 2바이트다(fmt 40바이트 이상).
			// 이걸 무시하고 bitsPerSample만 보면 **int32 PCM을 float32로 오독**한다.
			if audioFormat == wavFormatExtensible {
				if size < 40 {
					return nil, 0, errors.New("audio: WAVE_FORMAT_EXTENSIBLE인데 fmt 청크에 SubFormat이 없다")
				}
				audioFormat = binary.LittleEndian.Uint16(data[body+24 : body+26])
			}
			haveFmt = true
		case "data":
			dataBytes = data[body : body+size]
		}
		// 청크는 짝수 바이트 정렬(홀수면 패딩 1바이트).
		pos = body + size
		if size%2 == 1 {
			pos++
		}
	}

	if !haveFmt {
		return nil, 0, errors.New("audio: missing fmt chunk")
	}
	if dataBytes == nil {
		return nil, 0, errors.New("audio: missing data chunk")
	}
	if numChannels == 0 {
		return nil, 0, errors.New("audio: zero channels")
	}

	ch := int(numChannels)
	mono, err := decodeAndDownmix(audioFormat, bitsPerSample, ch, dataBytes)
	if err != nil {
		return nil, 0, err
	}
	return mono, int(sampleRate), nil
}

// decodeAndDownmix는 raw data를 프레임별 채널 평균(float32 mono [-1,1])으로 변환한다.
func decodeAndDownmix(audioFormat, bitsPerSample uint16, channels int, data []byte) ([]float32, error) {
	switch {
	case audioFormat == 1 && bitsPerSample == 16:
		bytesPerFrame := 2 * channels
		frames := len(data) / bytesPerFrame
		out := make([]float32, frames)
		for f := 0; f < frames; f++ {
			var sum float32
			base := f * bytesPerFrame
			for c := 0; c < channels; c++ {
				v := int16(binary.LittleEndian.Uint16(data[base+2*c : base+2*c+2]))
				sum += float32(v) / 32768.0
			}
			out[f] = sum / float32(channels)
		}
		return out, nil
	case audioFormat == 1 && bitsPerSample == 32:
		// int32 PCM. macOS 녹음 도구가 EXTENSIBLE + SubFormat=PCM + 32bit로 자주 내보낸다.
		bytesPerFrame := 4 * channels
		frames := len(data) / bytesPerFrame
		out := make([]float32, frames)
		const scale = 1.0 / 2147483648.0 // 2^31
		for f := 0; f < frames; f++ {
			var sum float64
			base := f * bytesPerFrame
			for c := 0; c < channels; c++ {
				v := int32(binary.LittleEndian.Uint32(data[base+4*c : base+4*c+4]))
				sum += float64(v) * scale
			}
			out[f] = float32(sum / float64(channels))
		}
		return out, nil
	case audioFormat == 3 && bitsPerSample == 32:
		bytesPerFrame := 4 * channels
		frames := len(data) / bytesPerFrame
		out := make([]float32, frames)
		for f := 0; f < frames; f++ {
			var sum float32
			base := f * bytesPerFrame
			for c := 0; c < channels; c++ {
				bits := binary.LittleEndian.Uint32(data[base+4*c : base+4*c+4])
				sum += math.Float32frombits(bits)
			}
			out[f] = sum / float32(channels)
		}
		return out, nil
	default:
		return nil, fmt.Errorf("audio: unsupported WAV format=%d bits=%d (want PCM16 or float32)", audioFormat, bitsPerSample)
	}
}

// RawChunk는 입력 장치·SDK가 준 **변환 전** 오디오 한 덩어리다(게인·다운믹스·리샘플 전, 진단용).
// PCM은 interleaved S16LE(Frames*Channels)이고 콜백 동안만 유효하다 — 붙잡으려면 복사한다.
type RawChunk struct {
	PCM        []int16
	Frames     int
	Rate       int // Hz
	Channels   int
	Seq        uint32 // 장치·SDK가 매긴 청크 번호(건너뛰면 빠진 것)
	Flags      uint32 // 장치별 플래그(compass: 0x1 = GAP)
	Generation uint32 // 캡처가 다시 시작되면 바뀐다
	TsMonoNs   uint64 // 첫 샘플의 장치 쪽 CLOCK_MONOTONIC(없으면 0)
}

// RawTapper는 변환 전 원음을 엿볼 수 있는 Source다(예: Ambarella compass_audio). tap은 받기 goroutine에서
// 청크마다 불리므로 빨리 돌아와야 하고 블록하면 안 된다. nil이면 끈다. Start 전후 언제든 바꿀 수 있다.
type RawTapper interface {
	SetRawTap(tap func(RawChunk))
}
