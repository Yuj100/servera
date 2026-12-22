package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// ---- GitHub deployments and check runs (ADR 0064) -------------------------------------------
//
// Each deployment from a GitHub repository is a check run on its commit, named like the commit
// status it replaces (servera/<service> (<environment>)), so a branch rule that requires one is met
// by the other: building, then live, failed or cancelled, with a summary and a link to the
// deployment. A service with an address is also a GitHub deployment in an environment named
// "<environment> – <service>", whose success links the site: GitHub lists it beside the repository
// and on the pull request ("View deployment"), and marks the one before it inactive. A preview's
// deployments go inactive when the preview closes.
//
// Both need the app's Checks and Deployments permissions. Without them (an app created before, a
// personal access token) GitHub answers 403 and the deployment is reported as a commit status, as
// before; the refusal is remembered for an hour, so a permission granted later is picked up.

// githubError keeps GitHub's HTTP status, so a missing permission can be told from a failure.
type githubError struct {
	Status int
	msg    string
}

func (e *githubError) Error() string { return e.msg }

// githubRefused is GitHub saying the credential may not do this: a permission the app lacks, or a
// personal access token where only an app may (check runs).
func githubRefused(err error) bool {
	var ge *githubError
	return errors.As(err, &ge) && (ge.Status == http.StatusForbidden || ge.Status == http.StatusNotFound)
}

// keyedQueue runs functions one after another for each key, in the order they were given, and
// functions of different keys at the same time: a deployment's "building" reaches GitHub before
// its "live".
type keyedQueue struct {
	mu    sync.Mutex
	tails map[uuid.UUID]chan struct{}
}

var hostReports = &keyedQueue{tails: map[uuid.UUID]chan struct{}{}}

func (q *keyedQueue) run(key uuid.UUID, fn func()) {
	q.mu.Lock()
	prev := q.tails[key]
	done := make(chan struct{})
	q.tails[key] = done
	q.mu.Unlock()
	go func() {
		if prev != nil {
			<-prev
		}
		defer func() {
			close(done)
			q.mu.Lock()
			if q.tails[key] == done {
				delete(q.tails, key)
			}
			q.mu.Unlock()
		}()
		fn()
	}()
}

// hostReport is one state of a deployment, as its Git host is told.
type hostReport struct {
	dep         Deployment
	sv          Service
	env         Environment
	state       string // pending, success, failure, cancelled
	description string
	context     string // the check's (and commit status's) name
	target      string // the deployment in the dashboard
	address     string // the service's public address, empty without one
	preview     bool
}

type githubRepoRef struct{ owner, name, auth string }

func (r githubRepoRef) path(format string, args ...any) string {
	return fmt.Sprintf("/repos/%s/%s", r.owner, r.name) + fmt.Sprintf(format, args...)
}

func (r githubRepoRef) key(what string) string {
	return strings.ToLower(r.owner+"/"+r.name) + " " + what
}

// refusals remembers what GitHub refused a repository, for an hour.
var refusals = struct {
	sync.Mutex
	until map[string]time.Time
}{until: map[string]time.Time{}}

func refused(key string) bool {
	refusals.Lock()
	defer refusals.Unlock()
	return time.Now().Before(refusals.until[key])
}

func remember(key string) {
	refusals.Lock()
	refusals.until[key] = time.Now().Add(time.Hour)
	refusals.Unlock()
}

// serviceAddress is the address a service's site opens at: its first domain that is one name (a
// wildcard is none), or empty.
func (s *Server) serviceAddress(ctx context.Context, serviceID, envID uuid.UUID) string {
	ds, _ := s.store.ListDomains(ctx, serviceID, envID)
	for _, d := range ds {
		if strings.HasPrefix(d.Hostname, "*.") {
			continue
		}
		scheme := "https"
		if s.outsideTLS(d.Hostname) == "none" {
			scheme = "http"
		}
		return scheme + "://" + d.Hostname
	}
	return ""
}

var checkTitles = map[string]string{"pending": "Building", "success": "Live", "failure": "Failed", "cancelled": "Cancelled"}

// reportCheckRun creates or completes the deployment's check run. False when GitHub refuses it:
// the caller reports a commit status instead.
func (s *Server) reportCheckRun(ctx context.Context, gh githubRepoRef, r hostReport) bool {
	if refused(gh.key("checks")) {
		return false
	}
	_, runID, _ := s.store.DeploymentGitHub(ctx, r.dep.ID)
	summary := fmt.Sprintf("**%s** in **%s**", r.sv.Name, r.env.Name)
	if r.state == "success" && r.address != "" {
		summary += fmt.Sprintf(" is live at %s.", r.address)
	} else if r.description != "" && r.state != "pending" {
		summary += ": " + r.description
	}
	summary += fmt.Sprintf("\n\n[Open the deployment in Servera](%s)", r.target)
	output := map[string]string{"title": checkTitles[r.state], "summary": summary}
	if r.state == "failure" {
		if text := s.failedBuildLog(ctx, gh, r); text != "" {
			output["text"] = text
		}
	}
	body := map[string]any{"name": r.context, "details_url": r.target, "external_id": r.dep.ID.String(), "output": output}
	now := time.Now().UTC().Format(time.RFC3339)
	if r.state == "pending" {
		body["status"], body["started_at"] = "in_progress", now
	} else {
		body["status"], body["completed_at"] = "completed", now
		body["conclusion"] = r.state // success, failure and cancelled are GitHub's words too
	}
	var err error
	if runID != 0 {
		err = s.github.do(ctx, http.MethodPatch, gh.path("/check-runs/%d", runID), gh.auth, body, nil)
	} else {
		body["head_sha"] = r.dep.Source.Commit
		var out struct {
			ID int64 `json:"id"`
		}
		if err = s.github.do(ctx, http.MethodPost, gh.path("/check-runs"), gh.auth, body, &out); err == nil {
			_ = s.store.SetDeploymentGitHub(ctx, r.dep.ID, 0, out.ID)
		}
	}
	if githubRefused(err) {
		remember(gh.key("checks"))
		return false
	}
	if err != nil {
		s.log.Debug("check run", "err", err)
	}
	return true
}

var deploymentStates = map[string]string{"pending": "in_progress", "success": "success", "failure": "failure", "cancelled": "inactive"}

// reportGitHubDeployment creates the GitHub deployment of a service with an address when it starts
// building, and sets its state as it goes.
func (s *Server) reportGitHubDeployment(ctx context.Context, gh githubRepoRef, r hostReport) {
	if r.address == "" || refused(gh.key("deployments")) {
		return
	}
	ghID, _, _ := s.store.DeploymentGitHub(ctx, r.dep.ID)
	if ghID == 0 {
		if r.state == "cancelled" {
			return
		}
		var out struct {
			ID int64 `json:"id"`
		}
		err := s.github.do(ctx, http.MethodPost, gh.path("/deployments"), gh.auth, map[string]any{
			"ref":         r.dep.Source.Commit,
			"environment": githubEnvironment(r.env.Name, r.sv.Name),
			"description": fmt.Sprintf("%s in %s", r.sv.Name, r.env.Name),
			"auto_merge":  false,
			// Servera deploys what it was given: GitHub is not to hold it for the commit's checks.
			"required_contexts":      []string{},
			"transient_environment":  r.preview,
			"production_environment": strings.EqualFold(r.env.Name, "production"),
			"payload":                map[string]string{"serveraDeployment": r.dep.ID.String(), "serveraService": r.sv.ID.String()},
		}, &out)
		if githubRefused(err) {
			remember(gh.key("deployments"))
			return
		}
		if err != nil || out.ID == 0 {
			s.log.Debug("github deployment", "err", err)
			return
		}
		ghID = out.ID
		_ = s.store.SetDeploymentGitHub(ctx, r.dep.ID, ghID, 0)
	}
	s.setGitHubDeploymentState(ctx, gh, ghID, deploymentStates[r.state], r.description, r.target, r.address)
}

func (s *Server) setGitHubDeploymentState(ctx context.Context, gh githubRepoRef, id int64, state, description, logURL, address string) {
	body := map[string]any{"state": state, "description": description, "log_url": logURL, "auto_inactive": true}
	if state == "success" {
		body["environment_url"] = address
	}
	if err := s.github.do(ctx, http.MethodPost, gh.path("/deployments/%d/statuses", id), gh.auth, body, nil); err != nil {
		if githubRefused(err) {
			remember(gh.key("deployments"))
		}
		s.log.Debug("github deployment status", "err", err)
	}
}

// githubEnvironment is the GitHub environment a service's deployments go to.
func githubEnvironment(env, service string) string { return env + " – " + service }

// deactivateGitHubDeployments marks the GitHub deployments of an environment that is going away
// inactive (a closed pull request's preview), so GitHub stops offering their links.
func (s *Server) deactivateGitHubDeployments(ctx context.Context, envID uuid.UUID) {
	deps, err := s.store.GitHubDeploymentsOf(ctx, envID)
	if err != nil || len(deps) == 0 {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		for _, dep := range deps {
			ghID, _, _ := s.store.DeploymentGitHub(ctx, dep.ID)
			owner, name, ok := repoOwner(dep.Config.Source.Repo)
			cred := s.gitCredential(ctx, s.workspaceOfService(ctx, dep.ServiceID), dep.Config.Source.Repo)
			if ghID == 0 || !ok || cred.token == "" || cred.conn != nil {
				continue
			}
			s.setGitHubDeploymentState(ctx, githubRepoRef{owner: owner, name: name, auth: "Bearer " + cred.token}, ghID, "inactive", "Preview closed", "", "")
		}
	}()
}

// ---- a failed build's log on GitHub ---------------------------------------------------------

// failedBuildLogLines is how much of a failed build's log a check run shows.
const failedBuildLogLines = 50

var ansiEscape = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)

// failedBuildLog is the end of a failed deployment's log for its check run, when its project shows
// it and the repository is private: everyone who can read the repository reads the check, so a
// public one never gets it. Secrets the service knows are masked; the rest is the build's own output.
func (s *Server) failedBuildLog(ctx context.Context, gh githubRepoRef, r hostReport) string {
	p, err := s.store.GetProject(ctx, r.sv.ProjectID)
	if err != nil || !p.GitHubBuildLogs {
		return ""
	}
	var repo struct {
		Private *bool `json:"private"`
	}
	if err := s.github.do(ctx, http.MethodGet, gh.path(""), gh.auth, nil, &repo); err != nil || repo.Private == nil || !*repo.Private {
		return ""
	}
	lines, err := s.store.LastLogLines(ctx, r.dep.ID, failedBuildLogLines)
	if err != nil || len(lines) == 0 {
		return ""
	}
	text, ok := s.maskSecrets(ctx, r, ansiEscape.ReplaceAllString(strings.Join(lines, "\n"), ""))
	if !ok {
		return "" // what to hide is not known: nothing is shown
	}
	text = strings.ReplaceAll(text, "```", "'''")
	return fmt.Sprintf("The last %d lines of the log:\n\n```\n%s\n```", len(lines), text)
}

// secretName is a variable whose name says it holds a secret.
var secretName = regexp.MustCompile(`(?i)(pass|secret|token|key|private|credential|auth|salt|cookie|session)`)

// maskSecrets hides, in text, the values of the service's sealed variables (ADR 0051), of those
// whose names say they are secrets, and of connection strings with a password: most secrets are
// not sealed.
func (s *Server) maskSecrets(ctx context.Context, r hostReport, text string) (string, bool) {
	resolve, err := s.envResolverSealed(ctx, r.sv.ProjectID, r.dep.EnvironmentID)
	if err != nil {
		return "", false
	}
	values, _, hidden := resolve(r.sv.ID, &r.dep.ID)
	var secrets []string
	for k, v := range values {
		if len(v) < 4 {
			continue
		}
		if hidden[k] || secretName.MatchString(k) || (strings.Contains(v, "://") && strings.Contains(v, "@")) {
			secrets = append(secrets, v)
		}
	}
	// The longest first, so a secret inside another is not half masked.
	slices.SortFunc(secrets, func(a, b string) int { return len(b) - len(a) })
	for _, v := range secrets {
		text = strings.ReplaceAll(text, v, "••••")
	}
	return text, true
}
