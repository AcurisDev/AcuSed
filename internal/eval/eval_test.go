package eval

import (
	"math"
	"strings"
	"testing"

	"github.com/acuris/pytogo/internal/detect"
	"github.com/acuris/pytogo/internal/msg"
)

func intp(v int) *int         { return &v }
func f64p(v float64) *float64 { return &v }

// ---- 매니페스트 파싱 ----

func TestParseManifestOK(t *testing.T) {
	m, err := ParseManifest([]byte(`
config: go_port/configs/event_detection.yaml
clips:
  - wav: Python/src/sample_sound/scream_1.wav
    note: "TODO(tuning): 도메인 기대는 EMERGENCY"
    expect:
      final_severity: NORMAL
      max_severity: WARNING
      must_include_categories: [human_scream_shout]
      must_not_trigger: [music]
      min_class_events: 1
`))
	if err != nil {
		t.Fatal(err)
	}
	if m.ConfigPath != "go_port/configs/event_detection.yaml" {
		t.Fatalf("config = %q", m.ConfigPath)
	}
	if len(m.Clips) != 1 {
		t.Fatalf("clips = %d", len(m.Clips))
	}
	c := m.Clips[0]
	if c.Expect.MaxSeverity != "WARNING" || *c.Expect.MinClassEvents != 1 {
		t.Fatalf("expect 파싱 실패: %+v", c.Expect)
	}
	if !strings.Contains(c.Note, "TODO(tuning)") {
		t.Fatalf("note = %q", c.Note)
	}
}

// 오타난 키를 조용히 무시하면 "기대치를 썼는데 아무것도 검사하지 않는" 최악의 실패 모드가 된다.
func TestParseManifestRejectsUnknownField(t *testing.T) {
	_, err := ParseManifest([]byte(`
clips:
  - wav: a.wav
    expect:
      finel_severity: NORMAL
`))
	if err == nil {
		t.Fatal("오타난 키는 에러여야 한다")
	}
}

func TestParseManifestValidation(t *testing.T) {
	cases := map[string]string{
		"clips 없음":  "clips: []",
		"wav 비었음":   "clips:\n  - wav: \"\"\n",
		"알 수 없는 레벨": "clips:\n  - wav: a.wav\n    expect:\n      final_severity: PANIC\n",
	}
	for name, src := range cases {
		if _, err := ParseManifest([]byte(src)); err == nil {
			t.Errorf("%s: 에러여야 한다", name)
		}
	}
}

// ---- 판정 로직 ----

func TestJudgePassAndFail(t *testing.T) {
	obs := Observed{
		FinalSeverity: "WARNING", MaxSeverity: "WARNING", MaxAggregate: 2.4,
		ClassEvents: 5, Categories: []string{"glass_breaking", "human_scream_shout"},
	}
	if f := Judge(Expect{
		FinalSeverity:         "WARNING",
		MaxSeverity:           "ATTENTION", // "이상"으로 판정 → WARNING은 통과
		MustIncludeCategories: []string{"human_scream_shout"},
		MustNotTrigger:        []string{"music"},
		MinClassEvents:        intp(3),
		MaxAggregate:          f64p(3.0),
	}, obs); len(f) != 0 {
		t.Fatalf("PASS여야 하는데 실패: %v", f)
	}

	fails := Judge(Expect{
		FinalSeverity:         "EMERGENCY",
		MustIncludeCategories: []string{"siren"},
		MustNotTrigger:        []string{"glass_breaking"},
		MinClassEvents:        intp(9),
		MaxAggregate:          f64p(1.0),
	}, obs)
	if len(fails) != 5 {
		t.Fatalf("실패 5건이어야 한다, got %d: %v", len(fails), fails)
	}
}

// max_severity는 "이상"이지만 final_severity는 정확 일치여야 한다.
func TestJudgeMaxSeverityIsAtLeastButFinalIsExact(t *testing.T) {
	obs := Observed{FinalSeverity: "EMERGENCY", MaxSeverity: "EMERGENCY"}
	if f := Judge(Expect{MaxSeverity: "WARNING"}, obs); len(f) != 0 {
		t.Fatalf("max_severity 초과 달성은 PASS여야 한다: %v", f)
	}
	if f := Judge(Expect{FinalSeverity: "WARNING"}, obs); len(f) != 1 {
		t.Fatalf("final_severity는 정확 일치여야 한다: %v", f)
	}
}

// 미지정 필드는 판정하지 않는다.
func TestJudgeEmptyExpectAlwaysPasses(t *testing.T) {
	if f := Judge(Expect{}, Observed{FinalSeverity: "EMERGENCY", ClassEvents: 99}); len(f) != 0 {
		t.Fatalf("빈 기대치는 항상 PASS: %v", f)
	}
}

// MinClassEvents=0은 "미지정"이 아니라 "0 이상"으로 동작해야 한다(포인터 사용의 근거).
func TestJudgeZeroValueIsDistinctFromUnset(t *testing.T) {
	obs := Observed{ClassEvents: 0}
	if f := Judge(Expect{MinClassEvents: intp(0)}, obs); len(f) != 0 {
		t.Fatalf("0 이상은 통과: %v", f)
	}
	if f := Judge(Expect{MaxClassEvents: intp(0)}, Observed{ClassEvents: 3}); len(f) != 1 {
		t.Fatalf("최대 0 위반을 잡아야 한다: %v", f)
	}
}

// ---- Recorder ----

func TestRecorderFoldsEvents(t *testing.T) {
	r := NewRecorder("a.wav", 3.0)
	r.OnEvent(msg.ClassEvent{Base: msg.Base{StreamTs: 0.96}, Label: "Screaming", Category: "human_scream_shout", NewState: "ONSET"})
	r.OnEvent(msg.ClassEvent{Base: msg.Base{StreamTs: 1.44}, Label: "Screaming", Category: "human_scream_shout", NewState: "ACTIVE"})
	// IDLE 복귀는 점화 증거가 아니다 — 카테고리 목록에 새로 넣지 않는다.
	r.OnEvent(msg.ClassEvent{Base: msg.Base{StreamTs: 2.4}, Label: "Music", Category: "music", NewState: "IDLE"})
	r.OnEvent(msg.SeverityStatus{Base: msg.Base{StreamTs: 1.44}, Level: "WARNING", AggregateScore: 2.4,
		ActiveCategories: map[string]string{"human_scream_shout": "ACTIVE", "human_crying_wailing": "ONSET", "music": "IDLE"}})
	r.OnEvent(msg.SeverityChange{Base: msg.Base{StreamTs: 1.44}, NewLevel: "WARNING", AggregateScore: 2.4})
	r.OnEvent(msg.SeverityChange{Base: msg.Base{StreamTs: 2.88}, NewLevel: "ATTENTION", AggregateScore: 1.1})

	o := r.Finish(6, 0)
	if o.Windows != 6 || o.ClassEvents != 3 || o.SeverityChanges != 2 {
		t.Fatalf("카운트 오류: %+v", o)
	}
	if o.FinalSeverity != "ATTENTION" {
		t.Fatalf("final = %s, want ATTENTION(마지막 전이)", o.FinalSeverity)
	}
	if o.MaxSeverity != "WARNING" {
		t.Fatalf("max = %s, want WARNING(도달 최고)", o.MaxSeverity)
	}
	if math.Abs(o.MaxAggregate-2.4) > 1e-9 {
		t.Fatalf("max_aggregate = %v", o.MaxAggregate)
	}
	if len(o.Categories) != 1 || o.Categories[0] != "human_scream_shout" {
		t.Fatalf("categories = %v (IDLE 전이는 제외돼야 한다)", o.Categories)
	}
	// 동시 활성은 비-IDLE만 센다 → scream + crying = 2.
	if o.PeakCoactive != 2 {
		t.Fatalf("peak_coactive = %d, want 2 (IDLE 제외)", o.PeakCoactive)
	}
}

// 같은 프레임에 status+change가 둘 다 오면 궤적에 ts가 중복되면 안 된다.
func TestRecorderDedupesTrajectoryByTimestamp(t *testing.T) {
	r := NewRecorder("a.wav", 2.0)
	r.OnEvent(msg.SeverityStatus{Base: msg.Base{StreamTs: 1.44}, Level: "WARNING", AggregateScore: 2.4,
		ActiveCategories: map[string]string{"a": "ACTIVE"}})
	r.OnEvent(msg.SeverityChange{Base: msg.Base{StreamTs: 1.44}, NewLevel: "WARNING", AggregateScore: 2.4,
		ActiveCategories: map[string]string{"a": "ACTIVE"}})
	r.OnEvent(msg.SeverityStatus{Base: msg.Base{StreamTs: 1.92}, Level: "WARNING", AggregateScore: 2.6,
		ActiveCategories: map[string]string{"a": "ACTIVE"}})
	o := r.Finish(2, 0)
	if len(o.Trajectory) != 2 {
		t.Fatalf("궤적 길이 = %d, want 2 (같은 ts 중복 제거)", len(o.Trajectory))
	}
	if o.Trajectory[0].StreamTs != 1.44 || o.Trajectory[1].StreamTs != 1.92 {
		t.Fatalf("궤적 ts = %v", o.Trajectory)
	}
	// 중복 제거가 SeverityChange 카운트까지 삼키면 안 된다.
	if o.SeverityChanges != 1 {
		t.Fatalf("severity_changes = %d, want 1", o.SeverityChanges)
	}
}

// ---- 윈도우/링 계획 ----

func TestPlanWindows(t *testing.T) {
	cases := []struct {
		dur  float64
		want int
	}{
		{0.5, 0},   // 한 윈도우도 못 채움
		{0.96, 1},  // 정확히 한 윈도우
		{1.44, 2},  // +1 hop
		{3.0, 5},   // floor((3-0.96)/0.48)+1 = 5
		{9.92, 19}, // scream_1 길이 근사
	}
	for _, c := range cases {
		if got := PlanWindows(c.dur, 0.96, 0.48); got != c.want {
			t.Errorf("PlanWindows(%v) = %d, want %d", c.dur, got, c.want)
		}
	}
}

// 부동소수 경계에서 오지 않을 윈도우를 세면 리플레이가 멈춘다 — 정확히 떨어지는 경우를 잠근다.
func TestPlanWindowsExactBoundary(t *testing.T) {
	// dur = 0.96 + 10*0.48 = 5.76 → 11 윈도우
	if got := PlanWindows(5.76, 0.96, 0.48); got != 11 {
		t.Fatalf("경계 = %d, want 11", got)
	}
}

func TestPlanRingSeconds(t *testing.T) {
	if got := PlanRingSeconds(20.0, 10.0); got != 22.0 {
		t.Fatalf("긴 클립은 확장해야 한다: %v", got)
	}
	if got := PlanRingSeconds(2.0, 10.0); got != 10.0 {
		t.Fatalf("짧은 클립은 기본값 유지: %v", got)
	}
}

// ---- 스윕 ----

func TestParseGrid(t *testing.T) {
	got, err := ParseGrid("0.3,0.45, 0.6")
	if err != nil || len(got) != 3 || got[1] != 0.45 {
		t.Fatalf("목록 파싱: %v %v", got, err)
	}
	got, err = ParseGrid("0.3:0.7:0.1")
	if err != nil {
		t.Fatal(err)
	}
	// stop 포함 + 부동소수 누적오차로 마지막이 빠지면 안 된다.
	if len(got) != 5 || math.Abs(got[len(got)-1]-0.7) > 1e-9 {
		t.Fatalf("범위 파싱 = %v (want 0.3..0.7, 5개)", got)
	}
	for _, bad := range []string{"", "a,b", "0.3:0.7", "0.7:0.3:0.1", "0.3:0.7:0"} {
		if _, err := ParseGrid(bad); err == nil {
			t.Errorf("%q는 에러여야 한다", bad)
		}
	}
}

func testConfig() detect.EventDetectionConfig {
	return detect.EventDetectionConfig{
		Categories: []detect.CategorySpec{{
			Name: "human_speech", SeverityWeight: 1.2,
			Classes: []detect.ClassSpec{
				{Label: "Speech", OnsetThreshold: 0.60, ActiveThreshold: 0.75},
				{Label: "Babbling", OnsetThreshold: 0.60, ActiveThreshold: 0.75},
			},
		}, {
			Name: "music", SeverityWeight: 0.5,
			Classes: []detect.ClassSpec{{Label: "Music", OnsetThreshold: 0.4}},
		}},
	}
}

func TestPatchCategory(t *testing.T) {
	cfg := testConfig()
	out, err := PatchCategory(cfg, "human_speech", ParamOnset, 0.35)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range out.Categories[0].Classes {
		if c.OnsetThreshold != 0.35 {
			t.Fatalf("카테고리 내 모든 클래스에 적용돼야 한다: %+v", c)
		}
	}
	// 원본 불변(깊은 복사) — 스윕이 원본을 오염시키면 이후 반복이 전부 오염된다.
	for _, c := range cfg.Categories[0].Classes {
		if c.OnsetThreshold != 0.60 {
			t.Fatalf("원본이 변경됐다: %+v", c)
		}
	}
	// 다른 카테고리는 불변.
	if out.Categories[1].Classes[0].OnsetThreshold != 0.4 {
		t.Fatal("다른 카테고리가 변경됐다")
	}

	if out, err = PatchCategory(cfg, "music", ParamWeight, 0.9); err != nil {
		t.Fatal(err)
	}
	if out.Categories[1].SeverityWeight != 0.9 || cfg.Categories[1].SeverityWeight != 0.5 {
		t.Fatal("weight 패치/원본 불변 실패")
	}
	if _, err := PatchCategory(cfg, "nope", ParamOnset, 0.5); err == nil {
		t.Fatal("없는 카테고리는 에러여야 한다")
	}
}

func TestParseSweepParam(t *testing.T) {
	if _, err := ParseSweepParam("onset_threshold"); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseSweepParam("nope"); err == nil {
		t.Fatal("알 수 없는 파라미터는 에러여야 한다")
	}
}

// ---- 분포 수집 ----

func TestScoreCollectorStats(t *testing.T) {
	c := NewScoreCollector()
	for i := 0; i <= 100; i++ {
		c.Add(map[string]float64{"Speech": float64(i) / 100.0, "Silence": 0.01})
	}
	if c.Frames() != 101 {
		t.Fatalf("frames = %d", c.Frames())
	}
	stats := c.Stats(0.3)
	if len(stats) != 2 {
		t.Fatalf("클래스 수 = %d", len(stats))
	}
	// max 내림차순 → Speech가 먼저.
	if stats[0].Label != "Speech" {
		t.Fatalf("정렬 = %v", stats[0].Label)
	}
	s := stats[0]
	if math.Abs(s.P50-0.5) > 1e-9 || math.Abs(s.P95-0.95) > 1e-9 || math.Abs(s.Max-1.0) > 1e-9 {
		t.Fatalf("백분위 오류: p50=%v p95=%v max=%v", s.P50, s.P95, s.Max)
	}
	// 0.3 초과 = 0.31..1.00 → 70/101.
	if math.Abs(s.OverThresholdFrac-70.0/101.0) > 1e-9 {
		t.Fatalf("over_threshold_frac = %v", s.OverThresholdFrac)
	}
	// 저점수 클래스도 통계가 남아야 한다(top-8 함정 회피의 핵심).
	if stats[1].Label != "Silence" || stats[1].Count != 101 {
		t.Fatalf("저점수 클래스가 유실됐다: %+v", stats[1])
	}
}

func TestPercentile(t *testing.T) {
	s := []float64{0, 1, 2, 3, 4}
	for _, c := range []struct{ p, want float64 }{{0, 0}, {50, 2}, {100, 4}, {25, 1}} {
		if got := Percentile(s, c.p); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("P%v = %v, want %v", c.p, got, c.want)
		}
	}
	if Percentile(nil, 50) != 0 {
		t.Error("빈 표본은 0")
	}
}

// RecordingModel은 결과를 그대로 통과시켜야 한다(파이프라인 동작 불변).
func TestRecordingModelPassesThrough(t *testing.T) {
	inner := stubModel{scores: map[string]float64{"Speech": 0.9, "Music": 0.1}}
	col := NewScoreCollector()
	m := RecordingModel{Inner: inner, Collector: col}
	got, err := m.Predict([]float32{0, 1}, 16000)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got["Speech"] != 0.9 {
		t.Fatalf("통과 실패: %v", got)
	}
	if col.Frames() != 1 {
		t.Fatalf("수집 실패: %d", col.Frames())
	}
	// 전체 맵이 기록됐는지(상위 N 절단 없음).
	if len(col.Stats(0)) != 2 {
		t.Fatal("전체 class_scores가 기록돼야 한다")
	}
}

type stubModel struct{ scores map[string]float64 }

func (s stubModel) Predict(pcm []float32, sampleRate int) (map[string]float64, error) {
	return s.scores, nil
}

// ---- 리포트 ----

func TestReportSummaryAndFormat(t *testing.T) {
	rep := Report{Results: []ClipResult{
		{Clip: Clip{Wav: "a.wav"}, Observed: Observed{FinalSeverity: "NORMAL", MaxSeverity: "WARNING"}},
		{Clip: Clip{Wav: "b.wav"}, Failures: []string{"카테고리 \"siren\" 미점화(미탐)"}},
		{Clip: Clip{Wav: "c.wav"}, Skipped: true, SkipReason: "파일 없음"},
	}}
	pass, fail, skip := rep.Summary()
	if pass != 1 || fail != 1 || skip != 1 {
		t.Fatalf("요약 = %d/%d/%d", pass, fail, skip)
	}
	out := rep.Format()
	for _, want := range []string{"a.wav", "PASS", "FAIL", "SKIP", "미점화"} {
		if !strings.Contains(out, want) {
			t.Errorf("리포트에 %q 없음:\n%s", want, out)
		}
	}
}

// 매니페스트 왕복(기준선 생성 → 재파싱)이 안정적인지.
func TestManifestRoundTrip(t *testing.T) {
	m := Manifest{
		ConfigPath: "configs/event_detection.yaml",
		Clips: []Clip{{
			Wav:  "x.wav",
			Note: "기준선",
			Expect: Expect{
				FinalSeverity: "NORMAL", MaxSeverity: "ATTENTION",
				MustIncludeCategories: []string{"human_speech"},
				MinClassEvents:        intp(2),
			},
		}},
	}
	raw, err := WriteManifest(m)
	if err != nil {
		t.Fatal(err)
	}
	back, err := ParseManifest(raw)
	if err != nil {
		t.Fatalf("왕복 파싱 실패: %v\n%s", err, raw)
	}
	if back.Clips[0].Expect.MaxSeverity != "ATTENTION" || *back.Clips[0].Expect.MinClassEvents != 2 {
		t.Fatalf("왕복 불일치: %+v", back.Clips[0].Expect)
	}
}

// ---- 세그먼트 수 판정(015) ----

// Speech FSM 층은 detect 이벤트와 **다른 신호**를 본다(detect: max(EMA,peak) vs 0.60,
// speech FSM: EMA vs 0.35). 한쪽이 잡혔다고 다른 쪽이 잡히지 않으므로 따로 고정해야 한다.
func TestJudgeSegmentCmds(t *testing.T) {
	obs := Observed{SegmentCmds: 2}
	if f := Judge(Expect{MinSegmentCmds: intp(2), MaxSegmentCmds: intp(2)}, obs); len(f) != 0 {
		t.Fatalf("정확값 일치는 PASS여야 한다: %v", f)
	}
	// 미탐(세그먼트가 줄어듦)
	if f := Judge(Expect{MinSegmentCmds: intp(3)}, obs); len(f) != 1 {
		t.Fatalf("min 위반을 잡아야 한다: %v", f)
	}
	// 과분절(세그먼트가 늘어남) — min만 고정하면 놓치는 회귀다.
	if f := Judge(Expect{MaxSegmentCmds: intp(1)}, obs); len(f) != 1 {
		t.Fatalf("max 위반을 잡아야 한다: %v", f)
	}
	// 미지정이면 판정하지 않는다.
	if f := Judge(Expect{}, obs); len(f) != 0 {
		t.Fatalf("미지정은 판정 없음: %v", f)
	}
	// "0개여야 한다"(무음 클립)를 표현할 수 있어야 한다 — 포인터 사용의 근거.
	if f := Judge(Expect{MaxSegmentCmds: intp(0)}, Observed{SegmentCmds: 1}); len(f) != 1 {
		t.Fatalf("0 고정 위반을 잡아야 한다: %v", f)
	}
}

// enable_speech_fsm은 클립별 opt-in이다(기존 12클립 기준선을 건드리지 않기 위해).
func TestParseManifestSpeechFsmOptIn(t *testing.T) {
	m, err := ParseManifest([]byte(`
clips:
  - wav: a.wav
  - wav: b.wav
    enable_speech_fsm: true
    expect:
      min_segment_cmds: 1
      max_segment_cmds: 1
`))
	if err != nil {
		t.Fatal(err)
	}
	if m.Clips[0].EnableSpeechFsm {
		t.Fatal("기본은 off여야 한다")
	}
	if !m.Clips[1].EnableSpeechFsm || *m.Clips[1].Expect.MinSegmentCmds != 1 {
		t.Fatalf("opt-in 파싱 실패: %+v", m.Clips[1])
	}
}
