package browser

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/desktop"
)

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

func TestStartUsesIsolatedHomeAndReportsExitedChrome(t *testing.T) {
	dir := t.TempDir()
	binary := filepath.Join(dir, "fake-chrome")
	envOut := filepath.Join(dir, "env")
	argsOut := filepath.Join(dir, "args")
	script := "#!/bin/sh\nprintf '%s\\n' \"$HOME\" \"$XDG_CONFIG_HOME\" \"$XDG_CACHE_HOME\" \"$XDG_DATA_HOME\" > \"$ZIZ_BROWSER_ENV_OUT\"\nprintf '%s\\n' \"$@\" > \"$ZIZ_BROWSER_ARGS_OUT\"\nprintf 'ERROR: Failed to connect to the bus\\n' >&2\nprintf 'fake Chrome failed\\n' >&2\nexit 17\n"
	if err := os.WriteFile(binary, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZIZ_BROWSER_WORKDIR", "relative-invalid")
	t.Setenv("ZIZ_BROWSER_ENV_OUT", envOut)
	t.Setenv("ZIZ_BROWSER_ARGS_OUT", argsOut)
	oldDirect := directChromeBinary
	directChromeBinary = filepath.Join(dir, "missing-chrome")
	t.Cleanup(func() { directChromeBinary = oldDirect })

	dataDir := filepath.Join(dir, "data")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := Start(ctx, binary, dataDir, "tg:1", make([]byte, 32))
	if err == nil {
		t.Fatal("exited Chrome started successfully")
	}
	message := err.Error()
	if !strings.Contains(message, "код 17") || !strings.Contains(message, "fake Chrome failed") {
		t.Fatalf("unexpected startup error: %v", err)
	}
	if strings.Contains(strings.ToLower(message), "connect to the bus") {
		t.Fatalf("dbus noise leaked into error: %v", err)
	}
	hash := sha256.Sum256([]byte("tg:1"))
	home := filepath.Join(dataDir, "browser", "work", hex.EncodeToString(hash[:]), "home")
	gotEnv, err := os.ReadFile(envOut)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Split(strings.TrimSpace(string(gotEnv)), "\n"); len(got) != 4 || got[0] != home || got[1] != home || got[2] != home || got[3] != home {
		t.Fatalf("Chrome environment = %q, want all homes %q", gotEnv, home)
	}
	if _, err := os.Stat(home); !os.IsNotExist(err) {
		t.Fatalf("working home retained: %v", err)
	}
	args, err := os.ReadFile(argsOut)
	if err != nil {
		t.Fatal(err)
	}
	for _, flag := range []string{
		"--disable-crash-reporter",
		"--disable-breakpad",
		"--disable-component-update",
		"--disable-sync",
		"--disable-default-apps",
		"--no-pings",
		"--disable-features=OptimizationHints,MediaRouter,Translate,AutofillServerCommunication",
	} {
		if !strings.Contains(string(args), flag) {
			t.Errorf("Chrome arguments missing %s: %s", flag, args)
		}
	}
}

func TestWaitTargetReturnsWhenChromeExits(t *testing.T) {
	processDone := make(chan struct{})
	close(processDone)
	s := &Session{processDone: processDone, stderr: &stderrTail{}}

	_, err := s.waitTarget(context.Background())
	if err == nil || !strings.Contains(err.Error(), "Chrome завершился до запуска DevTools") {
		t.Fatalf("waitTarget error = %v", err)
	}
}

func TestChromiumBinaryPrefersDirectInstall(t *testing.T) {
	direct := filepath.Join(t.TempDir(), "chrome")
	if err := os.WriteFile(direct, nil, 0700); err != nil {
		t.Fatal(err)
	}
	oldDirect := directChromeBinary
	directChromeBinary = direct
	t.Cleanup(func() { directChromeBinary = oldDirect })
	if got := chromiumBinary("google-chrome-stable"); got != direct {
		t.Fatalf("binary = %q, want direct Chrome %q", got, direct)
	}
}

func TestNormalUserAgentHidesHeadlessChrome(t *testing.T) {
	reported := "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 Chrome/131.0.0.0 HeadlessChrome/131.0.0.0 Safari/537.36"
	got := normalUserAgent(reported)
	if strings.Contains(got, "HeadlessChrome") || !strings.Contains(got, "Chrome/131.0.0.0") {
		t.Fatalf("normal user agent = %q", got)
	}
}

func TestSameLoginHostAllowsOnlyRequestedSiteAndSubdomains(t *testing.T) {
	for _, tc := range []struct {
		current, requested string
		want               bool
	}{
		{"kino.kz", "kino.kz", true},
		{"auth.kino.kz", "kino.kz", true},
		{"www.kino.kz", "kino.kz", true},
		{"kino.kz.evil.example", "kino.kz", false},
		{"accounts.google.com", "kino.kz", false},
	} {
		if got := sameLoginHost(tc.current, tc.requested); got != tc.want {
			t.Errorf("sameLoginHost(%q, %q) = %v, want %v", tc.current, tc.requested, got, tc.want)
		}
	}
}

func TestMouseWheelEventIncludesZeroHorizontalDelta(t *testing.T) {
	raw, err := json.Marshal(mouseWheelEvent(desktop.Action{Type: "scroll", X: 640, Y: 400, ScrollY: 600}))
	if err != nil {
		t.Fatal(err)
	}
	var event map[string]any
	if err := json.Unmarshal(raw, &event); err != nil {
		t.Fatal(err)
	}
	if event["type"] != "mouseWheel" || event["deltaX"] != float64(0) || event["deltaY"] != float64(600) {
		t.Fatalf("wheel event = %#v", event)
	}
}

func TestOpenURLBlocksPaymentBeforeNavigation(t *testing.T) {
	err := (&Session{}).OpenURL(context.Background(), "https://kaspi.kz/pay")
	var blocked *PaymentBlockedError
	if !errors.As(err, &blocked) || !blocked.Risk.Blocked {
		t.Fatalf("OpenURL payment error = %v", err)
	}
}
