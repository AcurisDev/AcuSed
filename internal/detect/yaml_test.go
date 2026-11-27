package detect

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
)

// YAML 로더를 Python load_config_from_yaml 결과(asdict JSON)와 구조적으로 대조한다.
// Go-from-YAML을 JSON으로 마샬 → Python asdict JSON과 tolerant 비교(nil 슬라이스==[] , 수치 ±1e-9).
func TestLoadConfigFromYAMLMatchesPython(t *testing.T) {
	dir := "../../testdata/detect_yaml"
	cfg, err := LoadConfigFromYAML(filepath.Join(dir, "config.yaml"))
	if err != nil {
		t.Fatalf("LoadConfigFromYAML: %v", err)
	}

	// Go 설정을 JSON(interface{})으로.
	goRaw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal go cfg: %v", err)
	}
	var goAny interface{}
	if err := json.Unmarshal(goRaw, &goAny); err != nil {
		t.Fatalf("unmarshal go cfg: %v", err)
	}

	// Python asdict 정답.
	expRaw, err := os.ReadFile(filepath.Join(dir, "expected_asdict.json"))
	if err != nil {
		t.Fatalf("read expected: %v", err)
	}
	var expAny interface{}
	if err := json.Unmarshal(expRaw, &expAny); err != nil {
		t.Fatalf("unmarshal expected: %v", err)
	}

	if diff := jsonDiff("$", goAny, expAny); diff != "" {
		t.Fatalf("YAML load != Python asdict:\n%s", diff)
	}
}

// jsonDiff는 tolerant 재귀 비교다. 불일치 경로를 반환(빈 문자열=동일).
//   - nil(=null)과 빈 배열은 같게 취급(Python asdict는 [], Go nil 슬라이스는 null).
//   - 수치는 float64로 ±1e-9.
func jsonDiff(path string, a, b interface{}) string {
	// nil / empty-array 동치 처리.
	if isEmptyList(a) && isEmptyList(b) {
		return ""
	}
	switch av := a.(type) {
	case map[string]interface{}:
		bv, ok := b.(map[string]interface{})
		if !ok {
			return path + ": type map vs " + typeName(b)
		}
		if len(av) != len(bv) {
			return path + ": map size " + itoa(len(av)) + " vs " + itoa(len(bv))
		}
		for k, avv := range av {
			bvv, ok := bv[k]
			if !ok {
				return path + "." + k + ": missing in expected"
			}
			if d := jsonDiff(path+"."+k, avv, bvv); d != "" {
				return d
			}
		}
		return ""
	case []interface{}:
		bv, ok := b.([]interface{})
		if !ok {
			return path + ": type array vs " + typeName(b)
		}
		if len(av) != len(bv) {
			return path + ": array len " + itoa(len(av)) + " vs " + itoa(len(bv))
		}
		for i := range av {
			if d := jsonDiff(path+"["+itoa(i)+"]", av[i], bv[i]); d != "" {
				return d
			}
		}
		return ""
	case float64:
		bv, ok := b.(float64)
		if !ok {
			return path + ": number vs " + typeName(b)
		}
		if math.Abs(av-bv) > 1e-9 {
			return path + ": " + ftoa(av) + " vs " + ftoa(bv)
		}
		return ""
	case bool:
		if bv, ok := b.(bool); !ok || bv != av {
			return path + ": bool mismatch"
		}
		return ""
	case string:
		if bv, ok := b.(string); !ok || bv != av {
			return path + ": string " + av + " vs " + typeName(b)
		}
		return ""
	case nil:
		if b == nil {
			return ""
		}
		return path + ": nil vs " + typeName(b)
	default:
		return path + ": unhandled type " + typeName(a)
	}
}

func isEmptyList(v interface{}) bool {
	if v == nil {
		return true
	}
	if s, ok := v.([]interface{}); ok {
		return len(s) == 0
	}
	return false
}

func typeName(v interface{}) string {
	switch v.(type) {
	case map[string]interface{}:
		return "map"
	case []interface{}:
		return "array"
	case float64:
		return "number"
	case bool:
		return "bool"
	case string:
		return "string"
	case nil:
		return "nil"
	default:
		return "other"
	}
}

func ftoa(f float64) string {
	b, _ := json.Marshal(f)
	return string(b)
}

// 핵심 병합 결과를 명시적으로도 검증(가독성 + Python 확인값).
func TestLoadConfigFromYAMLSpotChecks(t *testing.T) {
	cfg, err := LoadConfigFromYAML("../../testdata/detect_yaml/config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	siren := cfg.Categories[0]
	if siren.Name != "siren" || siren.SeverityWeight != 2.0 {
		t.Fatalf("siren cat = %+v", siren)
	}
	// defaults가 클래스에 병합: Siren ema 0.2, onset 0.33.
	if siren.Classes[0].EmaAlpha != 0.2 || siren.Classes[0].OnsetThreshold != 0.33 {
		t.Fatalf("Siren merged = ema %v onset %v, want 0.2/0.33", siren.Classes[0].EmaAlpha, siren.Classes[0].OnsetThreshold)
	}
	// 클래스 override 우선: Wail onset 0.5(ema는 default 0.2).
	if siren.Classes[1].OnsetThreshold != 0.5 || siren.Classes[1].EmaAlpha != 0.2 {
		t.Fatalf("Wail = onset %v ema %v, want 0.5/0.2", siren.Classes[1].OnsetThreshold, siren.Classes[1].EmaAlpha)
	}
	// tiers after_steps 오름차순 정렬.
	tiers := siren.SustainedEscalation.Tiers
	if len(tiers) != 2 || tiers[0].AfterSteps != 2 || tiers[1].AfterSteps != 5 {
		t.Fatalf("tiers = %+v, want [{2 1.2} {5 1.5}]", tiers)
	}
	// repeat/soft는 defaults, cooccur는 카테고리 한정.
	if !siren.Repeat.Enabled || siren.Repeat.WindowSteps != 10 || !siren.SoftPolicy.NoConfirmAlone || !siren.CooccurLatch.Enabled {
		t.Fatalf("siren nested merge wrong: %+v", siren)
	}
	gun := cfg.Categories[1]
	if gun.CooccurLatch.Enabled { // 카테고리에 없고 defaults에도 없음 → false
		t.Fatal("gun cooccur should be false")
	}
	if !gun.Repeat.Enabled { // defaults 전파
		t.Fatal("gun repeat should be true (from defaults)")
	}
	if gun.Classes[0].EmaAlpha != 0.5 {
		t.Fatalf("gunshot ema = %v, want 0.5", gun.Classes[0].EmaAlpha)
	}
	// aggregate 부분 지정: attn 1.5, confirm 3, warning은 기본 2.0.
	if cfg.Aggregate.AttentionThreshold != 1.5 || cfg.Aggregate.EmergencyConfirmSteps != 3 || cfg.Aggregate.WarningThreshold != 2.0 {
		t.Fatalf("aggregate = %+v", cfg.Aggregate)
	}
}

// defaults 블록이 없으면 _category_spec_from_dict 경로(병합 없이 dataclass 기본값).
func TestLoadConfigFromYAMLNoDefaults(t *testing.T) {
	yaml := []byte(`
categories:
  - name: siren
    severity_weight: 2.0
    classes:
      - label: Siren
        ema_alpha: 0.25
`)
	cfg, err := ParseConfigYAML(yaml)
	if err != nil {
		t.Fatal(err)
	}
	c := cfg.Categories[0].Classes[0]
	if c.EmaAlpha != 0.25 {
		t.Fatalf("ema = %v, want 0.25 (explicit)", c.EmaAlpha)
	}
	if c.OnsetThreshold != 0.40 { // dataclass 기본값
		t.Fatalf("onset = %v, want 0.40 (default)", c.OnsetThreshold)
	}
	// aggregate 미지정 → 전부 기본값.
	if cfg.Aggregate.WarningThreshold != 2.0 || cfg.Aggregate.HoldSteps != 6 {
		t.Fatalf("aggregate defaults wrong: %+v", cfg.Aggregate)
	}
}
