package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// The system workspace is nobody's (ADR 0129). This is the whole list of what was decided where workspaces,
// projects and people meet: who sees the project of an extension, and that nobody changes it there.
func TestTheSystemWorkspaceIsNobodys(t *testing.T) {
	t.Parallel()
	f := newLifeFixture(t)
	e := f.install(t)
	ctx := t.Context()
	project, service, env := e.ProjectID.String(), e.ServiceID.String(), e.EnvironmentID.String()
	var ws uuid.UUID
	f.one(t, &ws, `SELECT id FROM workspaces WHERE system`)
	mine := f.project.WorkspaceID
	member := f.person(t, "member@example.com", "owner") // of a workspace, not of the installation
	as := map[string]string{"an administrator": f.session, "an administrator's token": f.free, "a member": f.signIn(t, member)}

	// 1. In no list there is, except those that are for it. Lists go by membership; for a server's tables
	// administrators see what runs there, wherever it belongs.
	shown := map[string]string{
		"/extensions":         "an extension's own list",
		"/extensions/catalog": "what is installed of it",
		"/settings/publish":   "every address there is, before all of them change",
	}
	elsewhere := map[string]bool{"/cli/login-info": true, "/github": true, "/github/manifest/callback": true, "/github/setup": true, "/github/repos": true, "/git/repos": true} // ask GitHub, or nobody's
	asked := 0
	for _, r := range declaredRoutes {
		if r.Method != http.MethodGet || strings.Contains(r.Path, "{") || r.Path == "/openapi.json" || r.Path == "/changes" || elsewhere[r.Path] {
			continue
		}
		asked++
		for who, cred := range as {
			a, ok := f.dare(t, cred, r.Method, r.Path+"?q=clock&workspace="+mine.String()+"&environment="+env)
			if !ok {
				t.Errorf("GET %s cannot be asked in this test", r.Path)
				continue
			}
			found := strings.Contains(a.body, ws.String()) || strings.Contains(a.body, project) || strings.Contains(a.body, service) || strings.Contains(a.body, "Clock")
			if found && (shown[r.Path] == "" || who == "a member") {
				t.Errorf("%s finds it at %s: %s", who, r.Path, a.body)
			}
		}
	}
	if asked < 35 {
		t.Errorf("only %d lists were asked", asked)
	}

	// 2. Administrators read the project, for its logs and deployments. Nobody else knows of it.
	for _, path := range []string{"/projects/" + project, "/services/" + service + "?environment=" + env, "/services/" + service + "/deployments?environment=" + env} {
		for who, want := range map[string]int{"an administrator": http.StatusOK, "a member": http.StatusNotFound} {
			if a := f.call(t, as[who], http.MethodGet, path, ""); a.code != want {
				t.Errorf("%s reads %s: %d %s", who, path, a.code, a.body)
			}
		}
	}
	for user, want := range map[uuid.UUID]string{f.owner.ID: "viewer", member: ""} {
		if role, _ := f.store.ProjectRole(ctx, user, *e.ProjectID); role != want {
			t.Errorf("the role in the project is %q, want %q", role, want)
		}
		if role, _ := f.store.WorkspaceRole(ctx, user, ws); role != want {
			t.Errorf("the role in the workspace is %q, want %q", role, want)
		}
	}

	// 3. Nobody changes it by the ordinary routes, administrators included: that is for the extension's page.
	// Every route that changes something under the project, the service or the workspace is asked.
	ids := strings.NewReplacer("{projectID}", project, "{serviceID}", service, "{workspaceID}", ws.String(), "{environmentID}", env,
		"{deploymentID}", f.text(t, `SELECT id::text FROM deployments WHERE service_id=$1`, *e.ServiceID), "{domainID}", f.text(t, `SELECT id::text FROM domains WHERE service_id=$1`, *e.ServiceID),
		"{volumeID}", f.text(t, `SELECT id::text FROM volumes WHERE service_id=$1`, *e.ServiceID))
	allowed := map[string]string{ // for administrators, who are viewers there
		"PUT /projects/{projectID}/favorite":         "their own star",
		"DELETE /projects/{projectID}/favorite":      "their own star",
		"POST /domains/{domainID}/check":             "looks, and changes nothing",
		"POST /domains/{domainID}/cloudflare":        "for custom domains, and it has none",
		"POST /domains/{domainID}/cloudflare/revert": "the same",
		"POST /domains/{domainID}/cloudflare/proxy":  "the same",
	}
	asked = 0
	for _, r := range declaredRoutes {
		path := ids.Replace(r.Path)
		if r.Method == http.MethodGet || path == r.Path {
			continue
		}
		if i := strings.Index(path, "{"); i >= 0 {
			path = path[:i] + uuid.NewString()
			if strings.Count(r.Path, "/") != strings.Count(path, "/") {
				continue // deeper than an id of something that is not there
			}
		}
		asked++
		for _, who := range []string{"an administrator", "an administrator's token", "a member"} {
			a, ok := f.dare(t, as[who], r.Method, path+"?environment="+env)
			if !ok {
				t.Errorf("%s: %s %s went on without being refused", who, r.Method, r.Path)
				continue
			}
			refused := a.code == http.StatusForbidden || a.code == http.StatusNotFound
			if !refused && (allowed[r.Method+" "+r.Path] == "" || who == "a member") {
				t.Errorf("%s: %s %s is not refused: %d %s", who, r.Method, r.Path, a.code, a.body)
			}
		}
	}
	if asked < 60 {
		t.Errorf("only %d routes were asked", asked)
	}
	// Nor does it take in what is elsewhere.
	for path, body := range map[string]string{
		"/projects": `{"name":"more","workspaceId":"` + ws.String() + `"}`,
		"/projects/" + f.project.ID.String() + "/move": `{"workspaceId":"` + ws.String() + `"}`,
	} {
		if a := f.call(t, f.session, http.MethodPost, path, body); a.code != http.StatusForbidden && a.code != http.StatusNotFound {
			t.Errorf("%s: %d %s", path, a.code, a.body)
		}
	}
	if n := f.count(t, `projects p JOIN services s ON s.project_id=p.id AND s.deleted_at IS NULL WHERE p.workspace_id=$1 AND p.deleted_at IS NULL AND p.name='Clock' AND s.name='Clock'`, ws); n != 1 {
		t.Error("it was changed")
	}
	if n := f.count(t, `projects WHERE workspace_id=$1`, ws); n != 1 {
		t.Errorf("%d projects are in it", n)
	}
	// The store refuses too, whoever asks.
	if err := f.store.MoveProject(ctx, *e.ProjectID, mine); err == nil {
		t.Error("the project moved out")
	}
	if err := f.store.MoveProject(ctx, f.project.ID, ws); err == nil {
		t.Error("another project moved in")
	}

	// 4. Nobody becomes a member, not by the database either.
	if _, err := f.store.db.Exec(ctx, `INSERT INTO workspace_members (workspace_id, user_id, role) VALUES ($1,$2,'viewer')`, ws, f.owner.ID); err == nil {
		t.Error("it has a member")
	}
	if ok, err := f.store.workspaceForPeople(ctx, ws); ok || err != nil {
		t.Errorf("it is for people: %v (%v)", ok, err)
	}
	if ok, err := f.store.workspaceForPeople(ctx, mine); !ok || err != nil {
		t.Errorf("a workspace is not for people: %v (%v)", ok, err)
	}
	if n := f.count(t, `workspaces w WHERE w.system AND (EXISTS (SELECT 1 FROM workspace_members m WHERE m.workspace_id=w.id) OR EXISTS (SELECT 1 FROM workspace_invites i WHERE i.workspace_id=w.id))`); n != 0 {
		t.Error("somebody is in it, or was asked to be")
	}

}

// dare is a call that may need more of a server than a test has: false when it got that far.
func (f *lifeFixture) dare(t *testing.T, as, method, path string) (a answer, ok bool) {
	t.Helper()
	defer func() { ok = recover() == nil }()
	return f.call(t, as, method, path, "{}"), true
}

func (f *lifeFixture) text(t *testing.T, sql string, args ...any) (s string) {
	t.Helper()
	f.one(t, &s, sql, args...)
	return s
}

// Emptying a server moves an extension like any app, though nobody may move it by itself; to a server that
// cannot serve the name it calls it does not go, and says why.
func TestAnExtensionMovesWithItsServer(t *testing.T) {
	t.Parallel()
	f := newLifeFixture(t)
	e := f.install(t)
	ctx := t.Context()
	to, err := f.store.CreateNode(ctx, "other", hashToken("other"), true)
	if err != nil {
		t.Fatal(err)
	}
	from := *f.deployment.NodeID
	f.exec(t, `UPDATE deployments SET status='active', image='x', node_id=$2 WHERE service_id=$1`, *e.ServiceID, from)
	f.exec(t, `UPDATE volumes SET node_id=$2 WHERE service_id=$1`, *e.ServiceID, from)
	list, err := f.s.withData(ctx, from)
	if err != nil || !strings.Contains(fmt.Sprintf("%+v", list), e.ServiceID.String()) {
		t.Errorf("emptying its server leaves it out: %+v (%v)", list, err)
	}

	connect := func(features ...string) {
		f.s.hub.mu.Lock()
		defer f.s.hub.mu.Unlock()
		f.s.hub.agents[from] = &agentConn{nodeID: from, features: features}
		f.s.hub.agents[to.ID] = &agentConn{nodeID: to.ID, features: features}
	}
	t.Cleanup(func() {
		f.s.hub.mu.Lock()
		defer f.s.hub.mu.Unlock()
		clear(f.s.hub.agents)
	})
	sv, err := f.store.GetService(ctx, *e.ServiceID)
	if err != nil {
		t.Fatal(err)
	}
	connect()
	if _, err := f.s.doMoveService(ctx, sv, *e.EnvironmentID, to, nil); err == nil || !strings.Contains(err.Error(), "Update Servers") {
		t.Errorf("to an older server: %v", err)
	}
	// Without data it is deployed again at once, there.
	f.exec(t, `UPDATE volumes SET deleted_at=now() WHERE service_id=$1`, *e.ServiceID)
	connect("extension-name")
	moved, _, err := f.s.moveWithoutData(ctx, Node{ID: from}, &to.ID, nil)
	if err != nil || len(moved) != 1 || moved[0] != "Clock" {
		t.Errorf("moved %v (%v)", moved, err)
	}
	if n := f.count(t, `deployments WHERE service_id=$1 AND node_id=$2`, *e.ServiceID, to.ID); n != 1 {
		t.Errorf("%d deployments on the other server", n)
	}
}
