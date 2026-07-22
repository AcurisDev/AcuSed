package speech

import (
	"reflect"
	"strings"
	"testing"
)

// 섹션이 없으면 오늘의 DefaultConfig와 **정확히 동일**해야 한다.
// 이것이 "설정 외부화가 동작을 바꾸지 않았다"의 주 증명이다(GD-071).
func TestParseWithoutSectionEqualsDefault(t *testing.T) {
	got, err := ParseFromYAML([]byte("categories: []\nsome_other_key: 1\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, DefaultConfig()) {
		t.Fatalf("섹션 없음 → Default여야 한다\n got=%+v\nwant=%+v", got, DefaultConfig())
	}
}

func TestParseFullSection(t *testing.T) {
	got, err := ParseFromYAML([]byte(`
speech_fsm:
  evidence_labels: ["Speech", "Shout"]
  ema_alpha: 0.4
  enter_threshold: 0.5
  exit_threshold: 0.3
  candidate_hold_steps: 3
  silence_hangover_steps: 8
  lookback_seconds: 0.75
  lookahead_seconds: 0.25
`))
	if err != nil {
		t.Fatal(err)
	}
	want := Config{
		EvidenceLabels: []string{"Speech", "Shout"}, EmaAlpha: 0.4,
		EnterThreshold: 0.5, ExitThreshold: 0.3,
		CandidateHoldSteps: 3, SilenceHangoverSteps: 8,
		LookbackSeconds: 0.75, LookaheadSeconds: 0.25,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got=%+v\nwant=%+v", got, want)
	}
}

// 일부만 지정하면 나머지는 Default가 남아야 한다.
func TestParsePartialOverridesOnlyGivenFields(t *testing.T) {
	got, err := ParseFromYAML([]byte("speech_fsm:\n  enter_threshold: 0.55\n"))
	if err != nil {
		t.Fatal(err)
	}
	def := DefaultConfig()
	if got.EnterThreshold != 0.55 {
		t.Fatalf("enter_threshold = %v", got.EnterThreshold)
	}
	got.EnterThreshold = def.EnterThreshold
	if !reflect.DeepEqual(got, def) {
		t.Fatalf("지정하지 않은 필드가 변했다\n got=%+v\nwant=%+v", got, def)
	}
}

// "0을 명시"와 "미지정"이 구분돼야 한다(키 존재 검사 기반).
func TestParseExplicitZeroIsNotUnset(t *testing.T) {
	got, err := ParseFromYAML([]byte("speech_fsm:\n  lookback_seconds: 0\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got.LookbackSeconds != 0 {
		t.Fatalf("명시한 0이 반영되지 않았다: %v (Default %v)", got.LookbackSeconds, DefaultConfig().LookbackSeconds)
	}
}

// 조용히 망가지는 설정은 로드 시점에 거른다.
func TestParseRejectsBrokenConfigs(t *testing.T) {
	cases := map[string]string{
		// enter <= exit이면 히스테리시스가 무너져 채터링한다 — 실행해 보기 전엔 안 드러난다.
		"enter<=exit":       "speech_fsm:\n  enter_threshold: 0.2\n  exit_threshold: 0.35\n",
		"ema_alpha 0":       "speech_fsm:\n  ema_alpha: 0\n",
		"ema_alpha >1":      "speech_fsm:\n  ema_alpha: 1.5\n",
		"음수 hangover":       "speech_fsm:\n  silence_hangover_steps: -1\n",
		"evidence_labels 빈": "speech_fsm:\n  evidence_labels: []\n",
		"숫자 아닌 값":           "speech_fsm:\n  ema_alpha: \"빠르게\"\n",
		"라벨이 문자열 아님":        "speech_fsm:\n  evidence_labels: [1, 2]\n",
	}
	for name, src := range cases {
		if _, err := ParseFromYAML([]byte(src)); err == nil {
			t.Errorf("%s: 에러여야 한다", name)
		}
	}
}

func TestParseInvalidYAML(t *testing.T) {
	if _, err := ParseFromYAML([]byte("speech_fsm: [\n")); err == nil {
		t.Fatal("깨진 YAML은 에러여야 한다")
	} else if !strings.Contains(err.Error(), "speech") {
		t.Fatalf("에러 메시지에 패키지 맥락이 없다: %v", err)
	}
}
