package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/servera-build/servera/internal/cli/tui"
)

// savedTemplate is a project that was saved as a template of its workspace (ADR 0124).
type savedTemplate struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Services    []struct {
		Name string `json:"name"`
		Kind string `json:"kind"`
	} `json:"services"`
	Asks []templateAsk `json:"asks"`

	WorkspaceID string `json:"workspaceId,omitempty"`
}

// templateAsk is a value that a template was saved without.
type templateAsk struct {
	ID     string   `json:"id"`
	Key    string   `json:"key"`
	Secret bool     `json:"secret"`
	For    []string `json:"for"`
}

// what says what the template is: its description, or the services it makes.
func (t savedTemplate) what() string {
	if t.Description != "" {
		return t.Description
	}
	names := []string{}
	for _, s := range t.Services {
		names = append(names, s.Name)
	}
	return strings.Join(names, ", ")
}

// savedTemplates are those of the given workspaces, of all of the person's without one. A token for one
// project may not list them, and a server from before ADR 0124 has none: neither is an error of a list.
func savedTemplates(ctx context.Context, cl *Client, workspaces ...string) ([]savedTemplate, error) {
	if len(workspaces) == 0 {
		me, err := whoami(ctx, cl)
		if err != nil {
			return nil, err
		}
		for _, w := range me.Workspaces {
			workspaces = append(workspaces, w.ID)
		}
	}
	all := []savedTemplate{}
	for _, w := range workspaces {
		var list []savedTemplate
		var ae *APIError
		err := cl.Do(ctx, http.MethodGet, "/workspaces/"+w+"/templates", nil, &list)
		if errors.As(err, &ae) && (ae.Status == http.StatusForbidden || ae.Status == http.StatusNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, t := range list {
			t.WorkspaceID = w
			all = append(all, t)
		}
	}
	return all, nil
}

// findSaved is the template with that ID or name, nil when there is none.
func findSaved(list []savedTemplate, ref string) (*savedTemplate, error) {
	var found *savedTemplate
	for i, t := range list {
		if t.ID == ref {
			return &list[i], nil
		}
		if strings.EqualFold(t.Name, ref) {
			if found != nil {
				return nil, fmt.Errorf("several workspaces have a template %s: pass its ID (%s or %s)", t.Name, found.ID, t.ID)
			}
			found = &list[i]
		}
	}
	return found, nil
}

// savedFor finds a template among those of the target project's workspace.
func savedFor(ctx context.Context, tg *target, ref string) (*savedTemplate, error) {
	var there struct {
		Project struct {
			WorkspaceID string `json:"workspaceId"`
		} `json:"project"`
	}
	if err := tg.client.Do(ctx, http.MethodGet, "/projects/"+tg.project.ID, nil, &there); err != nil {
		return nil, err
	}
	list, err := savedTemplates(ctx, tg.client, there.Project.WorkspaceID)
	if err != nil {
		return nil, err
	}
	return findSaved(list, ref)
}

// answers pairs what was given, by variable or by service.VARIABLE, with what the template asks for, and
// says what is still missing. An empty answer is one: the value is then set later.
func (t savedTemplate) answers(given map[string]string) (answers map[string]string, missing []templateAsk, err error) {
	answers, used := map[string]string{}, map[string]bool{}
	for _, a := range t.Asks {
		for _, name := range []string{a.ID, a.Key} {
			if v, ok := given[name]; ok {
				answers[a.ID], used[name] = v, true
				break
			}
		}
		if _, ok := answers[a.ID]; !ok {
			missing = append(missing, a)
		}
	}
	for name := range given {
		if !used[name] {
			return nil, nil, fmt.Errorf("%s does not ask for %s; it asks for %s", t.Name, name, firstNonEmpty(asked(t.Asks), "nothing"))
		}
	}
	return answers, missing, nil
}

func asked(asks []templateAsk) string {
	ids := []string{}
	for _, a := range asks {
		ids = append(ids, a.ID)
	}
	return strings.Join(ids, ", ")
}

// use makes the template's services in the target's project.
func (t savedTemplate) use(ctx context.Context, tg *target, answers map[string]string, server string) ([]Service, error) {
	body := map[string]any{"answers": answers}
	if err := serverBody(ctx, tg.client, server, body); err != nil {
		return nil, err
	}
	var created []Service
	return created, tg.client.Do(ctx, http.MethodPost, "/projects/"+tg.project.ID+"/templates/"+t.ID, body, &created)
}

// addSaved is `servera add -t` for a saved template: in a terminal it asks for what was not given.
func addSaved(ctx context.Context, tg *target, t savedTemplate, given map[string]string, server string, asking bool) ([]Service, error) {
	answers, missing, err := t.answers(given)
	if err != nil {
		return nil, err
	}
	if len(missing) > 0 && !asking {
		return nil, fmt.Errorf("%s asks for %s: pass each with -v %s=VALUE (-v %s= sets it later)", t.Name, asked(missing), missing[0].ID, missing[0].ID)
	}
	for _, a := range missing {
		who := "For every service"
		if len(a.For) > 0 {
			who = "For " + strings.Join(a.For, ", ")
		}
		if answers[a.ID], err = tui.Ask(a.Key, who+"\nEnter alone sets it later", a.Secret, os.Stdin, os.Stderr); err != nil {
			return nil, err
		}
	}
	return t.use(ctx, tg, answers, server)
}

// ---- saving ------------------------------------------------------------------------------------------

type templatePlace struct {
	Service string `json:"service"`
	Key     string `json:"key"`
}

func (p templatePlace) String() string {
	if p.Service == "" {
		return p.Key
	}
	return p.Service + "." + p.Key
}

// decision is a value of a project, and what a template made from it does with it.
type decision struct {
	Variables []string `json:"variables"`
	Value     string   `json:"value,omitempty"`
	Secret    bool     `json:"secret"`
	Use       string   `json:"use"`

	places []templatePlace
}

// decisions reads the values of the target's environment, each with what was chosen for it (by VARIABLE
// or service.VARIABLE), or else what the server suggests.
func decisions(ctx context.Context, tg *target, chosen map[string]string) ([]decision, error) {
	var draft struct {
		Values []struct {
			Places    []templatePlace `json:"places"`
			Value     string          `json:"value"`
			Secret    bool            `json:"secret"`
			Suggested string          `json:"suggested"`
		} `json:"values"`
	}
	if err := tg.client.Do(ctx, http.MethodGet, "/projects/"+tg.project.ID+"/template"+tg.envQ(), nil, &draft); err != nil {
		return nil, err
	}
	out, used := []decision{}, map[string]bool{}
	for _, v := range draft.Values {
		d := decision{Value: v.Value, Secret: v.Secret, Use: v.Suggested, places: v.Places}
		exact := false
		for _, p := range v.Places {
			d.Variables = append(d.Variables, p.String())
			for _, name := range []string{p.String(), p.Key} {
				if use, ok := chosen[name]; ok {
					used[name] = true
					if !exact {
						d.Use = use
					}
					exact = exact || name == p.String()
					break
				}
			}
		}
		if !slices.Contains([]string{"keep", "generate", "ask"}, d.Use) {
			return nil, fmt.Errorf("%s: %q is not keep, generate or ask", d.Variables[0], d.Use)
		}
		out = append(out, d)
	}
	for name := range chosen {
		if !used[name] {
			return nil, fmt.Errorf("there is nothing to decide about %s in %s / %s", name, tg.project.Name, tg.env.Name)
		}
	}
	return out, nil
}

func saveTemplate(ctx context.Context, tg *target, name, description string, ds []decision) (savedTemplate, error) {
	type choice struct {
		templatePlace
		Use string `json:"use"`
	}
	values := []choice{}
	for _, d := range ds {
		for _, p := range d.places {
			values = append(values, choice{p, d.Use})
		}
	}
	var t savedTemplate
	return t, tg.client.Do(ctx, http.MethodPost, "/projects/"+tg.project.ID+"/template",
		map[string]any{"environmentId": tg.env.ID, "name": firstNonEmpty(name, tg.project.Name), "description": description, "values": values}, &t)
}

func saveTemplateCmd() *cobra.Command {
	var t targetFlags
	var description string
	var keep, generate, ask []string
	var yes, asJSON bool
	c := &cobra.Command{Use: "save [NAME]", Short: "Save the project as a template of its workspace", Args: takes(0, 1, ""),
		Long: "Save the project as a template of its workspace: its services with their settings, without their data.\n\n" +
			"Secrets are never saved. A new project gets new ones, or they are asked for. The other values are kept.\n" +
			"What becomes of each is shown before anything is saved.",
		RunE: func(cmd *cobra.Command, args []string) error {
			tg, err := resolve(cmd.Context(), t, false)
			if err != nil {
				return err
			}
			chosen := map[string]string{}
			for use, names := range map[string][]string{"keep": keep, "generate": generate, "ask": ask} {
				for _, n := range names {
					if was, ok := chosen[n]; ok && was != use {
						return fmt.Errorf("%s is given to both --%s and --%s", n, was, use)
					}
					chosen[n] = use
				}
			}
			ds, err := decisions(cmd.Context(), tg, chosen)
			if err != nil {
				return err
			}
			name := firstNonEmpty(strings.Join(args, ""), tg.project.Name)
			if !yes && !asJSON && len(ds) > 0 {
				rows := [][]string{{dim("VARIABLE"), dim("VALUE"), dim("IN THE TEMPLATE")}}
				for _, d := range ds {
					value := d.Value
					if d.Secret {
						value = "secret"
					}
					rows = append(rows, []string{strings.Join(d.Variables, ", "), value, map[string]string{"keep": "kept as it is", "generate": "a new one each time", "ask": "asked for"}[d.Use]})
				}
				table(rows)
			}
			if err := confirm(fmt.Sprintf("Save %s / %s as the template %s?", tg.project.Name, tg.env.Name, name), yes); err != nil {
				return err
			}
			saved, err := saveTemplate(cmd.Context(), tg, name, description, ds)
			if err != nil {
				return err
			}
			if asJSON {
				return printJSON(saved)
			}
			fmt.Printf("Saved %s. Add it to a project with `%s`\n", bold(saved.Name), addWith(saved, nil))
			return nil
		}}
	addTargetFlags(c, &t, false)
	c.Flags().StringVar(&description, "description", "", "What it is for")
	c.Flags().StringArrayVar(&keep, "keep", nil, "VARIABLE or service.VARIABLE to save as it is (repeatable)")
	c.Flags().StringArrayVar(&generate, "generate", nil, "VARIABLE or service.VARIABLE to make anew each time (repeatable)")
	c.Flags().StringArrayVar(&ask, "ask", nil, "VARIABLE or service.VARIABLE to ask for each time (repeatable)")
	c.Flags().BoolVarP(&yes, "yes", "y", false, "Skip confirmation")
	c.Flags().BoolVar(&asJSON, "json", false, "Output in JSON format")
	return c
}

// deleteSaved deletes the template with that ID or name, once agree has agreed.
func deleteSaved(ctx context.Context, ref string, agree func(savedTemplate) error) (savedTemplate, error) {
	cl, err := apiClient()
	if err != nil {
		return savedTemplate{}, err
	}
	list, err := savedTemplates(ctx, cl)
	if err != nil {
		return savedTemplate{}, err
	}
	t, err := findSaved(list, ref)
	if err != nil {
		return savedTemplate{}, err
	}
	if t == nil {
		return savedTemplate{}, fmt.Errorf("no saved template %q", ref)
	}
	if err := agree(*t); err != nil {
		return *t, err
	}
	return *t, cl.Do(ctx, http.MethodDelete, "/workspaces/"+t.WorkspaceID+"/templates/"+t.ID, nil, nil)
}

func deleteTemplateCmd() *cobra.Command {
	var yes bool
	c := &cobra.Command{Use: "delete NAME", Aliases: []string{"rm"}, Short: "Delete a saved template; projects made from it stay",
		Args: takes(1, 1, "Which saved template?", "servera templates"), RunE: func(cmd *cobra.Command, args []string) error {
			t, err := deleteSaved(cmd.Context(), args[0], func(t savedTemplate) error {
				return confirm("Delete the template "+t.Name+"? It cannot be put back.", yes)
			})
			if err != nil {
				return err
			}
			fmt.Println("Deleted", t.Name)
			return nil
		}}
	c.Flags().BoolVarP(&yes, "yes", "y", false, "Skip confirmation")
	return c
}

var plainName = regexp.MustCompile(`^[\p{L}\p{N}_.][\p{L}\p{N}_. -]*$`)

// addWith is the command that adds a saved template: by its name, unless a shell would read that
// otherwise or a built-in template has it.
func addWith(t savedTemplate, builtin []listing) string {
	taken := strings.EqualFold(t.Name, "list") || slices.ContainsFunc(builtin, func(l listing) bool { return strings.EqualFold(l.Key, t.Name) })
	switch {
	case taken || !plainName.MatchString(t.Name):
		return "servera add -t " + t.ID
	case strings.Contains(t.Name, " "):
		return `servera add -t "` + t.Name + `"`
	}
	return "servera add -t " + t.Name
}
