//go:build linux

package browser

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// processPath resolves a path using the observed process's working directory.
func processPath(value string, cwd func() (string, error)) (string, error) {
	if value == "" {
		return "", errors.New("empty process path")
	}
	if filepath.IsAbs(value) {
		return filepath.Clean(value), nil
	}
	dir, err := cwd()
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(dir) {
		return "", errors.New("process cwd is not absolute")
	}
	return filepath.Clean(filepath.Join(dir, value)), nil
}

func pathWithin(value, target string) bool {
	return value == target || strings.HasPrefix(value, target+string(os.PathSeparator))
}

func chromeUsesLegacyHome(home string) (bool, error) {
	return inspectChromium(func(proc string) (bool, error) {
		env, err := os.ReadFile(filepath.Join(proc, "environ"))
		if err != nil {
			return false, err
		}
		for _, item := range bytes.Split(env, []byte{0}) {
			parts := bytes.SplitN(item, []byte{'='}, 2)
			if len(parts) != 2 {
				continue
			}
			switch string(parts[0]) {
			case "HOME", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME":
				value, err := processPath(string(parts[1]), func() (string, error) { return os.Readlink(filepath.Join(proc, "cwd")) })
				if err != nil {
					return false, err
				}
				if pathWithin(value, home) {
					return true, nil
				}
			}
		}
		return false, nil
	})
}

func chromeUsesLegacyProfile(profile string) (bool, error) {
	return inspectChromium(func(proc string) (bool, error) {
		data, err := os.ReadFile(filepath.Join(proc, "cmdline"))
		if err != nil {
			return false, err
		}
		args := bytes.Split(data, []byte{0})
		for i, arg := range args {
			s := string(arg)
			var value string
			if strings.HasPrefix(s, "--user-data-dir=") {
				value = strings.TrimPrefix(s, "--user-data-dir=")
			} else if s == "--user-data-dir" {
				if i+1 >= len(args) {
					return false, errors.New("missing Chromium user-data-dir")
				}
				value = string(args[i+1])
			} else {
				continue
			}
			resolved, err := processPath(value, func() (string, error) { return os.Readlink(filepath.Join(proc, "cwd")) })
			if err != nil {
				return false, err
			}
			if pathWithin(resolved, profile) || pathWithin(profile, resolved) {
				return true, nil
			}
		}
		return false, nil
	})
}

func inspectChromium(check func(string) (bool, error)) (bool, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return false, err
	}
	for _, e := range entries {
		if _, err := strconv.Atoi(e.Name()); err != nil {
			continue
		}
		proc := filepath.Join("/proc", e.Name())
		comm, err := os.ReadFile(filepath.Join(proc, "comm"))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return false, err
		}
		name := strings.ToLower(string(comm))
		if !strings.Contains(name, "chrome") && !strings.Contains(name, "chromium") {
			continue
		}
		used, err := check(proc)
		if errors.Is(err, os.ErrNotExist) {
			if _, statErr := os.Stat(proc); errors.Is(statErr, os.ErrNotExist) {
				continue
			}
		}
		if err != nil {
			return false, fmt.Errorf("inspect Chromium process: %w", err)
		}
		if used {
			return true, nil
		}
	}
	return false, nil
}
