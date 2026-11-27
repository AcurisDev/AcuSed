package msg

import (
	"encoding/json"
	"strings"
	"testing"
)

// NewSedScore는 공통 필드를 채우고 snake_case JSON으로 라운드트립된다.
func TestSedScoreRoundtrip(t *testing.T) {
	sc := NewSedScore(1.44, SedScore{
		WindowStartTs: 0.48,
		WindowEndTs:   1.44,
		Peak:          0.5,
		Rms:           0.375,
		PeakDbfs:      -6.02,
		RmsDbfs:       -8.52,
		ClassScores:   map[string]float64{"Siren": 0.9},
		LagS:          0.1,
	})
	if sc.Type != "sed_score" || sc.SchemaVersion != SchemaVersionV1 || sc.StreamTs != 1.44 {
		t.Fatalf("common fields = %+v", sc.Base)
	}

	raw, err := json.Marshal(sc)
	if err != nil {
		t.Fatal(err)
	}
	// snake_case 태그 확인.
	for _, key := range []string{
		`"type":"sed_score"`, `"schema_version":1`, `"stream_ts":1.44`,
		`"window_start_ts":0.48`, `"window_end_ts":1.44`, `"class_scores"`, `"lag_s":0.1`,
	} {
		if !strings.Contains(string(raw), key) {
			t.Fatalf("json missing %q in %s", key, raw)
		}
	}

	var back SedScore
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if back.Type != sc.Type || back.WindowStartTs != sc.WindowStartTs ||
		back.ClassScores["Siren"] != 0.9 || back.LagS != 0.1 {
		t.Fatalf("roundtrip mismatch: %+v", back)
	}
}

// normalize는 "없을 때만" 채운다(호출자 값 우선). Python set_if_absent 대응.
func TestNormalizeSetIfAbsent(t *testing.T) {
	// 호출자가 Type/StreamTs를 미리 채운 경우 보존.
	pre := NewSedScore(9.0, SedScore{
		Base:        Base{Type: "custom", StreamTs: 5.0},
		ClassScores: map[string]float64{},
	})
	if pre.Type != "custom" {
		t.Fatalf("Type = %q, want custom (caller value preferred)", pre.Type)
	}
	if pre.StreamTs != 5.0 {
		t.Fatalf("StreamTs = %v, want 5.0 (caller value preferred)", pre.StreamTs)
	}
	if pre.SchemaVersion != 1 {
		t.Fatalf("SchemaVersion = %d, want 1 (filled)", pre.SchemaVersion)
	}

	// 미설정이면 채워진다.
	empty := NewSedScore(7.5, SedScore{})
	if empty.Type != "sed_score" || empty.SchemaVersion != 1 || empty.StreamTs != 7.5 {
		t.Fatalf("empty fill = %+v", empty.Base)
	}
}

// severity_change는 repeat_categories를 포함한다(§6 실제 발행 기준).
func TestSeverityChangeIncludesRepeatCategories(t *testing.T) {
	m := NewSeverityChange(2.0, SeverityChange{
		PrevLevel: "NORMAL", NewLevel: "WARNING", AggregateScore: 2.5,
		ActiveCategories: map[string]string{"siren": "ACTIVE"},
		RepeatCategories: map[string]bool{"siren": true},
	})
	raw, _ := json.Marshal(m)
	s := string(raw)
	if !strings.Contains(s, `"type":"severity_change"`) {
		t.Fatalf("type missing: %s", s)
	}
	if !strings.Contains(s, `"repeat_categories"`) || !strings.Contains(s, `"active_categories"`) {
		t.Fatalf("severity_change must include active_categories + repeat_categories: %s", s)
	}
}

// yamnet_scores의 top_scores는 [label, score] 배열로 직렬화/역직렬화된다(Python tuple 형태).
func TestYamnetScoresJSON(t *testing.T) {
	m := NewYamnetScores(0.48, YamnetScores{TopScores: []YamnetScore{{"Siren", 0.9}, {"Alarm", 0.5}}})
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"top_scores":[["Siren",0.9],["Alarm",0.5]]`) {
		t.Fatalf("json = %s", raw)
	}
	var back YamnetScores
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if len(back.TopScores) != 2 || back.TopScores[0].Label != "Siren" || back.TopScores[0].Score != 0.9 {
		t.Fatalf("roundtrip = %+v", back.TopScores)
	}
}

// 각 발행 타입의 type 문자열/스키마 확인.
func TestMessageTypesAndSchema(t *testing.T) {
	cases := []struct {
		typ string
		got Base
	}{
		{"class_event", NewClassEvent(1, ClassEvent{Label: "X"}).Base},
		{"severity_status", NewSeverityStatus(1, SeverityStatus{Level: "NORMAL"}).Base},
		{"yamnet_scores", NewYamnetScores(1, YamnetScores{TopScores: []YamnetScore{{"Siren", 0.9}}}).Base},
		{"asr_result", NewAsrResult(1, AsrResult{Text: "hi"}).Base},
		{"system_event", NewSystemEvent(1, SystemEvent{Kind: "THREAD_DIED"}).Base},
	}
	for _, c := range cases {
		if c.got.Type != c.typ {
			t.Errorf("Type = %q, want %q", c.got.Type, c.typ)
		}
		if c.got.SchemaVersion != 1 {
			t.Errorf("%s SchemaVersion = %d, want 1", c.typ, c.got.SchemaVersion)
		}
	}
}
