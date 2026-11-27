//go:build !linux

package browser

import "errors"

func requireTmpfs(string) error {
	return errors.New("browser: tmpfs verification is unavailable on this platform")
}
