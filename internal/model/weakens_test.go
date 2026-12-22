package model

import "testing"

func TestWeakens(t *testing.T) {
	off, on := false, true
	base := BackupConfig{Schedule: "0 3 * * *", RetentionDays: 14}
	for name, c := range map[string]struct {
		from, to BackupConfig
		want     bool
	}{
		"nothing changed":            {base, base, false},
		"defaults written out":       {BackupConfig{}, BackupConfig{RetentionDays: 14, PITR: &on, PITRDays: 7, DrillIntervalDays: 7}, false},
		"first schedule":             {BackupConfig{}, base, false},
		"schedule off":               {base, BackupConfig{RetentionDays: 14}, true},
		"another schedule":           {base, BackupConfig{Schedule: "0 3 1 1 *", RetentionDays: 14}, true},
		"kept longer":                {base, BackupConfig{Schedule: base.Schedule, RetentionDays: 30}, false},
		"kept shorter":               {base, BackupConfig{Schedule: base.Schedule, RetentionDays: 1}, true},
		"back to a shorter default":  {BackupConfig{RetentionDays: 30}, BackupConfig{}, true},
		"recovery off":               {BackupConfig{}, BackupConfig{PITR: &off}, true},
		"recovery on":                {BackupConfig{PITR: &off}, BackupConfig{}, false},
		"shorter recovery":           {BackupConfig{}, BackupConfig{PITRDays: 1}, true},
		"restores never tested":      {BackupConfig{}, BackupConfig{DrillIntervalDays: -1}, true},
		"restores tested again":      {BackupConfig{DrillIntervalDays: -1}, BackupConfig{}, false},
		"pause while backing up, on": {base, BackupConfig{Schedule: base.Schedule, RetentionDays: 14, Pause: true}, false},
	} {
		if got := (ServiceConfig{Backup: c.from}).Weakens(ServiceConfig{Backup: c.to}); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
