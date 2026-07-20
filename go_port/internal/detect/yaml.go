package detect

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// LoadConfigFromYAML은 YAML 파일에서 EventDetectionConfig를 로드한다.
// 대응: event_detection_config.py load_config_from_yaml.
// YAML에 없는 필드는 dataclass 기본값을 쓰고, top-level `defaults`가 있으면 카테고리/클래스에 deep-merge한다.
func LoadConfigFromYAML(path string) (EventDetectionConfig, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return EventDetectionConfig{}, err
	}
	return ParseConfigYAML(raw)
}

// ParseConfigYAML은 YAML 바이트에서 설정을 파싱한다.
func ParseConfigYAML(raw []byte) (EventDetectionConfig, error) {
	var root interface{}
	if err := yaml.Unmarshal(raw, &root); err != nil {
		return EventDetectionConfig{}, err
	}
	data := asMap(root) // nil → 빈 map

	levelGate := levelGateFromDict(asMap(data["level_gate"]))

	defaults := asMap(data["defaults"])
	catsData := asSlice(data["categories"])
	var categories []CategorySpec
	if len(defaults) > 0 {
		for _, c := range catsData {
			cd := asMap(c)
			cat, err := categoryFromDictWithDefaults(cd, defaults)
			if err != nil {
				return EventDetectionConfig{}, err
			}
			categories = append(categories, cat)
		}
	} else {
		for _, c := range catsData {
			cat, err := categoryFromDict(asMap(c))
			if err != nil {
				return EventDetectionConfig{}, err
			}
			categories = append(categories, cat)
		}
	}

	aggregate := defaultAggregate()
	if aggData := asMap(data["aggregate"]); len(aggData) > 0 {
		aggregate = aggregateFromDict(aggData)
	}

	// aggregate_groups는 Go 확장(GD-070). 키가 없으면 nil → 기존 SUM 경로 그대로.
	groups, err := aggregateGroupsFromData(data["aggregate_groups"], categories)
	if err != nil {
		return EventDetectionConfig{}, err
	}

	return EventDetectionConfig{
		Categories:              categories,
		Aggregate:               aggregate,
		LevelGate:               levelGate,
		AggregateGroups:         groups,
		PollTimeoutS:            getFloat(data, "poll_timeout_s", 0.5),
		EmitClassEvents:         getBool(data, "emit_class_events", true),
		EmitSeverityEvents:      getBool(data, "emit_severity_events", true),
		EnableFsmTransitionLogs: getBool(data, "enable_fsm_transition_logs", true),
	}, nil
}

// ---------------------------------------------------------------------------
// _from_dict 대응
// ---------------------------------------------------------------------------

func classSpecFromDict(d map[string]interface{}) (ClassSpec, error) {
	def := defaultClassSpec()
	label, ok := d["label"]
	if !ok {
		return ClassSpec{}, fmt.Errorf("detect: class spec missing 'label'")
	}
	return ClassSpec{
		Label:            fmt.Sprintf("%v", label),
		EmaAlpha:         getFloat(d, "ema_alpha", def.EmaAlpha),
		PeakHoldGamma:    getFloat(d, "peak_hold_gamma", def.PeakHoldGamma),
		OnsetThreshold:   getFloat(d, "onset_threshold", def.OnsetThreshold),
		ActiveThreshold:  getFloat(d, "active_threshold", def.ActiveThreshold),
		DecayThreshold:   getFloat(d, "decay_threshold", def.DecayThreshold),
		IdleThreshold:    getFloat(d, "idle_threshold", def.IdleThreshold),
		OnsetHoldSteps:   getInt(d, "onset_hold_steps", def.OnsetHoldSteps),
		DecayHoldSteps:   getInt(d, "decay_hold_steps", def.DecayHoldSteps),
		RecentLatchSteps: getInt(d, "recent_latch_steps", def.RecentLatchSteps),
		SubpatternBonus:  subpatternBonusFromDict(asMap(d["subpattern_bonus"])),
	}, nil
}

func subpatternRuleFromDict(d map[string]interface{}) SubpatternRule {
	def := defaultSubpatternRule()
	var labels []string
	for _, x := range asSlice(d["any_of"]) {
		s := strings.TrimSpace(fmt.Sprintf("%v", x))
		if s != "" {
			labels = append(labels, s)
		}
	}
	return SubpatternRule{
		AnyOf:    labels,
		MinScore: getFloat(d, "min_score", def.MinScore),
		Weight:   getFloat(d, "weight", def.Weight),
	}
}

func subpatternBonusFromDict(d map[string]interface{}) SubpatternBonusConfig {
	def := defaultSubpatternBonus()
	var rules []SubpatternRule
	for _, r := range asSlice(d["rules"]) {
		if rm, ok := toMap(r); ok {
			rules = append(rules, subpatternRuleFromDict(rm))
		}
	}
	mode := strings.ToLower(strings.TrimSpace(getString(d, "mode", def.Mode)))
	if mode == "" {
		mode = "additive"
	}
	if mode != "additive" && mode != "multiplicative" {
		mode = "additive"
	}
	return SubpatternBonusConfig{
		Enabled:              getBool(d, "enabled", false),
		Mode:                 mode,
		PostOnsetWindowSteps: intMax(1, getInt(d, "post_onset_window_steps", def.PostOnsetWindowSteps)),
		RequireAnchorRecent:  getBool(d, "require_anchor_recent", def.RequireAnchorRecent),
		MinRmsDb:             getFloat(d, "min_rms_db", def.MinRmsDb),
		BonusCap:             maxFloat(0.0, getFloat(d, "bonus_cap", def.BonusCap)),
		Rules:                rules,
	}
}

func repeatConfigFromDict(d map[string]interface{}) RepeatConfig {
	def := defaultRepeatConfig()
	return RepeatConfig{
		Enabled:          getBool(d, "enabled", false),
		WindowSteps:      getInt(d, "window_steps", def.WindowSteps),
		MinActiveHits:    getInt(d, "min_active_hits", def.MinActiveHits),
		RepeatLatchSteps: getInt(d, "repeat_latch_steps", def.RepeatLatchSteps),
	}
}

func softPolicyFromDict(d map[string]interface{}) SoftPolicyConfig {
	return SoftPolicyConfig{NoConfirmAlone: getBool(d, "no_confirm_alone", false)}
}

func sustainedTierFromDict(d map[string]interface{}) SustainedEscalationTier {
	def := defaultSustainedTier()
	return SustainedEscalationTier{
		AfterSteps: intMax(1, getInt(d, "after_steps", def.AfterSteps)),
		Multiplier: maxFloat(1.0, getFloat(d, "multiplier", def.Multiplier)),
	}
}

func sustainedFromDict(d map[string]interface{}) SustainedEscalationConfig {
	var tiers []SustainedEscalationTier
	for _, t := range asSlice(d["tiers"]) {
		if tm, ok := toMap(t); ok {
			tiers = append(tiers, sustainedTierFromDict(tm))
		}
	}
	// after_steps 오름차순 정렬(안정 정렬로 동점 순서 보존).
	sort.SliceStable(tiers, func(i, j int) bool { return tiers[i].AfterSteps < tiers[j].AfterSteps })
	return SustainedEscalationConfig{
		Enabled: getBool(d, "enabled", false),
		Tiers:   tiers,
	}
}

func cooccurLatchFromDict(d map[string]interface{}) CooccurLatchConfig {
	def := defaultCooccurLatch()
	return CooccurLatchConfig{
		Enabled:        getBool(d, "enabled", false),
		MinLabels:      intMax(1, getInt(d, "min_labels", def.MinLabels)),
		LatchSteps:     intMax(1, getInt(d, "latch_steps", def.LatchSteps)),
		ScoreThreshold: getFloat(d, "score_threshold", def.ScoreThreshold),
	}
}

func levelGateFromDict(d map[string]interface{}) LevelGateConfig {
	def := defaultLevelGate()
	return LevelGateConfig{
		MinRmsDbForOnset:      getFloat(d, "min_rms_db_for_onset", def.MinRmsDbForOnset),
		SilenceRmsDb:          getFloat(d, "silence_rms_db", def.SilenceRmsDb),
		WeightLminDb:          getFloat(d, "weight_lmin_db", def.WeightLminDb),
		WeightLmaxDb:          getFloat(d, "weight_lmax_db", def.WeightLmaxDb),
		SilenceDecayHoldScale: getFloat(d, "silence_decay_hold_scale", def.SilenceDecayHoldScale),
	}
}

func levelResidualFromDict(d map[string]interface{}) LevelResidualConfig {
	def := defaultLevelResidual()
	return LevelResidualConfig{
		MinRmsDb:   getFloat(d, "min_rms_db", def.MinRmsDb),
		RmsFloorDb: getFloat(d, "rms_floor_db", def.RmsFloorDb),
		RmsCeilDb:  getFloat(d, "rms_ceil_db", def.RmsCeilDb),
	}
}

func aggregateFromDict(d map[string]interface{}) AggregateFsmConfig {
	def := defaultAggregate()
	return AggregateFsmConfig{
		AttentionThreshold:     getFloat(d, "attention_threshold", def.AttentionThreshold),
		WarningThreshold:       getFloat(d, "warning_threshold", def.WarningThreshold),
		EmergencyThreshold:     getFloat(d, "emergency_threshold", def.EmergencyThreshold),
		NormalThreshold:        getFloat(d, "normal_threshold", def.NormalThreshold),
		AttentionDownThreshold: getFloat(d, "attention_down_threshold", def.AttentionDownThreshold),
		WarningDownThreshold:   getFloat(d, "warning_down_threshold", def.WarningDownThreshold),
		HoldSteps:              getInt(d, "hold_steps", def.HoldSteps),
		EmergencyConfirmSteps:  intMax(0, getInt(d, "emergency_confirm_steps", def.EmergencyConfirmSteps)),
		ScoreInfluence:         clamp(getFloat(d, "score_influence", def.ScoreInfluence), 0.0, 1.0),
	}
}

// categoryFromDict은 defaults 없이 카테고리를 만든다(대응: _category_spec_from_dict).
func categoryFromDict(d map[string]interface{}) (CategorySpec, error) {
	name, ok := d["name"]
	if !ok {
		return CategorySpec{}, fmt.Errorf("detect: category missing 'name'")
	}
	var classes []ClassSpec
	for _, c := range asSlice(d["classes"]) {
		cs, err := classSpecFromDict(asMap(c))
		if err != nil {
			return CategorySpec{}, err
		}
		classes = append(classes, cs)
	}
	return CategorySpec{
		Name:                fmt.Sprintf("%v", name),
		SeverityWeight:      getFloat(d, "severity_weight", 1.0),
		Classes:             classes,
		Mode:                getString(d, "mode", "normal"),
		LevelResidual:       levelResidualFromDict(asMap(d["level_residual"])),
		Repeat:              repeatConfigFromDict(asMap(d["repeat"])),
		SoftPolicy:          softPolicyFromDict(asMap(d["soft_policy"])),
		CooccurLatch:        cooccurLatchFromDict(asMap(d["cooccur_latch"])),
		SustainedEscalation: sustainedFromDict(asMap(d["sustained_escalation"])),
	}, nil
}

// categoryFromDictWithDefaults은 defaults를 병합해 카테고리를 만든다
// (대응: _category_spec_from_dict_with_defaults).
func categoryFromDictWithDefaults(d, defaults map[string]interface{}) (CategorySpec, error) {
	name, ok := d["name"]
	if !ok {
		return CategorySpec{}, fmt.Errorf("detect: category missing 'name'")
	}
	mergedCat := deepMerge(defaults, d)

	repeat := repeatConfigFromDict(asMap(mergedCat["repeat"]))
	cooccur := cooccurLatchFromDict(asMap(mergedCat["cooccur_latch"]))
	sustained := sustainedFromDict(asMap(mergedCat["sustained_escalation"]))
	// level_residual: 카테고리 레벨만(defaults 전파 없음).
	lvlRes := levelResidualFromDict(asMap(d["level_residual"]))

	// soft_policy: defaults + category override.
	softMerged := deepMerge(asMap(defaults["soft_policy"]), asMap(d["soft_policy"]))
	soft := softPolicyFromDict(softMerged)

	// class defaults = defaults에서 nested(repeat/soft_policy/cooccur_latch/sustained_escalation/level_residual) 제거.
	classDefaults := shallowCopy(defaults)
	delete(classDefaults, "repeat")
	delete(classDefaults, "soft_policy")
	delete(classDefaults, "cooccur_latch")
	delete(classDefaults, "sustained_escalation")
	delete(classDefaults, "level_residual")

	var classes []ClassSpec
	for _, c := range asSlice(d["classes"]) {
		mergedCls := deepMerge(classDefaults, asMap(c))
		cs, err := classSpecFromDict(mergedCls)
		if err != nil {
			return CategorySpec{}, err
		}
		classes = append(classes, cs)
	}

	// severity_weight: category → defaults → 1.0.
	sw := getFloat(d, "severity_weight", getFloat(mergedCat, "severity_weight", 1.0))

	return CategorySpec{
		Name:                fmt.Sprintf("%v", name),
		SeverityWeight:      sw,
		Classes:             classes,
		Mode:                getString(d, "mode", "normal"),
		LevelResidual:       lvlRes,
		Repeat:              repeat,
		SoftPolicy:          soft,
		CooccurLatch:        cooccur,
		SustainedEscalation: sustained,
	}, nil
}

// ---------------------------------------------------------------------------
// map 유틸 (Python dict.get / deep_merge 대응)
// ---------------------------------------------------------------------------

// deepMerge는 base에 override를 재귀 병합한다(base 불변). 대응: _deep_merge_dict.
func deepMerge(base, override map[string]interface{}) map[string]interface{} {
	out := shallowCopy(base)
	for k, v := range override {
		vm, vIsMap := toMap(v)
		if ov, ok := out[k]; ok {
			if om, oIsMap := toMap(ov); oIsMap && vIsMap {
				out[k] = deepMerge(om, vm)
				continue
			}
		}
		out[k] = v
	}
	return out
}

func shallowCopy(m map[string]interface{}) map[string]interface{} {
	out := make(map[string]interface{}, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// toMap은 v가 map이면 string-keyed map으로 정규화한다(yaml.v3는 map[string]interface{} 반환).
func toMap(v interface{}) (map[string]interface{}, bool) {
	switch m := v.(type) {
	case map[string]interface{}:
		return m, true
	case map[interface{}]interface{}:
		out := make(map[string]interface{}, len(m))
		for k, val := range m {
			out[fmt.Sprintf("%v", k)] = val
		}
		return out, true
	default:
		return nil, false
	}
}

// asMap은 v를 map으로 보되, 아니면 빈 map을 반환한다(Python `d.get(k, {}) or {}` 대응).
func asMap(v interface{}) map[string]interface{} {
	if m, ok := toMap(v); ok {
		return m
	}
	return map[string]interface{}{}
}

// asSlice는 v를 슬라이스로 보되, 아니면 빈 슬라이스를 반환한다.
func asSlice(v interface{}) []interface{} {
	if s, ok := v.([]interface{}); ok {
		return s
	}
	return nil
}

func getFloat(m map[string]interface{}, key string, def float64) float64 {
	v, ok := m[key]
	if !ok || v == nil {
		return def
	}
	switch x := v.(type) {
	case float64:
		return x
	case float32:
		return float64(x)
	case int:
		return float64(x)
	case int64:
		return float64(x)
	default:
		return def
	}
}

func getInt(m map[string]interface{}, key string, def int) int {
	v, ok := m[key]
	if !ok || v == nil {
		return def
	}
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case float64:
		return int(x)
	default:
		return def
	}
}

func getBool(m map[string]interface{}, key string, def bool) bool {
	v, ok := m[key]
	if !ok || v == nil {
		return def
	}
	if b, ok := v.(bool); ok {
		return b
	}
	return def
}

func getString(m map[string]interface{}, key, def string) string {
	v, ok := m[key]
	if !ok || v == nil {
		return def
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprintf("%v", v)
}

func maxFloat(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

// aggregateGroupsFromData는 `aggregate_groups`를 파싱·검증한다(Go 확장, GD-070).
//
// 검증을 로더에서 강하게 하는 이유: 잘못 선언된 그룹은 **조용히 점수를 억제**해
// "왜 EMERGENCY가 안 뜨지"로 나타난다. 런타임에 무시하지 말고 로드 시점에 거부한다.
func aggregateGroupsFromData(v interface{}, categories []CategorySpec) ([]AggregateGroupSpec, error) {
	items := asSlice(v)
	if len(items) == 0 {
		return nil, nil
	}
	known := make(map[string]bool, len(categories))
	for _, c := range categories {
		known[c.Name] = true
	}
	seen := map[string]string{} // 카테고리 → 이미 속한 그룹
	var out []AggregateGroupSpec
	for i, it := range items {
		gd := asMap(it)
		name, _ := gd["name"].(string)
		if name == "" {
			return nil, fmt.Errorf("detect: aggregate_groups[%d]: 'name'이 필요하다", i)
		}
		mode, _ := gd["mode"].(string)
		if mode == "" {
			mode = GroupModeMax
		}
		if mode != GroupModeMax && mode != GroupModeResidualMax {
			return nil, fmt.Errorf("detect: aggregate_groups[%q]: 알 수 없는 mode %q (%s|%s)",
				name, mode, GroupModeMax, GroupModeResidualMax)
		}
		catsRaw := asSlice(gd["categories"])
		if len(catsRaw) == 0 {
			return nil, fmt.Errorf("detect: aggregate_groups[%q]: 'categories'가 비었다", name)
		}
		var cats []string
		for _, cv := range catsRaw {
			cn, _ := cv.(string)
			if cn == "" {
				return nil, fmt.Errorf("detect: aggregate_groups[%q]: 빈 카테고리 이름", name)
			}
			if !known[cn] {
				return nil, fmt.Errorf("detect: aggregate_groups[%q]: 카테고리 %q가 config에 없다", name, cn)
			}
			if g, dup := seen[cn]; dup {
				return nil, fmt.Errorf("detect: 카테고리 %q가 그룹 %q와 %q에 중복 선언됐다", cn, g, name)
			}
			seen[cn] = name
			cats = append(cats, cn)
		}
		sec := getFloat(gd, "secondary_weight", 0.0)
		if sec < 0.0 || sec > 1.0 {
			return nil, fmt.Errorf("detect: aggregate_groups[%q]: secondary_weight %v는 [0,1] 범위여야 한다", name, sec)
		}
		if sec != 0.0 && mode != GroupModeMax {
			return nil, fmt.Errorf("detect: aggregate_groups[%q]: secondary_weight는 mode=max에서만 쓴다", name)
		}
		out = append(out, AggregateGroupSpec{Name: name, Mode: mode, Categories: cats, SecondaryWeight: sec})
	}
	return out, nil
}
