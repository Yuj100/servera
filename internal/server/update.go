package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/mod/semver"
)

// The update notice (ADR 0021): the control plane asks GitHub for the newest release every hour (ADR 0070)
// (final releases; release candidates too for an installation that runs one) and the dashboard shows it. Only a plain GET is made; SERVERA_UPDATE_CHECK=off turns it off.

const (
	updateInterval  = time.Hour // ADR 0070: a release is offered within the hour
	maxReleaseNotes = 20000     // bytes of Markdown kept for the dashboard
)

// Release is a published Servera release.
type Release struct {
	Version     string    `json:"version"`
	URL         string    `json:"url"`
	PublishedAt time.Time `json:"publishedAt"`
	Notes       string    `json:"notes"`
	Prerelease  bool      `json:"prerelease"`
	// ImagesURL is the release's images.txt: its server and agent images by digest, for the
	// Upgrade button (ADR 0022).
	ImagesURL string `json:"-"`
}

// VersionInfo is what GET /system/version returns.
type VersionInfo struct {
	Current         string     `json:"current"`
	Latest          *Release   `json:"latest,omitempty"`
	UpdateAvailable bool       `json:"updateAvailable"`
	CheckEnabled    bool       `json:"checkEnabled"`
	CheckedAt       *time.Time `json:"checkedAt,omitempty"`
	CheckError      string     `json:"checkError,omitempty"`
	// Behind are the releases newer than this one an upgrade would bring, newest first, each with
	// its notes (ADR 0069).
	Behind []Release `json:"behind" nullable:"false"`
	// Installed is the running version's release, for its notes after the upgrade.
	Installed *Release `json:"installed,omitempty"`
	// MustUpdate: two releases behind or more, or one of them fixes a security issue. The notice
	// cannot be dismissed then.
	MustUpdate bool `json:"mustUpdate"`
	// UpgradedAt is when the installation moved to this version; empty when it was installed so.
	UpgradedAt *time.Time `json:"upgradedAt,omitempty"`
	// Notice is what this administrator dismissed: the newest release offered, and the upgrade
	// announced.
	Notice UpdateNotice `json:"notice"`
	// Command upgrades the control-plane server to Latest.
	Command string `json:"command,omitempty"`
}

type updateState struct {
	mu        sync.Mutex
	latest    *Release
	releases  []Release // the releases of this installation's channel, as last fetched
	checkedAt time.Time
	err       string
}

// UpdateNotice is what an administrator dismissed on the dashboard (ADR 0069).
type UpdateNotice struct {
	// Dismissed is the release whose notice they closed; a newer one shows again.
	Dismissed string `json:"dismissed,omitempty"`
	// Seen is the version whose "updated" notice they closed.
	Seen string `json:"seen,omitempty"`
}

// versionHistory records the version the installation runs and the one before it, so the
// dashboard can say it was upgraded (ADR 0069).
type versionHistory struct {
	Version  string    `json:"version"`
	Previous string    `json:"previous,omitempty"`
	Since    time.Time `json:"since"`
}

const versionHistoryKey = "version_history"

func updateNoticeKey(userID string) string { return "update_notice:" + userID }

// securityHeading finds a release's notes' Security section (CHANGELOG.md's "### Security").
var securityHeading = regexp.MustCompile(`(?m)^#{2,4}\s+Security\s*$`)

// releaseVersionRe is a release's version: v1.2.3, or a pre-release such as v0.1.0-rc.3. A build
// from source is named by its commit, which can be all digits ("1504509"), and semver alone would
// take that for version 1504509.
var releaseVersionRe = regexp.MustCompile(`^v?\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$`)

// releaseCheckable is false for development builds, which have no release to compare with.
func releaseCheckable(v string) bool {
	return releaseVersionRe.MatchString(v) && semver.IsValid(canonicalVersion(v))
}

func canonicalVersion(v string) string {
	if !strings.HasPrefix(v, "v") {
		v = "v" + v
	}
	return v
}

// newer reports whether release a is newer than b.
func newer(a, b string) bool {
	return semver.Compare(canonicalVersion(a), canonicalVersion(b)) > 0
}

// releasesListURL is the list of releases behind a feed URL: GitHub's /releases/latest leaves
// pre-releases out, so while only release candidates exist it answers 404.
func releasesListURL(feed string) string {
	if base, ok := strings.CutSuffix(feed, "/releases/latest"); ok {
		return base + "/releases?per_page=30"
	}
	return feed
}

// fetchReleases reads the release feed: every published, non-draft release with a release version.
func (s *Server) fetchReleases(ctx context.Context) ([]Release, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releasesListURL(s.cfg.ReleasesURL), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Servera/"+s.cfg.Version)
	resp, err := s.releaseClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the release feed answered %s", resp.Status)
	}
	type ghRelease struct {
		TagName     string    `json:"tag_name"`
		HTMLURL     string    `json:"html_url"`
		Body        string    `json:"body"`
		PublishedAt time.Time `json:"published_at"`
		Draft       bool      `json:"draft"`
		Prerelease  bool      `json:"prerelease"`
		Assets      []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	raw, err := io.ReadAll(http.MaxBytesReader(nil, resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("release lookup: %w", err)
	}
	var list []ghRelease
	if err := json.Unmarshal(raw, &list); err != nil {
		// A feed that answers one release (a custom SERVERA_RELEASES_URL).
		var one ghRelease
		if err := json.Unmarshal(raw, &one); err != nil {
			return nil, fmt.Errorf("release lookup: %w", err)
		}
		list = []ghRelease{one}
	}
	out := []Release{}
	for _, r := range list {
		if r.Draft || !releaseCheckable(r.TagName) {
			continue
		}
		notes := r.Body
		if len(notes) > maxReleaseNotes {
			notes = notes[:maxReleaseNotes] + "\n\n…"
		}
		rel := Release{Version: r.TagName, URL: r.HTMLURL, PublishedAt: r.PublishedAt, Notes: notes, Prerelease: r.Prerelease}
		for _, a := range r.Assets {
			// Over HTTPS, as the feed itself; a plain-HTTP feed (a test's) may link plain HTTP.
			if a.Name == "images.txt" && (strings.HasPrefix(a.URL, "https://") || (strings.HasPrefix(s.cfg.ReleasesURL, "http://") && strings.HasPrefix(a.URL, "http://"))) {
				rel.ImagesURL = a.URL
			}
		}
		out = append(out, rel)
	}
	return out, nil
}

// fetchChannel is the newest release this installation can move to and every release of its
// channel: final releases, and pre-releases too when it runs one.
func (s *Server) fetchChannel(ctx context.Context) (*Release, []Release, error) {
	rels, err := s.fetchReleases(ctx)
	if err != nil {
		return nil, nil, err
	}
	pre := semver.Prerelease(canonicalVersion(s.cfg.Version)) != ""
	var best *Release
	channel := []Release{}
	for i := range rels {
		r := rels[i]
		if r.Prerelease && !pre {
			continue
		}
		channel = append(channel, r)
		if best == nil || newer(r.Version, best.Version) {
			best = &channel[len(channel)-1]
		}
	}
	if best != nil {
		b := *best
		best = &b
	}
	return best, channel, nil
}

// releasesBehind are the releases newer than current, newest first, and the release of current.
func releasesBehind(channel []Release, current string) (behind []Release, installed *Release) {
	behind = []Release{}
	for _, r := range channel {
		switch {
		case newer(r.Version, current):
			behind = append(behind, r)
		case canonicalVersion(r.Version) == canonicalVersion(current):
			rr := r
			installed = &rr
		}
	}
	sort.Slice(behind, func(i, j int) bool { return newer(behind[i].Version, behind[j].Version) })
	return behind, installed
}

// mustUpdate: two releases behind or more, or one of them has a Security section.
func mustUpdate(behind []Release) bool {
	if len(behind) >= 2 {
		return true
	}
	for _, r := range behind {
		if securityHeading.MatchString(r.Notes) {
			return true
		}
	}
	return false
}

// releaseFeed is the release list a check found, kept across restarts (ADR 0070).
type releaseFeed struct {
	CheckedAt time.Time `json:"checkedAt"`
	Releases  []Release `json:"releases"`
	// Images are each release's image list, which the API leaves out of Release.
	Images map[string]string `json:"images,omitempty"`
}

const releaseFeedKey = "release_feed"

// loadReleaseFeed restores, at start, the releases the last check found: a restarted Servera knows
// at once whether it is up to date, instead of saying it has not checked yet.
func (s *Server) loadReleaseFeed(ctx context.Context) {
	if !s.cfg.UpdateCheck || !releaseCheckable(s.cfg.Version) {
		return
	}
	var f releaseFeed
	if s.store.GetSetting(ctx, releaseFeedKey, &f) != nil || len(f.Releases) == 0 {
		return
	}
	pre := semver.Prerelease(canonicalVersion(s.cfg.Version)) != ""
	var best *Release
	channel := []Release{}
	for _, r := range f.Releases {
		if r.Prerelease && !pre {
			continue
		}
		r.ImagesURL = f.Images[r.Version]
		channel = append(channel, r)
	}
	for i := range channel {
		if best == nil || newer(channel[i].Version, best.Version) {
			b := channel[i]
			best = &b
		}
	}
	s.updates.mu.Lock()
	defer s.updates.mu.Unlock()
	if s.updates.checkedAt.IsZero() {
		s.updates.latest, s.updates.releases, s.updates.checkedAt = best, channel, f.CheckedAt
	}
}

// recordVersion notes, at startup, when the installation moved to a new version (ADR 0069).
func (s *Server) recordVersion(ctx context.Context) {
	if !releaseCheckable(s.cfg.Version) {
		return
	}
	var h versionHistory
	err := s.store.GetSetting(ctx, versionHistoryKey, &h)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return
	}
	if canonicalVersion(h.Version) == canonicalVersion(s.cfg.Version) {
		return
	}
	next := versionHistory{Version: s.cfg.Version, Since: time.Now().UTC()}
	if h.Version != "" {
		next.Previous = h.Version // an upgrade; a first start is not one
	}
	if err := s.store.SetSetting(ctx, versionHistoryKey, next); err != nil {
		s.log.Warn("record the version", "err", err)
	}
}

func (s *Server) checkForUpdate(ctx context.Context) {
	rel, channel, err := s.fetchChannel(ctx)
	s.updates.mu.Lock()
	defer s.updates.mu.Unlock()
	s.updates.checkedAt = time.Now()
	if err != nil {
		s.updates.err = err.Error()
		s.log.Debug("update check failed", "err", err)
		return
	}
	s.updates.err = ""
	s.updates.latest = rel
	s.updates.releases = channel
	// Kept for the next start, so a restart (an upgrade's above all) does not forget what it knew
	// (ADR 0070): the releases from the running one on.
	feed := releaseFeed{CheckedAt: s.updates.checkedAt, Releases: []Release{}, Images: map[string]string{}}
	for _, r := range channel {
		if !newer(s.cfg.Version, r.Version) {
			feed.Releases = append(feed.Releases, r)
			feed.Images[r.Version] = r.ImagesURL
		}
	}
	if s.store == nil {
		return // a test's server, without a database
	}
	go func() {
		if err := s.store.SetSetting(context.WithoutCancel(ctx), releaseFeedKey, feed); err != nil {
			s.log.Debug("keep the release list", "err", err)
		}
	}()
	if rel != nil && newer(rel.Version, s.cfg.Version) {
		s.log.Info("a newer Servera release is available", "current", s.cfg.Version, "latest", rel.Version)
	}
}

func (s *Server) runUpdateChecks(ctx context.Context) {
	if !s.cfg.UpdateCheck || !releaseCheckable(s.cfg.Version) {
		return
	}
	select {
	case <-ctx.Done():
		return
	case <-time.After(time.Minute): // let the installation settle first
	}
	t := time.NewTicker(updateInterval)
	defer t.Stop()
	for {
		s.checkForUpdate(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Server) versionInfo() VersionInfo {
	info := VersionInfo{Current: s.cfg.Version, CheckEnabled: s.cfg.UpdateCheck && releaseCheckable(s.cfg.Version)}
	s.updates.mu.Lock()
	defer s.updates.mu.Unlock()
	if !s.updates.checkedAt.IsZero() {
		at := s.updates.checkedAt
		info.CheckedAt = &at
	}
	info.CheckError = s.updates.err
	if l := s.updates.latest; l != nil {
		info.Latest = l
		info.UpdateAvailable = newer(l.Version, s.cfg.Version)
		if info.UpdateAvailable {
			info.Command = "sudo /opt/servera/upgrade.sh --version " + l.Version
		}
	}
	info.Behind, info.Installed = releasesBehind(s.updates.releases, s.cfg.Version)
	info.MustUpdate = mustUpdate(info.Behind)
	return info
}

// versionInfoFor is versionInfo with what this administrator dismissed and when the installation
// moved to its version.
func (s *Server) versionInfoFor(ctx context.Context, userID string) VersionInfo {
	info := s.versionInfo()
	var h versionHistory
	if s.store.GetSetting(ctx, versionHistoryKey, &h) == nil && h.Previous != "" &&
		canonicalVersion(h.Version) == canonicalVersion(info.Current) {
		at := h.Since
		info.UpgradedAt = &at
	}
	_ = s.store.GetSetting(ctx, updateNoticeKey(userID), &info.Notice)
	return info
}

// getVersion answers GET /system/version. Instance admins see the newest release and the
// command; everyone else sees only the running version.
func (s *Server) getVersion(w http.ResponseWriter, r *http.Request) {
	if !s.isInstanceAdmin(r) {
		writeJSON(w, http.StatusOK, VersionInfo{Current: s.cfg.Version, Behind: []Release{}})
		return
	}
	writeJSON(w, http.StatusOK, s.versionInfoFor(r.Context(), principal(r.Context()).UserID.String()))
}

type dismissUpdateRequest struct {
	// Dismissed closes the notice of this release; Seen closes the notice that the installation
	// was upgraded to this version.
	Dismissed string `json:"dismissed,omitempty" description:"Close the notice that this release is available. A newer release shows it again; it cannot be closed while the installation must update."`
	Seen      string `json:"seen,omitempty" description:"Close the notice that the installation was upgraded to this version."`
}

// dismissUpdate answers POST /system/version/notice: an administrator closes a notice, for
// themselves and on every browser (ADR 0069).
func (s *Server) dismissUpdate(w http.ResponseWriter, r *http.Request) {
	var in dismissUpdateRequest
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	uid := principal(r.Context()).UserID.String()
	info := s.versionInfoFor(r.Context(), uid)
	n := info.Notice
	if in.Dismissed != "" {
		if info.MustUpdate {
			why := "the installation is two releases behind or more"
			if len(info.Behind) < 2 {
				why = "it fixes a security issue"
			}
			writeError(w, http.StatusConflict, "this update cannot be put aside: "+why)
			return
		}
		n.Dismissed = in.Dismissed
	}
	if in.Seen != "" {
		n.Seen = in.Seen
	}
	if err := s.store.SetSetting(r.Context(), updateNoticeKey(uid), n); err != nil {
		s.fail(w, err)
		return
	}
	info.Notice = n
	writeJSON(w, http.StatusOK, info)
}

// postVersionCheck answers POST /system/version/check: look now instead of waiting.
func (s *Server) postVersionCheck(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.UpdateCheck || !releaseCheckable(s.cfg.Version) {
		writeError(w, http.StatusConflict, "update checks are off for this installation")
		return
	}
	s.checkForUpdate(r.Context())
	writeJSON(w, http.StatusOK, s.versionInfoFor(r.Context(), principal(r.Context()).UserID.String()))
}

// releaseClient is the client for the release feed; tests that build a Server by hand give gitHTTP.
func (s *Server) releaseClient() *http.Client {
	if s.releases != nil {
		return s.releases
	}
	return s.gitHTTP
}
