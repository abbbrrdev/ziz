package helpers

import "testing"

func TestStarterTemplatesAreWellFormed(t *testing.T) {
	seen := map[Kind]bool{}
	for _, tmpl := range StarterTemplates() {
		if tmpl.Name == "" || tmpl.Icon == "" || tmpl.Goal == "" || tmpl.Instructions == "" || len(tmpl.CheckinTimes) == 0 {
			t.Fatalf("incomplete template: %+v", tmpl)
		}
		seen[tmpl.Kind] = true
	}
	for _, k := range []Kind{Meal, Gym, Focus} {
		if !seen[k] {
			t.Fatalf("missing starter template for %s", k)
		}
	}
}

func TestValidateCustomAccepts(t *testing.T) {
	h, err := ValidateCustom("Чтение", "📚", "читать 20 минут в день", "Прочитал сегодня 20 минут?", []string{"21:00", "21:00"}, []int{1, 9, -1})
	if err != nil {
		t.Fatal(err)
	}
	if h.Kind != Custom || len(h.CheckinTimes) != 1 {
		t.Fatalf("duplicate check-in times should be deduplicated: %+v", h)
	}
	if len(h.Weekdays) != 1 || h.Weekdays[0] != 1 {
		t.Fatalf("out-of-range weekdays should be dropped: %+v", h.Weekdays)
	}
}

func TestValidateCustomDefaultsIcon(t *testing.T) {
	h, err := ValidateCustom("Чтение", "", "читать", "Прочитал?", []string{"21:00"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if h.Icon == "" {
		t.Fatal("empty icon should default to something")
	}
}

func TestValidateCustomRejectsBadInput(t *testing.T) {
	cases := []struct {
		name, icon, goal, instr string
		times                   []string
	}{
		{"", "📚", "goal", "instr", []string{"21:00"}},
		{"x", "📚", "", "instr", []string{"21:00"}},
		{"x", "📚", "goal", "", []string{"21:00"}},
		{"x", "📚", "goal", "instr", nil},
		{"x", "📚", "goal", "instr", []string{"25:99"}},
		{"x", "too many emoji icon", "goal", "instr", []string{"21:00"}},
	}
	for i, c := range cases {
		if _, err := ValidateCustom(c.name, c.icon, c.goal, c.instr, c.times, nil); err == nil {
			t.Errorf("case %d: expected an error", i)
		}
	}
}

func TestValidateCustomClampsTooManyCheckins(t *testing.T) {
	times := []string{"08:00", "10:00", "12:00", "14:00", "16:00", "18:00"}
	h, err := ValidateCustom("x", "📚", "goal", "instr", times, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(h.CheckinTimes) != maxCheckins {
		t.Fatalf("checkin times = %v, want %d entries", h.CheckinTimes, maxCheckins)
	}
}
