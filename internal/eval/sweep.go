package eval

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/acurisdev/acused/internal/detect"
)

// SweepParam은 스윕 대상 필드다.
type SweepParam string

const (
	ParamOnset  SweepParam = "onset_threshold"
	ParamActive SweepParam = "active_threshold"
	ParamWeight SweepParam = "severity_weight"
)

// ParseSweepParam은 문자열을 SweepParam으로 변환한다.
func ParseSweepParam(s string) (SweepParam, error) {
	switch SweepParam(s) {
	case ParamOnset, ParamActive, ParamWeight:
		return SweepParam(s), nil
	default:
		return "", fmt.Errorf("eval: 알 수 없는 스윕 파라미터 %q (onset_threshold|active_threshold|severity_weight)", s)
	}
}

// ParseGrid는 "0.3,0.4,0.5" 또는 "0.3:0.7:0.1"(start:stop:step, stop 포함)을 값 목록으로 만든다.
func ParseGrid(s string) ([]float64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, fmt.Errorf("eval: 그리드가 비었다")
	}
	if strings.Contains(s, ":") {
		parts := strings.Split(s, ":")
		if len(parts) != 3 {
			return nil, fmt.Errorf("eval: 범위 문법은 start:stop:step (받은 값 %q)", s)
		}
		var f [3]float64
		for i, p := range parts {
			v, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
			if err != nil {
				return nil, fmt.Errorf("eval: 그리드 %q: %w", s, err)
			}
			f[i] = v
		}
		start, stop, step := f[0], f[1], f[2]
		if step <= 0 {
			return nil, fmt.Errorf("eval: step은 양수여야 한다 (받은 값 %v)", step)
		}
		if stop < start {
			return nil, fmt.Errorf("eval: stop(%v) < start(%v)", stop, start)
		}
		var out []float64
		// 부동소수 누적오차로 마지막 값이 빠지지 않도록 인덱스 곱셈 + eps 여유.
		const eps = 1e-9
		for i := 0; ; i++ {
			v := start + float64(i)*step
			if v > stop+eps {
				break
			}
			out = append(out, roundTo(v, 6))
		}
		return out, nil
	}
	var out []float64
	for _, p := range strings.Split(s, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		v, err := strconv.ParseFloat(p, 64)
		if err != nil {
			return nil, fmt.Errorf("eval: 그리드 %q: %w", s, err)
		}
		out = append(out, v)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("eval: 그리드에 값이 없다")
	}
	return out, nil
}

func roundTo(v float64, digits int) float64 {
	p := 1.0
	for i := 0; i < digits; i++ {
		p *= 10
	}
	return float64(int64(v*p+copysign(0.5, v))) / p
}

func copysign(a, b float64) float64 {
	if b < 0 {
		return -a
	}
	return a
}

// PatchCategory는 config **사본**의 지정 카테고리 파라미터를 바꿔 반환한다.
//
// YAML 파일을 쓰지 않는다 — 스윕은 메모리에서만 패치한다. 운영 YAML을 스윕이 덮어쓰면
// 중단된 실행이 설정을 오염된 상태로 남긴다.
//
// onset/active는 **카테고리 안 모든 클래스**에 적용된다(P4 class_defaults 이전이라
// 클래스별 값이 복붙돼 있는 현 스키마에 맞춘 동작).
func PatchCategory(cfg detect.EventDetectionConfig, category string, param SweepParam, value float64) (detect.EventDetectionConfig, error) {
	out := cloneConfig(cfg)
	found := false
	for ci := range out.Categories {
		if out.Categories[ci].Name != category {
			continue
		}
		found = true
		switch param {
		case ParamWeight:
			out.Categories[ci].SeverityWeight = value
		case ParamOnset:
			for k := range out.Categories[ci].Classes {
				out.Categories[ci].Classes[k].OnsetThreshold = value
			}
		case ParamActive:
			for k := range out.Categories[ci].Classes {
				out.Categories[ci].Classes[k].ActiveThreshold = value
			}
		}
	}
	if !found {
		return cfg, fmt.Errorf("eval: 카테고리 %q를 config에서 찾지 못했다", category)
	}
	return out, nil
}

// cloneConfig는 스윕이 원본을 오염시키지 않도록 깊은 복사한다(슬라이스 공유 차단).
func cloneConfig(cfg detect.EventDetectionConfig) detect.EventDetectionConfig {
	out := cfg
	out.Categories = make([]detect.CategorySpec, len(cfg.Categories))
	for i, c := range cfg.Categories {
		nc := c
		nc.Classes = append([]detect.ClassSpec(nil), c.Classes...)
		// SubpatternBonus.Rules도 클래스마다 슬라이스라 공유를 끊는다.
		for k := range nc.Classes {
			nc.Classes[k].SubpatternBonus.Rules =
				append([]detect.SubpatternRule(nil), nc.Classes[k].SubpatternBonus.Rules...)
		}
		nc.SustainedEscalation.Tiers =
			append([]detect.SustainedEscalationTier(nil), c.SustainedEscalation.Tiers...)
		out.Categories[i] = nc
	}
	return out
}

// SweepCell은 그리드 한 점의 집계 결과다.
type SweepCell struct {
	Value  float64
	Passed int
	Total  int
	// Detail은 클립별 요약(라벨=관측 한 줄)이다.
	Detail []string
}

// FormatSweepTable은 스윕 결과를 표로 만든다.
func FormatSweepTable(category string, param SweepParam, cells []SweepCell) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n스윕: %s.%s\n", category, param)
	fmt.Fprintf(&b, "%-12s %-10s\n", "값", "PASS/전체")
	fmt.Fprintf(&b, "%s\n", strings.Repeat("-", 24))
	for _, c := range cells {
		fmt.Fprintf(&b, "%-12.4g %d/%d\n", c.Value, c.Passed, c.Total)
	}
	return b.String()
}
