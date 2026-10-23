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

// exclude_any: 총성 성분이 창 안에 있으면 차량 사고가 아니다. 창을 벗어나면 다시 성립.
func TestExcludeAnyBlocksEvent(t *testing.T) {
	spec := crashSpec()
	spec.Components["gunfire"] = []string{"Gunshot, gunfire"}
	spec.ExcludeAny = []string{"gunfire"}
	tr := NewTracker(spec, 0.48)
	if r := tr.Observe(map[string]float64{"Vehicle": 0.9, "Glass": 0.9, "Gunshot, gunfire": 0.5}); r.Satisfied || r.Score >= 0.5 {
		t.Fatalf("gunfire present: %+v, want not satisfied", r)
	}
	for i := 0; i < 4; i++ { // 창(4프레임) 밖으로 밀어낸다
		tr.Observe(map[string]float64{"Vehicle": 0.9, "Glass": 0.9})
	}
	if r := tr.Observe(map[string]float64{"Vehicle": 0.9, "Glass": 0.9}); !r.Satisfied {
		t.Fatalf("after gunfire left window: %+v, want satisfied", r)
	}
}

// component_min_score: 척도가 다른 합성 점수 성분은 자기 기준으로만 출현한다.
func TestComponentMinScore(t *testing.T) {
	spec := EventSpec{Name: "gun", Label: "__g__", WindowSeconds: 0.48, MinScore: 0.15, MinComponents: 2,
		RequiredAny:       []string{"impulse"},
		Components:        map[string][]string{"impulse": {"__gun_impulse__"}, "blast": {"Explosion"}},
		ComponentMinScore: map[string]float64{"impulse": 0.5}}
	tr := NewTracker(spec, 0.48)
	if r := tr.Observe(map[string]float64{"__gun_impulse__": 0.3, "Explosion": 0.9}); r.Satisfied {
		t.Fatalf("impulse 0.3 < 0.5 counted: %+v", r)
	}
	if r := tr.Observe(map[string]float64{"__gun_impulse__": 0.6, "Explosion": 0.9}); !r.Satisfied {
		t.Fatalf("impulse 0.6 not counted: %+v", r)
	}
}

type mapModel struct {
	seq []map[string]float64
	i   int
}

func (f *mapModel) Predict([]float32, int) (map[string]float64, error) {
	m := f.seq[f.i%len(f.seq)]
	f.i++
	return m, nil
}

// suppressed_by: 총성 사건이 창 안에서 성립하면 같은 창의 차량 사고는 성립해도 점수를 부분 증거로 낮춘다.
func TestSuppressedBy(t *testing.T) {
	crash := crashSpec()
	crash.SuppressedBy = []string{"gun"}
	gun := EventSpec{Name: "gun", Label: "__g__", WindowSeconds: 1.92, MinScore: 0.15, MinComponents: 2,
		RequiredAny: []string{"gun"}, Components: map[string][]string{"gun": {"Gunshot, gunfire"}, "blast": {"Explosion"}}}
	in := &mapModel{seq: []map[string]float64{
		{"Vehicle": 0.5, "Glass": 0.5, "Gunshot, gunfire": 0.5, "Explosion": 0.5}, // 둘 다 성립 → 사고 억제
		{"Vehicle": 0.5, "Glass": 0.5},                                            // 총성은 창 안에 남아 있다 → 계속 억제
		{}, {}, {}, {}, {}, {},                                                    // 총성은 증거가 빠진 뒤 자기 창만큼 성립이 남고, 억제는 그 뒤 창 하나 더 이어진다
		{"Vehicle": 0.5, "Glass": 0.5}, // 총성 기억이 사라짐 → 사고 성립
	}}
	m := WrapModel(in, []EventSpec{crash, gun}, 0.48)
	want := []bool{false, false, false, false, false, false, false, false, true}
	for i, w := range want {
		got, _ := m.Predict(nil, 16000)
		if (got["__vehicle_crash__"] >= 0.5) != w {
			t.Fatalf("frame %d: crash score %.2f, want satisfied=%v (gun %.2f)", i, got["__vehicle_crash__"], w, got["__g__"])
		}
	}
	if _, err := ParseFromYAML([]byte("composite_events:\n  - name: a\n    label: A\n    suppressed_by: [nope]\n    components: {x: [X]}\n")); err == nil {
		t.Fatal("unknown suppressed_by accepted")
	}
}
