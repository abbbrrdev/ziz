//go:build !linux && !darwin

package browser

import "errors"

var errProfileLocked = errors.New("browser: profile locking unsupported on this platform")

func lockProfile(_, _ string) (func(), error) { return nil, errProfileLocked }
