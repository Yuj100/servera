package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"golang.org/x/mod/semver"

	"github.com/servera-build/servera/internal/model"
	"github.com/servera-build/servera/internal/protocol"
)

// Updating by itself (ADR 0104). Off until an administrator gives it a window. Inside it Servera
// takes the newest release of the series it runs (0.4.2 to 0.4.3, never 0.5), the way the Upgrade
// button does: with a backup, back by itself when the new version does not start, and the other
// servers after it. Each release is tried once, and one whose notes say that something has to be
// done or known first is left to a person.

const (
	autoUpgradeKey   = "auto_upgrade"
	autoUpgradeEvery = 5 * time.Minute
)

// autoUpgrade is the setting as it is kept.
type autoUpgrade struct {
	Window *model.UpdateWindow `json:"window,omitempty"`
	// Tried is the release it went for last: one that failed is not tried again.
	Tried string `json:"tried,omitempty"`
}

// AutoUpgradeInfo is when Servera updates by itself, and what it would take.
type AutoUpgradeInfo struct {
	Window model.UpdateWindow `json:"window"`
	Next   string             `json:"next,omitempty" description:"The release it takes in its next window."`
	Asks   string             `json:"asks,omitempty" description:"The release it leaves to a person: its notes say that something has to be done or known first."`
}

type autoUpgradeRequest struct {
	Window   *model.UpdateWindow `json:"window,omitempty" description:"When Servera may update itself, in UTC. Leave it out to turn this off."`
	Password string              `json:"password,omitempty" description:"Required with a window."`
	Code     string              `json:"code,omitempty" description:"Authenticator or recovery code, required with a window while two-step sign-in is enabled."`
}

// upgradeNotesHeading finds CHANGELOG.md's "### Upgrade notes" in a release's notes.
var upgradeNotesHeading = regexp.MustCompile(`(?mi)^#{2,4}\s+Upgrade notes\s*$`)

// asksFirst says whether a release's notes have something to do or to know before upgrading. They
// say "Nothing to do" otherwise, or have no such section.
func asksFirst(notes string) bool {
	at := upgradeNotesHeading.FindStringIndex(notes)
	if at == nil {
		return false
	}
	for line := range strings.Lines(notes[at[1]:]) {
		switch line = strings.TrimRight(line, "\r\n"); {
		case strings.HasPrefix(line, "#"):
			return false
		case strings.TrimSpace(line) == "", strings.HasPrefix(line, "  "): // an entry reads on
		case !strings.HasPrefix(strings.ToLower(strings.TrimLeft(line, "-* ")), "nothing to do"):
			return true
		}
	}
	return false
}

// nextOfSeries is the newest release of the series this installation runs, and whether a release on
// the way to it asks for a person. nil when there is none it can install.
func (s *Server) nextOfSeries() (rel *Release, asks bool) {
	if !s.cfg.UpdateCheck || !releaseCheckable(s.cfg.Version) {
		return nil, false
	}
	s.updates.mu.Lock()
	behind, _ := releasesBehind(s.updates.releases, s.cfg.Version)
	s.updates.mu.Unlock()
	series := semver.MajorMinor(canonicalVersion(s.cfg.Version))
	for i, r := range behind {
		if semver.MajorMinor(canonicalVersion(r.Version)) != series {
			continue
		}
		if rel == nil {
			rel = &behind[i]
		}
		asks = asks || asksFirst(r.Notes)
	}
	if rel == nil || rel.ImagesURL == "" {
		return nil, false
	}
	return rel, asks
}

// autoUpgradeInfo is nil while updating by itself is off.
func (s *Server) autoUpgradeInfo(ctx context.Context) *AutoUpgradeInfo {
	var a autoUpgrade
	if s.store.GetSetting(ctx, autoUpgradeKey, &a) != nil || a.Window == nil {
		return nil
	}
	info := &AutoUpgradeInfo{Window: *a.Window}
	if rel, asks := s.nextOfSeries(); rel != nil {
		switch {
		case asks:
			info.Asks = rel.Version
		case rel.Version != a.Tried:
			info.Next = rel.Version
		}
	}
	return info
}

// PUT /system/upgrade/auto {"window", "password", "code"}: when Servera may update itself.
func (s *Server) putAutoUpgrade(w http.ResponseWriter, r *http.Request) {
	if !s.requireOwner(w, r) {
		return
	}
	var in autoUpgradeRequest
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	// Turning it off only takes something away: it needs no password.
	if in.Window != nil {
		if err := in.Window.Validate(); err != nil {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		if !s.confirmIdentity(w, r, principal(r.Context()).UserID, in.Password, in.Code) {
			return
		}
	}
	s.autoUp.Lock()
	defer s.autoUp.Unlock()
	var a autoUpgrade
	if err := s.store.GetSetting(r.Context(), autoUpgradeKey, &a); err != nil && !errors.Is(err, ErrNotFound) {
		s.fail(w, err)
		return
	}
	if a.Window == nil {
		a.Tried = "" // turned on again: the release it failed at gets another try
	}
	a.Window = in.Window
	if err := s.store.SetSetting(r.Context(), autoUpgradeKey, a); err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, nil, "system.auto_upgrade", "system", nil, map[string]any{"on": in.Window != nil, "window": in.Window})
	w.WriteHeader(http.StatusNoContent)
}

// runAutoUpgrades looks every few minutes whether an upgrade ended without anybody watching it, and
// whether one is due.
func (s *Server) runAutoUpgrades(ctx context.Context) {
	t := time.NewTicker(autoUpgradeEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.closeFailedPlan(ctx)
			if err := s.upgradeIfDue(ctx, time.Now()); err != nil && ctx.Err() == nil {
				s.log.Warn("update by itself", "err", err)
			}
		}
	}
}

// upgradeIfDue starts the upgrade to the newest release of the series while the window is open.
// What only has to wait (a deploy on its way, a backup, a restore or a move it would break off, an
// upgrade under way, the server's agent away, the image list out of reach) is looked at again a few
// minutes later.
func (s *Server) upgradeIfDue(ctx context.Context, now time.Time) error {
	run, err := s.planIfDue(ctx, now)
	if err != nil || run == nil {
		return err
	}
	return run()
}

// planIfDue keeps the plan of an upgrade that is due and gives back what starts it, which can take
// minutes: the agent pulls an image first.
func (s *Server) planIfDue(ctx context.Context, now time.Time) (func() error, error) {
	s.autoUp.Lock()
	defer s.autoUp.Unlock()
	var a autoUpgrade
	if err := s.store.GetSetting(ctx, autoUpgradeKey, &a); err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	if a.Window == nil || !a.Window.Contains(now) {
		return nil, nil
	}
	rel, asks := s.nextOfSeries()
	if rel == nil || asks || rel.Version == a.Tried || s.upgradeUnderWay(ctx) {
		return nil, nil
	}
	if n, err := s.store.DeploysInProgress(ctx); err != nil || n > 0 {
		return nil, err
	}
	if under, err := s.brokenOff(ctx); err != nil || len(under) > 0 {
		return nil, err
	}
	cp, online := s.controlPlaneNode(ctx)
	if !online || !s.hub.hasFeature(cp, protocol.FeatureUpgrader) {
		return nil, nil
	}
	server, agent, err := s.releaseImages(ctx, rel)
	if err != nil {
		return nil, err
	}
	a.Tried = rel.Version
	if err := s.store.SetSetting(ctx, autoUpgradeKey, a); err != nil {
		return nil, err
	}
	s.store.Audit(ctx, nil, nil, "system", "system.upgrade", "system", nil, map[string]any{"from": s.cfg.Version, "to": rel.Version, "auto": true})
	s.log.Info("updating by itself", "from", s.cfg.Version, "to", rel.Version)
	plan := s.beginPlan(ctx, rel, true)
	return func() error {
		if err := s.runUpgrader(ctx, cp, plan, server, agent); err != nil {
			return fmt.Errorf("start the upgrade to %s: %w", rel.Version, err)
		}
		return nil
	}, nil
}
