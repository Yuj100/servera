package server

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/protocol"
)

// One-click upgrades (ADR 0022). Settings → Updates' button asks the agent on the control plane's
// node to start the upgrader, a one-off container of the new release's agent image that runs that
// release's upgrade.sh and survives the restart of the control plane and the agent. The images come
// from the release's images.txt on GitHub, pinned by digest: the ones its workflow checked the
// signatures of. Then the other servers' agents follow, one at a time.

// upgradeStale is how long a running upgrade may say nothing before the dashboard calls it failed:
// pulls of large images and upgrade.sh's health wait (180 s) are its longest silent steps.
const upgradeStale = 20 * time.Minute

// releaseImageRe is a line of images.txt: "server ghcr.io/owner/servera-server@sha256:…". Only
// Servera's own images, pinned by digest; the registry is the release's (a mirror's, a test's).
var releaseImageRe = regexp.MustCompile(`^(server|agent) ([a-z0-9.-]+(?::[0-9]+)?(?:/[a-z0-9_.-]+)*/servera-(server|agent)@sha256:[0-9a-f]{64})$`)

// releaseImages reads the server and agent images of a release from its images.txt.
func (s *Server) releaseImages(ctx context.Context, rel *Release) (server, agent string, err error) {
	if rel == nil || rel.ImagesURL == "" {
		return "", "", errors.New("this release publishes no image list (images.txt): install it with upgrade.sh")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rel.ImagesURL, nil)
	if err != nil {
		return "", "", err
	}
	resp, err := s.releaseClient().Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("the release's image list answered %s", resp.Status)
	}
	sc := bufio.NewScanner(io.LimitReader(resp.Body, 64<<10))
	for sc.Scan() {
		m := releaseImageRe.FindStringSubmatch(strings.TrimSpace(sc.Text()))
		if m == nil || m[1] != m[3] {
			continue
		}
		if m[1] == "server" {
			server = m[2]
		} else {
			agent = m[2]
		}
	}
	if server == "" || agent == "" {
		return "", "", errors.New("the release's image list names no server and agent image")
	}
	return server, agent, nil
}

// controlPlaneNode is the node the control plane runs on, when its agent is connected.
func (s *Server) controlPlaneNode(ctx context.Context) (uuid.UUID, bool) {
	for _, id := range s.hub.OnlineNodes() {
		if s.isControlPlaneNode(ctx, id) {
			return id, true
		}
	}
	return uuid.Nil, false
}

// nodeUpgrade is the agents' upgrade after the control plane's, one node at a time.
type nodeUpgrade struct {
	mu      sync.Mutex
	running bool
	version string
	current string               // the node being upgraded
	done    []nodeUpgradeOutcome // in order
}

type nodeUpgradeOutcome struct {
	Node   string `json:"node"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

// UpgradeInfo is what GET /system/upgrade returns.
type UpgradeInfo struct {
	// Available: the button can upgrade to Latest; else Reason says why not (the command still can).
	Available bool                    `json:"available"`
	Reason    string                  `json:"reason,omitempty"`
	Status    *protocol.UpgradeStatus `json:"status,omitempty"`
	// Stale: a running upgrade that stopped saying anything, or whose container is gone.
	Stale          bool          `json:"stale"`
	RunningDeploys int           `json:"runningDeploys"`
	Nodes          []UpgradeNode `json:"nodes" nullable:"false"`
	// Plan is the upgrade started from the dashboard, from the click until every server runs the
	// new version (ADR 0070).
	Plan         *UpgradePlan         `json:"plan,omitempty"`
	NodesRunning bool                 `json:"nodesRunning"`
	NodesCurrent string               `json:"nodesCurrent,omitempty"`
	NodesDone    []nodeUpgradeOutcome `json:"nodesDone" nullable:"false"`
	// Auto is when Servera updates by itself; unset while that is off (ADR 0104).
	Auto *AutoUpgradeInfo `json:"auto,omitempty"`
}

// UpgradeNode is a server and the agent version it runs.
type UpgradeNode struct {
	Name         string `json:"name"`
	Version      string `json:"version"`
	Online       bool   `json:"online"`
	ControlPlane bool   `json:"controlPlane"`
	CanUpgrade   bool   `json:"canUpgrade"` // its agent can run the upgrader
}

type startUpgradeRequest struct {
	Version  string `json:"version"`
	Password string `json:"password"`
	Code     string `json:"code,omitempty" description:"Authenticator or recovery code, required while two-step sign-in is enabled."`
}

type startNodeUpgradesRequest struct {
	Password string `json:"password"`
	Code     string `json:"code,omitempty" description:"Authenticator or recovery code, required while two-step sign-in is enabled."`
}

// GET /system/upgrade: whether the button can upgrade, and the upgrade's progress.
func (s *Server) getUpgrade(w http.ResponseWriter, r *http.Request) {
	info := UpgradeInfo{Nodes: []UpgradeNode{}, NodesDone: []nodeUpgradeOutcome{}}
	cp, ok := s.controlPlaneNode(r.Context())
	if ok && s.hub.hasFeature(cp, protocol.FeatureUpgrader) {
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		var st protocol.UpgradeStatus
		if err := s.hub.RequestOK(ctx, cp, protocol.RequestUpgradeStatus, struct{}{}, nil, &st); err == nil && st.State != "" {
			info.Status = &st
			info.Stale = wentQuiet(st)
		}
		cancel()
	}
	info.Available, info.Reason = s.upgradeAvailable(r.Context(), cp, ok)
	if n, err := s.store.DeploysInProgress(r.Context()); err == nil {
		info.RunningDeploys = n
	}
	nodes, nerr := s.store.ListNodes(r.Context())
	if nerr == nil {
		for _, n := range nodes {
			info.Nodes = append(info.Nodes, UpgradeNode{Name: n.Name, Version: n.Version, Online: s.hub.Online(n.ID),
				ControlPlane: s.isControlPlaneNode(r.Context(), n.ID), CanUpgrade: s.hub.hasFeature(n.ID, protocol.FeatureUpgrader)})
		}
	}
	var plan UpgradePlan
	if s.store.GetSetting(r.Context(), upgradePlanKey, &plan) == nil && plan.Version != "" {
		if info.Status != nil {
			plan = s.failPlan(r.Context(), plan, *info.Status)
		}
		if nerr == nil {
			plan = s.settlePlan(r.Context(), plan, nodes)
		}
		info.Plan = &plan
	}
	info.Auto = s.autoUpgradeInfo(r.Context())
	s.nodeUp.mu.Lock()
	info.NodesRunning, info.NodesCurrent = s.nodeUp.running, s.nodeUp.current
	info.NodesDone = append(info.NodesDone, s.nodeUp.done...)
	s.nodeUp.mu.Unlock()
	writeJSON(w, http.StatusOK, info)
}

// upgradeAvailable says whether the button can upgrade to the newest release.
func (s *Server) upgradeAvailable(ctx context.Context, cp uuid.UUID, cpOnline bool) (bool, string) {
	switch {
	case !releaseCheckable(s.cfg.Version):
		return false, "This is a build from source, so there is no release to update it to."
	case !cpOnline:
		return false, "The agent on Servera's own server is not connected, so Servera cannot update itself now."
	case !s.hub.hasFeature(cp, protocol.FeatureUpgrader):
		return false, "The agent on Servera's own server is too old to update it. Run the command once; from then on the button does it."
	}
	s.updates.mu.Lock()
	latest := s.updates.latest
	s.updates.mu.Unlock()
	if latest == nil || !newer(latest.Version, s.cfg.Version) {
		return false, "Servera is up to date."
	}
	if latest.ImagesURL == "" {
		return false, "This release can only be installed with the command."
	}
	return true, ""
}

// POST /system/upgrade {"version", "password", "code"}: start the upgrade to the newest release.
func (s *Server) startUpgrade(w http.ResponseWriter, r *http.Request) {
	if !s.requireOwner(w, r) {
		return
	}
	var in startUpgradeRequest
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	if !s.confirmIdentity(w, r, principal(r.Context()).UserID, in.Password, in.Code) {
		return
	}
	cp, ok := s.controlPlaneNode(r.Context())
	if avail, reason := s.upgradeAvailable(r.Context(), cp, ok); !avail {
		writeError(w, http.StatusConflict, reason)
		return
	}
	s.updates.mu.Lock()
	latest := s.updates.latest
	s.updates.mu.Unlock()
	if in.Version != latest.Version {
		// Only the newest release, never an image name: going back stays a command-line action.
		writeError(w, http.StatusConflict, fmt.Sprintf("the newest release is %s", latest.Version))
		return
	}
	server, agent, err := s.releaseImages(r.Context(), latest)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	// From here until the plan is kept nobody else starts one.
	s.autoUp.Lock()
	defer s.autoUp.Unlock()
	if s.upgradeUnderWay(r.Context()) {
		writeError(w, http.StatusConflict, "an update is already running")
		return
	}
	if s.waitsForWork(w, r) {
		return
	}
	s.audit(r, nil, "system.upgrade", "system", nil, map[string]string{"from": s.cfg.Version, "to": latest.Version})
	plan, ctx := s.beginPlan(r.Context(), latest, false), context.WithoutCancel(r.Context())
	go func() {
		if err := s.runUpgrader(ctx, cp, plan, server, agent); err != nil {
			s.log.Warn("upgrade: not started", "version", plan.Version, "err", err)
		}
	}()
	w.WriteHeader(http.StatusAccepted)
}

// beginPlan keeps the upgrade before anything of it runs: the page shows it from the click on, while
// the agent may still pull the upgrader's image, and the new version carries on with it once it
// runs: the other servers (ADR 0070).
func (s *Server) beginPlan(ctx context.Context, rel *Release, auto bool) UpgradePlan {
	p := UpgradePlan{Version: rel.Version, From: s.cfg.Version, StartedAt: time.Now().UTC(), Phase: planServera, Auto: auto}
	s.savePlan(ctx, p)
	return p
}

// runUpgrader starts the upgrader on the control plane's node.
func (s *Server) runUpgrader(ctx context.Context, cp uuid.UUID, p UpgradePlan, server, agent string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	req := protocol.StartUpgradeRequest{Version: p.Version, ServerImage: server, AgentImage: agent}
	if err := s.hub.RequestOK(ctx, cp, protocol.RequestStartUpgrade, req, nil, nil); err != nil {
		// Only its own plan failed: by now another may have taken its place.
		var cur UpgradePlan
		if gerr := s.store.GetSetting(context.WithoutCancel(ctx), upgradePlanKey, &cur); gerr != nil || cur.StartedAt.Equal(p.StartedAt) {
			now := time.Now().UTC()
			p.Phase, p.FinishedAt, p.Detail = planFailed, &now, err.Error()
			s.savePlan(ctx, p)
		}
		return err
	}
	return nil
}

// UpgradePlan is an upgrade Servera started, from the dashboard or by itself: Servera first, then
// every other server's agent, which the new version does once it runs (ADR 0070).
type UpgradePlan struct {
	Version   string    `json:"version"`
	From      string    `json:"from"`
	StartedAt time.Time `json:"startedAt"`
	// Phase: servera (the control plane is being upgraded), servers (the other servers' agents),
	// done, or failed.
	Phase      string     `json:"phase" enum:"servera,servers,done,failed"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
	Detail     string     `json:"detail,omitempty"`
	// Auto: Servera started it by itself, in its window (ADR 0104).
	Auto bool `json:"auto,omitempty"`
}

const (
	upgradePlanKey = "upgrade_plan"
	planServera    = "servera"
	planServers    = "servers"
	planDone       = "done"
	planFailed     = "failed"
)

// settlePlan closes a plan that failed on the other servers once they all run its version anyway
// (Update Servers, or upgrade.sh --agent-only, after the server that failed came back): the
// warning that not every server runs it would otherwise stay after it stopped being true.
func (s *Server) settlePlan(ctx context.Context, p UpgradePlan, nodes []Node) UpgradePlan {
	if p.Phase != planFailed || canonicalVersion(p.Version) != canonicalVersion(s.cfg.Version) || len(nodes) == 0 {
		return p
	}
	for _, n := range nodes {
		if canonicalVersion(n.Version) != canonicalVersion(s.cfg.Version) {
			return p
		}
	}
	p.Phase, p.Detail = planDone, ""
	s.savePlan(ctx, p)
	return p
}

// wentQuiet says whether an upgrade that is said to run no longer does, or has said nothing for long.
func wentQuiet(st protocol.UpgradeStatus) bool {
	if st.State != "running" {
		return false
	}
	updated, err := time.Parse(time.RFC3339, st.UpdatedAt)
	return !st.Running || (err == nil && time.Since(updated) > upgradeStale)
}

// failPlan closes a plan whose upgrade ended before it moved Servera (an image that could not be
// pulled, a backup that failed): nothing restarted then, so only the upgrader's own report says so.
func (s *Server) failPlan(ctx context.Context, p UpgradePlan, st protocol.UpgradeStatus) UpgradePlan {
	if p.Phase != planServera || canonicalVersion(p.Version) == canonicalVersion(s.cfg.Version) {
		return p
	}
	// The report can still be about the try before this one. Its times are whole seconds.
	at, err := time.Parse(time.RFC3339, st.UpdatedAt)
	mine := err == nil && canonicalVersion(st.Version) == canonicalVersion(p.Version) && !at.Before(p.StartedAt.Add(-2*time.Second))
	detail := "it stopped without saying why"
	switch {
	case !mine && time.Since(p.StartedAt) < upgradeStale:
		return p
	case mine && (st.State == "failed" || st.State == "rolled-back"):
		detail = st.Detail
	case mine && !wentQuiet(st):
		return p
	}
	now := time.Now().UTC()
	p.Phase, p.FinishedAt, p.Detail = planFailed, &now, detail
	s.savePlan(ctx, p)
	return p
}

// closeFailedPlan is failPlan for an upgrade nobody watches.
func (s *Server) closeFailedPlan(ctx context.Context) {
	var plan UpgradePlan
	if s.store.GetSetting(ctx, upgradePlanKey, &plan) != nil || plan.Phase != planServera {
		return
	}
	cp, ok := s.controlPlaneNode(ctx)
	if !ok || !s.hub.hasFeature(cp, protocol.FeatureUpgrader) {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var st protocol.UpgradeStatus
	if err := s.hub.RequestOK(ctx, cp, protocol.RequestUpgradeStatus, struct{}{}, nil, &st); err == nil {
		s.failPlan(ctx, plan, st)
	}
}

// upgradeUnderWay says whether Servera or its servers are being upgraded now.
func (s *Server) upgradeUnderWay(ctx context.Context) bool {
	s.nodeUp.mu.Lock()
	running := s.nodeUp.running
	s.nodeUp.mu.Unlock()
	var plan UpgradePlan
	return running || s.homeMoving(ctx) || (s.store.GetSetting(ctx, upgradePlanKey, &plan) == nil && (plan.Phase == planServera || plan.Phase == planServers))
}

func (s *Server) savePlan(ctx context.Context, p UpgradePlan) {
	if err := s.store.SetSetting(context.WithoutCancel(ctx), upgradePlanKey, p); err != nil {
		s.log.Warn("upgrade: keep the plan", "err", err)
	}
}

// followUpgradePlan runs at start: when Servera was upgraded to this version, it waits for the
// upgrade to be declared healthy, then upgrades every other server's agent, one at a time. A restart
// in the middle of the servers goes on with the ones that are left.
func (s *Server) followUpgradePlan(ctx context.Context) {
	var plan UpgradePlan
	if s.store.GetSetting(ctx, upgradePlanKey, &plan) != nil || (plan.Phase != planServera && plan.Phase != planServers) {
		return
	}
	finish := func(phase, detail string) {
		now := time.Now().UTC()
		plan.Phase, plan.FinishedAt, plan.Detail = phase, &now, detail
		s.savePlan(ctx, plan)
	}
	if canonicalVersion(plan.Version) != canonicalVersion(s.cfg.Version) {
		// The upgrade did not happen (it went back, or never started): say so, once.
		if time.Since(plan.StartedAt) > 2*time.Minute {
			finish(planFailed, "Servera did not move to "+plan.Version)
		}
		return
	}
	// The upgrader declares the new version healthy after it has started: wait for that.
	deadline := time.Now().Add(15 * time.Minute)
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
		if time.Now().After(deadline) {
			finish(planFailed, "the update did not report its outcome")
			return
		}
		cp, ok := s.controlPlaneNode(ctx)
		if !ok || !s.hub.hasFeature(cp, protocol.FeatureUpgrader) {
			continue
		}
		var st protocol.UpgradeStatus
		qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		err := s.hub.RequestOK(qctx, cp, protocol.RequestUpgradeStatus, struct{}{}, nil, &st)
		cancel()
		if err != nil || st.State == "running" {
			continue
		}
		if st.State != "succeeded" {
			finish(planFailed, st.Step)
			return
		}
		break
	}
	// The other servers' agents reconnect after the restart; give them a moment.
	var todo []Node
	for wait := time.Now().Add(2 * time.Minute); ; {
		nodes, err := s.store.ListNodes(ctx)
		if err != nil {
			finish(planFailed, err.Error())
			return
		}
		todo = nil
		online := 0
		for _, n := range nodes {
			if s.isControlPlaneNode(ctx, n.ID) || canonicalVersion(n.Version) == canonicalVersion(s.cfg.Version) {
				continue
			}
			todo = append(todo, n)
			if s.hub.Online(n.ID) {
				online++
			}
		}
		if online == len(todo) || time.Now().After(wait) {
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
	}
	if len(todo) == 0 {
		finish(planDone, "")
		return
	}
	rel, err := s.releaseByVersion(ctx, s.cfg.Version)
	if err == nil {
		_, agent, ierr := s.releaseImages(ctx, rel)
		err = ierr
		if err == nil {
			plan.Phase = planServers
			s.savePlan(ctx, plan)
			s.nodeUp.mu.Lock()
			s.nodeUp.running, s.nodeUp.version, s.nodeUp.current, s.nodeUp.done = true, s.cfg.Version, "", nil
			s.nodeUp.mu.Unlock()
			s.store.Audit(ctx, nil, nil, "system", "system.upgrade_nodes", "system", nil, map[string]string{"to": s.cfg.Version})
			s.upgradeNodes(ctx, todo, agent)
			s.nodeUp.mu.Lock()
			var failed *nodeUpgradeOutcome
			for i := range s.nodeUp.done {
				if !s.nodeUp.done[i].OK {
					failed = &s.nodeUp.done[i]
				}
			}
			s.nodeUp.mu.Unlock()
			if failed != nil {
				finish(planFailed, failed.Node+": "+failed.Detail)
				return
			}
			finish(planDone, "")
			return
		}
	}
	finish(planFailed, err.Error())
}

// POST /system/upgrade/nodes {"password", "code"}: upgrade the other servers' agents to this version, one
// at a time, stopping at the first that fails; one that is offline is passed over.
func (s *Server) startNodeUpgrades(w http.ResponseWriter, r *http.Request) {
	if !s.requireOwner(w, r) {
		return
	}
	var in startNodeUpgradesRequest
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	if !s.confirmIdentity(w, r, principal(r.Context()).UserID, in.Password, in.Code) {
		return
	}
	if !releaseCheckable(s.cfg.Version) {
		writeError(w, http.StatusConflict, "a build from source: update the servers with upgrade.sh --agent-only")
		return
	}
	rel, err := s.releaseByVersion(r.Context(), s.cfg.Version)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	_, agent, err := s.releaseImages(r.Context(), rel)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	nodes, err := s.store.ListNodes(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	var todo []Node
	for _, n := range nodes {
		if !s.isControlPlaneNode(r.Context(), n.ID) && strings.TrimPrefix(n.Version, "v") != strings.TrimPrefix(s.cfg.Version, "v") {
			todo = append(todo, n)
		}
	}
	if len(todo) == 0 {
		writeError(w, http.StatusConflict, "every server runs "+s.cfg.Version)
		return
	}
	s.autoUp.Lock()
	defer s.autoUp.Unlock()
	if s.upgradeUnderWay(r.Context()) {
		writeError(w, http.StatusConflict, "an update is already running")
		return
	}
	if s.waitsForWork(w, r) {
		return
	}
	s.nodeUp.mu.Lock()
	s.nodeUp.running, s.nodeUp.version, s.nodeUp.current, s.nodeUp.done = true, s.cfg.Version, "", nil
	s.nodeUp.mu.Unlock()
	s.audit(r, nil, "system.upgrade_nodes", "system", nil, map[string]string{"to": s.cfg.Version})
	go s.upgradeNodes(context.WithoutCancel(r.Context()), todo, agent)
	w.WriteHeader(http.StatusAccepted)
}

var errOffline = errors.New("the server is offline")

// upgradeNodes upgrades each node's agent and waits for it to come back on the new version. It stops
// at the first that does not.
func (s *Server) upgradeNodes(ctx context.Context, nodes []Node, agent string) {
	defer func() {
		s.nodeUp.mu.Lock()
		s.nodeUp.running, s.nodeUp.current = false, ""
		s.nodeUp.mu.Unlock()
	}()
	record := func(name string, err error) {
		s.nodeUp.mu.Lock()
		o := nodeUpgradeOutcome{Node: name, OK: err == nil}
		if err != nil {
			o.Detail = err.Error()
		}
		s.nodeUp.done = append(s.nodeUp.done, o)
		s.nodeUp.mu.Unlock()
	}
	for _, n := range nodes {
		// One that is away says nothing about the release: it is left behind, and the others go on.
		if !s.hub.Online(n.ID) {
			record(n.Name, errOffline)
			continue
		}
		s.nodeUp.mu.Lock()
		s.nodeUp.current = n.Name
		s.nodeUp.mu.Unlock()
		err := s.upgradeNode(ctx, n, agent)
		record(n.Name, err)
		if err != nil {
			s.log.Warn("upgrade: a server's agent did not upgrade; the others were left as they are", "node", n.Name, "err", err)
			return
		}
	}
}

func (s *Server) upgradeNode(ctx context.Context, n Node, agent string) error {
	if !s.hub.Online(n.ID) {
		return errOffline
	}
	if !s.hub.hasFeature(n.ID, protocol.FeatureUpgrader) {
		return errors.New("its agent cannot update itself yet: run upgrade.sh --agent-only")
	}
	sctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	err := s.hub.RequestOK(sctx, n.ID, protocol.RequestStartUpgrade, protocol.StartUpgradeRequest{Version: s.cfg.Version, AgentImage: agent, AgentOnly: true}, nil, nil)
	cancel()
	if err != nil {
		return err
	}
	deadline := time.Now().Add(15 * time.Minute)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Second):
		}
		if !s.hub.Online(n.ID) {
			continue // restarting
		}
		got, err := s.store.GetNode(ctx, n.ID)
		if err == nil && strings.TrimPrefix(got.Version, "v") == strings.TrimPrefix(s.cfg.Version, "v") {
			return nil
		}
		var st protocol.UpgradeStatus
		qctx, qcancel := context.WithTimeout(ctx, 15*time.Second)
		qerr := s.hub.RequestOK(qctx, n.ID, protocol.RequestUpgradeStatus, struct{}{}, nil, &st)
		qcancel()
		if qerr == nil && (st.State == "failed" || st.State == "rolled-back") {
			return fmt.Errorf("%s: %s", st.Step, st.Detail)
		}
	}
	return errors.New("its agent did not come back on the new version within 15 minutes")
}

// releaseByVersion finds a published release, for its image list.
func (s *Server) releaseByVersion(ctx context.Context, version string) (*Release, error) {
	s.updates.mu.Lock()
	latest := s.updates.latest
	s.updates.mu.Unlock()
	if latest != nil && latest.Version == version {
		return latest, nil
	}
	rels, err := s.fetchReleases(ctx)
	if err != nil {
		return nil, err
	}
	for i := range rels {
		if rels[i].Version == version {
			return &rels[i], nil
		}
	}
	return nil, fmt.Errorf("release %s is not published", version)
}

// DeploysInProgress counts the deployments being built or rolled out now: an upgrade restarts the
// control plane in the middle of them. One that waits for a server is not in the middle of anything, and
// neither is one from more than a day ago: a server that is gone for good would hold updates back for ever.
func (s *Store) DeploysInProgress(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRow(ctx, `SELECT count(*) FROM deployments WHERE status `+sqlIn(inProgressStatuses())+`
		AND status_detail <> ALL($1) AND created_at > now() - interval '1 day'`, waitsForServers).Scan(&n)
	return n, err
}
