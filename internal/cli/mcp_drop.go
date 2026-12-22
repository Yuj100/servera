package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	planner "github.com/servera-build/servera/internal/plan"
)

type deployDirIn struct {
	serviceIn
	Path      string            `json:"path,omitempty" jsonschema:"Directory to upload (default: the working directory). Git-ignored files are skipped, and files with secrets stay here."`
	New       bool              `json:"new,omitempty" jsonschema:"Make what the directory needs (its apps, databases, secrets and addresses) as a new project, or in project when that is given"`
	Name      string            `json:"name,omitempty" jsonschema:"With new: the project's name (default: the directory's)"`
	Variables map[string]string `json:"variables,omitempty" jsonschema:"Values for the variables it was missing. With a service they are set on it before it is deployed."`
	Without   []string          `json:"without,omitempty" jsonschema:"Variables it goes without on purpose, by name"`
	Message   string            `json:"message,omitempty"`
	Wait      bool              `json:"wait,omitempty" jsonschema:"Wait for the end of a long build too, up to 20 minutes"`
	Server    string            `json:"server,omitempty" jsonschema:"For what was never deployed yet: the server to run it on, by name or ID (list-nodes); a running service moves with move-service"`
}

const deployDirAbout = "Put a local directory online. For a directory that is linked to a service, or with service, it deploys a new version of it. " +
	"With new it looks at the directory and makes everything it needs at once, or nothing: its apps, databases, secrets and addresses. " +
	"When a value is missing that only the person knows, it answers `missing: NAME (where the directory says what it is)` before anything is built: " +
	"ask the person, then call it again with variables, or with without for what it can go without. " +
	"It waits for the deployment, up to 50 seconds. " + heldToolNote

const howToGive = "\nAsk the person for it and call deploy-directory again with variables, or pass its name in without to deploy without it."

func deployDirectory(ctx context.Context, in deployDirIn) (any, error) {
	dir := firstNonEmpty(in.Path, ".")
	tg, err := resolve(ctx, in.flags(), true)
	if in.New || errors.Is(err, errNotLinked) || in.Service == "" && (errors.Is(err, errNoServices) || errors.Is(err, errSeveral)) {
		return deployFolder(ctx, in, dir, err)
	}
	if err != nil {
		return nil, err
	}
	if in.Server != "" {
		id, err := resolveServer(ctx, tg.client, in.Server)
		if err != nil {
			return nil, err
		}
		if d := tg.service.Deployment; d != nil {
			if d.NodeID != id {
				return nil, fmt.Errorf("%s has run already: move it to %s with move-service, then deploy", tg.service.Service.Name, in.Server)
			}
		} else if err := tg.client.Do(ctx, http.MethodPost, "/services/"+tg.service.Service.ID+"/move"+tg.envQ(),
			map[string]string{"nodeId": id}, nil); err != nil { // never deployed: it only takes the server
			return nil, err
		}
	}
	if err := needsNothing(ctx, tg, dir, in); err != nil {
		return nil, err
	}
	if len(in.Variables) > 0 {
		if err := tg.client.Do(ctx, http.MethodPatch, "/services/"+tg.service.Service.ID+"/variables"+tg.envQ(), map[string]any{"set": in.Variables}, nil); err != nil {
			return nil, err
		}
	}
	archive, _, err := packDirectory(dir, true)
	if err != nil {
		return nil, err
	}
	d, err := uploadArchive(ctx, tg, archive, in.Message)
	if err != nil {
		return nil, err
	}
	return waitDeployment(ctx, tg.client, d.ID, in.patience())
}

func (in deployDirIn) patience() time.Duration {
	if in.Wait {
		return waitLimit
	}
	return toolWait
}

// needsNothing answers what the directory needs and the service does not have. The planner is in this
// program too, so nothing is sent for it.
func needsNothing(ctx context.Context, tg *target, dir string, in deployDirIn) error {
	f, err := packFolder(dir)
	if err != nil {
		return err
	}
	p := planner.Make(f.name, planner.NewTree(f.read), planner.Options{})
	root := strings.Trim(strings.TrimPrefix(tg.service.Config.Source.RootDir, "./"), "/")
	app := ""
	for _, a := range p.Apps {
		if len(p.Apps) == 1 || a.RootDir != "" && a.RootDir == root || a.Dir != "" && a.Dir == root {
			app = a.Name
			break
		}
	}
	if app == "" || p.Compose != "" {
		return nil // which of its apps this service is cannot be told
	}
	var have variablesResponse
	if err := tg.client.Do(ctx, http.MethodGet, "/services/"+tg.service.Service.ID+"/variables"+tg.envQ(), nil, &have); err != nil {
		return err
	}
	set := map[string]bool{}
	for k := range have.Resolved {
		set[k] = true
	}
	for _, k := range have.Sealed {
		set[k] = true
	}
	for _, v := range have.Variables {
		set[v.Key] = true
	}
	without := in.Without
	if tg.cfg != nil {
		without = append(slices.Clone(without), tg.cfg.Without[tg.service.Service.ID]...)
	}
	var lacks []string
	for _, v := range p.Variables {
		if set[v.Name] || in.Variables[v.Name] != "" || v.Optional || !slices.Contains(v.Apps, app) || slices.Contains(without, v.Name) {
			continue
		}
		switch v.From {
		case planner.FromPerson:
			if v.Hint != "" && v.File != "" {
				lacks = append(lacks, fmt.Sprintf("%s (%s says %q)", v.Name, v.File, v.Hint))
			} else {
				lacks = append(lacks, v.Name)
			}
		case planner.FromDatabase:
			lacks = append(lacks, fmt.Sprintf("%s (from its %s: deploy-template makes one, and ${{NAME.VARIABLE}} refers to it)", v.Name, v.Of))
		}
	}
	if len(lacks) > 0 {
		return errors.New("missing: " + strings.Join(lacks, ", ") + howToGive)
	}
	if len(in.Without) > 0 && tg.cfg != nil {
		if cfg, err := LoadConfig(); err == nil {
			cfg.goesWithout(tg.service.Service.ID, in.Without)
			_ = cfg.Save()
		}
	}
	return nil
}

// deployFolder makes what a directory needs that no service belongs to yet.
func deployFolder(ctx context.Context, in deployDirIn, dir string, notLinked error) (any, error) {
	cfg, err := LoadConfig()
	if err != nil {
		return nil, err
	}
	cl, err := NewClient(cfg)
	if err != nil {
		return nil, err
	}
	d := &drop{client: cl, name: in.Name, server: in.Server, message: in.Message, without: in.Without, answers: in.Variables,
		start: map[string]string{}, databases: map[string]string{}}
	if d.folder, err = packFolder(dir); err != nil {
		return nil, err
	}
	wd, _ := os.Getwd()
	link, _, linked := cfg.LinkFor(wd)
	linked = linked && in.Project == "" && !in.New
	switch {
	case in.Project != "":
		p, err := cl.ResolveProject(ctx, in.Project)
		if err != nil {
			return nil, err
		}
		e, err := cl.ResolveEnvironment(ctx, p.ID, in.Environment)
		if err != nil {
			return nil, err
		}
		d.project, d.environment = p.ID, e.ID
	case linked:
		d.project, d.environment = link.ProjectID, link.EnvironmentID
	case !in.New:
		// Nothing says where it goes: say what it would become, and make nothing.
		p := planner.Make(d.folder.name, planner.NewTree(d.folder.read), planner.Options{})
		if p.Kind == planner.KindUnclear {
			return nil, errors.New(p.Problem)
		}
		return nil, fmt.Errorf("%s is not linked to a service. It is: %s. Call deploy-directory with new to put it online as a project of its own, "+
			"with new and project to add it to a project, or with service for a new version of a service", d.folder.name, p.Summary)
	}
	if err := d.send(ctx); err != nil {
		if errors.Is(err, errNoPlans) {
			return nil, errors.New("this server is too old to plan a directory: use create-project and create-service, then deploy-directory with service")
		}
		return nil, err
	}
	if d.planned.Plan.Kind == planner.KindUnclear {
		return nil, errors.New(d.planned.Plan.Problem)
	}
	if err := d.settle(in.New, linked, false, notLinked); err != nil {
		return nil, err
	}
	what, notes := d.says()
	res, err := d.apply(ctx)
	var missing *missingError
	if errors.As(err, &missing) {
		if len(missing.names) == 0 {
			return nil, errors.New(missing.message + "\nSay how it starts in the directory: a start script in package.json, a Procfile or a Dockerfile.")
		}
		return nil, errors.New(missing.message + howToGive)
	}
	if err != nil {
		return nil, err
	}
	if err := d.link(dir, res); err != nil {
		notes = append(notes, "The directory is not linked: "+err.Error())
	}
	services := d.results(ctx, res)
	out := map[string]any{"project": res.Project.Name, "projectId": res.Project.ID, "environment": res.Environment.Name, "is": what, "notes": nonNil(notes), "services": services}
	// One patience for all of them: they deploy at the same time.
	logs, until := map[string]any{}, time.Now().Add(in.patience())
	var held []string
	for i, r := range services {
		if r.DeploymentID == "" {
			continue
		}
		dep, over, err := awaitDeployment(ctx, cl, r.DeploymentID, time.Until(until))
		if err != nil {
			return nil, err
		}
		services[i].Status, services[i].StatusDetail = dep.Status, dep.StatusDetail
		switch {
		case !over:
			out["note"] = "not all of it is live yet: get-deployment-diagnosis with a deploymentId and wait=true tells how it ends"
		case heldBack(dep):
			held = append(held, r.Service+": "+heldNote(dep))
		case r.Kind == "app":
			lines, _ := deploymentLogLines(ctx, cl, r.DeploymentID)
			logs[r.Service] = lines[max(0, len(lines)-60):]
		}
	}
	if len(held) > 0 {
		return nil, errors.New(strings.Join(held, "\n\n"))
	}
	out["logTail"] = logs
	return out, nil
}
