package app

import (
	"fmt"
	"sort"
	"strings"

	"github.com/acurisdev/acused/internal/msg"
)

// eventlog.go — 러너 콘솔 출력용 이벤트 포매터(순수 함수, tag-free). 관측성 전용(GD-066):
// 파이프라인 계약(큐/드롭·stream_ts·발행 로직)은 건드리지 않는다.
//
// 두 러너(cmd/acu-sed·cmd/acu-sed-smoke)는 별개 main 패키지라 파일을 공유할 수 없어,
// 둘 다 이미 import하는 이 패키지에 둔다.

// FormatEventLine은 메시지를 사람이 읽는 한 줄로 만든다.
// show=false면 콘솔 출력에서 제외한다.
//
// 기본(verbose=false)은 **상태 전이만** 낸다: class_event·severity_change·asr_result.
// verbose=true면 per-frame(0.48s)으로 다발하는 severity_status·yamnet_scores도 낸다 — 시끄럽지만
// 파이프라인이 살아 있음을 보여주는 **하트비트**가 된다(전이가 없는 동안 콘솔이 죽어 보이는 문제, GD-067).
// --out JSONL에는 verbose와 무관하게 전부 기록된다.
func FormatEventLine(m msg.Message, verbose bool) (line string, show bool) {
	switch v := m.(type) {
	case msg.ClassEvent:
		return fmt.Sprintf("event class=%s cat=%s %s->%s smooth=%.3f raw=%.3f ts=%.2f",
			v.Label, v.Category, v.PrevState, v.NewState, v.SmoothedScore, v.RawScore, v.StreamTs), true
	case msg.SeverityChange:
		return fmt.Sprintf("severity %s->%s agg=%.3f cat=[%s] ts=%.2f",
			v.PrevLevel, v.NewLevel, v.AggregateScore, joinCategories(v.ActiveCategories), v.StreamTs), true
	case msg.AsrResult:
		return fmt.Sprintf("asr %q conf=%.3f seg=[%.2f,%.2f] ts=%.2f",
			v.Text, v.Confidence, v.SegmentStartTs, v.SegmentEndTs, v.StreamTs), true

	case msg.SeverityStatus:
		if !verbose {
			return "", false
		}
		return fmt.Sprintf("  status %s agg=%.3f cat=[%s] ts=%.2f",
			v.Level, v.AggregateScore, joinCategories(v.ActiveCategories), v.StreamTs), true
	case msg.YamnetScores:
		if !verbose {
			return "", false
		}
		return fmt.Sprintf("  scores %s ts=%.2f", joinTopScores(v.TopScores), v.StreamTs), true

	default:
		return "", false
	}
}

// joinTopScores는 top-N 클래스 점수를 "label(0.123)" 목록으로 잇는다(verbose 하트비트용).
func joinTopScores(top []msg.YamnetScore) string {
	if len(top) == 0 {
		return "(none)"
	}
	parts := make([]string, 0, len(top))
	for _, s := range top {
		parts = append(parts, fmt.Sprintf("%s(%.3f)", s.Label, s.Score))
	}
	return strings.Join(parts, ", ")
}

// joinCategories는 active_categories 키를 정렬해 쉼표로 잇는다(맵 순회 비결정성 제거).
func joinCategories(cats map[string]string) string {
	if len(cats) == 0 {
		return ""
	}
	keys := make([]string, 0, len(cats))
	for k := range cats {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return strings.Join(keys, ",")
}
