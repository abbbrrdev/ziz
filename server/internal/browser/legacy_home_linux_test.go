//go:build linux

package browser

import (
	"errors"
	"testing"
)

func TestProcessPathRelativeAndCwdFailure(t *testing.T) {
	got, err := processPath("data/browser/home", func() (string, error) { return "/srv/ziz", nil })
	if err != nil || got != "/srv/ziz/data/browser/home" {
		t.Fatalf("resolved %q: %v", got, err)
	}
	if !pathWithin(got, "/srv/ziz/data/browser/home") {
		t.Fatal("relative home not detected")
	}
	_, err = processPath("data/browser/home", func() (string, error) { return "", errors.New("unavailable") })
	if err == nil {
		t.Fatal("unreadable process cwd must fail closed")
	}
}
