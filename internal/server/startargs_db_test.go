package server

import (
	"net/http"
	"slices"
	"testing"

	"github.com/servera-build/servera/internal/model"
)

// Arguments that run without a shell stay the list they are, wherever a service's settings go, until somebody
// starts the service another way.
func TestStartArgsStayAList(t *testing.T) {
	t.Parallel()
	f := newPlanFixture(t)
	args := []string{"/whoami", "--port", "${{PORT}}", "--name", "it's $HOME"}
	p, env, made := f.made(t, "Listed", NewService{Name: "web", Variables: map[string]string{"PORT": "8080"}, Config: model.ServiceConfig{Deploy: model.DeployConfig{StartArgs: args}}})
	web := made["web"]
	runs := func(when string, sv Service, in Environment, command string, args ...string) {
		t.Helper()
		if d := f.config(t, sv, in).Deploy; d.StartCommand != command || !slices.Equal(d.StartArgs, args) {
			t.Errorf("%s: %q %q", when, d.StartCommand, d.StartArgs)
		}
	}
	save := func(deploy map[string]any) {
		t.Helper()
		f.request(t, f.owner, http.MethodPut, "/services/"+web.ID.String()+"/config?environment="+env.ID.String(),
			map[string]any{"source": map[string]any{"type": "image", "image": "nginx:1.27"}, "deploy": deploy}, nil, http.StatusOK)
	}

	another, production, _ := f.made(t, "Another")
	copied := f.again(t, p, env, another)
	if len(copied) != 1 {
		t.Fatalf("%+v", copied)
	}
	runs("made from a template", copied[0], production, "", args...)

	staging, err := f.store.CreateEnvironment(t.Context(), p.ID, "staging", &env.ID)
	if err != nil {
		t.Fatal(err)
	}
	runs("in a copy of the environment", web, staging, "", args...)

	save(map[string]any{"replicas": 2})
	runs("saved by an app that does not know them", web, env, "", args...)
	save(map[string]any{"startCommand": "/whoami --port $PORT"})
	runs("a start command in their place", web, env, "/whoami --port $PORT")

	sync := map[string]any{"from": staging.ID, "to": env.ID, "services": []map[string]any{{"serviceId": web.ID, "paths": []string{"deploy.startCommand"}}}}
	f.request(t, f.owner, http.MethodPost, "/projects/"+p.ID.String()+"/environments/sync", sync, nil, http.StatusOK)
	runs("copied from another environment", web, env, "", args...)

	save(map[string]any{"startArgs": []string{}})
	runs("taken away", web, env, "")
}
