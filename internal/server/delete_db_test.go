package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDeleteFinalBackupFailed(t *testing.T) {
	t.Parallel()
	for _, target := range []string{"service", "project", "environment"} {
		t.Run(target, func(t *testing.T) {
			t.Parallel()
			store := newTestStore(t)
			f := newDeletionFixture(t, store, StatusActive)
			s := &Server{store: store, log: slog.New(slog.DiscardHandler)}
			// With no connected agent on the deployment's node, the final backup fails.
			s.hub = newHub(s)

			token, hash := newToken(tokenPrefix)
			if _, err := store.CreateAPIToken(t.Context(), f.owner.ID, "delete test", hash, token[:8]); err != nil {
				t.Fatalf("create API token: %v", err)
			}
			path, confirmName := "/api/v1/services/"+f.service.ID.String(), f.service.Name
			switch target {
			case "project":
				path, confirmName = "/api/v1/projects/"+f.project.ID.String(), f.project.Name
			case "environment":
				// The last one cannot be deleted by itself.
				if _, err := store.CreateEnvironment(t.Context(), f.project.ID, "staging", nil); err != nil {
					t.Fatalf("create a second environment: %v", err)
				}
				env, err := store.GetEnvironment(t.Context(), f.deployment.EnvironmentID)
				if err != nil {
					t.Fatalf("get environment: %v", err)
				}
				path, confirmName = "/api/v1/projects/"+f.project.ID.String()+"/environments/"+env.ID.String(), env.Name
			}
			request := func(ctx context.Context, body map[string]any, read func()) *httptest.ResponseRecorder {
				t.Helper()
				encoded, err := json.Marshal(body)
				if err != nil {
					t.Fatalf("encode delete request: %v", err)
				}
				req := httptest.NewRequestWithContext(ctx, http.MethodDelete, path, noticedBody{bytes.NewReader(encoded), read})
				req.Header.Set("Authorization", "Bearer "+token)
				req.Header.Set("Content-Type", "application/json")
				rec := httptest.NewRecorder()
				s.routes().ServeHTTP(rec, req)
				return rec
			}

			rec := request(t.Context(), map[string]any{"confirmName": confirmName}, func() {})
			if got := rec.Code; got != http.StatusConflict {
				t.Fatalf("delete returned status %d, want %d: %s", got, http.StatusConflict, rec.Body.String())
			}
			var response apiError
			if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
				t.Fatalf("decode delete response %q: %v", rec.Body.String(), err)
			}
			if got, want := response.Code, "final_backup_failed"; got != want {
				t.Errorf("delete returned code %q, want %q", got, want)
			}
			if _, err := store.GetService(t.Context(), f.service.ID); err != nil {
				t.Errorf("service missing after failed delete: %v", err)
			}
			if _, err := store.GetProject(t.Context(), f.project.ID); err != nil {
				t.Errorf("project missing after failed delete: %v", err)
			}
			if _, err := store.GetEnvironment(t.Context(), f.deployment.EnvironmentID); err != nil {
				t.Errorf("environment missing after failed delete: %v", err)
			}

			// Whoever asked is gone before the backups begin: the deletion they confirmed goes on.
			ctx, leave := context.WithCancel(t.Context())
			defer leave()
			if rec := request(ctx, map[string]any{"confirmName": confirmName, "skipFinalBackup": true}, leave); rec.Code != http.StatusNoContent {
				t.Errorf("delete without a backup returned status %d: %s", rec.Code, rec.Body.String())
			}
		})
	}
}

// noticedBody does something once the body was read.
type noticedBody struct {
	io.Reader
	read func()
}

func (b noticedBody) Read(p []byte) (int, error) {
	n, err := b.Reader.Read(p)
	b.read()
	return n, err
}

// Deleting without the backup that fails still backs up the other databases, and never a standby.
func TestFinalBackupsGoOn(t *testing.T) {
	t.Parallel()
	store := newTestStore(t)
	f := newDeletionFixture(t, store, StatusActive)
	s := &Server{store: store, log: slog.New(slog.DiscardHandler)}
	s.hub = newHub(s) // no agent is connected: every backup fails
	for _, ns := range []NewService{
		{Name: "Second Database", Template: "redis"},
		{Name: "Standby Database", Template: "postgres", StandbyOf: &f.service.ID},
	} {
		ns.ProjectID, ns.Kind = f.project.ID, "database"
		sv, err := store.CreateService(t.Context(), ns)
		if err != nil {
			t.Fatalf("create %s: %v", ns.Name, err)
		}
		d := Deployment{ServiceID: sv.ID, EnvironmentID: f.deployment.EnvironmentID, NodeID: f.deployment.NodeID, Trigger: "manual"}
		if err := store.CreateDeployment(t.Context(), &d); err != nil {
			t.Fatalf("create deployment: %v", err)
		}
		if err := store.SetDeploymentStatus(t.Context(), d.ID, StatusActive, ""); err != nil {
			t.Fatalf("set deployment status: %v", err)
		}
	}
	envs, err := store.ListEnvironments(t.Context(), f.project.ID)
	if err != nil {
		t.Fatalf("list environments: %v", err)
	}
	for _, goOn := range []bool{false, true} {
		err := s.finalBackups(t.Context(), f.project.ID, envs, goOn)
		if err == nil {
			t.Fatalf("finalBackups(goOn %t) succeeded without a server", goOn)
		}
		tried := strings.Count(err.Error(), " Database (")
		if want := map[bool]int{false: 1, true: 2}[goOn]; tried != want {
			t.Errorf("finalBackups(goOn %t) tried %d databases, want %d: %v", goOn, tried, want, err)
		}
	}
}
