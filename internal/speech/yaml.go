package speech

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

// LoadFromYAML은 운영 YAML의 **Go 확장 섹션** `speech_fsm:`을 읽어 Config를 만든다(GD-071).
//
// **왜 detect 로더와 분리했는가**: `internal/detect/yaml.go`는 Python 원본과의 parity 경로라
// 손대지 않는다(골든이 잠그고 있다). 같은 파일을 읽되 **다른 섹션만** 보는 별도 로더를 둔다.
// Python 원본 YAML에는 이 섹션이 없으므로 Go 정본(`go_port/configs/`)에서만 의미가 있고,
// 섹션이 없으면 DefaultConfig()가 그대로 나온다 — 하위호환.
//
// **왜 `internal/config`가 아니라 여기인가**: `speech`와 `asr`가 **이미 `internal/config`를
// import**하고 있어, config가 이들을 import하면 순환이 된다. 설정은 소비자 패키지에 둔다.
//
// **부분 지정**: 키가 있으면 그 값을, 없으면 Default를 쓴다(`detect/yaml.go`의
// `getFloat(m, key, def)` 관용구와 동일). 존재 검사 기반이라 "0을 명시"와 "미지정"이 구분된다.
func LoadFromYAML(path string) (Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return DefaultConfig(), err
	}
	return ParseFromYAML(raw)
}

// ParseFromYAML은 YAML 바이트에서 speech_fsm 섹션을 읽는다(파일 없이 테스트 가능).
func ParseFromYAML(raw []byte) (Config, error) {
	cfg := DefaultConfig()
	var doc map[string]interface{}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return cfg, fmt.Errorf("speech: YAML 파싱: %w", err)
	}
	sec, ok := doc["speech_fsm"].(map[string]interface{})
	if !ok {
		return cfg, nil // 섹션 없음 → 기본값 그대로(하위호환)
	}

	if v, ok := sec["evidence_labels"]; ok {
		items, ok := v.([]interface{})
		if !ok {
			return cfg, fmt.Errorf("speech: evidence_labels는 목록이어야 한다")
		}
		labels := make([]string, 0, len(items))
		for _, it := range items {
			s, ok := it.(string)
			if !ok {
				return cfg, fmt.Errorf("speech: evidence_labels 항목은 문자열이어야 한다: %v", it)
			}
			labels = append(labels, s)
		}
		if len(labels) == 0 {
			return cfg, fmt.Errorf("speech: evidence_labels가 비었다 — 발화 증거가 없으면 FSM이 영원히 IDLE이다")
		}
		cfg.EvidenceLabels = labels
	}

	var errs []string
	getF := func(key string, dst *float64) {
		if v, ok := sec[key]; ok {
			f, err := toFloat(v)
			if err != nil {
				errs = append(errs, fmt.Sprintf("%s: %v", key, err))
				return
			}
			*dst = f
		}
	}
	getI := func(key string, dst *int) {
		if v, ok := sec[key]; ok {
			n, ok := v.(int)
			if !ok {
				errs = append(errs, fmt.Sprintf("%s: 정수여야 한다(%v)", key, v))
				return
			}
			*dst = n
		}
	}

	getF("ema_alpha", &cfg.EmaAlpha)
	getF("enter_threshold", &cfg.EnterThreshold)
	getF("exit_threshold", &cfg.ExitThreshold)
	getI("candidate_hold_steps", &cfg.CandidateHoldSteps)
	getI("silence_hangover_steps", &cfg.SilenceHangoverSteps)
	getF("lookback_seconds", &cfg.LookbackSeconds)
	getF("lookahead_seconds", &cfg.LookaheadSeconds)

	if len(errs) > 0 {
		return cfg, fmt.Errorf("speech: speech_fsm 섹션: %v", errs)
	}
	if err := cfg.Validate(); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// Validate는 설정이 FSM을 동작 불가로 만들지 않는지 확인한다.
// **조용히 망가지는 것**을 막는 게 목적이다 — 예컨대 enter <= exit이면 히스테리시스가 무너져
// 상태가 채터링하는데, 실행해 보기 전엔 드러나지 않는다.
func (c Config) Validate() error {
	if c.EmaAlpha <= 0 || c.EmaAlpha > 1 {
		return fmt.Errorf("speech: ema_alpha는 (0,1] 범위여야 한다: %g", c.EmaAlpha)
	}
	if c.EnterThreshold <= c.ExitThreshold {
		return fmt.Errorf("speech: enter_threshold(%g)는 exit_threshold(%g)보다 커야 한다(히스테리시스)",
			c.EnterThreshold, c.ExitThreshold)
	}
	if c.CandidateHoldSteps < 0 || c.SilenceHangoverSteps < 0 {
		return fmt.Errorf("speech: hold/hangover steps는 음수일 수 없다")
	}
	if c.LookbackSeconds < 0 || c.LookaheadSeconds < 0 {
		return fmt.Errorf("speech: lookback/lookahead_seconds는 음수일 수 없다")
	}
	if len(c.EvidenceLabels) == 0 {
		return fmt.Errorf("speech: evidence_labels가 비었다")
	}
	return nil
}

// toFloat는 YAML이 int로 파싱한 값도 받아준다(`ema_alpha: 1`처럼 쓸 수 있게).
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
