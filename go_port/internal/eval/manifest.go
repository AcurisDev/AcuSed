// Package eval은 리플레이 기반 튜닝·회귀 하네스의 **순수 로직**이다(신규 설계, 포팅 아님).
//
// 임계값 튜닝을 "마이크 재실행 반복"에서 "녹음 클립 + 기대치 선언 + 자동 평가"로 바꾸고,
// 동시에 **행동 회귀 스위트**가 된다 — 골든 parity는 "Python과 같은가"를 잠그지만
// "감지 품질이 나빠지지 않았는가"는 아무도 잠그지 않고 있었다(Review_Improve P1).
//
// 이 패키지는 **오프라인 소비자**다: detect 코어·실시간 경로를 일절 수정하지 않는다.
// 매니페스트 파싱·판정·집계는 전부 여기(tag·모델·클립 없이 단위 테스트 가능)에 두고,
// 실제 리플레이 배선만 cmd/acu-sed-eval이 담당한다(기존 `classify` 분리 관례와 동일).
package eval

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Expect는 한 클립의 기대치다. **모든 필드가 선택적**이며, 지정한 것만 판정한다.
// 정수 필드가 포인터인 이유: 0을 "미지정"이 아니라 "0이어야 한다"로 표현하기 위함.
type Expect struct {
	// FinalSeverity는 리플레이 종료 시점 레벨(NORMAL/ATTENTION/WARNING/EMERGENCY).
	FinalSeverity string `yaml:"final_severity,omitempty"`
	// MaxSeverity는 리플레이 중 **도달한 최고** 레벨. 짧은 이벤트는 종료 시점엔 이미
	// 하강해 있을 수 있어(디케이), 감지 여부는 보통 이쪽이 실질 지표다.
	MaxSeverity string `yaml:"max_severity,omitempty"`
	// MustIncludeCategories는 한 번이라도 점화(비-IDLE)돼야 하는 카테고리.
	MustIncludeCategories []string `yaml:"must_include_categories,omitempty"`
	// MustNotTrigger는 점화되면 안 되는 카테고리(오탐 감시).
	MustNotTrigger []string `yaml:"must_not_trigger,omitempty"`
	MinClassEvents *int     `yaml:"min_class_events,omitempty"`
	MaxClassEvents *int     `yaml:"max_class_events,omitempty"`
	// MinAggregate/MaxAggregate는 aggregate 점수 **최댓값**의 허용 범위다.
	MinAggregate *float64 `yaml:"min_aggregate,omitempty"`
	MaxAggregate *float64 `yaml:"max_aggregate,omitempty"`
	// MinSegmentCmds/MaxSegmentCmds는 Speech FSM이 **확정한 세그먼트 수**다(015).
	// `enable_speech_fsm: true`인 클립에서만 의미가 있다.
	//
	// **왜 detect 이벤트와 별개인가**: detect human_speech는 `max(EMA, peak_hold)`를 0.60과
	// 비교해 "음성이 났다"를 알리고(이벤트/severity/ASR 트리거), Speech FSM은 **EMA만**을
	// 0.35와 비교해 발화의 시작·끝 **경계**를 정한다(컷팅). 보는 신호도 임계값도 다르므로
	// 한쪽이 잡혔다고 다른 쪽이 잡히지 않는다 — 두 층을 따로 고정해야 회귀가 잡힌다.
	MinSegmentCmds *int `yaml:"min_segment_cmds,omitempty"`
	MaxSegmentCmds *int `yaml:"max_segment_cmds,omitempty"`
}

// Clip은 매니페스트의 한 항목이다.
type Clip struct {
	Wav string `yaml:"wav"`
	// Note는 사람용 메모(판정에 쓰이지 않는다). 기준선과 도메인 기대가 어긋나는 항목에
	// `TODO(tuning):`를 남기는 자리다.
	Note string `yaml:"note,omitempty"`
	// EnableSpeechFsm은 이 클립에서 Speech FSM 스테이지를 함께 돌린다(기본 off, 015).
	//
	// **왜 전역이 아니라 클립별 opt-in인가**: Speech FSM을 켜면 sed_score가 raw 큐 + tee로
	// fan-out된다(GD-029). detect 소비 경로는 불변이지만 큐/goroutine이 하나 늘어 드롭
	// 거동이 이론적으로 달라질 수 있다. 기존 12클립 기준선(013)을 **건드리지 않기 위해**
	// 발화 클립에서만 켠다.
	EnableSpeechFsm bool   `yaml:"enable_speech_fsm,omitempty"`
	Expect          Expect `yaml:"expect"`
}

// Manifest는 클립 목록 + 평가 설정이다.
type Manifest struct {
	// ConfigPath는 detect YAML 경로(비우면 러너의 --config, 그것도 없으면 DefaultConfig).
	ConfigPath string `yaml:"config,omitempty"`
	Clips      []Clip `yaml:"clips"`
}

// LoadManifest는 매니페스트 YAML을 읽어 검증한다.
func LoadManifest(path string) (Manifest, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Manifest{}, err
	}
	return ParseManifest(raw)
}

// ParseManifest는 매니페스트 바이트를 파싱·검증한다(파일 없이 테스트 가능).
func ParseManifest(raw []byte) (Manifest, error) {
	var m Manifest
	// KnownFields: 오타난 키를 조용히 무시하면 "기대치를 썼는데 판정이 안 되는" 최악의
	// 실패 모드가 된다(테스트가 통과하는데 아무것도 검사하지 않는 상태).
	dec := yaml.NewDecoder(strings.NewReader(string(raw)))
	dec.KnownFields(true)
	if err := dec.Decode(&m); err != nil {
		return Manifest{}, fmt.Errorf("eval: 매니페스트 파싱: %w", err)
	}
	if len(m.Clips) == 0 {
		return Manifest{}, fmt.Errorf("eval: 매니페스트에 clips가 없다")
	}
	for i, c := range m.Clips {
		if strings.TrimSpace(c.Wav) == "" {
			return Manifest{}, fmt.Errorf("eval: clips[%d]: wav가 비었다", i)
		}
		if err := validateSeverity(c.Expect.FinalSeverity); err != nil {
			return Manifest{}, fmt.Errorf("eval: clips[%d] (%s) final_severity: %w", i, c.Wav, err)
		}
		if err := validateSeverity(c.Expect.MaxSeverity); err != nil {
			return Manifest{}, fmt.Errorf("eval: clips[%d] (%s) max_severity: %w", i, c.Wav, err)
		}
	}
	return m, nil
}

// severityRank는 레벨의 상대 순위다(비교·최댓값 계산용).
var severityRank = map[string]int{"NORMAL": 0, "ATTENTION": 1, "WARNING": 2, "EMERGENCY": 3}

func validateSeverity(s string) error {
	if s == "" {
		return nil // 미지정 = 판정하지 않음
	}
	if _, ok := severityRank[s]; !ok {
		return fmt.Errorf("알 수 없는 레벨 %q (NORMAL|ATTENTION|WARNING|EMERGENCY)", s)
	}
	return nil
}

// SeverityAtLeast는 a가 b 이상인지 반환한다.
func SeverityAtLeast(a, b string) bool { return severityRank[a] >= severityRank[b] }

// MaxSeverity는 두 레벨 중 높은 쪽을 반환한다.
func MaxSeverity(a, b string) string {
	if severityRank[a] >= severityRank[b] {
		return a
	}
	return b
}

// WriteManifest는 매니페스트를 YAML로 직렬화한다(기준선 생성용).
func WriteManifest(m Manifest) ([]byte, error) {
	return yaml.Marshal(m)
}

func sortedKeys(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
