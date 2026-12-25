package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/ids"
	"github.com/servera-build/servera/internal/protocol"
)

// extensionBuildsFixture is buildServerFixture without a build server of its own, and with an extension that
// may add some.
type extensionBuildsFixture struct {
	*buildServerFixture
	ext uuid.UUID
	mux http.Handler
}

func newExtensionBuildsFixture(t *testing.T) *extensionBuildsFixture {
	t.Helper()
	f := &extensionBuildsFixture{buildServerFixture: newBuildServerFixture(t)}
	starts := extensionServerStarts
	t.Cleanup(func() { extensionServerStarts = starts })
	f.s.cfg.BaseDomain, f.s.cfg.PublicURL = "apps.example.com", "https://servera.example.com"
	f.ext = f.extension(t, "Cloud", f.project.ID)
	r := chi.NewRouter()
	for _, rt := range extensionBuildsRoutes {
		r.MethodFunc(rt.Method, rt.Path, func(w http.ResponseWriter, r *http.Request) {
			e, err := f.store.Extension(r.Context(), uuid.MustParse(r.Header.Get("X-Extension")))
			if err != nil {
				t.Error(err)
			}
			rt.Handler(f.s, w, r, &e)
		})
	}
	f.mux = r
	return f
}

func (f *extensionBuildsFixture) extension(t *testing.T, name string, projects ...uuid.UUID) uuid.UUID {
	t.Helper()
	id := ids.New()
	f.exec(t, `INSERT INTO extensions (id, name, contract, level, permissions) VALUES ($1, $2, 1, 1, $3)`, id, name, []string{mayBuildServers})
	for _, p := range projects {
		f.exec(t, `INSERT INTO extension_projects VALUES ($1, $2)`, id, p)
	}
	return id
}

func (f *extensionBuildsFixture) as(t *testing.T, ext uuid.UUID, method, path, body string, code int, into any) string {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, path, bytes.NewBufferString(body))
	req.Header.Set("X-Extension", ext.String())
	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, req)
	if rec.Code != code {
		t.Fatalf("%s %s: got %d, want %d: %s", method, path, rec.Code, code, rec.Body)
	}
	if into != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), into); err != nil {
			t.Fatalf("%s %s: %v in %s", method, path, err, rec.Body)
		}
	}
	return rec.Body.String()
}

func (f *extensionBuildsFixture) servers(t *testing.T) (out []extensionServer) {
	t.Helper()
	f.as(t, f.ext, http.MethodGet, "/build-servers", "", http.StatusOK, &out)
	return out
}

func (f *extensionBuildsFixture) waiting(t *testing.T, ext uuid.UUID) (out []extensionBuild) {
	t.Helper()
	f.as(t, ext, http.MethodGet, "/builds", "", http.StatusOK, &out)
	return out
}

// joins has a server that was added connect.
func (f *extensionBuildsFixture) joins(t *testing.T, key string) (n Node) {
	t.Helper()
	nodes, err := f.store.nodesWhere(t.Context(), `extension_key=$1`, key)
	if err != nil || len(nodes) != 1 {
		t.Fatalf("%v, %v", nodes, err)
	}
	f.join(t, nodes[0].ID, key)
	f.exec(t, `UPDATE nodes SET status='online', last_seen_at=now() WHERE id=$1`, nodes[0].ID)
	return nodes[0]
}

// From the first build that waits to the server that is let go.
func TestExtensionAddsABuildServer(t *testing.T) {
	f := newExtensionBuildsFixture(t)
	stranger := f.extension(t, "Stranger")
	f.hold = make(chan struct{})
	dep := f.deploy(t)
	done := f.begin(t, dep)
	f.says(t, dep, "Waiting for a build server from Cloud")

	b := f.waiting(t, f.ext)
	if len(b) != 1 || b[0].ID != dep.ID || b[0].Name != "api" || b[0].Project.ID != f.project.ID {
		t.Fatalf("what waits: %+v", b)
	}
	if other := f.waiting(t, stranger); len(other) != 0 {
		t.Errorf("one that was not given the project sees %+v", other)
	}
	f.as(t, stranger, http.MethodPut, "/builds/"+dep.ID.String()+"/refusal", `{"why":"mine now"}`, http.StatusNotFound, nil)

	var added, again extensionServer
	f.as(t, f.ext, http.MethodPut, "/build-servers/one", `{"arch":"amd64"}`, http.StatusCreated, &added)
	f.as(t, f.ext, http.MethodPut, "/build-servers/one", `{"arch":"amd64"}`, http.StatusOK, &again)
	if added.State != "starting" || added.Name != again.Name || !strings.Contains(added.JoinCommand, "srvnode_") || added.JoinCommand == again.JoinCommand {
		t.Errorf("asked twice it is one server, with a command that works: %+v, %+v", added, again)
	}
	if s := f.servers(t); len(s) != 1 || s[0].JoinCommand != "" {
		t.Errorf("the list shows a command: %+v", s)
	}
	f.as(t, stranger, http.MethodPost, "/build-servers/one/retire", "", http.StatusNotFound, nil)

	n := f.joins(t, "one")
	soon(t, "it builds", func() bool { return strings.Contains(f.said(), "one build") })
	if s := f.servers(t)[0]; s.State != "ready" || s.Building != 1 {
		t.Errorf("while it builds: %+v", s)
	}
	if left := f.waiting(t, f.ext); len(left) != 0 {
		t.Errorf("it waits no more: %+v", left)
	}
	if body := f.as(t, f.ext, http.MethodPost, "/build-servers/one/retire", "", http.StatusConflict, nil); !strings.Contains(body, `"building"`) {
		t.Error(body)
	}
	f.as(t, f.ext, http.MethodDelete, "/build-servers/one", "", http.StatusConflict, nil)

	// It is nobody's to see or to place anything on.
	if all, _ := f.store.ListNodes(t.Context()); slices.ContainsFunc(all, func(x Node) bool { return x.ID == n.ID }) {
		t.Error("it is among the servers of the installation")
	}

	close(f.hold)
	<-done
	if now := f.now(t, dep); now.Status == StatusFailed {
		t.Fatalf("%s: %s\n%s", now.Status, now.StatusDetail, f.log(t, dep))
	}
	f.as(t, f.ext, http.MethodPost, "/build-servers/one/retire", "", http.StatusNoContent, nil)
	if s := f.servers(t)[0]; s.State != "retired" {
		t.Errorf("%+v", s)
	}
	if n, err := f.store.GetNode(t.Context(), n.ID); err != nil || n.Schedulable {
		t.Errorf("services may be placed on a retired one (%v)", err)
	}
	if _, err := f.s.chosenNode(httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", nil), n.ID); err == nil {
		t.Error("a new service can be put on it by its id")
	}
	if _, ok := f.s.builders.take(Deployment{ID: ids.New()}, []uuid.UUID{n.ID}, 2); ok {
		t.Error("a retired one gets a build")
	}
	f.as(t, f.ext, http.MethodDelete, "/build-servers/one", "", http.StatusNoContent, nil)
	f.as(t, f.ext, http.MethodDelete, "/build-servers/one", "", http.StatusNoContent, nil)
	if len(f.servers(t)) != 0 {
		t.Error("it is still there")
	}
}

// What a person agreed to holds, whatever the extension asks for.
func TestExtensionBuildServerLimits(t *testing.T) {
	f := newExtensionBuildsFixture(t)
	add := func(key string, code int) string {
		t.Helper()
		return f.as(t, f.ext, http.MethodPut, "/build-servers/"+key, `{"arch":"arm64"}`, code, nil)
	}
	f.exec(t, `UPDATE extensions SET build_servers=2, build_servers_hourly=3`)
	add("a", http.StatusCreated)
	add("b", http.StatusCreated)
	if body := add("c", http.StatusConflict); !strings.Contains(body, `"full"`) {
		t.Errorf("a third at once: %s", body)
	}
	f.as(t, f.ext, http.MethodDelete, "/build-servers/a", "", http.StatusNoContent, nil)
	add("c", http.StatusCreated)
	f.as(t, f.ext, http.MethodDelete, "/build-servers/b", "", http.StatusNoContent, nil)
	add("d", http.StatusTooManyRequests) // one that is gone counts for the hour
	f.exec(t, `UPDATE extension_servers_added SET at = at - interval '61 minutes'`)
	add("d", http.StatusCreated)

	f.exec(t, `UPDATE extensions SET state='leaving', leaving_at=now()`)
	f.as(t, f.ext, http.MethodDelete, "/build-servers/c", "", http.StatusNoContent, nil)
	if body := add("e", http.StatusConflict); !strings.Contains(body, `"leaving"`) {
		t.Errorf("while it leaves: %s", body)
	}
	if left, err := f.store.extensionLeaves(t.Context(), f.ext); err != nil || len(left) != 1 || !strings.HasPrefix(left[0], "The build server build-") {
		t.Errorf("what is left: %v (%v)", left, err)
	}
	said := httptest.NewRecorder()
	e, err := f.store.Extension(t.Context(), f.ext)
	if err != nil {
		t.Fatal(err)
	}
	f.s.extensionSaysLeft(said, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/left", nil), &e)
	if said.Code != http.StatusConflict || !strings.Contains(said.Body.String(), `"servers"`) {
		t.Errorf("it left with a server: %d %s", said.Code, said.Body)
	}
	if _, err := f.store.removeExtension(t.Context(), &e, nil, false); err == nil {
		t.Error("removed with a server that nobody was told of")
	}
	f.exec(t, `UPDATE extensions SET state='installed', permissions='{}'`)
	if body := add("d", http.StatusForbidden); !strings.Contains(body, `"permission"`) {
		t.Errorf("without the permission: %s", body)
	}
	for _, body := range []string{`{}`, `{"arch":"riscv"}`} {
		f.as(t, f.ext, http.MethodPut, "/build-servers/x", body, http.StatusUnprocessableEntity, nil)
	}
}

// A build ends with a reason when no server comes.
func TestExtensionAddsNoBuildServer(t *testing.T) {
	f := newExtensionBuildsFixture(t)
	failed := func(dep Deployment, why string) {
		t.Helper()
		if now := f.now(t, dep); now.Status != StatusFailed || now.StatusDetail != why {
			t.Errorf("%s: %q, want %q", now.Status, now.StatusDetail, why)
		}
	}

	dep := f.deploy(t)
	done := f.begin(t, dep)
	f.says(t, dep, "Waiting for a build server from Cloud")
	f.as(t, f.ext, http.MethodPut, "/builds/"+dep.ID.String()+"/refusal", `{"why":"the provider has none free"}`, http.StatusNoContent, nil)
	<-done
	failed(dep, "Cloud adds no build server: the provider has none free")

	// Nor does one that brings an app back wait for somebody who said no.
	dep = f.deploy(t)
	dep.Trigger = "failover"
	done = f.begin(t, dep)
	f.says(t, dep, "Waiting for a build server from Cloud")
	f.as(t, f.ext, http.MethodPut, "/builds/"+dep.ID.String()+"/refusal", `{"why":"no"}`, http.StatusNoContent, nil)
	<-done
	failed(dep, "Cloud adds no build server: no")

	// While the server it runs on is away there is nothing to add one for. Then it is asked anew.
	dep = f.deploy(t)
	done = f.begin(t, dep)
	f.says(t, dep, "Waiting for a build server from Cloud")
	f.away(f.home)
	f.says(t, dep, waitingForServer)
	if b := f.waiting(t, f.ext); len(b) != 0 {
		t.Errorf("%+v", b)
	}
	f.join(t, f.home, "home")
	f.says(t, dep, "Waiting for a build server from Cloud")
	f.as(t, f.ext, http.MethodPut, "/builds/"+dep.ID.String()+"/refusal", `{"why":"still none"}`, http.StatusNoContent, nil)
	<-done
	failed(dep, "Cloud adds no build server: still none")

	// With a second one there is still somebody to wait for.
	second := f.extension(t, "Other", f.project.ID)
	dep = f.deploy(t)
	done = f.begin(t, dep)
	f.says(t, dep, "Waiting for a build server from Cloud")
	f.as(t, f.ext, http.MethodPut, "/builds/"+dep.ID.String()+"/refusal", `{"why":"none"}`, http.StatusNoContent, nil)
	time.Sleep(10 * buildServerPoll)
	if now := f.now(t, dep); now.Status != StatusBuilding {
		t.Fatalf("%s: %s", now.Status, now.StatusDetail)
	}
	f.as(t, second, http.MethodPut, "/builds/"+dep.ID.String()+"/refusal", `{"why":"none either"}`, http.StatusNoContent, nil)
	<-done
	failed(dep, "Cloud adds no build server: none; Other adds no build server: none either")
	f.exec(t, `DELETE FROM extensions WHERE id=$1`, second)

	// Added, and never there.
	extensionServerStarts = 300 * time.Millisecond
	dep = f.deploy(t)
	done = f.begin(t, dep)
	f.as(t, f.ext, http.MethodPut, "/build-servers/lost", `{"arch":"amd64"}`, http.StatusCreated, nil)
	<-done
	failed(dep, "the build server of Cloud did not connect within 0 minutes")

	// A lost one of before is no reason for the next build, which waits for a new one.
	dep = f.deploy(t)
	done = f.begin(t, dep)
	f.says(t, dep, "Waiting for a build server from Cloud")
	time.Sleep(10 * buildServerPoll)
	if now := f.now(t, dep); now.Status != StatusBuilding {
		t.Errorf("%s: %s", now.Status, now.StatusDetail)
	}
	f.s.deployer.cancel(dep.ID)
	<-done

	placementWait = 100 * time.Millisecond
	failed(f.run(t, f.deploy(t)), "Cloud did not add a build server within 0 minutes")

	// It was not given the project: as if it were not there.
	f.exec(t, `DELETE FROM extension_projects`)
	if now := f.run(t, f.deploy(t)); !strings.HasPrefix(now.StatusDetail, "there is no build server") {
		t.Error(now.StatusDetail)
	}
}

// It is told where Servera is and who is on the private network, and every other server that it is one of those
// that reach less.
func TestExtensionBuildServerOnTheNetwork(t *testing.T) {
	f := newExtensionBuildsFixture(t)
	for _, key := range []string{"one", "two"} {
		f.as(t, f.ext, http.MethodPut, "/build-servers/"+key, `{"arch":"amd64"}`, http.StatusCreated, nil)
	}
	one, two := f.joins(t, "one"), f.joins(t, "two")
	f.exec(t, `UPDATE nodes SET wg_public_key='key-'||id WHERE wg_public_key=''`)
	index := func(id uuid.UUID) int {
		n, err := f.store.GetNode(t.Context(), id)
		if err != nil || n.MeshIndex == nil {
			t.Fatalf("%+v (%v)", n, err)
		}
		return *n.MeshIndex
	}
	home, err := f.s.desiredState(t.Context(), f.home)
	if err != nil || home.Mesh == nil || !slices.Equal(home.Mesh.Ordered, []int{index(one.ID), index(two.ID)}) {
		t.Errorf("%+v (%v)", home.Mesh, err)
	}
	f.s.hub.mu.Lock()
	f.s.hub.agents[one.ID].features = append(f.s.hub.agents[one.ID].features, protocol.FeatureServerURL)
	f.s.hub.mu.Unlock()
	if err := f.store.SetNodeConnectHost(t.Context(), one.ID, "10.127.0.1"); err != nil { // through the home's door
		t.Fatal(err)
	}
	ds, err := f.s.desiredState(t.Context(), one.ID)
	if err != nil || ds.ControlPlane == nil || len(ds.Routes) != 0 {
		t.Errorf("%+v (%v)", ds, err)
	}
	if ds.Mesh == nil || slices.ContainsFunc(ds.Mesh.Peers, func(p protocol.MeshPeer) bool { return p.Index == index(two.ID) }) {
		t.Errorf("two of them see each other: %+v", ds.Mesh)
	}
}

// An update that adds the permission says how many there can be, and that another person changes them
// meanwhile is no other page.
func TestExtensionUpdateAddsBuildServers(t *testing.T) {
	t.Parallel()
	f := newLifeFixture(t)
	e := f.install(t)
	f.shelf.put(clockRaw, strings.Replace(strings.Replace(clockFile, "own-variables]", "own-variables, build-servers]", 1), "1.0.0", "2.0.0", 1))
	p := f.preview(t, map[string]any{"extension": e.ID})
	if !slices.Contains(p.Changes, ExtensionChange{What: "Build servers it may add", To: "2 at a time, 2 an hour"}) {
		t.Errorf("%+v", p.Changes)
	}
	path := "/extensions/" + e.ID.String()
	f.do(t, http.MethodPost, path+"/update", map[string]any{"consent": p.Consent}, http.StatusOK, nil)

	f.shelf.put(clockRaw, strings.Replace(strings.Replace(clockFile, "own-variables]", "own-variables, build-servers]", 1), "1.0.0", "3.0.0", 1))
	p = f.preview(t, map[string]any{"extension": e.ID})
	f.do(t, http.MethodPatch, path, map[string]any{"buildServers": map[string]int{"most": 5, "hourly": 5}}, http.StatusOK, nil)
	f.do(t, http.MethodPost, path+"/update", map[string]any{"consent": p.Consent}, http.StatusOK, nil)
}

// The numbers are agreed to at installing, changed later, and gone with the permission.
func TestExtensionBuildServersAreAgreedTo(t *testing.T) {
	t.Parallel()
	f := newLifeFixture(t)
	f.shelf.put(clockRaw, strings.Replace(clockFile, "own-variables]", "own-variables, build-servers]", 1))
	p := f.preview(t, map[string]any{"source": clockSource})
	if p.BuildServers == nil || *p.BuildServers != (ExtensionBuildServers{2, 2}) {
		t.Fatalf("%+v", p.BuildServers)
	}
	in := map[string]any{"source": clockSource, "consent": p.Consent, "settings": map[string]string{"CLOCK_TOKEN": "x"}, "buildServers": map[string]int{"most": 21, "hourly": 1}}
	f.do(t, http.MethodPost, "/extensions", in, http.StatusUnprocessableEntity, nil)
	in["buildServers"] = map[string]int{"most": 3, "hourly": 1}
	var e Extension
	f.do(t, http.MethodPost, "/extensions", in, http.StatusCreated, &e)
	if e.BuildServers == nil || *e.BuildServers != (ExtensionBuildServers{3, 1}) {
		t.Errorf("%+v", e.BuildServers)
	}
	path := "/extensions/" + e.ID.String()
	f.do(t, http.MethodPatch, path, map[string]any{"buildServers": map[string]int{"most": 0, "hourly": 5}}, http.StatusUnprocessableEntity, nil)
	f.do(t, http.MethodPatch, path, map[string]any{"buildServers": map[string]int{"most": 5, "hourly": 5}}, http.StatusOK, &e)
	if *e.BuildServers != (ExtensionBuildServers{5, 5}) {
		t.Errorf("%+v", e.BuildServers)
	}
	f.audited(t, "extension.change")

	// A version that may have none waits until they are gone, and Remove Anyway takes them along.
	if _, _, err := f.store.saveExtensionServer(t.Context(), e.ID, "one", "amd64", hashToken("one")); err != nil {
		t.Fatal(err)
	}
	f.shelf.put(clockRaw, strings.Replace(clockFile, "1.0.0", "2.0.0", 1))
	p = f.preview(t, map[string]any{"extension": e.ID})
	f.do(t, http.MethodPost, path+"/update", map[string]any{"consent": p.Consent}, http.StatusConflict, nil)
	var out removedExtension
	f.do(t, http.MethodDelete, path, nil, http.StatusOK, &out)
	if out.Removed || len(out.Left) != 1 {
		t.Errorf("%+v", out)
	}
	f.do(t, http.MethodDelete, path+"?anyway=true", nil, http.StatusOK, &out)
	if !out.Removed || f.count(t, `nodes WHERE extension_id IS NOT NULL`) != 0 {
		t.Errorf("%+v", out)
	}
}
