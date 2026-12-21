package server

import (
	"log/slog"
	"testing"
	"time"
)

// A first start is not an upgrade; a start on a new version records the one before (ADR 0069).
func TestRecordVersion(t *testing.T) {
	t.Parallel()
	store := newTestStore(t)
	ctx := t.Context()
	start := func(v string) VersionInfo {
		s := &Server{store: store, log: slog.New(slog.DiscardHandler), cfg: Config{Version: v}}
		s.recordVersion(ctx)
		return s.versionInfoFor(ctx, "u1")
	}
	if v := start("v0.1.0-rc.17"); v.UpgradedAt != nil {
		t.Errorf("a first install counts as an upgrade: %v", v.UpgradedAt)
	}
	if v := start("v0.1.0-rc.17"); v.UpgradedAt != nil {
		t.Errorf("a restart counts as an upgrade: %v", v.UpgradedAt)
	}
	v := start("v0.1.0-rc.18")
	if v.UpgradedAt == nil {
		t.Fatal("the upgrade was not recorded")
	}
	var h versionHistory
	if err := store.GetSetting(ctx, versionHistoryKey, &h); err != nil || h.Previous != "v0.1.0-rc.17" || h.Version != "v0.1.0-rc.18" {
		t.Errorf("history %+v %v", h, err)
	}
	if v := start("dev"); v.UpgradedAt != nil {
		t.Error("a development build is recorded")
	}
}

// A restarted Servera knows the releases the last check found, image lists included (ADR 0070).
func TestReleaseFeedSurvivesRestart(t *testing.T) {
	t.Parallel()
	store := newTestStore(t)
	ctx := t.Context()
	feed := releaseFeed{CheckedAt: time.Now().UTC(), Releases: []Release{
		{Version: "v0.1.0-rc.17", Notes: "rc17", Prerelease: true},
		{Version: "v0.1.0-rc.18", Notes: "rc18", Prerelease: true},
	}, Images: map[string]string{"v0.1.0-rc.18": "https://example.com/images.txt"}}
	if err := store.SetSetting(ctx, releaseFeedKey, feed); err != nil {
		t.Fatal(err)
	}
	s := &Server{store: store, log: slog.New(slog.DiscardHandler), cfg: Config{Version: "v0.1.0-rc.17", UpdateCheck: true}}
	s.loadReleaseFeed(ctx)
	v := s.versionInfo()
	if !v.UpdateAvailable || v.Latest == nil || v.Latest.Version != "v0.1.0-rc.18" || v.CheckedAt == nil || v.Installed == nil {
		t.Fatalf("restored %+v", v)
	}
	if s.updates.latest.ImagesURL == "" {
		t.Error("the image list was not restored: the button could not upgrade")
	}
}

// A plan that did not reach this version ends as failed; a finished one is left alone.
func TestUpgradePlanThatDidNotHappen(t *testing.T) {
	t.Parallel()
	store := newTestStore(t)
	ctx := t.Context()
	s := &Server{store: store, log: slog.New(slog.DiscardHandler), cfg: Config{Version: "v0.1.0-rc.17"}}
	plan := UpgradePlan{Version: "v0.1.0-rc.18", From: "v0.1.0-rc.17", StartedAt: time.Now().Add(-5 * time.Minute), Phase: planServera}
	if err := store.SetSetting(ctx, upgradePlanKey, plan); err != nil {
		t.Fatal(err)
	}
	s.followUpgradePlan(ctx)
	var got UpgradePlan
	if err := store.GetSetting(ctx, upgradePlanKey, &got); err != nil || got.Phase != planFailed || got.FinishedAt == nil {
		t.Fatalf("plan %+v %v", got, err)
	}
	s.followUpgradePlan(ctx) // nothing to do
	var again UpgradePlan
	_ = store.GetSetting(ctx, upgradePlanKey, &again)
	if !again.FinishedAt.Equal(*got.FinishedAt) {
		t.Error("a finished plan was followed again")
	}
}

// A plan that failed on another server is closed once every server runs its version: the warning
// "not every server runs" went on after the MacBook Pro left behind by rc.37 was upgraded.
func TestFailedPlanSettlesOnceEveryServerCaughtUp(t *testing.T) {
	t.Parallel()
	store := newTestStore(t)
	ctx := t.Context()
	s := &Server{store: store, log: slog.New(slog.DiscardHandler), cfg: Config{Version: "v0.1.0-rc.37"}}
	failed := UpgradePlan{Version: "v0.1.0-rc.37", From: "v0.1.0-rc.36", StartedAt: time.Now(), Phase: planFailed,
		Detail: "tayfuns-macbook-pro: pull the upgrader: no such host"}
	behind := []Node{{Name: "cp", Version: "v0.1.0-rc.37"}, {Name: "tayfuns-macbook-pro", Version: "v0.1.0-rc.36"}}
	if got := s.settlePlan(ctx, failed, behind); got.Phase != planFailed {
		t.Fatalf("a server still behind: %+v", got)
	}
	caughtUp := []Node{{Name: "cp", Version: "v0.1.0-rc.37"}, {Name: "tayfuns-macbook-pro", Version: "0.1.0-rc.37"}}
	if got := s.settlePlan(ctx, failed, caughtUp); got.Phase != planDone || got.Detail != "" {
		t.Fatalf("every server caught up: %+v", got)
	}
	var saved UpgradePlan
	if err := store.GetSetting(ctx, upgradePlanKey, &saved); err != nil || saved.Phase != planDone {
		t.Fatalf("saved %+v %v", saved, err)
	}
	// Servera itself did not move: that failure stays.
	other := UpgradePlan{Version: "v0.1.0-rc.38", Phase: planFailed, Detail: "Servera did not move to v0.1.0-rc.38"}
	if got := s.settlePlan(ctx, other, caughtUp); got.Phase != planFailed {
		t.Fatalf("a plan for another version: %+v", got)
	}
}
