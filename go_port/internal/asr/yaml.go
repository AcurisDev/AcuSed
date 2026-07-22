package asr

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

// LoadFromYAML은 운영 YAML의 **Go 확장 섹션** `asr:`을 읽어 Config/PreprocessConfig를
// 만든다(GD-071). 설계 근거는 speech 쪽과 동일하다 — `internal/detect/yaml.go`(parity 경로)를
// 건드리지 않고 같은 파일의 다른 섹션만 읽으며, `internal/config`는 asr가 이미 import하고
// 있어 순환이 되므로 로더를 소비자 패키지에 둔다.
//
// 섹션이 없으면 DefaultConfig()/DefaultPreprocessConfig() 그대로다(하위호환).
// 부분 지정은 키 존재 검사 기반이라 "0을 명시"와 "미지정"이 구분된다.
//
// `Enabled`와 `DebugWavDir`는 **YAML로 받지 않는다**: 전자는 `--enable-asr` 플래그가 정하는
// 실행 스위치이고, 후자는 디버그 편의라 설정 파일에 남으면 의도치 않게 WAV를 쏟아낸다.
func LoadFromYAML(path string) (Config, PreprocessConfig, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return DefaultConfig(), DefaultPreprocessConfig(), err
	}
	return ParseFromYAML(raw)
}

// ParseFromYAML은 YAML 바이트에서 asr 섹션을 읽는다(파일 없이 테스트 가능).
func ParseFromYAML(raw []byte) (Config, PreprocessConfig, error) {
	cfg := DefaultConfig()
	pre := DefaultPreprocessConfig()

	var doc map[string]interface{}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return cfg, pre, fmt.Errorf("asr: YAML 파싱: %w", err)
	}
	sec, ok := doc["asr"].(map[string]interface{})
	if !ok {
		return cfg, pre, nil // 섹션 없음 → 기본값(하위호환)
	}

	var errs []string
	getF := func(m map[string]interface{}, key string, dst *float64) {
		if v, ok := m[key]; ok {
			f, err := toFloat(v)
			if err != nil {
				errs = append(errs, fmt.Sprintf("%s: %v", key, err))
				return
			}
			*dst = f
		}
	}
	getI := func(m map[string]interface{}, key string, dst *int) {
		if v, ok := m[key]; ok {
			n, ok := v.(int)
			if !ok {
				errs = append(errs, fmt.Sprintf("%s: 정수여야 한다(%v)", key, v))
				return
			}
			*dst = n
		}
	}
	getB := func(m map[string]interface{}, key string, dst *bool) {
		if v, ok := m[key]; ok {
			b, ok := v.(bool)
			if !ok {
				errs = append(errs, fmt.Sprintf("%s: true/false여야 한다(%v)", key, v))
				return
			}
			*dst = b
		}
	}

	if v, ok := sec["trigger_category"]; ok {
		s, ok := v.(string)
		if !ok || s == "" {
			return cfg, pre, fmt.Errorf("asr: trigger_category는 비어 있지 않은 문자열이어야 한다")
		}
		cfg.TriggerCategory = s
	}
	getF(sec, "max_audio_seconds", &cfg.MaxAudioSeconds)
	getF(sec, "lookback_seconds", &cfg.LookbackSeconds)
	getF(sec, "tail_margin_seconds", &cfg.TailMarginSeconds)
	getF(sec, "min_segment_seconds", &cfg.MinSegmentSeconds)
	getF(sec, "collect_timeout_seconds", &cfg.CollectTimeoutSeconds)
	getF(sec, "cooldown_seconds", &cfg.CooldownSeconds)
	getF(sec, "poll_timeout_seconds", &cfg.PollTimeoutS)

	if v, ok := sec["preprocess"]; ok {
		pm, ok := v.(map[string]interface{})
		if !ok {
			return cfg, pre, fmt.Errorf("asr: preprocess는 매핑이어야 한다")
		}
		getB(pm, "normalize_peak", &pre.NormalizePeak)
		getB(pm, "noise_gate_enabled", &pre.NoiseGateEnabled)
		getF(pm, "noise_gate_threshold_db", &pre.NoiseGateThresholdDb)
		getB(pm, "trim_silence", &pre.TrimSilence)
		getF(pm, "trim_threshold_db", &pre.TrimThresholdDb)
		getF(pm, "trim_margin_s", &pre.TrimMarginS)
		getI(pm, "trim_frame_length", &pre.TrimFrameLength)
	}

	if len(errs) > 0 {
		return cfg, pre, fmt.Errorf("asr: asr 섹션: %v", errs)
	}
	if err := validate(cfg, pre); err != nil {
		return cfg, pre, err
	}
	return cfg, pre, nil
}

// validate는 스테이지를 조용히 망가뜨리는 값을 거른다.
func validate(c Config, p PreprocessConfig) error {
	if c.TriggerCategory == "" {
		return fmt.Errorf("asr: trigger_category가 비었다")
	}
	if c.MaxAudioSeconds <= 0 {
		return fmt.Errorf("asr: max_audio_seconds는 양수여야 한다: %g", c.MaxAudioSeconds)
	}
	if c.MinSegmentSeconds < 0 || c.LookbackSeconds < 0 || c.TailMarginSeconds < 0 {
		return fmt.Errorf("asr: lookback/tail_margin/min_segment_seconds는 음수일 수 없다")
	}
	if c.MinSegmentSeconds > c.MaxAudioSeconds {
		return fmt.Errorf("asr: min_segment_seconds(%g) > max_audio_seconds(%g) — 모든 구간이 스킵된다",
			c.MinSegmentSeconds, c.MaxAudioSeconds)
	}
	if c.CollectTimeoutSeconds <= 0 {
		return fmt.Errorf("asr: collect_timeout_seconds는 양수여야 한다: %g", c.CollectTimeoutSeconds)
	}
	if c.CooldownSeconds < 0 {
		return fmt.Errorf("asr: cooldown_seconds는 음수일 수 없다")
	}
	if c.PollTimeoutS <= 0 {
		return fmt.Errorf("asr: poll_timeout_seconds는 양수여야 한다: %g", c.PollTimeoutS)
	}
	// TrimFrameLength=0은 전처리에서 나눗셈 위험 + 트리밍 무효화다(app.Run도 방어하고 있다).
	if p.TrimFrameLength <= 0 {
		return fmt.Errorf("asr: preprocess.trim_frame_length는 양수여야 한다: %d", p.TrimFrameLength)
	}
	return nil
}

func toFloat(v interface{}) (float64, error) {
	switch t := v.(type) {
	case float64:
		return t, nil
	case int:
		return float64(t), nil
	default:
		return 0, fmt.Errorf("숫자여야 한다(%v)", v)
	}
}
