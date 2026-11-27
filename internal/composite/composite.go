// Package composite는 "복합 사건" 검출이다(신규 설계, 포팅 아님 — 027).
//
// 왜 필요한가: 차량 사고 같은 사건은 끌림·충돌·유리·파편·차량 소리가 수 초에 걸쳐 섞여 나온다. SED 모델은
// 0.96초 조각마다 따로 이름을 붙여, 사고 한 건이 "동전·가위·식기·자전거" 같은 **가중치 낮은 생활음으로
// 쪼개진다**. 조각 하나하나는 위험하지 않아 detect가 중요 사건으로 올리지 못한다(실녹음 2026-10-21).
// detect의 subpattern_bonus는 기준 클래스가 켜져 있어야 하고 같은 프레임만 보며 보너스가 작아(≤0.10)
// 이 문제를 못 푼다.
//
// 동작: 사건마다 "성분"(라벨 묶음)을 선언하고, 최근 WindowSeconds 안에 서로 다른 성분이 MinComponents종
// 이상 나왔고 RequiredAny 성분 중 하나가 포함되면 사건으로 본다. 결과는 합성 클래스(Label)로 class_scores에
// 주입되고(WrapModel), 운영 YAML의 전용 카테고리가 위험 등급으로 받는다. detect 코어는 건드리지 않는다.
package composite

import (
	"fmt"
	"os"
	"sort"

	"gopkg.in/yaml.v3"
)

// EventSpec은 복합 사건 하나의 정의다(운영 YAML `composite_events:` 항목).
type EventSpec struct {
	Name          string              `yaml:"name"`
	Label         string              `yaml:"label"`          // 주입할 합성 클래스(예: __vehicle_crash__)
	WindowSeconds float64             `yaml:"window_seconds"` // 성분을 모으는 시간 폭
	MinScore      float64             `yaml:"min_score"`      // 라벨 점수가 이 이상이면 성분 출현
	MinComponents int                 `yaml:"min_components"` // 서로 다른 성분 수 하한
	RequiredAny   []string            `yaml:"required_any"`   // 이 중 하나는 반드시 포함(구분자)
	Components    map[string][]string `yaml:"components"`     // 성분 이름 → 라벨들
	// ExcludeAny 성분이 창 안에 있으면 이 사건이 아니다(예: 총성이 들리면 차량 사고로 보지 않는다, 029).
	ExcludeAny []string `yaml:"exclude_any"`
	// ComponentMinScore는 성분별 출현 기준(없으면 MinScore). 합성 점수 성분(예: __gun_impulse__)처럼
	// 척도가 다른 성분에 쓴다.
	ComponentMinScore map[string]float64 `yaml:"component_min_score"`
	// SuppressedBy에 적은 다른 사건이 최근 WindowSeconds 안에 성립했으면 이 사건은 성립하지 않는다(우선순위).
	// 예: 총성 장면의 폭발+차량 라벨이 차량 사고로 먼저 잡히는 것을 막는다(029). WrapModel 안에서만 적용된다.
	SuppressedBy []string `yaml:"suppressed_by"`
}

// LoadFromYAML은 운영 YAML의 Go 확장 섹션 `composite_events:`를 읽는다(GD-071과 같은 소비자 패키지 로더 관례).
// 섹션이 없으면 빈 목록(하위호환). detect 로더는 이 섹션을 모른 채 무시한다.
func LoadFromYAML(path string) ([]EventSpec, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParseFromYAML(raw)
}

// ParseFromYAML은 YAML 바이트에서 composite_events를 읽고 검증한다.
func ParseFromYAML(raw []byte) ([]EventSpec, error) {
	var doc struct {
		Events []EventSpec `yaml:"composite_events"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("composite: YAML 파싱: %w", err)
	}
	for i := range doc.Events {
		e := &doc.Events[i]
		if e.Label == "" || len(e.Components) == 0 {
			return nil, fmt.Errorf("composite: %q: label과 components가 필요합니다", e.Name)
		}
		if e.WindowSeconds <= 0 {
			e.WindowSeconds = 3.84
		}
		if e.MinComponents <= 0 {
			e.MinComponents = 2
		}
		for _, list := range [][]string{e.RequiredAny, e.ExcludeAny} {
			for _, r := range list {
				if _, ok := e.Components[r]; !ok {
					return nil, fmt.Errorf("composite: %q: required_any/exclude_any %q가 components에 없습니다", e.Name, r)
				}
			}
		}
		for c := range e.ComponentMinScore {
			if _, ok := e.Components[c]; !ok {
				return nil, fmt.Errorf("composite: %q: component_min_score %q가 components에 없습니다", e.Name, c)
			}
		}
	}
	names := map[string]bool{}
	for _, e := range doc.Events {
		names[e.Name] = true
	}
	for _, e := range doc.Events {
		for _, s := range e.SuppressedBy {
			if !names[s] || s == e.Name {
				return nil, fmt.Errorf("composite: %q: suppressed_by %q가 다른 사건 이름이 아닙니다", e.Name, s)
			}
		}
	}
	return doc.Events, nil
}

// Tracker는 사건 하나의 최근 성분 출현을 쌓는다. goroutine-safe하지 않다(WrapModel이 잠금).
type Tracker struct {
	spec    EventSpec
	l2c     map[string]string
	names   []string // 성분 이름(정렬, 결정적 순서)
	hist    []map[string]bool
	head, n int
}

// NewTracker는 hopSeconds 간격으로 Observe가 불린다고 보고 창 크기를 정한다.
func NewTracker(spec EventSpec, hopSeconds float64) *Tracker {
	l2c := map[string]string{}
	var names []string
	for c, labels := range spec.Components {
		names = append(names, c)
		for _, l := range labels {
			l2c[l] = c
		}
	}
	sort.Strings(names)
	w := int(spec.WindowSeconds/hopSeconds + 0.5)
	if w < 1 {
		w = 1
	}
	return &Tracker{spec: spec, l2c: l2c, names: names, hist: make([]map[string]bool, w)}
}

// Result는 한 프레임의 판정이다.
type Result struct {
	Score      float64  // 0~1. 조건을 만족하면 0.6 이상, 아니면 부분 증거(0.4 미만)
	Satisfied  bool     // MinComponents·RequiredAny 충족
	Components []string // 창 안에서 나온 성분(정렬)
}

// Observe는 한 프레임의 class_scores를 넣고 최근 창의 판정을 돌려준다.
func (t *Tracker) Observe(scores map[string]float64) Result {
	cur := map[string]bool{}
	for l, v := range scores {
		c, ok := t.l2c[l]
		if !ok {
			continue
		}
		thr := t.spec.MinScore
		if m, ok := t.spec.ComponentMinScore[c]; ok {
			thr = m
		}
		if v >= thr {
			cur[c] = true
		}
	}
	t.hist[t.head] = cur
	t.head = (t.head + 1) % len(t.hist)
	if t.n < len(t.hist) {
		t.n++
	}
	seen := map[string]bool{}
	for _, h := range t.hist {
		for c := range h {
			seen[c] = true
		}
	}
	var r Result
	for _, c := range t.names {
		if seen[c] {
			r.Components = append(r.Components, c)
		}
	}
	required := len(t.spec.RequiredAny) == 0
	for _, c := range t.spec.RequiredAny {
		if seen[c] {
			required = true
		}
	}
	excluded := false
	for _, c := range t.spec.ExcludeAny {
		if seen[c] {
			excluded = true
		}
	}
	// 제외 성분은 사건의 증거로 세지 않는다(창 안에 있으면 사건 자체가 아니다).
	k, need := 0, t.spec.MinComponents
	for _, c := range r.Components {
		if !contains(t.spec.ExcludeAny, c) {
			k++
		}
	}
	r.Satisfied = required && !excluded && k >= need
	switch {
	case r.Satisfied:
		// 성분이 더 많을수록 확신이 커진다: 최소 충족 0.6, 이후 성분 1종당 +0.1.
		r.Score = 0.6 + 0.1*float64(k-need)
		if r.Score > 1 {
			r.Score = 1
		}
	default:
		// 부분 증거는 onset(0.5) 아래로 묶어 둔다 — 화면에서 "모이는 중"으로만 보인다.
		r.Score = 0.4 * float64(k) / float64(need+1)
	}
	return r
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
