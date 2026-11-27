// Package msg — 메시지 스키마/정규화(DEC-003: type·schema_version·stream_ts, snake_case JSON).
// 대응: Python acu_sed/messages.py, types.py.
//
// 실제 발행 타입 기준(python_dev_status §6): messages.py 정의와 달리
// severity_change는 repeat_categories를 포함하고, yamnet_scores는 정의엔 없지만 발행된다.
// event는 생산자가 없어(미구현) 제외한다. segment_cmd는 Python 원본엔 생산자가 없었지만(GD-030),
// 스키마(segment_type 필드로 envelope의 type과 충돌 회피)는 그대로 이식해 Go Speech FSM(GD-031)이 생산한다.
package msg

import (
	"encoding/json"
	"fmt"
)

// SchemaVersionV1은 현재 스키마 버전이다(DEC-003).
const SchemaVersionV1 = 1

// Message는 발행 가능한 메시지의 마커 인터페이스다.
// 모든 메시지 타입은 Base를 임베딩하므로 자동으로 이 인터페이스를 충족한다.
// 여러 타입을 담는 큐(event_output/asr 등)의 원소 타입으로 쓴다.
type Message interface{ isMessage() }

func (Base) isMessage() {}

// Base는 모든 메시지 공통 필드다(임베딩).
type Base struct {
	Type          string  `json:"type"`
	SchemaVersion int     `json:"schema_version"`
	StreamTs      float64 `json:"stream_ts"`
}

// normalize는 공통 필드를 "없을 때만" 채운다(Python set_if_absent = 호출자 값 우선).
// 주의: StreamTs는 0.0을 "없음"으로 본다(typed struct 한계). 실제 발행 경로는 생성자가 stream_ts를
// 명시로 넘기고, 발행 시각이 0.0인 경우는 스트림 시작 프레임뿐이라 사실상 무해하다.
func (b *Base) normalize(msgType string, streamTs float64) {
	if b.Type == "" {
		b.Type = msgType
	}
	if b.SchemaVersion == 0 {
		b.SchemaVersion = SchemaVersionV1
	}
	if b.StreamTs == 0 {
		b.StreamTs = streamTs
	}
}

// SedScore는 sed_score 메시지다(sed_thread 발행).
type SedScore struct {
	Base
	WindowStartTs float64            `json:"window_start_ts"`
	WindowEndTs   float64            `json:"window_end_ts"`
	Peak          float64            `json:"peak"`
	Rms           float64            `json:"rms"`
	PeakDbfs      float64            `json:"peak_dbfs"`
	RmsDbfs       float64            `json:"rms_dbfs"`
	ClassScores   map[string]float64 `json:"class_scores"`
	LagS          float64            `json:"lag_s"`
}

// NewSedScore는 공통 필드를 정규화한 sed_score를 반환한다(호출자가 채운 필드는 보존).
func NewSedScore(streamTs float64, m SedScore) SedScore {
	m.normalize("sed_score", streamTs)
	return m
}

// ClassEvent는 class_event 메시지다(종류별 FSM 전이).
type ClassEvent struct {
	Base
	Label         string  `json:"label"`
	Category      string  `json:"category"`
	PrevState     string  `json:"prev_state"`
	NewState      string  `json:"new_state"`
	SmoothedScore float64 `json:"smoothed_score"`
	RawScore      float64 `json:"raw_score"`
}

// NewClassEvent는 정규화한 class_event를 반환한다.
func NewClassEvent(streamTs float64, m ClassEvent) ClassEvent {
	m.normalize("class_event", streamTs)
	return m
}

// SeverityChange는 severity_change 메시지다.
// 실제 발행 기준으로 repeat_categories를 포함한다(messages.py 정의엔 없음, §6).
type SeverityChange struct {
	Base
	PrevLevel        string            `json:"prev_level"`
	NewLevel         string            `json:"new_level"`
	AggregateScore   float64           `json:"aggregate_score"`
	ActiveCategories map[string]string `json:"active_categories"`
	RepeatCategories map[string]bool   `json:"repeat_categories"`
}

// NewSeverityChange는 정규화한 severity_change를 반환한다.
func NewSeverityChange(streamTs float64, m SeverityChange) SeverityChange {
	m.normalize("severity_change", streamTs)
	return m
}

// SeverityStatus는 severity_status 메시지다(프레임 단위 스냅샷).
type SeverityStatus struct {
	Base
	Level            string            `json:"level"`
	AggregateScore   float64           `json:"aggregate_score"`
	ActiveCategories map[string]string `json:"active_categories"`
}

// NewSeverityStatus는 정규화한 severity_status를 반환한다.
func NewSeverityStatus(streamTs float64, m SeverityStatus) SeverityStatus {
	m.normalize("severity_status", streamTs)
	return m
}

// YamnetScore는 (label, score) 쌍이다. JSON은 Python 발행 형태 그대로 2원소 배열 ["label", score].
type YamnetScore struct {
	Label string
	Score float64
}

// MarshalJSON은 ["label", score] 배열로 직렬화한다(Python tuple 대응).
func (s YamnetScore) MarshalJSON() ([]byte, error) {
	return json.Marshal([2]any{s.Label, s.Score})
}

// UnmarshalJSON은 ["label", score] 배열을 파싱한다.
func (s *YamnetScore) UnmarshalJSON(b []byte) error {
	var arr []json.RawMessage
	if err := json.Unmarshal(b, &arr); err != nil {
		return err
	}
	if len(arr) != 2 {
		return fmt.Errorf("msg: YamnetScore expects [label, score], got %d elements", len(arr))
	}
	if err := json.Unmarshal(arr[0], &s.Label); err != nil {
		return err
	}
	return json.Unmarshal(arr[1], &s.Score)
}

// YamnetScores는 yamnet_scores 메시지다(매 프레임 raw score 상위 8, score 내림차순).
// messages.py에 스키마 미정의(§6)라 실제 발행(top_scores 리스트) 기준으로 정의한다.
type YamnetScores struct {
	Base
	TopScores []YamnetScore `json:"top_scores"`
}

// NewYamnetScores는 정규화한 yamnet_scores를 반환한다.
func NewYamnetScores(streamTs float64, m YamnetScores) YamnetScores {
	m.normalize("yamnet_scores", streamTs)
	return m
}

// AsrResult는 asr_result 메시지다.
type AsrResult struct {
	Base
	Text           string  `json:"text"`
	Language       string  `json:"language"`
	Confidence     float64 `json:"confidence"`
	SegmentStartTs float64 `json:"segment_start_ts"`
	SegmentEndTs   float64 `json:"segment_end_ts"`
	DurationS      float64 `json:"duration_s"`
}

// NewAsrResult는 정규화한 asr_result를 반환한다.
func NewAsrResult(streamTs float64, m AsrResult) AsrResult {
	m.normalize("asr_result", streamTs)
	return m
}

// SegmentCmd는 segment_cmd 메시지다(Speech FSM 발행, GD-030/GD-031).
// SegmentType은 Python messages.py SegmentCmd 정의를 그대로 따른다 — payload의 세그먼트 종류를
// "type"이 아닌 "segment_type"으로 둬 envelope 공통 필드 Base.Type과의 충돌을 피한다.
// Reason/Meta는 Python 쪽 정의(TypedDict total=False)와 스키마 parity를 위해 존재하되 현재
// Speech FSM 스테이지는 채우지 않는다(옵션 필드, omitempty).
type SegmentCmd struct {
	Base
	SegmentType string         `json:"segment_type"` // 예: "speech"
	StartTs     float64        `json:"start_ts"`
	EndTs       float64        `json:"end_ts"`
	Reason      string         `json:"reason,omitempty"`
	Meta        map[string]any `json:"meta,omitempty"`
}

// NewSegmentCmd는 정규화한 segment_cmd를 반환한다.
func NewSegmentCmd(streamTs float64, m SegmentCmd) SegmentCmd {
	m.normalize("segment_cmd", streamTs)
	return m
}

// SystemEvent는 system_event 메시지다(rt.SystemEvent의 JSON 발행 형태).
type SystemEvent struct {
	Base
	Kind   string         `json:"kind"`
	Detail map[string]any `json:"detail"`
}

// NewSystemEvent는 정규화한 system_event를 반환한다.
func NewSystemEvent(streamTs float64, m SystemEvent) SystemEvent {
	m.normalize("system_event", streamTs)
	return m
}
