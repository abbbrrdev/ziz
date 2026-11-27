//go:build !linux

package browser

import "errors"

func chromeUsesLegacyHome(string) (bool, error) {
	return false, errors.New("legacy Chromium process inspection is unavailable on this platform")
}

func chromeUsesLegacyProfile(string) (bool, error) {
	return false, errors.New("legacy Chromium process inspection is unavailable on this platform")
}
