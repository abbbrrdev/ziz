package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/imessage"
)

// imessageRelayCmd is intentionally independent of config.Load: the Mac only
// needs chat.db access plus the relay URL/token, never a model API key or the
// server's .env file.
func imessageRelayCmd(ctx context.Context, args []string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet("imessage-relay", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	server := fs.String("server", "", "Tailscale URL of the Ziz server, e.g. http://100.x.x.x:8789")
	token := fs.String("token", "", "iMessage relay token")
	tokenFile := fs.String("token-file", "", "path to a file containing the iMessage relay token")
	db := fs.String("db", filepath.Join(home, "Library", "Messages", "chat.db"), "path to Messages chat.db")
	state := fs.String("state", "", "relay state path (default: ~/Library/Application Support/Ziz)")
	groups := fs.Bool("groups", false, "read iMessage groups (also requires ZIZ_IMESSAGE_GROUPS=on on the server)")
	interval := fs.Duration("interval", time.Second, "chat.db polling interval")
	check := fs.Bool("check", false, "only check signed binary access to chat.db and Messages, then exit")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	bridge := &imessage.Bridge{DBPath: *db, Log: newLogger(), IncludeGroups: *groups}
	if *check {
		if err := bridge.Check(ctx); err != nil {
			return err
		}
		fmt.Println("✅ iMessage: доступ к chat.db и Messages есть")
		return nil
	}
	if *server == "" || (*token == "" && *tokenFile == "") || (*token != "" && *tokenFile != "") {
		return errors.New("usage: ziz imessage-relay --server http://100.x.x.x:8789 (--token <secret> | --token-file <path>) [--groups], or --check")
	}
	if *tokenFile != "" {
		b, err := os.ReadFile(*tokenFile)
		if err != nil {
			return fmt.Errorf("read relay token file: %w", err)
		}
		*token = strings.TrimSpace(string(b))
	}
	return imessage.RunRelay(ctx, imessage.RelayConfig{
		Bridge: bridge, Server: *server, Token: *token, StatePath: *state,
		Interval: *interval, Log: newLogger(),
	})
}
