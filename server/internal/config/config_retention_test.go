package config

import (
	"testing"
	"time"
)

func TestSensitiveRetentionSettings(t *testing.T) {
	t.Setenv("ZIZ_CALL_RECORDING_RETENTION_DAYS", "3")
	t.Setenv("ZIZ_EXPORT_RETENTION_HOURS", "5")
	if got, err := CallRecordingRetention(); err != nil || got != 72*time.Hour {
		t.Fatalf("call: %v %v", got, err)
	}
	if got, err := ExportRetention(); err != nil || got != 5*time.Hour {
		t.Fatalf("export: %v %v", got, err)
	}
	for _, bad := range []string{"0", "-1", "nonsense", "999999999999999999"} {
		t.Setenv("ZIZ_EXPORT_RETENTION_HOURS", bad)
		if _, err := ExportRetention(); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
}
