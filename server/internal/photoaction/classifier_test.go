package photoaction

import "testing"

func TestParse(t *testing.T) {
	cases := []struct {
		in   string
		want Kind
	}{
		{`{"kind":"event","confidence":0.9,"fields":{"title":"Концерт"}}`, Event},
		{`garbage`, Other}, {`{"kind":"event","confidence":0.9,"fields":{}} trailing`, Other},
		{`{"kind":"event","confidence":2,"fields":{}}`, Other},
		{`{"kind":"event","fields":{}}`, Other}, {`{"kind":"event","confidence":0.5,"fields":null}`, Other},
		{`{"kind":"event","confidence":0.5,"fields":{"unknown":true}}`, Other},
		{`{"kind":"invented","confidence":0.5,"fields":{}}`, Other},
	}
	for _, tc := range cases {
		if got := Parse(tc.in); got.Kind != tc.want {
			t.Errorf("Parse(%q)=%q, want %q", tc.in, got.Kind, tc.want)
		}
	}
}
