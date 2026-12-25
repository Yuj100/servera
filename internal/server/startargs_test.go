package server

import (
	"encoding/json"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/compose"
	"github.com/servera-build/servera/internal/extfile"
	"github.com/servera-build/servera/internal/model"
	"github.com/servera-build/servera/internal/protocol"
)

func TestStartArgs(t *testing.T) {
	fill := func(port int, env map[string]string, args ...string) ([]string, error) {
		d := Deployment{Config: model.ServiceConfig{Deploy: model.DeployConfig{StartArgs: args}, Networking: model.NetworkingConfig{Port: port}}}
		return d.startArgs(env)
	}
	env := map[string]string{"URL": "postgres://u:p w@db/app", "EMPTY": ""}
	got, err := fill(0, env, "/app", "--db=${{ URL }}", "$HOME", "two words", "${{EMPTY}}")
	if want := []string{"/app", "--db=postgres://u:p w@db/app", "$HOME", "two words", ""}; err != nil || !slices.Equal(got, want) {
		t.Errorf("filled: %q, want %q, %v", got, want, err)
	}
	for arg, says := range map[string]string{"${{NOPE}}": "${{NOPE}}, which is not a variable of this service", "${{db.URL}}": "${{db.URL}}, which is not a variable of this service",
		"${{MY-URL}}": "${{MY-URL}}, which is not the name of a variable"} {
		_, err := fill(0, env, "${{URL}}", arg, "${{LATER}}")
		if err == nil || !strings.HasPrefix(err.Error(), "the start command uses "+says) || strings.Contains(err.Error(), "p w") {
			t.Errorf("%s is named, and no value is: %v", arg, err)
		}
	}

	// The port of its settings is in no variable of its own, and a PORT of its own is what the container gets.
	for want, own := range map[string]map[string]string{"3000": nil, "9000": {"PORT": "9000"}} {
		if got, err := fill(3000, own, "${{PORT}}"); err != nil || got[0] != want {
			t.Errorf("PORT with %v is %q, want %s, %v", own, got, want, err)
		}
	}

	// What a source before left in the settings does not start a function or a request, and does not fail them.
	left := model.DeployConfig{StartArgs: []string{"/app", "${{NOPE}}"}}
	for _, d := range []Deployment{{Source: DeploymentSource{Bundle: "x"}, Config: model.ServiceConfig{Deploy: left}},
		{Config: model.ServiceConfig{Source: model.SourceConfig{Type: model.SourceHTTP}, Deploy: left}}} {
		if got, err := d.startArgs(env); got != nil || err != nil {
			t.Errorf("%+v starts with %q, %v", d.Source, got, err)
		}
	}

	if cmd, args := argsFor(nil, got, true); cmd != nil || !slices.Equal(args, got) {
		t.Errorf("an agent that knows them: %q %q", cmd, args)
	}
	cmd, args := argsFor(nil, []string{"/app", "$HOME", "two words"}, false)
	if args != nil || !slices.Equal(cmd, []string{`exec /app '$HOME' 'two words'`}) {
		t.Errorf("an older agent gets a shell command: %q %q", cmd, args)
	}

	both := model.DeployConfig{StartCommand: "npm start", StartArgs: []string{"/app"}}
	if both.Args() != nil || startText(both) != "npm start" {
		t.Error("a start command wins over arguments")
	}
	if got := startText(model.DeployConfig{StartArgs: []string{"/app", "two words"}}); got != "exec /app 'two words'" {
		t.Errorf("the builder is told %q", got)
	}
}

// Updating Servera replaces no container of a service without arguments: its hash is of the same text.
func TestWorkloadHashWithoutArgs(t *testing.T) {
	w := protocol.Workload{Name: "web", Image: "nginx", Command: []string{"npm start"}}
	if b, err := json.Marshal(w); err != nil || strings.Contains(string(b), `"args"`) {
		t.Errorf("the workload names arguments it does not have: %s %v", b, err)
	}
	a := w
	a.Args = []string{"/app"}
	if hashWorkload(a) == hashWorkload(w) {
		t.Error("other arguments are another container")
	}
}

func TestComposeListBecomesStartArgs(t *testing.T) {
	plan, err := compose.Parse(t.Context(), []byte(`services: {a: {image: x, entrypoint: ["/app", "two words"]}, b: {image: x, entrypoint: /app two words}}`),
		nil, compose.Options{Offered: offeredVersions})
	if err != nil {
		t.Fatal(err)
	}
	for _, cs := range plan.Services {
		ns, err := (&Server{}).composeService(uuid.New(), cs)
		if err != nil {
			t.Fatal(err)
		}
		d := ns.Config.Deploy
		if cs.Name == "a" && (d.StartCommand != "" || !slices.Equal(d.StartArgs, []string{"/app", "two words"})) {
			t.Errorf("a list: %q %q", d.StartCommand, d.StartArgs)
		}
		if cs.Name == "b" && (d.StartCommand != "exec /app two words" || d.StartArgs != nil) {
			t.Errorf("text: %q %q", d.StartCommand, d.StartArgs)
		}
	}
}

// An update that starts another program with the same words says so: whether the image's own entrypoint runs
// them, and whether a shell does, is in no line of the page.
func TestAnUpdateThatStartsOtherwiseIsSeen(t *testing.T) {
	file := func(command string) *extfile.File {
		t.Helper()
		f, err := extfile.Parse(t.Context(), []byte(strings.Replace(clockFile, "    environment:\n", command+"    environment:\n", 1)))
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	const list = "    command: [serve]\n"
	for other, same := range map[string]bool{list: true, list + "    entrypoint: []\n": false, "    entrypoint: [serve]\n": false, "    command: serve\n": false} {
		a, b := file(list), file(other)
		if ownCommand(a) != ownCommand(b) {
			t.Fatalf("%q is shown: %q", other, ownCommand(b))
		}
		if sameUnseen(a, b) != same || sameUnseen(b, a) != same {
			t.Errorf("%q: the same %v, want %v", other, !same, same)
		}
	}
	if !sameUnseen(file(""), file(list)) {
		t.Error("a command that has its line is said twice")
	}
}

// A start command and arguments take each other's place, so they are one change, which is put back and copied
// as one.
func TestStartArgsAreTheStartCommandWrittenAsAList(t *testing.T) {
	listed := model.ServiceConfig{Deploy: model.DeployConfig{StartArgs: []string{"/app", "two words"}, Replicas: 2}}
	typed := model.ServiceConfig{Deploy: model.DeployConfig{StartCommand: "npm start", Replicas: 2}}
	for _, tc := range []struct {
		name       string
		base, now  model.ServiceConfig
		from, next string
	}{
		{"a command typed over them", listed, typed, `["/app","two words"]`, `"npm start"`},
		{"them in place of a command", typed, listed, `"npm start"`, `["/app","two words"]`},
		{"taken away", listed, model.ServiceConfig{Deploy: model.DeployConfig{Replicas: 2}}, `["/app","two words"]`, `null`},
	} {
		changes := settingChanges(tc.base, tc.now)
		if len(changes) != 1 || changes[0].Path != "deploy.startCommand" || string(changes[0].From) != tc.from || string(changes[0].To) != tc.next {
			t.Errorf("%s: %+v", tc.name, changes)
			continue
		}
		back, err := restoreSetting(tc.now, tc.base, changes[0].Path)
		if err != nil || len(settingChanges(tc.base, back)) != 0 || back.Deploy.Replicas != 2 {
			t.Errorf("%s: put back to %+v, %v", tc.name, back.Deploy, err)
		}
	}
	if changes := settingChanges(listed, listed); len(changes) != 0 {
		t.Errorf("the same arguments are a change: %+v", changes)
	}
}

// Servera reads what a database starts with and adds to it, as text.
func TestDatabasesTakeNoStartArgs(t *testing.T) {
	r, cfg := httptest.NewRequest("PUT", "/", nil), model.ServiceConfig{Deploy: model.DeployConfig{StartArgs: []string{"postgres"}}}
	if err := (&Server{}).mayConfigure(r, Service{Kind: "database"}, uuid.New(), model.ServiceConfig{}, cfg); err == nil || !strings.Contains(err.Error(), "deploy.startCommand") {
		t.Errorf("a database: %v", err)
	}
	if err := (&Server{}).mayConfigure(r, Service{Kind: "app"}, uuid.New(), model.ServiceConfig{}, cfg); err != nil {
		t.Errorf("an app: %v", err)
	}
}
