package eval

import (
	"strings"
	"testing"
)

func obsTop(clip, truth string, ts, y, h float64, top []ScoredLabel) FrameObs {
	return FrameObs{Clip: clip, Truth: truth, StreamTs: ts, YamnetScream: y,
		HeadScores: map[string]float64{"scream": h}, YamnetTop: top}
}

func TestFrameFlag(t *testing.T) {
	// augment, yThr=hThr=thr=0.5
	cases := []struct {
		name     string
		o        FrameObs
		wantFlag string
	}{
		{"negative FA", obsTop("n", TruthNegative, 0, 0.01, 0.9, nil), FlagFA},
		{"negative ok", obsTop("n", TruthNegative, 0, 0.01, 0.1, nil), FlagNone},
		{"positive miss", obsTop("p", TruthPositive, 0, 0.2, 0.2, nil), FlagMiss},
		{"positive recover", obsTop("p", TruthPositive, 0, 0.1, 0.9, nil), FlagRecover}, // yam<0.5<=head
		{"positive both ok", obsTop("p", TruthPositive, 0, 0.9, 0.9, nil), FlagNone},    // 둘 다 발화 → 회복 아님
	}
	for _, c := range cases {
		if got := FrameFlag(c.o, CombineAugment, 0.5, 0.5, 0.5, 0.5); got != c.wantFlag {
			t.Errorf("%s: flag=%q, want %q", c.name, got, c.wantFlag)
		}
	}
}

func TestLongestFlaggedRun(t *testing.T) {
	// negative 클립: FA가 2.., 4..5 두 구간. 최장=2프레임(ts 4~5).
	frames := []FrameObs{
		obsTop("n", TruthNegative, 0.0, 0.0, 0.1, nil), // ok
		obsTop("n", TruthNegative, 0.5, 0.0, 0.9, nil), // FA
		obsTop("n", TruthNegative, 1.0, 0.0, 0.1, nil), // ok
		obsTop("n", TruthNegative, 1.5, 0.0, 0.9, nil), // FA
		obsTop("n", TruthNegative, 2.0, 0.0, 0.9, nil), // FA (연속 2)
	}
	run, lo, hi := LongestFlaggedRun(frames, FlagFA, CombineAugment, 0, 0.5, 0.5, 0.5)
	if run != 2 || lo != 1.5 || hi != 2.0 {
		t.Fatalf("run=%d lo=%.1f hi=%.1f, want 2/1.5/2.0", run, lo, hi)
	}
}

func TestGroupByClipOrdersFrames(t *testing.T) {
	obs := []FrameObs{
		obsTop("b", TruthNegative, 0.5, 0, 0, nil),
		obsTop("a", TruthPositive, 1.0, 0, 0, nil),
		obsTop("a", TruthPositive, 0.5, 0, 0, nil),
	}
	g := GroupByClip(obs)
	if len(g) != 2 || g[0].Clip != "a" || g[1].Clip != "b" {
		t.Fatalf("클립 정렬 오류: %+v", g)
	}
	if g[0].Frames[0].StreamTs != 0.5 || g[0].Frames[1].StreamTs != 1.0 {
		t.Fatalf("프레임 ts 정렬 오류: %+v", g[0].Frames)
	}
}

func TestTopKLabelsExcludesSynthetic(t *testing.T) {
	scores := map[string]float64{
		"Speech": 0.7, "Shout": 0.1, "Music": 0.05,
		"__scream_head__": 0.95, "__head_pain__": 0.8, // 합성 — 제외돼야
	}
	top := topKLabels(scores, 5)
	if len(top) != 3 {
		t.Fatalf("합성 라벨이 남았다: %+v", top)
	}
	if top[0].Label != "Speech" || top[1].Label != "Shout" {
		t.Fatalf("정렬 오류: %+v", top)
	}
	// K 절단.
	if len(topKLabels(scores, 2)) != 2 {
		t.Fatal("K 절단 실패")
	}
}

func TestFormatTimelineFlagsAndFilter(t *testing.T) {
	obs := []FrameObs{
		obsTop("n", TruthNegative, 0.0, 0.0, 0.1, []ScoredLabel{{"Speech", 0.7}}),                     // ok
		obsTop("n", TruthNegative, 0.5, 0.01, 0.95, []ScoredLabel{{"Speech", 0.72}, {"Shout", 0.09}}), // FA
	}
	// OnlyFlagged: FA 행만.
	out := FormatTimeline(obs, CombineAugment, 0, 0.5, 0.5, 0.5, TimelineOpts{OnlyFlagged: true, ShowTop: true})
	if !strings.Contains(out, "⚠FA(augment)") {
		t.Fatalf("FA 플래그 없음:\n%s", out)
	}
	if strings.Contains(out, "0.100") { // ok 행의 head=0.1 → 필터되면 안 보인다(FA 행 head=0.95)
		t.Fatalf("OnlyFlagged인데 미플래그 행이 남음:\n%s", out)
	}
	if !strings.Contains(out, "yamnet top: Speech 0.720") {
		t.Fatalf("ShowTop 출력 없음:\n%s", out)
	}
	// 요약: FA 1/2.
	if !strings.Contains(out, "FA 1/2") {
		t.Fatalf("클립 요약 없음:\n%s", out)
	}
}

func TestFormatTimelineMaxRows(t *testing.T) {
	var obs []FrameObs
	for i := 0; i < 10; i++ {
		obs = append(obs, FrameObs{Clip: "c", Frame: i, Truth: TruthNegative,
			StreamTs: float64(i) * 0.5, YamnetScream: 0.9, HeadScores: map[string]float64{"scream": 0.9}})
	}
	out := FormatTimeline(obs, CombineAugment, 0, 0.5, 0.5, 0.5, TimelineOpts{MaxRows: 3})
	if !strings.Contains(out, "생략") {
		t.Fatalf("MaxRows 절단 표시 없음:\n%s", out)
	}
}
