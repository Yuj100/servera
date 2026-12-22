package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// A service gets another name: everything that led to it still does, in every environment, sealed or not,
// and nothing waits for a deployment because of it.
func TestReferencesFollowARenamedService(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	ctx, store, env := t.Context(), f.store, f.env.ID
	create := func(name string) Service {
		t.Helper()
		sv, err := store.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: name, Kind: "app"})
		if err != nil {
			t.Fatal(err)
		}
		return sv
	}
	www, office := create("shop.example.com"), create("backoffice")
	other, err := store.CreateEnvironment(ctx, f.project.ID, "staging", nil)
	if err != nil {
		t.Fatal(err)
	}
	set := func(env uuid.UUID, id *uuid.UUID, vars map[string]string, seal ...string) {
		t.Helper()
		if err := store.UpsertVariablesSealing(ctx, f.project.ID, env, id, vars, nil, seal); err != nil {
			t.Fatal(err)
		}
	}
	set(env, &www.ID, map[string]string{"API_URL": "https://api.example.com", "SELF": "${{shop.example.com.API_URL}}"})
	set(env, &office.ID, map[string]string{"API_URL": "${{shop.example.com.API_URL}}", "SECRET": "k-${{shop.example.com.API_URL}}", "BY_SLUG": "${{shop-example-com.API_URL}}"}, "SECRET")
	set(env, nil, map[string]string{"EVERYONES": "${{shop.example.com.API_URL}}"})
	set(other.ID, &office.ID, map[string]string{"API_URL": "${{shop.example.com.API_URL}}"})

	// What backoffice runs was made from these variables, an hour ago.
	dep := uuid.New()
	f.exec(t, `INSERT INTO deployments (id, service_id, environment_id, node_id, status, trigger, config, created_at)
		SELECT $1, $2, environment_id, node_id, 'active', 'manual', config, now() - interval '1 hour' FROM deployments WHERE id=$3`, dep, office.ID, f.deployment.ID)
	f.exec(t, `UPDATE variables SET updated_at=now() - interval '2 hours'`)
	if err := f.s.recordVariables(ctx, Deployment{ID: dep, ServiceID: office.ID, EnvironmentID: env}); err != nil {
		t.Fatal(err)
	}
	// It has no variables kept: when they last changed is all that is known of it.
	old := uuid.New()
	f.exec(t, `INSERT INTO deployments (id, service_id, environment_id, node_id, status, trigger, config, created_at)
		SELECT $1, $2, environment_id, node_id, 'removed', 'manual', config, now() - interval '90 minutes' FROM deployments WHERE id=$3`, old, office.ID, f.deployment.ID)

	token, hash := newToken(tokenPrefix)
	if _, err := store.CreateAPIToken(ctx, f.owner.ID, "test", hash, token[:8]); err != nil {
		t.Fatal(err)
	}
	rename := func(id uuid.UUID, name string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(context.WithoutCancel(ctx), http.MethodPatch, "/api/v1/services/"+id.String(), strings.NewReader(`{"name":"`+name+`"}`))
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		f.mux.ServeHTTP(rec, req)
		return rec
	}
	if rec := rename(www.ID, "www"); rec.Code != http.StatusOK {
		t.Fatalf("renaming answered %d: %s", rec.Code, rec.Body)
	}

	resolved := func(env, id uuid.UUID, key string) string {
		t.Helper()
		got, warnings, err := f.s.ResolvedEnv(ctx, f.project.ID, env, id, nil)
		if err != nil || len(warnings) != 0 {
			t.Errorf("resolving: %v %v", warnings, err)
		}
		return got[key]
	}
	for key, want := range map[string]string{"API_URL": "https://api.example.com", "SECRET": "k-https://api.example.com", "BY_SLUG": "https://api.example.com", "EVERYONES": "https://api.example.com"} {
		if got := resolved(env, office.ID, key); got != want {
			t.Errorf("%s is %q, want %q", key, got, want)
		}
	}
	if got := resolved(env, www.ID, "SELF"); got != "https://api.example.com" {
		t.Errorf("its own is %q", got)
	}
	vars, err := store.ListVariables(ctx, env, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range vars {
		if strings.Contains(v.Value, "${{shop.example.com.") {
			t.Errorf("%s still says %s", v.Key, v.Value)
		}
		if v.Key == "SECRET" && !v.Sealed {
			t.Error("a sealed variable is not sealed any more")
		}
		if v.ServiceID != nil && *v.ServiceID == office.ID && time.Since(v.UpdatedAt) < time.Hour {
			t.Errorf("%s says it was changed now", v.Key)
		}
	}
	there, err := store.ListVariables(ctx, other.ID, &office.ID, false)
	if err != nil || len(there) != 1 || there[0].Value != "${{www.API_URL}}" {
		t.Errorf("in the other environment: %+v %v", there, err)
	}

	hashes, err := store.DeploymentVarsHashes(ctx, []uuid.UUID{dep, old})
	if err != nil {
		t.Fatal(err)
	}
	if variablesChangedSince(vars, office.ID, hashes[dep], time.Now().Add(-time.Hour)) {
		t.Error("backoffice waits for a deployment, and nothing about it changed")
	}
	if variablesChangedSince(vars, office.ID, hashes[old], time.Now().Add(-90*time.Minute)) {
		t.Error("a deployment without its variables kept counts as changed")
	}
	snap, ok, err := store.DeploymentVariables(ctx, dep)
	if err != nil || !ok || snap.Own["API_URL"] != "${{www.API_URL}}" || snap.Shared["EVERYONES"] != "${{www.API_URL}}" || len(snap.Sealed) != 1 {
		t.Errorf("Put Back would bring back %+v %v", snap, err)
	}

	// A name that is taken is refused, and nothing moves.
	if rec := rename(www.ID, "Backoffice"); rec.Code != http.StatusConflict {
		t.Errorf("a name that is taken answered %d", rec.Code)
	}
	if got := resolved(env, office.ID, "API_URL"); got != "https://api.example.com" {
		t.Errorf("after a refused name: %q", got)
	}
}

// Postgres is called main now and still has the slug postgres. A new Postgres does not take over what
// leads to it, whether it is made or put back.
func TestANewServiceTakesNoReferencesOver(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	ctx, store, env := t.Context(), f.store, f.env.ID
	create := func(name string) Service {
		t.Helper()
		sv, err := store.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: name, Kind: "app", Variables: map[string]string{"NAME": name}})
		if err != nil {
			t.Fatal(err)
		}
		return sv
	}
	db, app := create("Postgres"), create("app")
	if err := store.UpsertVariables(ctx, f.project.ID, env, &app.ID, map[string]string{"DB": "${{postgres.WHO}}"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertVariables(ctx, f.project.ID, env, &db.ID, map[string]string{"WHO": "the first"}, nil); err != nil {
		t.Fatal(err)
	}
	check := func(when string) {
		t.Helper()
		if got, warnings, err := f.s.ResolvedEnv(ctx, f.project.ID, env, app.ID, nil); err != nil || got["DB"] != "the first" {
			t.Errorf("%s: DB is %q (%v %v)", when, got["DB"], warnings, err)
		}
	}
	if err := store.UpdateService(ctx, db.ID, "main", nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	check("renamed")
	second := create("Postgres")
	check("with a new Postgres")
	if second.Name != "Postgres" || second.Slug == db.Slug {
		t.Fatalf("the new one is %s, %s", second.Name, second.Slug)
	}
	if err := store.SoftDeleteService(ctx, second.ID, f.drop(deletedService, second.ID, second.Name)); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertVariables(ctx, f.project.ID, env, &app.ID, map[string]string{"DB": "${{postgres.WHO}}"}, nil); err != nil {
		t.Fatal(err)
	}
	check("the new one deleted")
	if _, err := store.Restore(ctx, second.ID); err != nil {
		t.Fatal(err)
	}
	check("the new one put back")

	// What was written for the second one leads to it again once it is put back.
	other := create("other")
	if err := store.UpsertVariables(ctx, f.project.ID, env, &other.ID, map[string]string{"DB": "${{Postgres.NAME}}"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := store.SoftDeleteService(ctx, second.ID, f.drop(deletedService, second.ID, second.Name)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Restore(ctx, second.ID); err != nil {
		t.Fatal(err)
	}
	if got, _, err := f.s.ResolvedEnv(ctx, f.project.ID, env, other.ID, nil); err != nil || got["DB"] != "Postgres" {
		t.Errorf("deleted and put back, the new one is referenced as %q %v", got["DB"], err)
	}
	check("the new one put back again")

	// What Servera writes itself about the first one leads to it, though its slug is the other's name.
	services, err := store.ListServices(ctx, f.project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := scopeOf(services, serviceIn(t, services, db.ID)); got != "main" {
		t.Errorf("a new reference to the first one says %s", got)
	}
}

// A value never resolves to nothing while the service it leads to gets another name.
func TestResolvingWhileAServiceIsRenamed(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	ctx, store, env := t.Context(), f.store, f.env.ID
	app, err := store.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: "app", Kind: "app"})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertVariables(ctx, f.project.ID, env, &app.ID, map[string]string{"DB": "${{" + f.service.Name + ".SERVERA_SERVICE_ID}}"}, nil); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		var err error
		for i := 0; i < 60 && err == nil; i++ {
			err = store.UpdateService(ctx, f.service.ID, []string{"one.two", "three four", "five"}[i%3], nil, nil, nil)
		}
		done <- err
	}()
	for n := 0; ; n++ {
		got, _, err := f.s.ResolvedEnv(ctx, f.project.ID, env, app.ID, nil)
		if err != nil || got["DB"] != f.service.ID.String() {
			t.Fatalf("read %d: %q %v", n, got["DB"], err)
		}
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
			return
		default:
		}
	}
}

func serviceIn(t *testing.T, services []Service, id uuid.UUID) Service {
	t.Helper()
	for _, sv := range services {
		if sv.ID == id {
			return sv
		}
	}
	t.Fatal("it is not there")
	return Service{}
}

// Services made in one go are as old as each other: which was made last is still the same every time.
func TestServicesMadeTogetherKeepTheirOrder(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	ctx, store := t.Context(), f.store
	var web, api, app Service
	if err := store.atomically(ctx, func(ctx context.Context) error {
		for name, sv := range map[string]*Service{"web": &web, "api": &api, "app": &app} {
			var err error
			if *sv, err = store.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: name, Kind: "app"}); err != nil {
				return err
			}
		}
		return store.UpsertVariables(ctx, f.project.ID, f.env.ID, &app.ID, map[string]string{"A": "${{web.SERVERA_SERVICE_ID}}"}, nil)
	}); err != nil {
		t.Fatal(err)
	}
	x := 10.0
	for i, step := range []func() error{
		func() error { return store.UpdateService(ctx, web.ID, "frontend", nil, nil, nil) },
		func() error { return store.UpdateService(ctx, api.ID, "web", nil, nil, nil) },
		func() error { return store.UpdateService(ctx, web.ID, "", nil, &x, &x) },
		func() error { return store.UpdateService(ctx, api.ID, "", nil, &x, &x) },
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
		if got, _, err := f.s.ResolvedEnv(ctx, f.project.ID, f.env.ID, app.ID, nil); err != nil || got["A"] != web.ID.String() {
			t.Errorf("after step %d it leads to %s %v, want %s", i, got["A"], err, web.ID)
		}
	}
}

// Whoever copies references while a service is being renamed waits for it: no old name is written after.
func TestWritersWaitForARename(t *testing.T) {
	t.Parallel()
	f := newKeptFixture(t)
	ctx, store, env := t.Context(), f.store, f.env.ID
	app, err := store.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: "app", Kind: "app"})
	if err != nil {
		t.Fatal(err)
	}
	// A name that is not its slug, which would hide a miss.
	if err := store.UpdateService(ctx, f.service.ID, "My API", nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertVariables(ctx, f.project.ID, env, &app.ID, map[string]string{"A": "${{My API.SERVERA_SERVICE_ID}}"}, nil); err != nil {
		t.Fatal(err)
	}
	dep := uuid.New()
	f.exec(t, `INSERT INTO deployments (id, service_id, environment_id, node_id, status, trigger, config)
		SELECT $1, $2, environment_id, node_id, 'active', 'manual', config FROM deployments WHERE id=$3`, dep, app.ID, f.deployment.ID)

	tx, err := store.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if err := store.followName(ctx, tx, f.service.ID, "www"); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE services SET name='www' WHERE id=$1`, f.service.ID); err != nil {
		t.Fatal(err)
	}
	var copied Environment
	done := make(chan error, 2)
	go func() {
		var err error
		copied, err = store.CreateEnvironment(ctx, f.project.ID, "copy", &env)
		done <- err
	}()
	go func() { done <- f.s.recordVariables(ctx, Deployment{ID: dep, ServiceID: app.ID, EnvironmentID: env}) }()
	select {
	case err := <-done:
		t.Fatalf("one did not wait: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if vars, err := store.ListVariables(ctx, copied.ID, &app.ID, false); err != nil || len(vars) != 1 || vars[0].Value != "${{www.SERVERA_SERVICE_ID}}" {
		t.Errorf("the copy has %+v %v", vars, err)
	}
	if snap, _, err := store.DeploymentVariables(ctx, dep); err != nil || snap.Own["A"] != "${{www.SERVERA_SERVICE_ID}}" {
		t.Errorf("the deployment was made of %+v %v", snap, err)
	}
}
