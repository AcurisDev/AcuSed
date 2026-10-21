package composite

import (
	"testing"
)

func crashSpec() EventSpec {
	return EventSpec{
		Name: "vehicle_crash", Label: "__vehicle_crash__", WindowSeconds: 1.92, MinScore: 0.15, MinComponents: 2,
		RequiredAny: []string{"vehicle"},
		Components: map[string][]string{
			"vehicle": {"Vehicle", "Bicycle"},
			"glass":   {"Glass", "Chink, clink"},
			"debris":  {"Coin (dropping)", "Dishes, pots, and pans"},
		},
	}
}

// 성분은 같은 프레임이 아니어도 창(1.92s = 4프레임) 안에 흩어져 있으면 묶인다. 창을 벗어나면 풀린다.
func TestTrackerJoinsComponentsAcrossFrames(t *testing.T) {
	tr := NewTracker(crashSpec(), 0.48)
	steps := []struct {
		scores map[string]float64
		want   bool
	}{
		{map[string]float64{"Glass": 0.6}, false},                        // 유리만 — 차량 없음
		{map[string]float64{"Coin (dropping)": 0.3}, false},              // 유리+파편 — 주방 같은 조합, 여전히 아님
		{map[string]float64{"Bicycle": 0.2}, true},                       // 차량이 합류 → 사고
		{map[string]float64{"Inside, small room": 0.9}, true},            // 창 안에 남아 있음
		{map[string]float64{}, true},                                     // 유리는 이제 창 밖, 파편+차량 남음
		{map[string]float64{}, true},                                     // 차량+? 파편은 창 밖 → 아래에서 확인
		{map[string]float64{}, false},                                    // 전부 창 밖
		{map[string]float64{"Vehicle": 0.9, "Glass": 0.14}, false},       // 유리 0.14 < min_score
		{map[string]float64{"Vehicle": 0.9, "Chink, clink": 0.15}, true}, // 경계값 포함
	}
	for i, s := range steps {
		r := tr.Observe(s.scores)
		if i == 5 {
			// 창=4프레임: 프레임2(Bicycle)~5 → 차량만 남는다
			if r.Satisfied || len(r.Components) != 1 {
				t.Fatalf("step 5: %+v, want only vehicle left (not satisfied)", r)
			}
			continue
		}
		if r.Satisfied != s.want {
			t.Fatalf("step %d: satisfied=%v want %v (%+v)", i, r.Satisfied, s.want, r)
		}
		if r.Satisfied && r.Score < 0.6 || !r.Satisfied && r.Score >= 0.5 {
			t.Fatalf("step %d: score %.2f inconsistent with satisfied=%v", i, r.Score, r.Satisfied)
		}
	}
}

// 주방(유리+파편)만으로는 아무리 많아도 사고가 아니다 — 구분자(차량) 필수.
func TestRequiredComponentGates(t *testing.T) {
	tr := NewTracker(crashSpec(), 0.48)
	for i := 0; i < 20; i++ {
		if r := tr.Observe(map[string]float64{"Glass": 0.9, "Dishes, pots, and pans": 0.9}); r.Satisfied {
			t.Fatalf("frame %d: kitchen-only combination satisfied crash rule", i)
		}
	}
}

func TestScoreGrowsWithComponents(t *testing.T) {
	tr := NewTracker(crashSpec(), 0.48)
	r := tr.Observe(map[string]float64{"Vehicle": 0.9, "Glass": 0.9, "Coin (dropping)": 0.9})
	if !r.Satisfied || r.Score < 0.69 || r.Score > 0.71 {
		t.Fatalf("3 components: %+v, want satisfied score 0.7", r)
	}
}

func TestParseFromYAML(t *testing.T) {
	ev, err := ParseFromYAML([]byte(`
categories: []
composite_events:
  - name: vehicle_crash
    label: "__vehicle_crash__"
    min_score: 0.15
    required_any: [vehicle]
    components:
      vehicle: [Vehicle]
      glass: [Glass]
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(ev) != 1 || ev[0].WindowSeconds != 3.84 || ev[0].MinComponents != 2 || len(ev[0].Components["vehicle"]) != 1 {
		t.Fatalf("parsed = %+v", ev)
	}
	if ev, err := ParseFromYAML([]byte("categories: []\n")); err != nil || len(ev) != 0 {
		t.Fatalf("no section: %v %v", ev, err)
	}
	if _, err := ParseFromYAML([]byte("composite_events:\n  - name: x\n    label: L\n    required_any: [nope]\n    components: {a: [A]}\n")); err == nil {
		t.Fatal("unknown required component accepted")
	}
}

type fake struct{ closed bool }

func (f *fake) Predict([]float32, int) (map[string]float64, error) {
	return map[string]float64{"Vehicle": 0.5, "Glass": 0.5}, nil
}
func (f *fake) Close() error { f.closed = true; return nil }

func TestWrapModelInjectsAndDelegatesClose(t *testing.T) {
	in := &fake{}
	m := WrapModel(in, []EventSpec{crashSpec()}, 0.48)
	got, err := m.Predict(nil, 16000)
	if err != nil {
		t.Fatal(err)
	}
	if got["Vehicle"] != 0.5 || got["__vehicle_crash__"] < 0.6 {
		t.Fatalf("scores = %v", got)
	}
	if m.Close() != nil || !in.closed {
		t.Fatal("Close not delegated")
	}
}
