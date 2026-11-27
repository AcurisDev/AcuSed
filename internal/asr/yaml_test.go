package asr

import (
	"reflect"
	"testing"
)

// 섹션이 없으면 오늘의 Default와 **정확히 동일**해야 한다(GD-071의 주 증명).
func TestParseWithoutSectionEqualsDefaults(t *testing.T) {
	cfg, pre, err := ParseFromYAML([]byte("categories: []\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cfg, DefaultConfig()) {
		t.Fatalf("Config가 Default와 다르다\n got=%+v\nwant=%+v", cfg, DefaultConfig())
	}
	if !reflect.DeepEqual(pre, DefaultPreprocessConfig()) {
		t.Fatalf("PreprocessConfig가 Default와 다르다\n got=%+v\nwant=%+v", pre, DefaultPreprocessConfig())
	}
}

func TestParseFullSection(t *testing.T) {
	cfg, pre, err := ParseFromYAML([]byte(`
asr:
  trigger_category: human_shout
  max_audio_seconds: 3.0
  lookback_seconds: 1.0
  tail_margin_seconds: 0.25
  min_segment_seconds: 0.4
  collect_timeout_seconds: 2.0
  cooldown_seconds: 0.5
  poll_timeout_seconds: 0.2
  preprocess:
    normalize_peak: true
    noise_gate_enabled: true
    noise_gate_threshold_db: -25.0
    trim_silence: false
    trim_threshold_db: -40.0
    trim_margin_s: 0.1
    trim_frame_length: 256
`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.TriggerCategory != "human_shout" || cfg.MaxAudioSeconds != 3.0 || cfg.PollTimeoutS != 0.2 {
		t.Fatalf("Config 파싱 실패: %+v", cfg)
	}
	if !pre.NormalizePeak || !pre.NoiseGateEnabled || pre.TrimSilence || pre.TrimFrameLength != 256 {
		t.Fatalf("PreprocessConfig 파싱 실패: %+v", pre)
	}
	// Enabled/DebugWavDir는 YAML로 받지 않는다(실행 스위치·디버그 편의).
	if cfg.Enabled || cfg.DebugWavDir != "" {
		t.Fatalf("Enabled/DebugWavDir는 YAML에서 오면 안 된다: %+v", cfg)
	}
}

func TestParsePartialOverridesOnlyGivenFields(t *testing.T) {
	cfg, pre, err := ParseFromYAML([]byte("asr:\n  cooldown_seconds: 2.0\n"))
	if err != nil {
		t.Fatal(err)
	}
	def := DefaultConfig()
	if cfg.CooldownSeconds != 2.0 {
		t.Fatalf("cooldown = %v", cfg.CooldownSeconds)
	}
	cfg.CooldownSeconds = def.CooldownSeconds
	if !reflect.DeepEqual(cfg, def) {
		t.Fatalf("지정하지 않은 필드가 변했다\n got=%+v\nwant=%+v", cfg, def)
	}
	if !reflect.DeepEqual(pre, DefaultPreprocessConfig()) {
		t.Fatalf("preprocess 섹션이 없는데 변했다: %+v", pre)
	}
}

// preprocess만 지정해도 상위 필드는 Default여야 한다.
func TestParsePreprocessOnly(t *testing.T) {
	cfg, pre, err := ParseFromYAML([]byte("asr:\n  preprocess:\n    trim_silence: false\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cfg, DefaultConfig()) {
		t.Fatalf("Config가 변했다: %+v", cfg)
	}
	if pre.TrimSilence {
		t.Fatal("trim_silence=false가 반영되지 않았다")
	}
	if pre.TrimThresholdDb != DefaultPreprocessConfig().TrimThresholdDb {
		t.Fatalf("지정하지 않은 preprocess 필드가 변했다: %+v", pre)
	}
}

// "0을 명시"와 "미지정" 구분(키 존재 검사).
func TestParseExplicitZeroIsNotUnset(t *testing.T) {
	cfg, _, err := ParseFromYAML([]byte("asr:\n  cooldown_seconds: 0\n"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.CooldownSeconds != 0 {
		t.Fatalf("명시한 0이 반영되지 않았다: %v", cfg.CooldownSeconds)
	}
}

// 조용히 스테이지를 망가뜨리는 값은 로드 시점에 거른다.
func TestParseRejectsBrokenConfigs(t *testing.T) {
	cases := map[string]string{
		"trigger_category 빈":      "asr:\n  trigger_category: \"\"\n",
		"max_audio 0":             "asr:\n  max_audio_seconds: 0\n",
		"min_segment > max_audio": "asr:\n  min_segment_seconds: 5.0\n",
		"collect_timeout 0":       "asr:\n  collect_timeout_seconds: 0\n",
		"poll_timeout 0":          "asr:\n  poll_timeout_seconds: 0\n",
		"음수 lookback":             "asr:\n  lookback_seconds: -1\n",
		// 0이면 전처리에서 나눗셈 위험 + 트리밍 무효화.
		"trim_frame_length 0": "asr:\n  preprocess:\n    trim_frame_length: 0\n",
		"preprocess가 매핑 아님":   "asr:\n  preprocess: 3\n",
		"숫자 아닌 값":             "asr:\n  cooldown_seconds: 느리게\n",
	}
	for name, src := range cases {
		if _, _, err := ParseFromYAML([]byte(src)); err == nil {
			t.Errorf("%s: 에러여야 한다", name)
		}
	}
}
