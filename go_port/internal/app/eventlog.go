package app

import (
	"fmt"
	"sort"
	"strings"

	"github.com/acuris/pytogo/internal/msg"
)

// eventlog.go — 러너 콘솔 출력용 이벤트 포매터(순수 함수, tag-free). 관측성 전용(GD-066):
// 파이프라인 계약(큐/드롭·stream_ts·발행 로직)은 건드리지 않는다.
//
// 두 러너(cmd/acu-sed·cmd/acu-sed-smoke)는 별개 main 패키지라 파일을 공유할 수 없어,
// 둘 다 이미 import하는 이 패키지에 둔다.

// FormatEventLine은 메시지를 사람이 읽는 한 줄로 만든다.
// show=false면 콘솔 출력에서 제외한다 — per-frame으로 다발하는 yamnet_scores·severity_status는
// 노이즈라 기본 제외(verbose 확장은 유예). --out JSONL에는 그대로 다 기록된다.
func FormatEventLine(m msg.Message) (line string, show bool) {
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
	default:
		// yamnet_scores·severity_status 등 고빈도 타입은 콘솔에서 제외.
		return "", false
	}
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
