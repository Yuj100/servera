package server

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/google/uuid"
)

// The services that use a database use the one restored from it after one request: by reference, by
// address and through a shared variable. What leads elsewhere, and the databases' own variables, stay.
func TestUseInstead(t *testing.T) {
	t.Parallel()
	store := newTestStore(t)
	f := newDeletionFixture(t, store, StatusActive)
	ctx, env := t.Context(), f.deployment.EnvironmentID
	src := f.service
	make := func(name string, from *uuid.UUID) Service {
		sv, err := store.CreateService(ctx, NewService{ProjectID: src.ProjectID, Name: name, Kind: "database", Template: "postgres", RestoredFrom: from})
		if err != nil {
			t.Fatal(err)
		}
		return sv
	}
	now, earlier, api := make("Restored", &src.ID), make("Earlier", &src.ID), make("api", nil)
	set := func(id *uuid.UUID, vars map[string]string) {
		if err := store.UpsertVariablesSealing(ctx, src.ProjectID, env, id, vars, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	own := map[string]string{"SELF": "${{" + src.Slug + ".PGHOST}}"}
	set(&src.ID, own)
	set(&earlier.ID, own)
	set(&now.ID, own)
	set(&api.ID, map[string]string{"DATABASE_URL": "${{" + src.Slug + ".DATABASE_URL}}", "HOST": src.Slug + ".servera.internal:5432", "OTHER": "${{other.URL}}", "PLAIN": "x"})
	if err := store.UpsertVariablesSealing(ctx, src.ProjectID, env, &api.ID, nil, nil, []string{"DATABASE_URL"}); err != nil {
		t.Fatal(err)
	}
	set(nil, map[string]string{"DB": "${{ \"" + src.Name + "\".DATABASE_URL }}?sslmode=disable"})

	token, hash := newToken(tokenPrefix)
	if _, err := store.CreateAPIToken(ctx, f.owner.ID, "test", hash, token[:8]); err != nil {
		t.Fatal(err)
	}
	s := &Server{store: store, log: slog.New(slog.DiscardHandler)}
	s.hub = newHub(s)
	ask := func(id uuid.UUID) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(context.WithoutCancel(ctx), http.MethodPost, "/api/v1/services/"+id.String()+"/use-instead?environment="+env.String(), nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		s.routes().ServeHTTP(rec, req)
		return rec
	}
	if rec := ask(api.ID); rec.Code != http.StatusBadRequest && rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("one that was not restored answered %d: %s", rec.Code, rec.Body)
	}
	rec := ask(now.ID)
	var got repointed
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("answered %d: %s", rec.Code, rec.Body)
	}
	if !slices.Equal(got.Services, []uuid.UUID{api.ID}) || !slices.Equal(got.Shared, []string{"DB"}) {
		t.Fatalf("it says it changed %+v", got)
	}
	vars, err := store.ListVariables(ctx, env, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		api.ID.String() + " DATABASE_URL": "${{" + now.Slug + ".DATABASE_URL}}",
		api.ID.String() + " HOST":         now.Slug + ".servera.internal:5432",
		api.ID.String() + " OTHER":        "${{other.URL}}",
		api.ID.String() + " PLAIN":        "x",
		"DB":                              "${{" + now.Slug + ".DATABASE_URL}}?sslmode=disable",
		src.ID.String() + " SELF":         own["SELF"],
		earlier.ID.String() + " SELF":     own["SELF"],
		now.ID.String() + " SELF":         own["SELF"],
	}
	for _, v := range vars {
		key := v.Key
		if v.ServiceID != nil {
			key = v.ServiceID.String() + " " + key
		}
		if w, ok := want[key]; ok && w != v.Value {
			t.Errorf("%s is %q, want %q", key, v.Value, w)
		}
		if v.Key == "DATABASE_URL" && v.ServiceID != nil && *v.ServiceID == api.ID && !v.Sealed {
			t.Error("a sealed variable is not sealed any more")
		}
		delete(want, key)
	}
	if len(want) != 0 {
		t.Errorf("not there: %v", want)
	}
}

func TestPointedTo(t *testing.T) {
	from, to := Service{ID: uuid.New(), Name: "Postgres", Slug: "postgres"}, Service{ID: uuid.New(), Name: "Postgres (14:02)", Slug: "postgres-14-02"}
	for value, want := range map[string]string{
		"${{Postgres.DATABASE_URL}}":                  "${{postgres-14-02.DATABASE_URL}}",
		"postgres://u:p@postgres.servera.internal/db": "postgres://u:p@postgres-14-02.servera.internal/db",
		"postgres://u:p@postgres.railway.internal/db": "postgres://u:p@postgres-14-02.servera.internal/db",
		"my-postgres.servera.internal":                "my-postgres.servera.internal",
		"a.postgres.servera.internal":                 "a.postgres.servera.internal",
		"${{postgres-2.DATABASE_URL}}":                "${{postgres-2.DATABASE_URL}}",
		"${{shared.postgres}}":                        "${{shared.postgres}}",
		"postgres":                                    "postgres",
	} {
		if got := pointedTo(value, []Service{from, to}, from, to); got != want {
			t.Errorf("%s became %s, want %s", value, got, want)
		}
	}

	// It was renamed, and a newer database is called what its slug is: that one's references stay.
	from.Name = "main"
	newer := Service{ID: uuid.New(), Name: "Postgres", Slug: "postgres-2"}
	for value, want := range map[string]string{
		"${{Postgres.DATABASE_URL}}":                  "${{Postgres.DATABASE_URL}}",
		"${{main.DATABASE_URL}}":                      "${{postgres-14-02.DATABASE_URL}}",
		"postgres://u:p@postgres.servera.internal/db": "postgres://u:p@postgres-14-02.servera.internal/db",
	} {
		if got := pointedTo(value, []Service{from, newer, to}, from, to); got != want {
			t.Errorf("beside a newer one, %s became %s, want %s", value, got, want)
		}
	}
}
