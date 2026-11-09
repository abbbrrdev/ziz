package browser

import "testing"

func TestNormalizeKeysAndModifiers(t *testing.T) {
	for _, tc := range []struct {
		in, key, code string
		modifier      int
	}{{"CTRL", "Control", "ControlLeft", 2}, {"CMD", "Meta", "MetaLeft", 4}, {"ENTER", "Enter", "Enter", 0}, {"ARROWDOWN", "ArrowDown", "ArrowDown", 0}, {"l", "l", "KeyL", 0}} {
		key, code, mod := normalizeKey(tc.in)
		if key != tc.key || code != tc.code || mod != tc.modifier {
			t.Errorf("normalizeKey(%q)=(%q,%q,%d)", tc.in, key, code, mod)
		}
	}
}
