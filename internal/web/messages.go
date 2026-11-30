// Package web은 브라우저 실시간 모니터다(신규 설계, 포팅 아님 — GD-083).
// 엔진이 이미 내보내는 메시지(class_event·severity_change·severity_status·yamnet_scores·asr_result)를
// JSON 그대로 WebSocket(/ws)으로 흘리고, 모니터 전용 보조 메시지 4종(hello·audio_level·asr_status·segment)을
// 더한다. 화면(HTML)은 바이너리에 내장한다. 순수 Go(CGO-free)라 기본 빌드에 들어간다.
//
// 실시간 보호(DEC-002와 같은 원칙): Publish는 절대 블록하지 않는다. 브라우저마다 bounded 큐를 두고
// 가득 차면 가장 오래된 프레임을 버린다(DROP_OLD). 느린/끊긴 브라우저가 엔진을 늦출 수 없다.
package web

import (
	"path/filepath"

	"github.com/acurisdev/acused/internal/msg"
	"github.com/acurisdev/acused/internal/segment"
)

// 모니터 전용 메시지 타입. 엔진 메시지와 같은 공통 필드(type/schema_version/stream_ts)를 쓴다.
const (
	TypeHello      = "hello"
	TypeAudioLevel = "audio_level"
	TypeAsrStatus  = "asr_status"
	TypeSegment    = "segment"
)

// Hello는 접속 직후 1회 보내는 장치 정보다. wall_ms와 stream_ts로 브라우저가 stream_ts를 벽시계로 환산한다.
type Hello struct {
	msg.Base
	Device string `json:"device"`
	Meta   string `json:"meta,omitempty"`
	WallMs int64  `json:"wall_ms"`
	// LiveAudio면 /audio에서 원음을 들을 수 있다(화면이 Play 버튼을 보인다, GD-101).
	LiveAudio bool `json:"live_audio,omitempty"`
}

// AudioLevel은 SED 창(0.96s)마다의 입력 음량이다(sed_score의 rms/peak dBFS만 추린 것).
type AudioLevel struct {
	msg.Base
	RmsDbfs  float64 `json:"rms_dbfs"`
	PeakDbfs float64 `json:"peak_dbfs"`
}

// AsrStatus는 ASR 상태 전이(IDLE/COLLECTING/PREPROCESSING/PROCESSING)다(GD-067 OnStatus 훅).
type AsrStatus struct {
	msg.Base
	State       string  `json:"state"`
	SegStartTs  float64 `json:"seg_start_ts"`
	SegLatestTs float64 `json:"seg_latest_ts"`
}

// Segment는 Speech FSM이 잘라 저장한 발화 WAV 알림이다. AudioURL은 오디오 제공이 켜졌을 때만 채운다.
type Segment struct {
	msg.Base
	File      string  `json:"file"`
	AudioURL  string  `json:"audio_url,omitempty"`
	StartTs   float64 `json:"start_ts"`
	EndTs     float64 `json:"end_ts"`
	DurationS float64 `json:"duration_s"`
}

func base(typ string, streamTs float64) msg.Base {
	return msg.Base{Type: typ, SchemaVersion: msg.SchemaVersionV1, StreamTs: streamTs}
}

// NewAudioLevel은 sed_score에서 음량만 추린다. stream_ts는 sed_score와 같다.
func NewAudioLevel(sc msg.SedScore) AudioLevel {
	return AudioLevel{Base: base(TypeAudioLevel, sc.StreamTs), RmsDbfs: sc.RmsDbfs, PeakDbfs: sc.PeakDbfs}
}

// NewAsrStatus는 ASR 상태 전이를 메시지로 만든다. stream_ts는 수집 구간의 최신 시각이다.
func NewAsrStatus(state string, segStartTs, segLatestTs float64) AsrStatus {
	return AsrStatus{Base: base(TypeAsrStatus, segLatestTs), State: state, SegStartTs: segStartTs, SegLatestTs: segLatestTs}
}

// NewSegment는 세그먼트 파일 알림을 메시지로 만든다. serveAudio면 /segments/<file> 경로를 싣는다.
func NewSegment(f segment.SegmentFile, serveAudio bool) Segment {
	name := filepath.Base(f.Path)
	s := Segment{Base: base(TypeSegment, f.EndTs), File: name, StartTs: f.StartTs, EndTs: f.EndTs, DurationS: f.DurationS}
	if serveAudio {
		s.AudioURL = "/segments/" + name
	}
	return s
}
