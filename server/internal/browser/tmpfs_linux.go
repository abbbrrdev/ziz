//go:build linux

package browser

import (
	"fmt"
	"syscall"
)

func requireTmpfs(path string) error {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		return err
	}
	if uint64(stat.Type) != 0x01021994 {
		return fmt.Errorf("browser: work directory is not on tmpfs")
	}
	return nil
}
