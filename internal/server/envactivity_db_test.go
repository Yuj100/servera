package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/model"
)

// An environment's activity holds every deployment once, by itself or in its change set, newest
// first, with who did it and page by page.
func TestEnvironmentActivity(t *testing.T) {
	t.Parallel()
	store := newTestStore(t)
	ctx := t.Context()
	owner, workspace, err := store.CreateOwner(ctx, "owner@example.com", "Ada", "unused-password-hash")
	if err != nil {
		t.Fatal(err)
	}
	p, env, err := store.CreateProject(ctx, workspace.ID, "Shop", "")
	if err != nil {
		t.Fatal(err)
	}
	service := func(name string) Service {
		sv, err := store.CreateService(ctx, NewService{ProjectID: p.ID, Name: name, Kind: "app"})
		if err != nil {
			t.Fatal(err)
		}
		return sv
	}
	api, web, gone := service("api"), service("web"), service("gone")
	noon := time.Date(2026, 3, 4, 12, 0, 0, 0, time.UTC)
	deploy := func(sv Service, minute int, d Deployment) uuid.UUID {
		t.Helper()
		d.ServiceID, d.EnvironmentID, d.Config = sv.ID, env.ID, model.ServiceConfig{}
		if err := store.CreateDeployment(ctx, &d); err != nil {
			t.Fatal(err)
		}
		if _, err := store.db.Exec(ctx, `UPDATE deployments SET created_at=$2 WHERE id=$1`, d.ID, noon.Add(time.Duration(minute)*time.Minute)); err != nil {
			t.Fatal(err)
		}
		return d.ID
	}
	set := ChangeSet{ID: uuid.New(), Message: "New pricing", Summary: []changeSetService{}}
	if err := store.CreateChangeSet(ctx, p.ID, env.ID, &owner.ID, &set); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(ctx, `UPDATE change_sets SET created_at=$2 WHERE id=$1`, set.ID, noon.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	deploy(api, 1, Deployment{Trigger: "create", TriggeredBy: &owner.ID})
	deploy(web, 2, Deployment{Trigger: "push", TriggeredBy: &owner.ID, Source: DeploymentSource{Message: "Add retries", AuthorName: "Grace"}})
	failed := deploy(api, 3, Deployment{Trigger: "manual", TriggeredBy: &owner.ID, ChangeSetID: &set.ID, ChangeMessage: set.Message})
	if err := store.SetDeploymentStatus(ctx, failed, StatusFailed, "build failed: no"); err != nil {
		t.Fatal(err)
	}
	deploy(gone, 4, Deployment{Trigger: "create"})
	for i := range 40 {
		deploy(web, 5+i, Deployment{Trigger: "redeploy", TriggeredBy: &owner.ID})
	}
	if err := store.SoftDeleteService(ctx, gone.ID, nil); err != nil {
		t.Fatal(err)
	}

	token, hash := newToken(tokenPrefix)
	if _, err := store.CreateAPIToken(ctx, owner.ID, "test", hash, token[:8]); err != nil {
		t.Fatal(err)
	}
	mux := (&Server{store: store}).routes()
	page := func(before string) []activityEntry {
		t.Helper()
		q := url.Values{"environment": {env.ID.String()}}
		if before != "" {
			q.Set("before", before)
		}
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/v1/projects/"+p.ID.String()+"/activity?"+q.Encode(), nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var got activityResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &got); rec.Code != http.StatusOK || err != nil {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		return got.Entries
	}
	first := page("")
	if len(first) != activityPage {
		t.Fatalf("%d entries on the first page", len(first))
	}
	rest := page(first[len(first)-1].At.Format(time.RFC3339Nano))
	var said []string
	for _, e := range slices.Concat(first, rest)[39:] {
		switch {
		case e.Deployment != nil:
			said = append(said, fmt.Sprintf("%s %s by %s", e.Deployment.Service, e.Deployment.Trigger, e.Deployment.Author))
		default:
			said = append(said, fmt.Sprintf("%s by %s: %s", e.ChangeSet.Message, e.ChangeSet.Author, e.ChangeSet.Deployments[0].StatusDetail))
		}
	}
	if want := []string{"web redeploy by Ada", "New pricing by Ada: build failed: no", "web push by Grace", "api create by Ada"}; !slices.Equal(said, want) {
		t.Errorf("got %q, want %q", said, want)
	}
}
