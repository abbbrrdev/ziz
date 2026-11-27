package config

import (
	"fmt"
	"strconv"
	"time"
)

func retentionDuration(name, fallback string, unit time.Duration) (time.Duration, error) {
	n, err := strconv.Atoi(get(name, fallback))
	if err != nil || n < 1 || int64(n) > int64((1<<63-1)/unit) {
		return 0, fmt.Errorf("%s must be a positive integer within the supported duration range", name)
	}
	return time.Duration(n) * unit, nil
}

func CallRecordingRetention() (time.Duration, error) {
	return retentionDuration("ZIZ_CALL_RECORDING_RETENTION_DAYS", "7", 24*time.Hour)
}
func ExportRetention() (time.Duration, error) {
	return retentionDuration("ZIZ_EXPORT_RETENTION_HOURS", "24", time.Hour)
}
