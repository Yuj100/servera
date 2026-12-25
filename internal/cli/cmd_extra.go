package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/servera-build/servera/internal/cli/tui"
	"github.com/servera-build/servera/internal/compose"
	"github.com/servera-build/servera/internal/model"
	"github.com/servera-build/servera/internal/words"
)

// Commands that complete the Railway CLI surface: delete, cron list, templates search,
// domain status, postgres pitr status, api and mcp install.

func deleteCmd() *cobra.Command {
	c := projectCmd()
	for _, sc := range c.Commands() {
		if sc.Name() == "delete" {
			c.RemoveCommand(sc)
			sc.Use, sc.Short = "delete [PROJECT]", "Delete the linked (or given) project; databases get a final backup first"
			sc.Aliases = nil
			return sc
		}
	}
	panic("project delete command missing")
}

func cronListCmd() *cobra.Command {
	var t targetFlags
	var asJSON bool
	c := &cobra.Command{Use: "list", Aliases: []string{"ls"}, Short: "List cron services and their schedules", RunE: func(cmd *cobra.Command, _ []string) error {
		tg, err := resolve(cmd.Context(), t, false)
		if err != nil {
			return err
		}
		var canvas struct {
			Services []struct {
				Service    Service     `json:"service"`
				Deployment *Deployment `json:"deployment"`
				Config     struct {
					Source struct {
						Type    string `json:"type"`
						Request struct {
							Method string `json:"method"`
							URL    string `json:"url"`
						} `json:"request"`
					} `json:"source"`
					Deploy struct {
						CronSchedule string   `json:"cronSchedule"`
						StartCommand string   `json:"startCommand"`
						StartArgs    []string `json:"startArgs"`
					} `json:"deploy"`
				} `json:"config"`
			} `json:"services"`
		}
		if err := tg.client.Do(cmd.Context(), http.MethodGet, "/projects/"+tg.project.ID+"/canvas"+tg.envQ(), nil, &canvas); err != nil {
			return err
		}
		type row struct {
			Service  string `json:"service"`
			Schedule string `json:"schedule"`
			Command  string `json:"command"`
			Status   string `json:"status"`
		}
		out := []row{}
		for _, s := range canvas.Services {
			if s.Config.Deploy.CronSchedule == "" {
				continue
			}
			st := "not deployed"
			if s.Deployment != nil {
				st = s.Deployment.Status
			}
			does := firstNonEmpty(s.Config.Deploy.StartCommand, compose.ShellJoin(s.Config.Deploy.StartArgs))
			if src := s.Config.Source; src.Type == model.SourceHTTP {
				does = firstNonEmpty(src.Request.Method, "GET") + " " + openURL(src.Request.URL)
			}
			out = append(out, row{s.Service.Name, s.Config.Deploy.CronSchedule, does, st})
		}
		if asJSON {
			return printJSON(out)
		}
		rows := [][]string{{dim("SERVICE"), dim("SCHEDULE (UTC)"), dim("COMMAND"), dim("LAST RUN")}}
		for _, r := range out {
			rows = append(rows, []string{r.Service, r.Schedule, words.Cut(r.Command, 50), stateWord(r.Status)})
		}
		listed(rows, "No cron services in "+tg.env.Name)
		return nil
	}}
	addTargetFlags(c, &t, false)
	c.Flags().BoolVar(&asJSON, "json", false, "Output in JSON format")
	return c
}

// openURL is a request's URL without what may be a secret in it: its query, and a user with a password.
// It is cut as text, as ${{NAME}} in it keeps it from being read as a URL.
func openURL(raw string) string {
	raw, _, _ = strings.Cut(raw, "#")
	raw, _, _ = strings.Cut(raw, "?")
	scheme, rest, ok := strings.Cut(raw, "://")
	if !ok {
		scheme, rest = "", raw
	} else {
		scheme += "://"
	}
	host, path, _ := strings.Cut(rest, "/")
	if at := strings.LastIndex(host, "@"); at >= 0 {
		rest = strings.TrimSuffix(host[at+1:]+"/"+path, "/")
	}
	return scheme + rest
}

func domainStatusCmd() *cobra.Command {
	var t targetFlags
	var asJSON bool
	c := &cobra.Command{Use: "status DOMAIN", Short: "Check DNS and certificate status of a domain", Args: which("servera domain list"), RunE: func(cmd *cobra.Command, args []string) error {
		res, err := domainStatusCheck(cmd.Context(), t, args[0])
		if err != nil {
			return err
		}
		if asJSON {
			return printJSON(res)
		}
		printDomainStatus(res)
		return nil
	}}
	addTargetFlags(c, &t, true)
	c.Flags().BoolVar(&asJSON, "json", false, "Output in JSON format")
	return c
}

func pitrStatusCmd() *cobra.Command {
	var t targetFlags
	var asJSON bool
	c := &cobra.Command{Use: "status", Short: "Show whether point-in-time recovery is on and how far back it reaches", RunE: func(cmd *cobra.Command, _ []string) error {
		tg, err := resolve(cmd.Context(), t, true)
		if err != nil {
			return err
		}
		var out map[string]any
		if err := tg.client.Do(cmd.Context(), http.MethodGet, "/services/"+tg.service.Service.ID+"/recovery"+tg.envQ(), nil, &out); err != nil {
			return err
		}
		if asJSON {
			return printJSON(out)
		}
		fmt.Print(recoveryText(out, time.Local))
		return nil
	}}
	addTargetFlags(c, &t, true)
	c.Flags().BoolVar(&asJSON, "json", false, "Output in JSON format")
	return c
}

// recoveryText is what `servera postgres pitr status` says of the server's answer.
func recoveryText(r map[string]any, zone *time.Location) string {
	at := func(v any) (string, bool) {
		s, _ := v.(string)
		t, err := time.Parse(time.RFC3339, s)
		return t.In(zone).Format("2 Jan 15:04"), err == nil
	}
	state := "off"
	if r["pitr"] == true {
		state = "on"
		if from, ok := at(r["earliest"]); ok {
			state += ", back to " + from
		} else {
			state += ", from its first full copy"
		}
	}
	away := "no"
	if r["offsite"] == true {
		away = "yes"
	}
	out := "Point-in-time recovery: " + state + "\nCopies elsewhere: " + away + "\n"
	if w, _ := r["walShipping"].(map[string]any); w != nil && r["pitr"] == true {
		if e, _ := w["lastError"].(string); e != "" {
			out += "The last changes were not copied: " + words.Why(e).String() + "\n"
		}
	}
	return out
}

// apiCmd calls the Servera REST API directly (the counterpart of `railway api`).
func apiCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "api METHOD PATH [JSON_BODY]",
		Short: "Call the Servera API with your token, e.g. `servera api GET /projects`",
		Long:  "PATH is relative to /api/v1. Use - as JSON_BODY to read the body from stdin. The response is printed as returned.",
		Args:  takes(2, 3, "which method and path?"),
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := apiClient()
			if err != nil {
				return err
			}
			method := strings.ToUpper(args[0])
			path := "/" + strings.TrimPrefix(strings.TrimPrefix(args[1], "/api/v1"), "/")
			var in []byte
			ct := ""
			if len(args) == 3 {
				in, ct = []byte(args[2]), "application/json"
				if args[2] == "-" {
					if in, err = io.ReadAll(os.Stdin); err != nil {
						return err
					}
				}
				if !json.Valid(in) {
					return errors.New("JSON_BODY is not valid JSON")
				}
			}
			var resp *http.Response
			for {
				var body io.Reader
				if ct != "" {
					body = bytes.NewReader(in)
				}
				if resp, err = cl.req(cmd.Context(), method, path, body, ct); err != nil {
					return err
				}
				defer resp.Body.Close()
				held := heldFor(resp)
				if held == "" {
					break
				}
				if err := cl.waitForYes(cmd.Context(), held); err != nil {
					return err
				}
			}
			raw, _ := io.ReadAll(resp.Body)
			var pretty bytes.Buffer
			if json.Indent(&pretty, raw, "", "  ") == nil {
				raw = pretty.Bytes()
			}
			if len(raw) > 0 {
				fmt.Println(string(raw))
			}
			if resp.StatusCode >= 300 {
				return &exitError{code: 1}
			}
			return nil
		},
	}
	return c
}

// mcpInstallCmd registers `servera mcp` with AI coding agents.
func mcpInstallCmd() *cobra.Command {
	var agent string
	var project bool
	c := &cobra.Command{Use: "install", Short: "Add the Servera MCP server to an AI agent: Claude Code, Cursor, VS Code, Codex, Gemini CLI or Windsurf", RunE: func(cmd *cobra.Command, _ []string) error {
		self, err := os.Executable()
		if err != nil {
			self = "servera"
		}
		switch agent {
		case "claude", "claude-code":
			if _, err := exec.LookPath("claude"); err != nil {
				fmt.Printf("Claude Code is not on PATH. Run this once it is installed:\n\n  claude mcp add servera -- %s mcp\n", self)
				return nil
			}
			scope := "user"
			if project {
				scope = "project"
			}
			p := exec.CommandContext(cmd.Context(), "claude", "mcp", "add", "--scope", scope, "servera", "--", self, "mcp")
			p.Stdout, p.Stderr = os.Stdout, os.Stderr
			return p.Run()
		case "cursor", "vscode":
			file := filepath.Join(".cursor", "mcp.json")
			key := "mcpServers"
			if agent == "vscode" {
				file, key = filepath.Join(".vscode", "mcp.json"), "servers"
			}
			if !project {
				home, _ := os.UserHomeDir()
				if agent == "vscode" {
					fmt.Printf("For VS Code add this to .vscode/mcp.json (run with --project to write it here):\n\n")
					raw, _ := json.MarshalIndent(map[string]any{key: map[string]any{"servera": map[string]any{"command": self, "args": []string{"mcp"}}}}, "", "  ")
					fmt.Println(string(raw))
					return nil
				}
				file = filepath.Join(home, file)
			}
			return mergeMCPConfig(file, key, self)
		case "codex":
			// Codex reads TOML; the table is appended once.
			home, _ := os.UserHomeDir()
			file := filepath.Join(home, ".codex", "config.toml")
			if project {
				file = filepath.Join(".codex", "config.toml")
			}
			return appendCodexConfig(file, self)
		case "gemini":
			home, _ := os.UserHomeDir()
			file := filepath.Join(home, ".gemini", "settings.json")
			if project {
				file = filepath.Join(".gemini", "settings.json")
			}
			return mergeMCPConfig(file, "mcpServers", self)
		case "windsurf":
			home, _ := os.UserHomeDir()
			return mergeMCPConfig(filepath.Join(home, ".codeium", "windsurf", "mcp_config.json"), "mcpServers", self)
		}
		return fmt.Errorf("unknown agent %q (%s)", agent, strings.Join(mcpAgents, ", "))
	}}
	c.Flags().StringVar(&agent, "agent", "claude", strings.Join(mcpAgents, ", "))
	c.Flags().BoolVar(&project, "project", false, "Install for this project only instead of for your user")
	return c
}

// mcpAgents are the agents `servera mcp install --agent` knows.
var mcpAgents = []string{"claude", "cursor", "vscode", "codex", "gemini", "windsurf"}

// appendCodexConfig adds the server to Codex's config.toml unless it is there already.
func appendCodexConfig(file, self string) error {
	raw, _ := os.ReadFile(file)
	if strings.Contains(string(raw), "[mcp_servers.servera]") {
		fmt.Println("The servera MCP server is already in", file)
		return nil
	}
	block := fmt.Sprintf("\n[mcp_servers.servera]\ncommand = %q\nargs = [\"mcp\"]\n", self)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.WriteString(block); err != nil {
		return err
	}
	fmt.Println("Added the servera MCP server to", file)
	return nil
}

func mergeMCPConfig(file, key, self string) error {
	doc := map[string]any{}
	if raw, err := os.ReadFile(file); err == nil {
		if err := json.Unmarshal(raw, &doc); err != nil {
			return fmt.Errorf("%s is not valid JSON; add the server by hand", file)
		}
	}
	servers, _ := doc[key].(map[string]any)
	if servers == nil {
		servers = map[string]any{}
	}
	servers["servera"] = map[string]any{"command": self, "args": []string{"mcp"}}
	doc[key] = servers
	raw, _ := json.MarshalIndent(doc, "", "  ")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(file, append(raw, '\n'), 0o644); err != nil {
		return err
	}
	fmt.Println("Added the servera MCP server to", file)
	return nil
}

// ---- tcp-proxy --------------------------------------------------------------------------------

type tcpProxy struct {
	ID              string `json:"id"`
	ApplicationPort int    `json:"applicationPort"`
	PublicPort      int    `json:"publicPort"`
	Domain          string `json:"domain"`
	RequireTLS      bool   `json:"requireTls"`
	Protocol        string `json:"protocol"`
}

// tlsLabel says how a proxy treats TLS.
func (p tcpProxy) tlsLabel() string {
	switch {
	case p.Protocol == "":
		return "raw TCP"
	case p.RequireTLS:
		return "required"
	}
	return "optional"
}

func tcpProxyCmd() *cobra.Command {
	var t targetFlags
	var asJSON, yes bool
	var port int
	c := &cobra.Command{Use: "tcp-proxy", Aliases: []string{"tcp-proxies"}, Short: "Expose a service port on a public TCP port (databases, game servers…)"}
	list := &cobra.Command{Use: "list", Aliases: []string{"ls"}, Short: "List TCP proxies of the service", RunE: func(cmd *cobra.Command, _ []string) error {
		tg, err := resolve(cmd.Context(), t, true)
		if err != nil {
			return err
		}
		var ps []tcpProxy
		if err := tg.client.Do(cmd.Context(), http.MethodGet, "/services/"+tg.service.Service.ID+"/tcp-proxies"+tg.envQ(), nil, &ps); err != nil {
			return err
		}
		if asJSON {
			return printJSON(ps)
		}
		if len(ps) == 0 {
			fmt.Println("No TCP proxies. Create one with: servera tcp-proxy create --port <application port>")
			return nil
		}
		rows := [][]string{{dim("PUBLIC ADDRESS"), dim("→ PORT"), dim("TLS"), dim("ID")}}
		for _, p := range ps {
			rows = append(rows, []string{fmt.Sprintf("%s:%d", p.Domain, p.PublicPort), fmt.Sprint(p.ApplicationPort), p.tlsLabel(), p.ID})
		}
		table(rows)
		return nil
	}}
	create := &cobra.Command{Use: "create", Short: "Create a TCP proxy to a port of the service", RunE: func(cmd *cobra.Command, _ []string) error {
		tg, err := resolve(cmd.Context(), t, true)
		if err != nil {
			return err
		}
		var p tcpProxy
		if err := tg.client.Do(cmd.Context(), http.MethodPost, "/services/"+tg.service.Service.ID+"/tcp-proxies"+tg.envQ(), map[string]int{"applicationPort": port}, &p); err != nil {
			return err
		}
		if asJSON {
			return printJSON(p)
		}
		fmt.Printf("%s:%d → %s:%d\n", bold(p.Domain), p.PublicPort, tg.service.Service.Name, p.ApplicationPort)
		fmt.Println(dim("Services that use the public address pick it up on their next deploy."))
		return nil
	}}
	create.Flags().IntVar(&port, "port", 0, "Application port inside the service (default: the database's port)")
	del := &cobra.Command{Use: "delete [PUBLIC_PORT|ID]", Aliases: []string{"rm", "remove"}, Short: "Delete a TCP proxy", Args: takes(0, 1, ""),
		RunE: func(cmd *cobra.Command, args []string) error {
			tg, err := resolve(cmd.Context(), t, true)
			if err != nil {
				return err
			}
			var ps []tcpProxy
			if err := tg.client.Do(cmd.Context(), http.MethodGet, "/services/"+tg.service.Service.ID+"/tcp-proxies"+tg.envQ(), nil, &ps); err != nil {
				return err
			}
			for _, p := range ps {
				if len(args) == 0 && len(ps) == 1 || len(args) == 1 && (args[0] == p.ID || args[0] == fmt.Sprint(p.PublicPort)) {
					if err := confirm(fmt.Sprintf("Delete TCP proxy %s:%d? Clients using it lose access.", p.Domain, p.PublicPort), yes); err != nil {
						return err
					}
					return tg.client.Do(cmd.Context(), http.MethodDelete, "/tcp-proxies/"+p.ID, nil, nil)
				}
			}
			return errors.New("TCP proxy not found (pass its public port or ID)")
		}}
	del.Flags().BoolVarP(&yes, "yes", "y", false, "Skip confirmation")
	var requireTLS bool
	update := &cobra.Command{Use: "update [PUBLIC_PORT|ID] --require-tls=true|false", Short: "Require TLS on a database's TCP proxy, or let plaintext clients in", Args: takes(0, 1, ""),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !cmd.Flags().Changed("require-tls") {
				return errors.New("pass --require-tls=true or --require-tls=false")
			}
			tg, err := resolve(cmd.Context(), t, true)
			if err != nil {
				return err
			}
			var ps []tcpProxy
			if err := tg.client.Do(cmd.Context(), http.MethodGet, "/services/"+tg.service.Service.ID+"/tcp-proxies"+tg.envQ(), nil, &ps); err != nil {
				return err
			}
			for _, p := range ps {
				if len(args) == 0 && len(ps) == 1 || len(args) == 1 && (args[0] == p.ID || args[0] == fmt.Sprint(p.PublicPort)) {
					var out tcpProxy
					if err := tg.client.Do(cmd.Context(), http.MethodPatch, "/tcp-proxies/"+p.ID, map[string]bool{"requireTls": requireTLS}, &out); err != nil {
						return err
					}
					if asJSON {
						return printJSON(out)
					}
					fmt.Printf("%s:%d: TLS %s\n", bold(out.Domain), out.PublicPort, out.tlsLabel())
					return nil
				}
			}
			return errors.New("TCP proxy not found (pass its public port or ID)")
		}}
	update.Flags().BoolVar(&requireTLS, "require-tls", true, "Refuse clients that do not negotiate TLS")
	for _, sc := range []*cobra.Command{list, create, del, update} {
		addTargetFlags(sc, &t, true)
		sc.Flags().BoolVar(&asJSON, "json", false, "Output in JSON format")
	}
	c.AddCommand(list, create, update, del)
	return c
}

// printDomainStatus says what the installation found, then what this computer sees: a computer's
// own resolver can remember for an hour that a new name did not exist, and that is no fault of the
// domain.
func printDomainStatus(res map[string]any) {
	str := func(v any) string {
		if v == nil {
			return ""
		}
		return fmt.Sprint(v)
	}
	domain, state, detail := str(res["domain"]), str(res["state"]), str(res["detail"])
	var records []string
	if rs, ok := res["records"].([]any); ok {
		for _, r := range rs {
			if m, ok := r.(map[string]any); ok {
				records = append(records, fmt.Sprintf("%v %v %v", m["type"], m["name"], m["value"]))
			}
		}
	}
	here := str(res["dns"])
	if a, ok := res["dns"].([]string); ok {
		here = strings.Join(a, ", ")
	}
	https := str(res["https"])
	if m, ok := res["https"].(map[string]any); ok {
		https = fmt.Sprintf("valid, from %v, until %v", m["issuer"], m["expires"])
	}
	lagging := state == "live" && strings.HasPrefix(here, "lookup failed")
	if forPeople() {
		ui()
		st := state
		if st == "" {
			st = "unknown"
		}
		if res["attached"] == false {
			show(tui.Header(domain, "not attached to this service"))
		} else {
			show(tui.Header(domain, "as the installation sees it"))
			show("  " + tui.Status(st) + "  " + tui.Muted.Render(detail))
			for _, r := range records {
				show("  " + tui.Subtle.Render("record ") + " " + r)
			}
		}
		show("\n" + tui.Title.Render("From this computer"))
		show("  " + tui.Subtle.Render("DNS    ") + " " + here)
		show("  " + tui.Subtle.Render("HTTPS  ") + " " + https)
		if lagging {
			show("\n" + tui.Note("This computer's DNS has not caught up: it may remember for up to an hour that the name did not exist.", ""))
		}
		return
	}
	fmt.Printf("domain:   %s\n", domain)
	if res["attached"] == false {
		fmt.Println("attached: no")
	} else {
		fmt.Printf("state:    %s\ndetail:   %s\n", state, detail)
		for _, r := range records {
			fmt.Printf("record:   %s\n", r)
		}
	}
	fmt.Printf("dns here: %s\nhttps here: %s\n", here, https)
	if lagging {
		fmt.Println("note:     this computer's DNS has not caught up; it may remember for up to an hour that the name did not exist")
	}
}
