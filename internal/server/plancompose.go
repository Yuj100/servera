package server

import (
	"context"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/compose"
	"github.com/servera-build/servera/internal/model"
	"github.com/servera-build/servera/internal/plan"
)

// ---- A folder with a Compose file (ADR 0106) ----------------------------------------------------

// prepareCompose plans the file in the project it goes to, with the answers. It asks registries, so
// it runs before the transaction.
func (j *planJob) prepareCompose(ctx context.Context) error {
	existing := []Service{}
	if j.project != nil {
		var err error
		if existing, err = j.s.store.ListServices(ctx, j.project.ID); err != nil {
			return err
		}
	}
	values := map[string]string{}
	for _, v := range j.plan.Variables {
		switch {
		case v.File != j.plan.Compose, slices.Contains(j.in.Without, v.Name):
		case j.answered(v.Name):
			values[v.Name] = j.in.Answers[v.Name]
		case v.From == plan.FromSecret:
			made, err := planSecret(v.Value)
			if err != nil {
				return err
			}
			values[v.Name] = made
		case v.From == plan.FromAddress:
			values[v.Name] = composeAddress(v)
		}
	}
	pv, err := j.s.planCompose(j.s.withWorkspaceRegistries(ctx, j.workspace), composeRequest{Content: j.src.Compose, Values: values}, existing)
	if err != nil {
		return err
	}
	for _, v := range j.plan.Variables {
		if v.From != plan.FromAddress || v.File != j.plan.Compose {
			continue
		}
		at := ""
		if i := slices.IndexFunc(pv.Plan.Services, func(s compose.Service) bool { return s.Name == v.Of || s.Title != "" && s.Title == v.Of }); i >= 0 {
			at = j.at(v, pv.Plan.Services[i].Slug, "")
		}
		pv.Plan.Replace(composeAddress(v), at)
	}
	unset(&pv.Plan, values)
	for i := range pv.Plan.Services {
		sv := &pv.Plan.Services[i]
		sv.Volumes = slices.DeleteFunc(sv.Volumes, func(v compose.Volume) bool { return slices.Contains(j.src.Code[sv.Name], v.Path) })
	}
	j.compose = pv
	return nil
}

// composeAddress holds the place of an address in a Compose file until its service has a name.
func composeAddress(v plan.Variable) string { return "__servera_address_" + v.Name + "__" }

// fromCompose makes a Compose file's services, or gives those that are built a new version.
func (m *planMaker) fromCompose(ctx context.Context) error {
	if m.update != nil {
		return m.composeAgain(ctx)
	}
	made, err := m.s.createPlanned(ctx, m.project, m.compose, m.existing, plannedOptions{Prefix: m.name, Node: m.node, Whole: m})
	if err != nil {
		return err
	}
	m.made = made
	byName := map[string]Service{} // by the name in the file, which is the app's in the plan
	for i, cs := range m.compose.Plan.Services {
		byName[cs.Name] = made[i]
		if cs.Title != "" {
			byName[cs.Title] = made[i]
		}
	}
	m.of, m.db, m.hosts = map[string]Service{}, map[string]Service{}, map[string]string{}
	for _, a := range m.plan.Apps {
		m.of[a.Name] = byName[a.Name]
		m.res.Services = append(m.res.Services, byName[a.Name].ID)
	}
	for _, d := range m.plan.Databases {
		if i := slices.IndexFunc(made, func(sv Service) bool { return sv.Template == d.Kind }); i >= 0 {
			m.db[d.Name] = made[i]
		}
	}
	for _, sv := range made {
		if sv.Kind != "app" {
			m.res.Services = append(m.res.Services, sv.ID)
		}
	}
	return m.envFiles(ctx)
}

// envFiles sets what the env_file lines of a Compose file name: it is not in the file's own variables.
func (m *planMaker) envFiles(ctx context.Context) error {
	for _, a := range m.plan.Apps {
		sv, ok := m.of[a.Name]
		if !ok {
			continue
		}
		domains, err := m.s.store.ListDomains(ctx, sv.ID, m.env.ID)
		if err != nil {
			return err
		}
		if len(domains) > 0 {
			m.hosts[a.Name] = domains[0].Hostname
		}
	}
	vars := slices.DeleteFunc(slices.Clone(m.plan.Variables), func(v plan.Variable) bool { return v.File == m.plan.Compose })
	for _, a := range m.plan.Apps {
		if _, there := m.have[a.Name]; m.update != nil && !there {
			continue
		}
		a.Port = 0 // the file has said it
		if err := m.variables(ctx, a, vars); err != nil {
			return err
		}
	}
	return nil
}

// ---- A new version of a stack

// inCompose is a variable of the file that has no value yet (compose.Placeholder).
var inCompose = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

func (j *planJob) composeVariables() []plan.Variable {
	return slices.DeleteFunc(slices.Clone(j.plan.Variables), func(v plan.Variable) bool { return v.File != j.plan.Compose })
}

// unset is for variables that stay without a value: what consists of one is not set, elsewhere there
// is nothing in its place, as Compose has it.
func unset(p *compose.Plan, values map[string]string) {
	for _, v := range p.Variables {
		if values[v.Name] != "" {
			continue
		}
		empty := compose.Placeholder(v.Name)
		for _, sv := range p.Services {
			maps.DeleteFunc(sv.Variables, func(_, value string) bool { return value == empty })
		}
		p.Replace(empty, "")
	}
}

// composeOnto reads a Compose file with the names its services have in a project that is there.
func (s *Server) composeOnto(ctx context.Context, text string, values map[string]string, existing []Service) (*compose.Plan, error) {
	return compose.Parse(ctx, []byte(text), values, compose.Options{Offered: offeredVersions, Buckets: s.storageEnabled(), Slug: func(name string) string {
		if i := slices.IndexFunc(existing, func(sv Service) bool { return isCalled(sv.Name, sv.Slug, name) }); i >= 0 {
			return existing[i].Slug
		}
		return model.Slugify(name)
	}})
}

// composeOf is an app's service in the file.
func composeOf(p *compose.Plan, app string) (compose.Service, bool) {
	i := slices.IndexFunc(p.Services, func(cs compose.Service) bool { return cs.Name == app || cs.Title != "" && cs.Title == app })
	if i < 0 {
		return compose.Service{}, false
	}
	return p.Services[i], true
}

// composeUpdate completes what a new version of a stack is: what it asks for, and in a note what of
// its file is not done. It is none when neither its folder's name nor all its services are known.
func (s *Server) composeUpdate(ctx context.Context, u *planUpdate, made *plan.Plan, src *planSource, was map[uuid.UUID]*FolderSource, have hasVariables) (bool, error) {
	all, err := s.store.ListServices(ctx, u.ProjectID)
	if err != nil {
		return false, err
	}
	var fresh []string
	for _, a := range made.Apps {
		if _, ok := u.Services[a.Name]; !ok && !slices.ContainsFunc(all, func(sv Service) bool { return isCalled(sv.Name, sv.Slug, a.Name) }) {
			fresh = append(fresh, a.Name)
		}
	}
	for _, d := range made.Databases {
		if !slices.ContainsFunc(all, func(sv Service) bool { return sv.Kind == "database" && sameEngine(sv.Template, d.Kind) }) {
			fresh = append(fresh, d.Name)
		}
	}
	known, changed := false, len(fresh) > 0
	for _, id := range u.Services {
		if f := was[id]; f != nil && f.Name == made.Name {
			known, changed = true, changed || f.Compose != hashOf(src.Compose)
		}
	}
	if !known && len(fresh) > 0 {
		return false, nil
	}
	if changed {
		note := path.Base(made.Compose) + " has changed: only the apps built from this folder get a new version, with the variables they lack. Change ports, commands and other services in the project."
		if len(fresh) > 0 {
			note += " New in it: " + strings.Join(fresh, ", ") + "."
		}
		made.Notes = append(made.Notes, note)
	}
	file, err := s.composeOnto(ctx, src.Compose, nil, all)
	if err != nil {
		return false, err
	}
	lacking, there := map[string]bool{}, map[string]bool{}
	for app := range u.Services {
		cs, _ := composeOf(file, app)
		for name, value := range cs.Variables {
			for _, of := range inCompose.FindAllStringSubmatch(value, -1) {
				if have.lacks(app, name) {
					lacking[of[1]] = true
				} else {
					there[of[1]] = true
				}
			}
		}
	}
	for _, v := range made.Variables {
		if v.File == made.Compose && lacking[v.Name] && (v.From == plan.FromPerson && !v.Optional ||
			v.From == plan.FromSecret && there[v.Name]) { // a secret that something has already: nobody here can say it
			u.Ask = append(u.Ask, v.Name)
		}
	}
	return true, nil
}

// composeAgain gives the apps of a stack that are built from the folder a new version, with the
// variables of the file that they lack, and those that were answered.
func (m *planMaker) composeAgain(ctx context.Context) error {
	m.of, m.db, m.hosts = map[string]Service{}, map[string]Service{}, map[string]string{}
	for _, a := range m.plan.Apps { // others of the stack may be named by a variable
		if i := slices.IndexFunc(m.existing, func(sv Service) bool { return isCalled(sv.Name, sv.Slug, a.Name) }); i >= 0 {
			m.of[a.Name] = m.existing[i]
		}
	}
	if err := m.updated(); err != nil {
		return err
	}
	for _, d := range m.plan.Databases {
		if i := slices.IndexFunc(m.existing, func(sv Service) bool { return sv.Kind == "database" && sameEngine(sv.Template, d.Kind) }); i >= 0 {
			m.db[d.Name] = m.existing[i]
		}
	}
	if err := m.envFiles(ctx); err != nil {
		return err
	}
	values := map[string]string{}
	for _, v := range m.composeVariables() {
		value := ""
		var err error
		switch {
		case m.answered(v.Name):
			value = m.in.Answers[v.Name]
		case slices.Contains(m.in.Without, v.Name), v.From == plan.FromPerson:
		case v.From == plan.FromFolder:
			continue // the file has it
		default:
			if value, err = m.fill(ctx, v); err != nil {
				return err
			}
		}
		if value != "" {
			values[v.Name] = value
		}
	}
	names, err := m.s.composeOnto(ctx, m.src.Compose, nil, m.existing)
	if err != nil {
		return err
	}
	full, err := m.s.composeOnto(ctx, m.src.Compose, values, m.existing)
	if err != nil {
		return err
	}
	unset(full, values)
	used := map[string]bool{}
	for _, a := range m.plan.Apps {
		if _, ok := m.update.Services[a.Name]; !ok {
			continue
		}
		before, _ := composeOf(names, a.Name)
		now, _ := composeOf(full, a.Name)
		set := map[string]string{}
		for name, value := range now.Variables {
			given := false
			for _, of := range inCompose.FindAllStringSubmatch(before.Variables[name], -1) {
				if m.answered(of[1]) {
					given, used[of[1]] = true, true
				}
			}
			if given || m.have.lacks(a.Name, name) {
				set[name] = value
			}
		}
		if err := m.store(ctx, a.Name, set); err != nil {
			return err
		}
		if err := m.deploy(ctx, m.of[a.Name], m.source(a), "cli"); err != nil {
			return err
		}
		m.res.Services = append(m.res.Services, m.of[a.Name].ID)
	}
	for _, v := range m.composeVariables() {
		if m.answered(v.Name) && !used[v.Name] {
			return validationError{fmt.Errorf("%s is used by nothing that gets a new version: change it in the project", v.Name)}
		}
	}
	return nil
}

// built completes a Compose service that is built from the folder.
func (m *planMaker) built(ns *NewService, cs compose.Service) {
	if cs.Build == nil {
		return
	}
	i := slices.IndexFunc(m.plan.Apps, func(a plan.App) bool { return a.Name == cs.Name || cs.Title != "" && a.Name == cs.Title })
	if i < 0 {
		return
	}
	from := m.settings(m.plan.Apps[i])
	ns.Config.Source, ns.Config.Build = from.Source, from.Build
}

// deployPlanned deploys a Compose service: from the folder when it is built, from its image
// otherwise.
func (m *planMaker) deployPlanned(ctx context.Context, sv Service, cs compose.Service) error {
	if cs.Build != nil && m.src.Repo == "" {
		return m.deploy(ctx, sv, m.source(plan.App{Name: cs.Name, Stack: "Dockerfile"}), "cli")
	}
	return m.deploy(ctx, sv, DeploymentSource{}, "create")
}
