package audio

import (
	"encoding/binary"
	"math"
	"os"
)

// EncodeWAVMono는 mono float32([-1,1]) 샘플을 표준 PCM16 LE WAV 바이트로 인코딩한다(GD-035).
// ParseWAVMono와 정확히 round-trip 된다(리더는 int16 → v/32768). KWS 친화 포맷.
//
// float32→int16 변환: clamp(x,-1,1)·32768 → math.Round → int16(포화 [-32768,32767]).
// x가 int16 격자(k/32768)면 무손실 round-trip, 그 밖의 값은 양자화 오차 ≤ 1/32768.
func EncodeWAVMono(samples []float32, sampleRate int) []byte {
	const (
		numChannels    = 1
		bitsPerSample  = 16
		bytesPerSample = bitsPerSample / 8
	)
	dataLen := len(samples) * bytesPerSample
	byteRate := sampleRate * numChannels * bytesPerSample
	blockAlign := numChannels * bytesPerSample

	buf := make([]byte, 0, 44+dataLen)
	buf = append(buf, "RIFF"...)
	buf = appendU32(buf, uint32(36+dataLen)) // ChunkSize = 36 + Subchunk2Size
	buf = append(buf, "WAVE"...)

	// fmt 서브청크(16바이트, PCM).
	buf = append(buf, "fmt "...)
	buf = appendU32(buf, 16)
	buf = appendU16(buf, 1) // AudioFormat = 1 (PCM)
	buf = appendU16(buf, numChannels)
	buf = appendU32(buf, uint32(sampleRate))
	buf = appendU32(buf, uint32(byteRate))
	buf = appendU16(buf, uint16(blockAlign))
	buf = appendU16(buf, bitsPerSample)

	// data 서브청크.
	buf = append(buf, "data"...)
	buf = appendU32(buf, uint32(dataLen))
	for _, x := range samples {
		buf = appendU16(buf, uint16(floatToInt16(x)))
	}
	return buf
}

// WriteWAVMono는 mono float32 샘플을 PCM16 WAV 파일로 쓴다(비원자적; 원자적 저장은 segment 스테이지).
func WriteWAVMono(path string, samples []float32, sampleRate int) error {
	return os.WriteFile(path, EncodeWAVMono(samples, sampleRate), 0o644)
}

// floatToInt16은 float32([-1,1])를 포화·반올림해 int16으로 변환한다(ParseWAVMono의 역).
func floatToInt16(x float32) int16 {
	v := math.Round(float64(x) * 32768.0)
	if v > 32767 {
		return 32767
	}
	if v < -32768 {
		return -32768
	}
	return int16(v)
}

func appendU16(b []byte, v uint16) []byte {
	return binary.LittleEndian.AppendUint16(b, v)
}

func appendU32(b []byte, v uint32) []byte {
	return binary.LittleEndian.AppendUint32(b, v)
}
