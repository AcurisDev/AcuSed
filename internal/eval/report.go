package eval

import (
	"fmt"
	"path/filepath"
	"strings"
)

// ClipResult는 클립 한 개의 평가 결과다.
type ClipResult struct {
	Clip     Clip
	Observed Observed
	Failures []string
	// Skipped/SkipReason: 클립 파일 부재 등으로 평가하지 못한 경우(FAIL 아님).
	Skipped    bool
	SkipReason string
	// Err는 리플레이 자체가 실패한 경우(FAIL로 센다).
	Err error
}

// Passed는 평가되어 기대치를 모두 만족했는지다.
func (r ClipResult) Passed() bool {
	return !r.Skipped && r.Err == nil && len(r.Failures) == 0
}

// Report는 전체 평가 결과다.
type Report struct {
	Results []ClipResult
}

// Summary는 (통과, 실패, 스킵) 수를 반환한다.
func (r Report) Summary() (pass, fail, skip int) {
	for _, res := range r.Results {
		switch {
		case res.Skipped:
			skip++
		case res.Passed():
			pass++
		default:
			fail++
		}
	}
	return
}

// Format은 사람이 읽는 표 + 요약을 만든다.
func (r Report) Format() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%-22s %-8s %-10s %-10s %6s %8s  %s\n",
		"클립", "결과", "final", "max", "events", "max_agg", "점화 카테고리")
	fmt.Fprintf(&b, "%s\n", strings.Repeat("-", 110))
	for _, res := range r.Results {
		name := filepath.Base(res.Clip.Wav)
		if res.Skipped {
			fmt.Fprintf(&b, "%-22s %-8s %s\n", name, "SKIP", res.SkipReason)
			continue
		}
		if res.Err != nil {
			fmt.Fprintf(&b, "%-22s %-8s %v\n", name, "ERROR", res.Err)
			continue
		}
		verdict := "PASS"
		if len(res.Failures) > 0 {
			verdict = "FAIL"
		}
		cats := strings.Join(res.Observed.Categories, ",")
		if cats == "" {
			cats = "-"
		}
		fmt.Fprintf(&b, "%-22s %-8s %-10s %-10s %6d %8.3f  %s\n",
			name, verdict, res.Observed.FinalSeverity, res.Observed.MaxSeverity,
			res.Observed.ClassEvents, res.Observed.MaxAggregate, cats)
		for _, f := range res.Failures {
			fmt.Fprintf(&b, "%-22s   └ %s\n", "", f)
		}
	}
	pass, fail, skip := r.Summary()
	fmt.Fprintf(&b, "%s\n", strings.Repeat("-", 110))
	fmt.Fprintf(&b, "요약: PASS %d · FAIL %d · SKIP %d (전체 %d)\n", pass, fail, skip, len(r.Results))
	return b.String()
}

// FormatCoactivity는 동시 점화(P5 판단 근거) 표를 만든다.
func FormatCoactivity(results []ClipResult) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n동시 점화 관측 (Review §P5 판단 근거)\n")
	fmt.Fprintf(&b, "%-22s %8s %10s  %s\n", "클립", "최대동시", "max_agg", "동시 점화 카테고리")
	fmt.Fprintf(&b, "%s\n", strings.Repeat("-", 100))
	for _, res := range results {
		if res.Skipped || res.Err != nil {
			continue
		}
		cats := strings.Join(res.Observed.PeakCoactiveCategories, ",")
		if cats == "" {
			cats = "-"
		}
		fmt.Fprintf(&b, "%-22s %8d %10.3f  %s\n",
			filepath.Base(res.Clip.Wav), res.Observed.PeakCoactive, res.Observed.MaxAggregate, cats)
	}
	return b.String()
}
