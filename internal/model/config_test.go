package model

import (
	"strings"
	"testing"
	"time"
)

func TestPrivateGitHost(t *testing.T) {
	for host, want := range map[string]bool{
		"192.168.1.5": true, "10.0.0.2": true, "172.21.0.4": true, "127.0.0.1": true, "::1": true, "[fd00::1]": true,
		"fe80::1": true, "localhost": true, "gitea": true, "git.lan": true, "nas.local": true, "git.home.arpa": true,
		"git.corp.internal": true, "8.8.8.8": false, "gitlab.com": false, "git.example.com": false, "lan.example.com": false, "": false,
	} {
		if got := PrivateGitHost(host); got != want {
			t.Errorf("PrivateGitHost(%q) = %v, want %v", host, got, want)
		}
	}
}

func TestNormalizeRepoURLPlainHTTP(t *testing.T) {
	for in, ok := range map[string]bool{
		"http://192.168.1.5:3000/acme/app.git": true,
		"http://gitea.lan/acme/app":            true,
		"http://git.example.com/acme/app":      false,
		"http://user:pass@gitea.lan/acme/app":  false,
		"https://gitlab.com/group/sub/app.git": true,
	} {
		if _, err := NormalizeRepoURL(in); (err == nil) != ok {
			t.Errorf("NormalizeRepoURL(%q): err=%v, want ok=%v", in, err, ok)
		}
	}
}

func TestValidateStaticBuilder(t *testing.T) {
	for dir, ok := range map[string]bool{
		"": true, "public": true, "docs/site": true, "./dist": true, "site.v2/out_1": true, "çıktı": true,
		"../etc": false, "site/../../x": false, "..": false, "/srv": false,
		"site\nroot * /": false, "a b": false, "{env.HOME}": false, "site}": false, "x#y": false, `x"y`: false, "x\ty": false,
	} {
		c := ServiceConfig{Build: BuildConfig{Builder: BuilderStatic, StaticDir: dir, SPAFallback: true}}
		if err := c.Validate(); (err == nil) != ok {
			t.Errorf("staticDir %q: err = %v, want ok %v", dir, err, ok)
		}
	}
}

func TestValidateHealthAndLiveness(t *testing.T) {
	cases := []struct {
		d  DeployConfig
		ok bool
	}{
		{DeployConfig{HealthcheckPath: "/health", Liveness: true}, true},
		{DeployConfig{HealthcheckCommand: "pg_isready -q", Liveness: true}, true},
		{DeployConfig{Liveness: true}, false}, // nothing to keep checking
		{DeployConfig{HealthcheckPath: "/health", HealthcheckCommand: "true"}, false},
		{DeployConfig{HealthcheckCommand: "true\nrm -rf /"}, false},
	}
	for _, tc := range cases {
		if err := (ServiceConfig{Deploy: tc.d}).Validate(); (err == nil) != tc.ok {
			t.Errorf("%+v: err = %v, want ok %v", tc.d, err, tc.ok)
		}
	}
}

func TestUpdateWindowContains(t *testing.T) {
	at := func(day time.Weekday, hour int) time.Time {
		// 2026-12-13 is a Sunday.
		return time.Date(2026, 12, 13+int(day), hour, 30, 0, 0, time.UTC)
	}
	night := UpdateWindow{Days: []int{0, 6}, StartHour: 22, EndHour: 4} // weekend nights, past midnight
	cases := []struct {
		w    UpdateWindow
		t    time.Time
		want bool
	}{
		{UpdateWindow{StartHour: 2, EndHour: 5}, at(time.Wednesday, 3), true},
		{UpdateWindow{StartHour: 2, EndHour: 5}, at(time.Wednesday, 5), false},
		{UpdateWindow{StartHour: 0, EndHour: 0}, at(time.Monday, 13), true}, // the whole day
		{night, at(time.Saturday, 23), true},
		{night, at(time.Sunday, 3), true},   // began on Saturday
		{night, at(time.Monday, 2), true},   // began on Sunday
		{night, at(time.Tuesday, 2), false}, // began on Monday
		{night, at(time.Sunday, 12), false},
	}
	for _, tc := range cases {
		if got := tc.w.Contains(tc.t); got != tc.want {
			t.Errorf("%+v at %s: got %v", tc.w, tc.t.Format("Mon 15:04"), got)
		}
	}
	bad := ServiceConfig{Source: SourceConfig{Type: SourceImage, Image: "nginx", AutoUpdate: &UpdateWindow{Days: []int{7}, StartHour: 2, EndHour: 4}}}
	if bad.Validate() == nil {
		t.Error("day 7 accepted")
	}
}

// Overlap falls back to the draining time, as one setting meant both before (ADR 0060).
func TestDeployOverlap(t *testing.T) {
	zero, thirty := 0, 30
	for _, c := range []struct {
		d    DeployConfig
		want int
	}{
		{DeployConfig{}, 10},
		{DeployConfig{DrainSeconds: 25}, 25},
		{DeployConfig{DrainSeconds: 25, OverlapSeconds: &zero}, 0},
		{DeployConfig{OverlapSeconds: &thirty}, 30},
	} {
		if got := c.d.Overlap(); got != c.want {
			t.Errorf("%+v: overlap %d, want %d", c.d, got, c.want)
		}
	}
	big := 4000
	cfg := ServiceConfig{Deploy: DeployConfig{OverlapSeconds: &big}}
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "overlapSeconds") {
		t.Errorf("an overlap of 4000 seconds: %v", err)
	}
}

func TestValidateUserWorkingDirShm(t *testing.T) {
	for _, d := range []DeployConfig{
		{User: "1000"}, {User: "node"}, {User: "1000:1000"}, {User: "www-data:www-data"},
		{WorkingDir: "/srv/app"}, {ShmSizeMB: 2048},
	} {
		if err := (&ServiceConfig{Deploy: d}).Validate(); err != nil {
			t.Errorf("%+v: %v", d, err)
		}
	}
	for _, d := range []DeployConfig{
		{User: "1000:"}, {User: "a b"}, {User: "-u"}, {User: "x;rm"},
		{WorkingDir: "srv"}, {WorkingDir: "/a\nb"}, {ShmSizeMB: -1}, {ShmSizeMB: 20000},
	} {
		if err := (&ServiceConfig{Deploy: d}).Validate(); err == nil {
			t.Errorf("%+v is refused", d)
		}
	}
}

// A number that reaches a query or a time calculation has a bound at both ends.
func TestValidateBounds(t *testing.T) {
	for name, set := range map[string]func(c *ServiceConfig, n int){
		"backup.retentionDays":      func(c *ServiceConfig, n int) { c.Backup.RetentionDays = n },
		"backup.pitrDays":           func(c *ServiceConfig, n int) { c.Backup.PITRDays = n },
		"backup.drillIntervalDays":  func(c *ServiceConfig, n int) { c.Backup.DrillIntervalDays = n },
		"deploy.healthcheckTimeout": func(c *ServiceConfig, n int) { c.Deploy.HealthcheckTimeout = n },
		"deploy.drainSeconds":       func(c *ServiceConfig, n int) { c.Deploy.DrainSeconds = n },
		"deploy.overlapSeconds":     func(c *ServiceConfig, n int) { c.Deploy.OverlapSeconds = &n },
		"deploy.scale (pause)":      func(c *ServiceConfig, n int) { c.Deploy.Scale = &ScaleConfig{PauseAfterSeconds: n} },
		"deploy.scale (stop)":       func(c *ServiceConfig, n int) { c.Deploy.Scale = &ScaleConfig{StopAfterSeconds: n} },
		"deploy.scale (timeout)":    func(c *ServiceConfig, n int) { c.Deploy.Scale = &ScaleConfig{TimeoutSeconds: n} },
	} {
		field, _, _ := strings.Cut(name, " ")
		for n, ok := range map[int]bool{-99999999: false, -2: false, 0: true, 30: true, 99999999: false, 1 << 40: false} {
			c := ServiceConfig{Source: SourceConfig{Type: SourceCode, Runtime: Runtimes[0]}}
			set(&c, n)
			if err := c.Validate(); (err == nil) != ok || err != nil && !strings.Contains(err.Error(), field) {
				t.Errorf("%s = %d: %v, want ok=%v", name, n, err, ok)
			}
		}
	}
	for n, ok := range map[int]bool{-1: false, 1: true, 90: true, 3650: true, 3651: false} {
		if err := (ServiceConfig{Backup: BackupConfig{RetentionDays: n}}).Validate(); (err == nil) != ok {
			t.Errorf("backups kept for %d days: %v, want ok=%v", n, err, ok)
		}
	}
}
