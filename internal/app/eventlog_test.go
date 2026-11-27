package app

import (
	"strings"
	"testing"

	"github.com/acurisdev/acused/internal/msg"
)

// eventlog_test.go — 포매터 단위 테스트(tag-free, -race). GD-066.

func TestFormatEventLineClassEvent(t *testing.T) {
	m := msg.NewClassEvent(1.44, msg.ClassEvent{
		Label: "Screaming", Category: "human_distress",
		PrevState: "ONSET", NewState: "ACTIVE",
		SmoothedScore: 0.8123, RawScore: 0.9031,
	})
	got, show := FormatEventLine(m, false)
	if !show {
		t.Fatal("class_event must be shown")
	}
	want := "event class=Screaming cat=human_distress ONSET->ACTIVE smooth=0.812 raw=0.903 ts=1.44"
	if got != want {
		t.Fatalf("\n got=%q\nwant=%q", got, want)
	}
}

func TestFormatEventLineSeverityChange(t *testing.T) {
	m := msg.NewSeverityChange(1.92, msg.SeverityChange{
		PrevLevel: "WARNING", NewLevel: "EMERGENCY", AggregateScore: 2.15,
		ActiveCategories: map[string]string{"human_distress": "ACTIVE"},
	})
	got, show := FormatEventLine(m, false)
	if !show {
		t.Fatal("severity_change must be shown")
	}
	want := "severity WARNING->EMERGENCY agg=2.150 cat=[human_distress] ts=1.92"
	if got != want {
		t.Fatalf("\n got=%q\nwant=%q", got, want)
	}
}

func TestFormatEventLineSeverityChangeCategoriesSorted(t *testing.T) {
	// 맵 순회 비결정성 제거: 키 정렬.
	m := msg.NewSeverityChange(1.0, msg.SeverityChange{
		PrevLevel: "NORMAL", NewLevel: "WARNING",
		ActiveCategories: map[string]string{"zeta": "ACTIVE", "alpha": "ACTIVE", "mid": "ACTIVE"},
	})
	for i := 0; i < 20; i++ {
		got, _ := FormatEventLine(m, false)
		if want := "cat=[alpha,mid,zeta]"; !strings.Contains(got, want) {
			t.Fatalf("categories not sorted: %q", got)
		}
	}
	// 빈 맵
	m2 := msg.NewSeverityChange(1.0, msg.SeverityChange{PrevLevel: "NORMAL", NewLevel: "ATTENTION"})
	if got, _ := FormatEventLine(m2, false); !strings.Contains(got, "cat=[]") {
		t.Fatalf("empty categories: %q", got)
	}
}

func TestFormatEventLineAsrResult(t *testing.T) {
	m := msg.NewAsrResult(3.70, msg.AsrResult{
		Text: "119신고해 | top3: a(0.9)", Confidence: 0.9981,
		SegmentStartTs: 1.2, SegmentEndTs: 3.7,
	})
	got, show := FormatEventLine(m, false)
	if !show {
		t.Fatal("asr_result must be shown")
	}
	want := `asr "119신고해 | top3: a(0.9)" conf=0.998 seg=[1.20,3.70] ts=3.70`
	if got != want {
		t.Fatalf("\n got=%q\nwant=%q", got, want)
	}
}

func TestFormatEventLineNoisyTypesHidden(t *testing.T) {
	// 기본(verbose=false): per-frame 다발 타입은 콘솔 제외(show=false).
	noisy := []msg.Message{
		msg.NewYamnetScores(1.0, msg.YamnetScores{TopScores: []msg.YamnetScore{{Label: "x", Score: 0.5}}}),
		msg.NewSeverityStatus(1.0, msg.SeverityStatus{Level: "NORMAL"}),
		msg.NewSedScore(1.0, msg.SedScore{}),
	}
	for _, m := range noisy {
		if line, show := FormatEventLine(m, false); show || line != "" {
			t.Fatalf("%T should be hidden, got line=%q show=%v", m, line, show)
		}
	}
}

// verbose=true면 per-frame 타입이 하트비트로 노출된다(GD-067). 전이가 없는 동안 콘솔이 죽어 보이는 문제.
func TestFormatEventLineVerboseHeartbeat(t *testing.T) {
	st := msg.NewSeverityStatus(2.40, msg.SeverityStatus{
		Level: "ATTENTION", AggregateScore: 1.2,
		ActiveCategories: map[string]string{"human_speech": "ACTIVE"},
	})
	got, show := FormatEventLine(st, true)
	if !show {
		t.Fatal("severity_status must be shown when verbose")
	}
	if want := "  status ATTENTION agg=1.200 cat=[human_speech] ts=2.40"; got != want {
		t.Fatalf("\n got=%q\nwant=%q", got, want)
	}

	ys := msg.NewYamnetScores(2.40, msg.YamnetScores{
		TopScores: []msg.YamnetScore{{Label: "Speech", Score: 0.987}, {Label: "Hiss", Score: 0.02}},
	})
	got, show = FormatEventLine(ys, true)
	if !show {
		t.Fatal("yamnet_scores must be shown when verbose")
	}
	if want := "  scores Speech(0.987), Hiss(0.020) ts=2.40"; got != want {
		t.Fatalf("\n got=%q\nwant=%q", got, want)
	}

	// 빈 top_scores 방어.
	if got, _ := FormatEventLine(msg.NewYamnetScores(1.0, msg.YamnetScores{}), true); !strings.Contains(got, "(none)") {
		t.Fatalf("empty top scores: %q", got)
	}

	// sed_score는 verbose여도 콘솔에 안 낸다(파이프라인 내부 메시지).
	if _, show := FormatEventLine(msg.NewSedScore(1.0, msg.SedScore{}), true); show {
		t.Fatal("sed_score must stay hidden even in verbose")
	}
}
