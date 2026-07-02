package detect

import (
	"bufio"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
)

// 골든 대조(test_plan §2 L2, GD-009): FSM 상태전이 시퀀스·프레임은 정확 일치,
// 수치는 ±1e-4. snapshot.aggregate_score가 프레임별 주 신호.
const goldenEps = 1e-4

const goldenBaseDir = "../../testdata/detect"

type manifestEntry struct {
	Scenario string `json:"scenario"`
	Frames   int    `json:"frames"`
	Dir      string `json:"dir"`
}

type inputFrame struct {
	Frame       int                `json:"frame"`
	StreamTs    float64            `json:"stream_ts"`
	ClassScores map[string]float64 `json:"class_scores"`
	RmsDbfs     *float64           `json:"rms_dbfs"`
}

type expTransition struct {
	Label         string  `json:"label"`
	Category      string  `json:"category"`
	PrevState     string  `json:"prev_state"`
	NewState      string  `json:"new_state"`
	SmoothedScore float64 `json:"smoothed_score"`
	RawScore      float64 `json:"raw_score"`
	StreamTs      float64 `json:"stream_ts"`
}

type expSeverity struct {
	PrevLevel        string            `json:"prev_level"`
	NewLevel         string            `json:"new_level"`
	AggregateScore   float64           `json:"aggregate_score"`
	ActiveCategories map[string]string `json:"active_categories"`
	RepeatCategories map[string]bool   `json:"repeat_categories"`
	StreamTs         float64           `json:"stream_ts"`
}

type expClassState struct {
	State          string  `json:"state"`
	SmoothedScore  float64 `json:"smoothed_score"`
	PeakHoldScore  float64 `json:"peak_hold_score"`
	ActiveDuration int     `json:"active_duration"`
	Category       string  `json:"category"`
}

type expSnapshot struct {
	SeverityLevel    string                   `json:"severity_level"`
	AggregateScore   float64                  `json:"aggregate_score"`
	RepeatCategories map[string]bool          `json:"repeat_categories"`
	ClassStates      map[string]expClassState `json:"class_states"`
}

type expectedFrame struct {
	Frame              int             `json:"frame"`
	StreamTs           float64         `json:"stream_ts"`
	ClassTransitions   []expTransition `json:"class_transitions"`
	SeverityTransition *expSeverity    `json:"severity_transition"`
	Snapshot           expSnapshot     `json:"snapshot"`
}

func readJSONLines[T any](t *testing.T, path string) []T {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer f.Close()
	var out []T
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 1<<20)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var v T
		if err := json.Unmarshal(line, &v); err != nil {
			t.Fatalf("unmarshal %s: %v", path, err)
		}
		out = append(out, v)
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("scan %s: %v", path, err)
	}
	return out
}

func TestGoldenParity(t *testing.T) {
	manifestPath := filepath.Join(goldenBaseDir, "manifest.json")
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	var manifest []manifestEntry
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("unmarshal manifest: %v", err)
	}
	if len(manifest) == 0 {
		t.Fatal("manifest empty")
	}

	for _, entry := range manifest {
		entry := entry
		t.Run(entry.Scenario, func(t *testing.T) {
			dir := filepath.Join(goldenBaseDir, entry.Scenario)

			cfgRaw, err := os.ReadFile(filepath.Join(dir, "config.json"))
			if err != nil {
				t.Fatalf("read config: %v", err)
			}
			var cfg EventDetectionConfig
			if err := json.Unmarshal(cfgRaw, &cfg); err != nil {
				t.Fatalf("unmarshal config: %v", err)
			}

			inputs := readJSONLines[inputFrame](t, filepath.Join(dir, "input.jsonl"))
			expected := readJSONLines[expectedFrame](t, filepath.Join(dir, "expected.jsonl"))
			if len(inputs) != len(expected) {
				t.Fatalf("frame count mismatch: input=%d expected=%d", len(inputs), len(expected))
			}
			if entry.Frames != len(expected) {
				t.Fatalf("manifest frames=%d but expected has %d", entry.Frames, len(expected))
			}

			d := NewDetector(cfg)
			for i := range inputs {
				in := inputs[i]
				exp := expected[i]
				cts, sev := d.ProcessScores(in.ClassScores, in.StreamTs, in.RmsDbfs)
				snap := d.Snapshot()
				compareFrame(t, entry.Scenario, i, exp, cts, sev, snap)
			}
		})
	}
}

func compareFrame(
	t *testing.T,
	scenario string,
	frame int,
	exp expectedFrame,
	cts []ClassTransition,
	sev *SeverityTransition,
	snap Snapshot,
) {
	t.Helper()
	loc := func(field string) string {
		return scenario + " frame=" + itoa(frame) + " " + field
	}

	// --- class_transitions: 순서/개수/필드 정확, 수치 ±1e-4 ---
	if len(cts) != len(exp.ClassTransitions) {
		t.Fatalf("%s: count got=%d want=%d\n got=%+v\n want=%+v",
			loc("class_transitions"), len(cts), len(exp.ClassTransitions), cts, exp.ClassTransitions)
	}
	for k := range cts {
		got, want := cts[k], exp.ClassTransitions[k]
		if got.Label != want.Label || got.Category != want.Category ||
			got.PrevState.String() != want.PrevState || got.NewState.String() != want.NewState {
			t.Fatalf("%s[%d]: state/label mismatch\n got=%s/%s %s->%s\n want=%s/%s %s->%s",
				loc("class_transitions"), k,
				got.Label, got.Category, got.PrevState, got.NewState,
				want.Label, want.Category, want.PrevState, want.NewState)
		}
		floatEq(t, loc("class_transitions["+itoa(k)+"].smoothed_score"), got.SmoothedScore, want.SmoothedScore)
		floatEq(t, loc("class_transitions["+itoa(k)+"].raw_score"), got.RawScore, want.RawScore)
		floatEq(t, loc("class_transitions["+itoa(k)+"].stream_ts"), got.StreamTs, want.StreamTs)
	}

	// --- severity_transition: null 여부 일치 + 필드 ---
	if (sev == nil) != (exp.SeverityTransition == nil) {
		t.Fatalf("%s: presence mismatch got_nil=%v want_nil=%v\n got=%+v\n want=%+v",
			loc("severity_transition"), sev == nil, exp.SeverityTransition == nil, sev, exp.SeverityTransition)
	}
	if sev != nil {
		want := exp.SeverityTransition
		if sev.PrevLevel.String() != want.PrevLevel || sev.NewLevel.String() != want.NewLevel {
			t.Fatalf("%s: level mismatch got=%s->%s want=%s->%s",
				loc("severity_transition"), sev.PrevLevel, sev.NewLevel, want.PrevLevel, want.NewLevel)
		}
		floatEq(t, loc("severity_transition.aggregate_score"), sev.AggregateScore, want.AggregateScore)
		floatEq(t, loc("severity_transition.stream_ts"), sev.StreamTs, want.StreamTs)
		strMapEq(t, loc("severity_transition.active_categories"), sev.ActiveCategories, want.ActiveCategories)
		boolMapEq(t, loc("severity_transition.repeat_categories"), sev.RepeatCategories, want.RepeatCategories)
	}

	// --- snapshot ---
	if snap.SeverityLevel != exp.Snapshot.SeverityLevel {
		t.Fatalf("%s: got=%s want=%s", loc("snapshot.severity_level"), snap.SeverityLevel, exp.Snapshot.SeverityLevel)
	}
	floatEq(t, loc("snapshot.aggregate_score"), snap.AggregateScore, exp.Snapshot.AggregateScore)
	boolMapEq(t, loc("snapshot.repeat_categories"), snap.RepeatCategories, exp.Snapshot.RepeatCategories)

	if len(snap.ClassStates) != len(exp.Snapshot.ClassStates) {
		t.Fatalf("%s: class_states count got=%d want=%d\n got=%+v\n want=%+v",
			loc("snapshot"), len(snap.ClassStates), len(exp.Snapshot.ClassStates), snap.ClassStates, exp.Snapshot.ClassStates)
	}
	for label, want := range exp.Snapshot.ClassStates {
		got, ok := snap.ClassStates[label]
		if !ok {
			t.Fatalf("%s: missing label %q in Go snapshot", loc("snapshot.class_states"), label)
		}
		if got.State != want.State || got.Category != want.Category || got.ActiveDuration != want.ActiveDuration {
			t.Fatalf("%s[%q]: got state=%s cat=%s dur=%d want state=%s cat=%s dur=%d",
				loc("snapshot.class_states"), label,
				got.State, got.Category, got.ActiveDuration, want.State, want.Category, want.ActiveDuration)
		}
		floatEq(t, loc("snapshot.class_states["+label+"].smoothed_score"), got.SmoothedScore, want.SmoothedScore)
		floatEq(t, loc("snapshot.class_states["+label+"].peak_hold_score"), got.PeakHoldScore, want.PeakHoldScore)
	}
}

func floatEq(t *testing.T, field string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > goldenEps {
		t.Fatalf("%s: got=%.9g want=%.9g diff=%.3g (>%.0e)", field, got, want, math.Abs(got-want), goldenEps)
	}
}

func strMapEq(t *testing.T, field string, got, want map[string]string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: size got=%v want=%v", field, got, want)
	}
	for k, wv := range want {
		if gv, ok := got[k]; !ok || gv != wv {
			t.Fatalf("%s: got=%v want=%v", field, got, want)
		}
	}
}

func boolMapEq(t *testing.T, field string, got, want map[string]bool) {
	t.Helper()
	// 골든은 True인 항목만 담는다. Go도 동일(true만 넣음). false 값은 없다고 가정.
	if len(got) != len(want) {
		t.Fatalf("%s: size got=%v want=%v", field, got, want)
	}
	for k, wv := range want {
		if gv, ok := got[k]; !ok || gv != wv {
			t.Fatalf("%s: got=%v want=%v", field, got, want)
		}
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}
