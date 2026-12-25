package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/servera-build/servera/internal/cli/tui"
	"github.com/servera-build/servera/internal/words"
)

func loginCmd() *cobra.Command {
	var token, url string
	var browserless bool
	c := &cobra.Command{
		Use:   "login [URL]",
		Short: "Sign in to a Servera installation",
		Long:  "Opens the dashboard to approve this CLI and stores an API token in ~/.config/servera/config.json.\nUse --token for CI (or set SERVERA_URL and SERVERA_TOKEN).",
		Args:  takes(0, 1, ""),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := LoadConfig()
			if err != nil {
				return err
			}
			if len(args) == 1 {
				url = args[0]
			}
			if url == "" {
				url = cfg.URL
			}
			if url == "" {
				return errors.New("pass the dashboard URL: servera login https://servera.example.com")
			}
			if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
				url = "https://" + url
			}
			cfg.URL = strings.TrimSuffix(url, "/")
			ctx := cmd.Context()
			if token == "" {
				if token, err = deviceLogin(ctx, cfg.URL, browserless); err != nil {
					return err
				}
			}
			cfg.Token = token
			cl, _ := NewClient(cfg)
			me, err := whoami(ctx, cl)
			if err != nil {
				return err
			}
			cfg.saved = cfg.signIn
			if err := cfg.Save(); err != nil {
				return err
			}
			if forPeople() {
				show(tui.Done("Signed in as "+me.User.Email, "") + tui.Muted.Render("  on "+hostOf(cfg.URL)))
				return nil
			}
			fmt.Printf("Signed in as %s on %s\n", bold(me.User.Email), cfg.URL)
			return nil
		},
	}
	c.Flags().StringVar(&token, "token", "", "API token, for signing in without a browser")
	c.Flags().BoolVar(&browserless, "browserless", false, "Print the approval URL instead of opening a browser")
	return c
}

// runningAgent is the coding agent whose shell this is, by the variable each sets in the commands it
// runs; empty when a person typed it.
func runningAgent(env func(string) string) string {
	for _, a := range [][2]string{
		{"CLAUDECODE", "Claude Code"},
		{"CURSOR_AGENT", "Cursor"},
		{"GEMINI_CLI", "Gemini CLI"},
		{"CODEX_THREAD_ID", "Codex"},
		{"CODEX_SANDBOX", "Codex"},
	} {
		if env(a[0]) != "" {
			return a[1]
		}
	}
	return ""
}

type loginStart struct {
	DeviceCode string `json:"deviceCode"`
	UserCode   string `json:"userCode"`
	VerifyURL  string `json:"verifyUrl"`
	Interval   int    `json:"interval"`
	ExpiresIn  int    `json:"expiresIn"`
}

// startLogin asks for a login to approve, for this computer, the agent on it if one runs this, and the
// project linked to the folder: the approval page offers to limit an agent to it (ADR 0108).
func startLogin(ctx context.Context, anon *Client, host, agent, project string) (start loginStart, err error) {
	who := map[string]string{"client": host}
	if agent != "" {
		who["agent"] = agent
	}
	if project != "" {
		who["projectId"] = project
	}
	err = anon.Do(ctx, http.MethodPost, "/cli/login", who, &start)
	var ae *APIError
	if len(who) > 1 && errors.As(err, &ae) && strings.Contains(ae.Message, "unknown field") {
		// An older server names the login after the computer alone.
		return startLogin(ctx, anon, host, "", "")
	}
	return start, err
}

// deviceLogin runs the browser approval flow and returns the new API token.
func deviceLogin(ctx context.Context, base string, browserless bool) (string, error) {
	host, _ := os.Hostname()
	anon := &Client{URL: base, HTTP: &http.Client{Timeout: 30 * time.Second}}
	project := ""
	if cfg, err := LoadConfig(); err == nil && cfg.URL == base {
		wd, _ := os.Getwd()
		if link, _, ok := cfg.LinkFor(wd); ok {
			project = link.ProjectID
		}
	}
	start, err := startLogin(ctx, anon, host, agentName(ctx), project)
	if err != nil {
		return "", fmt.Errorf("cannot reach %s: %w", base, err)
	}
	var wait *tui.Live
	if moving() {
		ui()
		how := "Opening it in your browser: approve the sign-in there,"
		if browserless {
			how = "Open " + start.VerifyURL + " and approve the sign-in,"
		}
		showErr(tui.Header("Sign in to "+hostOf(base)) + "\n" +
			"  " + tui.Muted.Render("Your code") + "   " + tui.Title.Render(start.UserCode) + "\n\n" +
			"  " + tui.Muted.Render(how) + "\n" +
			"  " + tui.Muted.Render("or in the Servera app: Settings → You → Agents and Tokens → Approve a Sign-In.") + "\n")
		if !browserless {
			openBrowser(start.VerifyURL)
		}
		wait = tui.NewLive(os.Stderr, termWidth, func(frame int) string {
			return tui.Steps([]tui.Step{{Label: "Waiting for approval", State: "now"}}, frame)
		})
		defer wait.Stop("")
	} else {
		fmt.Fprintf(os.Stderr, "Your code: %s\n", bold(start.UserCode))
		if browserless || !isTTY(os.Stdout) {
			fmt.Fprintf(os.Stderr, "Open %s, enter the code and approve the sign-in,\nor approve it in the Servera app: Settings → You → Agents and Tokens → Approve a Sign-In.\n", start.VerifyURL)
		} else {
			fmt.Fprintf(os.Stderr, "Opening %s: enter the code above and approve the sign-in.\n", start.VerifyURL)
			openBrowser(start.VerifyURL)
		}
	}
	deadline := time.Now().Add(time.Duration(start.ExpiresIn) * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(time.Duration(max(start.Interval, 1)) * time.Second):
		}
		var res struct {
			Token string `json:"token"`
		}
		err := anon.Do(ctx, http.MethodGet, "/cli/login/"+start.DeviceCode, nil, &res)
		var ae *APIError
		switch {
		case err == nil && res.Token != "":
			return res.Token, nil
		case errors.As(err, &ae) && (ae.Status == http.StatusGone || ae.Status == http.StatusForbidden):
			return "", err
		}
	}
	return "", errors.New("nobody approved the sign-in in time: run `servera login` again")
}

type meResponse struct {
	User struct {
		ID    string `json:"id"`
		Email string `json:"email"`
		Name  string `json:"name"`
	} `json:"user"`
	Workspaces []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Role string `json:"role"`
	} `json:"workspaces"`
	BaseDomain string `json:"baseDomain"`
}

func whoami(ctx context.Context, cl *Client) (*meResponse, error) {
	var me meResponse
	return &me, cl.Do(ctx, http.MethodGet, "/me", nil, &me)
}

func logoutCmd() *cobra.Command {
	var keep bool
	c := &cobra.Command{Use: "logout", Short: "Sign out, and revoke the token this computer has", RunE: func(cmd *cobra.Command, _ []string) error {
		cfg, err := LoadConfig()
		if err != nil {
			return err
		}
		inShell := ""
		if os.Getenv("SERVERA_TOKEN") != "" {
			inShell = "\nSERVERA_TOKEN is set in this shell: remove it there."
		}
		cl, err := NewClient(&Config{signIn: cfg.saved})
		if err != nil {
			fmt.Println("You are not signed in." + inShell)
			return nil
		}
		said := "Signed out. The token still works, as you asked; revoke it with `servera token revoke` or in the dashboard."
		if !keep {
			said = "Signed out, and the token revoked."
			var ae *APIError
			if err := revokeOwnToken(cmd.Context(), cl); errors.As(err, &ae) && ae.Status == http.StatusUnauthorized {
				said = "Signed out. The token had stopped working before."
			} else if err != nil {
				said = fmt.Sprintf("Signed out here. The token could not be revoked (%v): revoke it in the dashboard, under Settings → You → Agents and Tokens.", err)
			}
		}
		cfg.saved.Token = ""
		if err := cfg.Save(); err != nil {
			return err
		}
		fmt.Println(said + inShell)
		return nil
	}}
	c.Flags().BoolVar(&keep, "keep-token", false, "Only forget the token locally")
	return c
}

func revokeOwnToken(ctx context.Context, cl *Client) error {
	var cur struct {
		ID string `json:"id"`
	}
	if err := cl.Do(ctx, http.MethodGet, "/tokens/current", nil, &cur); err != nil {
		return err
	}
	return cl.Do(ctx, http.MethodDelete, "/tokens/"+cur.ID, nil, nil)
}

func whoamiCmd() *cobra.Command {
	var asJSON bool
	c := &cobra.Command{Use: "whoami", Short: "Show the signed-in user", RunE: func(cmd *cobra.Command, _ []string) error {
		cfg, err := LoadConfig()
		if err != nil {
			return err
		}
		cl, err := NewClient(cfg)
		if err != nil {
			return err
		}
		me, err := whoami(cmd.Context(), cl)
		if err != nil {
			return err
		}
		if asJSON {
			return printJSON(me)
		}
		fmt.Printf("%s (%s) on %s\n", bold(me.User.Email), me.User.Name, cfg.URL)
		var cur struct {
			Role     string   `json:"role"`
			Projects []string `json:"projects"`
		}
		if cl.Do(cmd.Context(), http.MethodGet, "/tokens/current", nil, &cur) == nil && (cur.Role != "" || cur.Projects != nil) {
			scope := "all projects"
			if cur.Projects != nil {
				scope = words.Plural(len(cur.Projects), "project", "projects")
			}
			role := "with your own role"
			if cur.Role != "" {
				role = "at most as " + cur.Role
			}
			fmt.Printf("The token reaches %s, %s\n", scope, role)
		}
		return nil
	}}
	c.Flags().BoolVar(&asJSON, "json", false, "Output in JSON format")
	return c
}

func saveLink(cfg *Config, l Link) error {
	wd, _ := os.Getwd()
	cfg.Links[wd] = l
	return cfg.Save()
}

func initCmd() *cobra.Command {
	var name string
	var asJSON bool
	c := &cobra.Command{Use: "init", Aliases: []string{"new"}, Short: "Create a new project and link this directory to it", RunE: func(cmd *cobra.Command, _ []string) error {
		cfg, err := LoadConfig()
		if err != nil {
			return err
		}
		cl, err := NewClient(cfg)
		if err != nil {
			return err
		}
		if name == "" {
			wd, _ := os.Getwd()
			name = baseName(wd)
		}
		var res struct {
			Project     Project     `json:"project"`
			Environment Environment `json:"environment"`
		}
		if err := cl.Do(cmd.Context(), http.MethodPost, "/projects", map[string]string{"name": name}, &res); err != nil {
			return err
		}
		if err := saveLink(cfg, Link{ProjectID: res.Project.ID, ProjectName: res.Project.Name, EnvironmentID: res.Environment.ID, EnvironmentName: res.Environment.Name}); err != nil {
			return err
		}
		if asJSON {
			return printJSON(res)
		}
		fmt.Printf("Created project %s and linked it to this directory (%s)\n", bold(res.Project.Name), res.Environment.Name)
		return nil
	}}
	c.Flags().StringVarP(&name, "name", "n", "", "Project name (defaults to the directory name)")
	c.Flags().BoolVar(&asJSON, "json", false, "Output in JSON format")
	return c
}

func baseName(p string) string {
	parts := strings.Split(strings.TrimRight(p, "/"), "/")
	return parts[len(parts)-1]
}

func listProjects(cmd *cobra.Command, asJSON bool) error {
	cfg, err := LoadConfig()
	if err != nil {
		return err
	}
	cl, err := NewClient(cfg)
	if err != nil {
		return err
	}
	ps, err := cl.Projects(cmd.Context())
	if err != nil {
		return err
	}
	if asJSON {
		return printJSON(ps)
	}
	if forPeople() {
		ui()
		rows := [][]string{}
		for _, p := range ps {
			rows = append(rows, []string{tui.Title.Render(p.Name), fmt.Sprint(p.Services), tui.Subtle.Render(p.ID)})
		}
		show(tui.Header("Projects", hostOf(cl.URL), plural(len(ps), "project")))
		show(tui.Table([]string{"NAME", "SERVICES", "ID"}, rows))
		return nil
	}
	rows := [][]string{{"NAME", "SERVICES", "ID"}}
	for _, p := range ps {
		rows = append(rows, []string{p.Name, fmt.Sprint(p.Services), p.ID})
	}
	table(rows)
	return nil
}

func listCmd() *cobra.Command {
	var asJSON bool
	c := &cobra.Command{Use: "list", Aliases: []string{"ls"}, Short: "List all projects", RunE: func(cmd *cobra.Command, _ []string) error {
		return listProjects(cmd, asJSON)
	}}
	c.Flags().BoolVar(&asJSON, "json", false, "Output in JSON format")
	return c
}

func projectCmd() *cobra.Command {
	c := &cobra.Command{Use: "project", Aliases: []string{"projects"}, Short: "Manage projects"}
	var asJSON, yes bool
	list := &cobra.Command{Use: "list", Aliases: []string{"ls"}, Short: "List all projects", RunE: func(cmd *cobra.Command, _ []string) error {
		return listProjects(cmd, asJSON)
	}}
	list.Flags().BoolVar(&asJSON, "json", false, "Output in JSON format")
	var t targetFlags
	var skip bool
	del := &cobra.Command{Use: "delete [PROJECT]", Aliases: []string{"rm", "remove"}, Short: "Delete a project (databases get a final backup first)", Args: takes(0, 1, ""), RunE: func(cmd *cobra.Command, args []string) error {
		if err := named(&t.project, args); err != nil {
			return err
		}
		tg, err := resolve(cmd.Context(), t, false)
		if err != nil {
			return err
		}
		if err := confirm(fmt.Sprintf("Delete project %s and stop all its services?", tg.project.Name), yes); err != nil {
			return err
		}
		if err := deleteNamed(cmd.Context(), tg.client, "/projects/"+tg.project.ID, tg.project.Name, skip, "add --skip-final-backup"); err != nil {
			return err
		}
		fmt.Println("Deleted", tg.project.Name+putBackHint(cmd.Context(), tg.client, tg.project.ID, tg.project.Name))
		return nil
	}}
	addTargetFlags(del, &t, false)
	del.Flags().BoolVarP(&yes, "yes", "y", false, "Skip confirmation")
	skipBackup(del, &skip)
	c.AddCommand(list, linkCmd(), del)
	return c
}

func linkCmd() *cobra.Command {
	var t targetFlags
	var asJSON bool
	c := &cobra.Command{Use: "link", Short: "Link this directory to a project, environment and service", RunE: func(cmd *cobra.Command, _ []string) error {
		ctx := cmd.Context()
		cfg, err := LoadConfig()
		if err != nil {
			return err
		}
		cl, err := NewClient(cfg)
		if err != nil {
			return err
		}
		var p Project
		if t.project != "" {
			if p, err = cl.ResolveProject(ctx, t.project); err != nil {
				return err
			}
		} else {
			ps, err := cl.Projects(ctx)
			if err != nil {
				return err
			}
			names, counts := make([]string, len(ps)), make([]string, len(ps))
			for i, x := range ps {
				names[i], counts[i] = x.Name, plural(x.Services, "service")
			}
			i, err := chooseWith("Select a project", names, counts)
			if err != nil {
				return err
			}
			p = ps[i]
		}
		var env Environment
		if t.environment != "" {
			if env, err = cl.ResolveEnvironment(ctx, p.ID, t.environment); err != nil {
				return err
			}
		} else {
			envs, err := cl.Environments(ctx, p.ID)
			if err != nil {
				return err
			}
			names := make([]string, len(envs))
			for i, x := range envs {
				names[i] = x.Name
			}
			i, err := choose("Select an environment", names)
			if err != nil {
				return err
			}
			env = envs[i]
		}
		l := Link{ProjectID: p.ID, ProjectName: p.Name, EnvironmentID: env.ID, EnvironmentName: env.Name}
		if t.service != "" {
			s, err := cl.ResolveService(ctx, p.ID, env.ID, t.service)
			if err != nil {
				return err
			}
			l.ServiceID, l.ServiceName = s.Service.ID, s.Service.Name
		}
		if err := saveLink(cfg, l); err != nil {
			return err
		}
		if asJSON {
			return printJSON(l)
		}
		msg := fmt.Sprintf("Linked to %s (%s)", bold(p.Name), env.Name)
		if l.ServiceName != "" {
			msg += " service " + bold(l.ServiceName)
		}
		fmt.Println(msg)
		return nil
	}}
	addTargetFlags(c, &t, true)
	c.Flags().BoolVar(&asJSON, "json", false, "Output in JSON format")
	return c
}

func unlinkCmd() *cobra.Command {
	return &cobra.Command{Use: "unlink", Short: "Remove this directory's link", RunE: func(*cobra.Command, []string) error {
		cfg, err := LoadConfig()
		if err != nil {
			return err
		}
		wd, _ := os.Getwd()
		_, dir, ok := cfg.LinkFor(wd)
		if !ok {
			return errors.New("this directory is not linked")
		}
		delete(cfg.Links, dir)
		if err := cfg.Save(); err != nil {
			return err
		}
		fmt.Println("Unlinked", dir)
		return nil
	}}
}

func statusCmd() *cobra.Command {
	var t targetFlags
	var asJSON bool
	c := &cobra.Command{Use: "status", Short: "Show the linked project's services, and everything that needs you", RunE: func(cmd *cobra.Command, _ []string) (err error) {
		ctx := cmd.Context()
		tg, err := resolve(ctx, t, false)
		if errors.Is(err, errNotLinked) && t.environment == "" {
			return installationStatus(ctx, asJSON)
		}
		if err != nil {
			return err
		}
		svcs, err := tg.client.Canvas(ctx, tg.project.ID, tg.env.ID)
		if err != nil {
			return err
		}
		needs, unread := tg.client.Needs(ctx)
		if errors.Is(unread, errNoList) {
			unread = nil // an older Servera: its services are all there is to say
		}
		if asJSON {
			out := map[string]any{"project": tg.project, "environment": tg.env, "services": svcs, "needs": needs}
			if unread != nil {
				out["needsError"] = unread.Error()
			}
			if err := printJSON(out); err != nil {
				return err
			}
			return unread
		}
		// The services are read; the list is not. It is said, and the command fails.
		defer func() {
			if err == nil {
				err = unread
			}
		}()
		// Which server each service runs on: a person's Mac or a machine behind a router matters now.
		servers := map[string]string{}
		var ns []struct{ ID, Name string }
		if tg.client.Do(ctx, http.MethodGet, "/nodes", nil, &ns) == nil && len(ns) > 1 {
			for _, n := range ns {
				servers[n.ID] = n.Name
			}
		}
		server := func(s CanvasService) string {
			if s.Deployment == nil {
				return ""
			}
			return servers[s.Deployment.NodeID]
		}
		domain := func(s CanvasService) string {
			if len(s.Domains) == 0 {
				return ""
			}
			return s.Domains[0].Hostname
		}
		if forPeople() {
			ui()
			head := []string{"SERVICE", "STATE"}
			if len(servers) > 0 {
				head = append(head, "SERVER")
			}
			head = append(head, "DOMAIN", "CPU", "MEMORY")
			rows := [][]string{}
			for _, s := range svcs {
				row := []string{tui.Title.Render(s.Service.Name), tui.Word(s.word())}
				if len(servers) > 0 {
					row = append(row, tui.Muted.Render(server(s)))
				}
				dom := ""
				if d := domain(s); d != "" {
					dom = tui.Link.Render(d)
				}
				row = append(row, dom, words.Percent(s.CPU), words.Bytes(s.MemoryMB*(1<<20)))
				rows = append(rows, row)
			}
			show(tui.Header(tg.project.Name, tg.env.Name, hostOf(tg.client.URL)))
			if len(rows) == 0 {
				show(tui.Note("No services yet:", "servera up"))
			} else {
				show(tui.Table(head, rows))
			}
			if needs != nil {
				show("\n" + needsScreen(needs, tg.project.ID, time.Now()))
			}
			return nil
		}
		fmt.Printf("Project: %s\nEnvironment: %s\n\n", tg.project.Name, tg.env.Name)
		head := []string{"SERVICE", "STATE"}
		if len(servers) > 0 {
			head = append(head, "SERVER")
		}
		rows := [][]string{append(head, "DOMAIN", "CPU", "MEMORY")}
		for _, s := range svcs {
			row := []string{s.Service.Name, s.word().Label}
			if len(servers) > 0 {
				row = append(row, server(s))
			}
			rows = append(rows, append(row, domain(s), words.Percent(s.CPU), words.Bytes(s.MemoryMB*(1<<20))))
		}
		table(rows)
		if needs != nil {
			fmt.Print("\n" + needsText(needs, tg.project.ID, time.Now()))
		}
		return nil
	}}
	addTargetFlags(c, &t, false)
	c.Flags().BoolVar(&asJSON, "json", false, "Output in JSON format")
	return c
}

// installationStatus is `servera status` where no project is linked: the one list, on its own.
func installationStatus(ctx context.Context, asJSON bool) error {
	cl, err := apiClient()
	if err != nil {
		return err
	}
	needs, err := cl.Needs(ctx)
	switch {
	case errors.Is(err, errNoList):
		return errNotLinked
	case err != nil:
		return err
	case asJSON:
		return printJSON(map[string]any{"needs": needs})
	case forPeople():
		ui()
		show(tui.Header("Servera", hostOf(cl.URL)))
		show(needsScreen(needs, "", time.Now()))
	default:
		fmt.Print(needsText(needs, "", time.Now()))
	}
	return nil
}

// word is the service's state in words. A server from before the state sends a deployment's status.
func (s CanvasService) word() words.Word {
	if s.State.Is == "" {
		is, doing := "none", ""
		if s.Deployment != nil {
			switch d := s.Deployment.Status; d {
			case "active":
				is = "online"
			case "failed", "crashed":
				is = "down"
			case "removed":
				is = "stopped"
			default:
				doing = d
			}
		}
		return words.Service(is, doing, false, false)
	}
	return words.Service(s.State.Is, s.State.Doing, s.State.LastFailed, s.State.LastHeld)
}

// elsewhere counts the rows of other projects: in a linked directory they are named, not listed.
func (n *Needs) elsewhere(project string) (here func(Need) bool, others string) {
	here = func(r Need) bool { return project == "" || r.ProjectID == "" || r.ProjectID == project }
	count := 0
	for _, r := range n.Rows {
		if !here(r) && (r.Rank == "broken" || r.Rank == "waiting") { // as the headline counts
			count++
		}
	}
	if count == 0 {
		return here, ""
	}
	return here, words.Count(count) + " in other projects"
}

// needsScreen draws the one list (ADR 0101): what needs someone, or else what was checked. Rows keep
// their number in the whole list, which `servera open` takes.
func needsScreen(n *Needs, project string, now time.Time) string {
	out := []string{tui.Word(words.Needs(n.State, n.Count))}
	tone := map[string]string{"broken": "danger", "waiting": "warning"}
	here, others := n.elsewhere(project)
	first := 0
	for i, r := range n.Rows {
		if !here(r) {
			continue
		}
		if first == 0 {
			first = i + 1
		}
		facts := []string{}
		if r.Where != "" {
			facts = append(facts, r.Where)
		}
		facts = append(facts, words.Ago(r.Since, now))
		at := fmt.Sprintf("%*d  ", len(fmt.Sprint(len(n.Rows))), i+1)
		out = append(out, "", tui.Subtle.Render(at)+tui.Word(words.Word{Label: r.Title, Tone: tone[r.Rank]})+"  "+tui.Muted.Render(strings.Join(facts, " · ")))
		if r.Detail != "" {
			out = append(out, strings.Repeat(" ", len(at)+2)+tui.Muted.Render(r.Detail))
		}
	}
	if others != "" {
		out = append(out, "", tui.Muted.Render(others))
	}
	if first > 0 {
		out = append(out, "", tui.Note("Open one where it is fixed:", fmt.Sprintf("servera open %d", first)))
	}
	if n.Count == 0 && len(n.Facts) > 0 {
		out = append(out, "")
		for _, f := range n.Facts {
			mark := tui.Success.Render("✓")
			if !f.Fresh {
				mark = tui.Muted.Render("?")
			}
			out = append(out, mark+" "+tui.Text.Render(f.Text)+"  "+tui.Muted.Render(words.Ago(f.At, now)))
		}
	}
	return strings.Join(out, "\n")
}

// needsText is the same for a script or an agent reading the command's output.
func needsText(n *Needs, project string, now time.Time) string {
	here, others := n.elsewhere(project)
	out := words.Needs(n.State, n.Count).Label + "\n"
	for _, r := range n.Rows {
		if !here(r) {
			continue
		}
		out += fmt.Sprintf("- [%s] %s", r.Rank, r.Title)
		if r.Where != "" {
			out += " (" + r.Where + ")"
		}
		out += ", " + words.Ago(r.Since, now) + "\n"
		if r.Detail != "" {
			out += "  " + r.Detail + "\n"
		}
		out += "  " + r.Action.Label + ": " + r.Action.URL + "\n"
	}
	if others != "" {
		out += others + "\n"
	}
	if len(n.Rows) > 0 {
		return out // what is well is not worth a line beside what is not
	}
	for _, f := range n.Facts {
		old := ""
		if !f.Fresh {
			old = " (checked " + words.Ago(f.At, now) + ")"
		}
		out += "- " + f.Text + old + "\n"
	}
	return out
}

func openCmd() *cobra.Command {
	var t targetFlags
	var printOnly bool
	c := &cobra.Command{Use: "open [number]", Short: "Open the project, a service or a row of `servera status` in the dashboard", Args: takes(0, 1, ""),
		Example: "  servera open      # the linked project\n  servera open -s api\n  servera open 2    # where the second thing that needs you is fixed",
		RunE: func(cmd *cobra.Command, args []string) error {
			u, err := pageToOpen(cmd.Context(), t, args)
			if err != nil {
				return err
			}
			if printOnly || !isTTY(os.Stdout) {
				fmt.Println(u)
				return nil
			}
			openBrowser(u)
			return nil
		}}
	addTargetFlags(c, &t, true)
	c.Flags().BoolVar(&printOnly, "print", false, "Print the URL instead of opening it")
	return c
}

func pageToOpen(ctx context.Context, t targetFlags, args []string) (string, error) {
	if len(args) == 0 {
		tg, err := resolve(ctx, t, t.service != "")
		if err != nil {
			return "", err
		}
		at := url.Values{}
		if t.environment != "" || t.service != "" {
			at.Set("env", tg.env.ID)
		}
		if tg.service != nil {
			at.Set("service", tg.service.Service.ID)
		}
		u := tg.cfg.URL + "/projects/" + tg.project.ID
		if len(at) > 0 {
			u += "?" + at.Encode()
		}
		return u, nil
	}
	cl, err := apiClient()
	if err != nil {
		return "", err
	}
	needs, err := cl.Needs(ctx)
	if err != nil {
		return "", err
	}
	if len(needs.Rows) == 0 {
		if needs.State == "unknown" {
			return "", errors.New("it cannot be checked now whether something needs you")
		}
		return "", errors.New("nothing needs you")
	}
	n, err := strconv.Atoi(args[0])
	if err != nil || n < 1 || n > len(needs.Rows) {
		return "", fmt.Errorf("give a number from 1 to %d, as `servera status` lists them", len(needs.Rows))
	}
	return needs.Rows[n-1].Action.URL, nil
}

func docsCmd() *cobra.Command {
	return &cobra.Command{Use: "docs", Short: "Open the Servera documentation", Run: func(*cobra.Command, []string) {
		u := "https://github.com/servera-build/servera/tree/main/docs"
		if isTTY(os.Stdout) {
			openBrowser(u)
		}
		fmt.Println(u)
	}}
}
