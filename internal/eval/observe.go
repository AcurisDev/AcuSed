package eval

import (
	"fmt"
	"math"
	"sort"

	"github.com/acurisdev/acused/internal/msg"
)

// AggregatePoint는 한 프레임의 aggregate 궤적 표본이다(P5 판단 근거 덤프용).
type AggregatePoint struct {
	StreamTs         float64           `json:"stream_ts" yaml:"stream_ts"`
	Level            string            `json:"level" yaml:"level"`
	AggregateScore   float64           `json:"aggregate_score" yaml:"aggregate_score"`
	ActiveCategories map[string]string `json:"active_categories,omitempty" yaml:"active_categories,omitempty"`
	_                struct{}          // 필드 추가 시 positional 초기화 방지
}

// Observed는 클립 한 개의 리플레이 관측 결과다.
type Observed struct {
	Wav             string
	DurationSeconds float64
	Windows         int // 실제로 처리된 detect 프레임 수

	FinalSeverity   string
	MaxSeverity     string
	MaxAggregate    float64
	ClassEvents     int
	SeverityChanges int
	// SegmentCmds는 Speech FSM이 확정해 실제로 추출·저장·알림된 세그먼트 수다(015).
	// `enable_speech_fsm`이 꺼진 클립에서는 항상 0이다.
	SegmentCmds int

	// Categories는 한 번이라도 비-IDLE로 점화된 카테고리(정렬).
	Categories []string
	// Labels는 점화된 클래스 라벨(정렬). 어떤 클래스가 카테고리를 올렸는지 추적용.
	Labels []string
	// PeakCoactive는 한 프레임에서 **동시에** 활성이던 카테고리 수의 최댓값이다.
	// Review §P5(상관 카테고리 SUM 인플레이션)의 핵심 지표 — 이 값이 크면서 aggregate가
	// 함께 튀면 그룹 MAX 도입(016)을 검토할 근거가 된다.
	PeakCoactive int
	// PeakCoactiveCategories는 PeakCoactive를 기록한 시점의 카테고리 목록.
	PeakCoactiveCategories []string
	// Trajectory는 aggregate 궤적(레벨/점수/동시 활성 카테고리).
	Trajectory []AggregatePoint
}

// Recorder는 이벤트 스트림을 Observed로 접는다. app.Run의 OnEvent가 **직렬화 호출**을
// 보장하므로(GD-066) 자체 락은 두지 않는다 — 단일 리플레이 전용이다.
type Recorder struct {
	obs        Observed
	categories map[string]bool
	labels     map[string]bool
}

// NewRecorder는 빈 레코더를 만든다.
func NewRecorder(wav string, durationSeconds float64) *Recorder {
	return &Recorder{
		obs: Observed{
			Wav:             wav,
			DurationSeconds: durationSeconds,
			FinalSeverity:   "NORMAL",
			MaxSeverity:     "NORMAL",
		},
		categories: map[string]bool{},
		labels:     map[string]bool{},
	}
}

// OnEvent는 app.Run에 넘길 sink다.
func (r *Recorder) OnEvent(m msg.Message) {
	switch v := m.(type) {
	case msg.ClassEvent:
		r.obs.ClassEvents++
		// 비-IDLE 전이만 "점화"로 센다. IDLE 복귀는 점화 증거가 아니다.
		if v.NewState != "IDLE" {
			if v.Category != "" {
				r.categories[v.Category] = true
			}
			if v.Label != "" {
				r.labels[v.Label] = true
			}
		}
	case msg.SeverityChange:
		r.obs.SeverityChanges++
		r.obs.FinalSeverity = v.NewLevel
		r.obs.MaxSeverity = MaxSeverity(r.obs.MaxSeverity, v.NewLevel)
		r.note(v.StreamTs, v.NewLevel, v.AggregateScore, v.ActiveCategories)
	case msg.SeverityStatus:
		// per-frame 상태 — aggregate 궤적의 주 표본원이다.
		r.obs.MaxSeverity = MaxSeverity(r.obs.MaxSeverity, v.Level)
		r.note(v.StreamTs, v.Level, v.AggregateScore, v.ActiveCategories)
	}
}

func (r *Recorder) note(ts float64, level string, agg float64, active map[string]string) {
	if agg > r.obs.MaxAggregate {
		r.obs.MaxAggregate = agg
	}
	// 동시 활성 카테고리 = 그 프레임에 비-IDLE인 것.
	var names []string
	for name, st := range active {
		if st != "IDLE" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	if len(names) > r.obs.PeakCoactive {
		r.obs.PeakCoactive = len(names)
		r.obs.PeakCoactiveCategories = names
	}
	cp := make(map[string]string, len(active))
	for k, v := range active {
		cp[k] = v
	}
	pt := AggregatePoint{StreamTs: ts, Level: level, AggregateScore: agg, ActiveCategories: cp}
	// 같은 프레임에서 severity_status와 severity_change가 **둘 다** 발행되므로(전이가 일어난
	// 프레임), 그대로 append하면 궤적에 같은 ts가 두 번 남아 덤프를 읽기 어렵게 만든다.
	// 같은 ts면 마지막 것으로 갱신한다 — 전이 정보를 담은 쪽이 뒤에 오는 게 보통이다.
	if n := len(r.obs.Trajectory); n > 0 && r.obs.Trajectory[n-1].StreamTs == ts {
		r.obs.Trajectory[n-1] = pt
		return
	}
	r.obs.Trajectory = append(r.obs.Trajectory, pt)
}

// Finish는 관측을 마감해 Observed를 반환한다(windows = detect 처리 프레임 수,
// segmentCmds = 추출·저장된 speech 세그먼트 수).
func (r *Recorder) Finish(windows, segmentCmds int) Observed {
	r.obs.Windows = windows
	r.obs.SegmentCmds = segmentCmds
	r.obs.Categories = sortedKeys(r.categories)
	r.obs.Labels = sortedKeys(r.labels)
	sort.Slice(r.obs.Trajectory, func(i, j int) bool {
		return r.obs.Trajectory[i].StreamTs < r.obs.Trajectory[j].StreamTs
	})
	return r.obs
}

// Judge는 기대치와 관측을 대조해 **실패 사유 목록**을 반환한다(빈 슬라이스 = PASS).
// 순수 함수다 — 합성 Observed로 tag·파일 없이 전부 테스트된다.
func Judge(e Expect, o Observed) []string {
	var fails []string
	has := func(list []string, want string) bool {
		for _, v := range list {
			if v == want {
				return true
			}
		}
		return false
	}

	if e.FinalSeverity != "" && o.FinalSeverity != e.FinalSeverity {
		fails = append(fails, fmt.Sprintf("final_severity=%s, 기대 %s", o.FinalSeverity, e.FinalSeverity))
	}
	// max_severity는 "이상"으로 판정한다 — 감지 강도가 기대보다 **높은** 것은
	// 이 지표에서 실패가 아니다(과하게 잡히는지는 must_not_trigger/max_aggregate가 본다).
	if e.MaxSeverity != "" && !SeverityAtLeast(o.MaxSeverity, e.MaxSeverity) {
		fails = append(fails, fmt.Sprintf("max_severity=%s, 기대 %s 이상", o.MaxSeverity, e.MaxSeverity))
	}
	for _, want := range e.MustIncludeCategories {
		if !has(o.Categories, want) {
			fails = append(fails, fmt.Sprintf("카테고리 %q 미점화(미탐)", want))
		}
	}
	for _, bad := range e.MustNotTrigger {
		if has(o.Categories, bad) {
			fails = append(fails, fmt.Sprintf("카테고리 %q 점화(오탐)", bad))
		}
	}
	if e.MinClassEvents != nil && o.ClassEvents < *e.MinClassEvents {
		fails = append(fails, fmt.Sprintf("class_events=%d < 최소 %d", o.ClassEvents, *e.MinClassEvents))
	}
	if e.MaxClassEvents != nil && o.ClassEvents > *e.MaxClassEvents {
		fails = append(fails, fmt.Sprintf("class_events=%d > 최대 %d", o.ClassEvents, *e.MaxClassEvents))
	}
	if e.MinAggregate != nil && o.MaxAggregate < *e.MinAggregate {
		fails = append(fails, fmt.Sprintf("max_aggregate=%.3f < 최소 %.3f", o.MaxAggregate, *e.MinAggregate))
	}
	if e.MaxAggregate != nil && o.MaxAggregate > *e.MaxAggregate {
		fails = append(fails, fmt.Sprintf("max_aggregate=%.3f > 최대 %.3f", o.MaxAggregate, *e.MaxAggregate))
	}
	if e.MinSegmentCmds != nil && o.SegmentCmds < *e.MinSegmentCmds {
		fails = append(fails, fmt.Sprintf("segment_cmds=%d < 최소 %d", o.SegmentCmds, *e.MinSegmentCmds))
	}
	if e.MaxSegmentCmds != nil && o.SegmentCmds > *e.MaxSegmentCmds {
		fails = append(fails, fmt.Sprintf("segment_cmds=%d > 최대 %d", o.SegmentCmds, *e.MaxSegmentCmds))
	}
	return fails
}

// PlanWindows는 클립 길이에서 처리 가능한 SED 윈도우 수를 계산한다.
//
// **왜 필요한가**: `app.Run`은 MaxWindows<=0이면 시그널/치명 이벤트로만 종료한다. FileSource는
// EOF에서 전달을 멈추지만 **sed 스테이지는 다음 윈도우를 계속 기다리므로** 리플레이가 끝나지
// 않는다. 반대로 실제 가용 윈도우보다 크게 잡아도 마찬가지로 남은 윈도우를 기다리며 멈춘다.
// → 클립 길이에서 **정확한** 윈도우 수를 계산해 넘겨야 한다.
func PlanWindows(durationSeconds, windowSeconds, hopSeconds float64) int {
	if durationSeconds <= 0 || windowSeconds <= 0 || hopSeconds <= 0 {
		return 0
	}
	if durationSeconds < windowSeconds {
		return 0 // 한 윈도우도 못 채운다
	}
	// 첫 윈도우는 [0, window), 이후 hop 간격. 부동소수 경계에서 한 윈도우를 더 세면
	// 오지 않을 윈도우를 기다리며 멈추므로 소량의 epsilon으로 안쪽으로 깎는다.
	const eps = 1e-9
	return int(math.Floor((durationSeconds-windowSeconds)/hopSeconds+eps)) + 1
}

// PlanRingSeconds는 클립을 담기 충분한 RingBuffer 길이를 고른다.
//
// **왜 필요한가**: FileSource는 realtime 페이싱이 없어 **즉시 전량 전달**한다. 링이 클립보다
// 짧으면 overwrite되어 SED가 뒤처지고 resync·윈도우 스킵이 생기는데, **에러 없이 조용히**
// 그렇게 된다(평가 결과가 클립 길이에 따라 달라지는 가장 위험한 종류의 버그).
func PlanRingSeconds(durationSeconds, current float64) float64 {
	want := durationSeconds + 2.0 // 여유분(윈도우/hop 경계 + 세그먼트 추출 lookback)
	if want < current {
		return current
	}
	return want
}
