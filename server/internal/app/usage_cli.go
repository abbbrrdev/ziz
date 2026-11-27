package app

import (
	"flag"
	"fmt"

	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/usage"
)

func usageCmd(args []string) error {
	flags := flag.NewFlagSet("usage", flag.ContinueOnError)
	flags.SetOutput(nil)
	days := flags.Int("days", 7, "number of local calendar days")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *days < 1 {
		return fmt.Errorf("usage: --days must be at least 1")
	}
	cfg, err := config.Load(".env")
	if err != nil {
		return err
	}
	recorder, err := usage.Open(cfg.DataDir, usage.Options{SecretKey: cfg.SecretKey, Location: cfg.Location, Logger: newLogger()})
	if err != nil {
		return err
	}
	report, err := recorder.Summary(*days, recorderNow())
	if err != nil {
		return err
	}
	fmt.Println(report.String())
	return nil
}
