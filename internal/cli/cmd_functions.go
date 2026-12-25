package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/servera-build/servera/internal/codebundle"
	"github.com/servera-build/servera/internal/words"
)

// Functions (ADR 0067): services whose source is a few files of code. `servera functions` makes
// one, pulls its files into a folder, pushes them back (and deploys), and sends it requests.

type functionCode struct {
	Runtime        string            `json:"runtime"`
	RuntimeVersion string            `json:"runtimeVersion"`
	Bundle         string            `json:"bundle"`
	Files          []codebundle.File `json:"files"`
}

type functionRuntime struct {
	Key      string `json:"key"`
	Name     string `json:"name"`
	Version  string `json:"version"`
	Entry    string `json:"entry"`
	Starters []struct {
		Key  string `json:"key"`
		Name string `json:"name"`
	} `json:"starters"`
}

// skipInFolder are what a function's folder holds that is not the function: installed packages,
// caches, editors' and Git's files.
var skipInFolder = []string{"node_modules", "__pycache__", ".venv", "venv", ".git", ".servera", "dist"}

// readFunctionDir reads a folder as a function's files.
func readFunctionDir(dir string) ([]codebundle.File, error) {
	var files []codebundle.File
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		if rel == "." {
			return nil
		}
		base := d.Name()
		if strings.HasPrefix(base, ".") || slices.Contains(skipInFolder, base) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		files = append(files, codebundle.File{Path: filepath.ToSlash(rel), Content: string(b)})
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := codebundle.Check(files); err != nil {
		return nil, fmt.Errorf("%s: %w", dir, err)
	}
	return files, nil
}

// writeFunctionDir writes a function's files into a folder.
func writeFunctionDir(dir string, files []codebundle.File) error {
	for _, f := range files {
		if err := codebundle.ValidPath(f.Path); err != nil {
			return err
		}
		p := filepath.Join(dir, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, []byte(f.Content), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func isFunction(s CanvasService) bool { return s.Config.Source.Type == "code" }

// besideJSON is where the words of a command go that streams its log: with --json, stdout has only JSON.
func besideJSON(asJSON bool) *os.File {
	if asJSON {
		return os.Stderr
	}
	return os.Stdout
}

func functionsCmd() *cobra.Command {
	var t targetFlags
	var asJSON, watch bool
	var dir, runtime, starter, method, data string
	var headers []string
	c := &cobra.Command{Use: "functions", Aliases: []string{"function", "fn"}, Short: "Functions: services whose source is a few files of code"}

	list := &cobra.Command{Use: "list", Aliases: []string{"ls"}, Short: "List the project's functions in the environment", RunE: func(cmd *cobra.Command, _ []string) error {
		tg, err := resolve(cmd.Context(), t, false)
		if err != nil {
			return err
		}
		svcs, err := tg.client.Canvas(cmd.Context(), tg.project.ID, tg.env.ID)
		if err != nil {
			return err
		}
		var fns []CanvasService
		for _, s := range svcs {
			if isFunction(s) {
				fns = append(fns, s)
			}
		}
		if asJSON {
			return printJSON(fns)
		}
		if len(fns) == 0 {
			fmt.Println("No functions. Make one with: servera functions new <name>")
			return nil
		}
		rows := [][]string{{dim("NAME"), dim("RUNTIME"), dim("RUNS"), dim("STATE")}}
		for _, s := range fns {
			runs := "on requests"
			switch {
			case s.Config.Deploy.CronSchedule != "":
				runs = "cron " + s.Config.Deploy.CronSchedule
			case s.Config.Source.Mode == "worker":
				runs = "always (worker)"
			}
			rows = append(rows, []string{s.Service.Name, s.Config.Source.Runtime, runs, inColor(s.word())})
		}
		table(rows)
		return nil
	}}

	newCmd := &cobra.Command{Use: "new NAME", Short: "Make a function from a runtime's starter, write its files here and deploy it", Args: takes(1, 1, "what should it be called?"),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			tg, err := resolve(ctx, t, false)
			if err != nil {
				return err
			}
			var rts []functionRuntime
			if err := tg.client.Do(ctx, http.MethodGet, "/functions/runtimes", nil, &rts); err != nil {
				return err
			}
			if !slices.ContainsFunc(rts, func(r functionRuntime) bool { return r.Key == runtime }) {
				keys := make([]string, len(rts))
				for i, r := range rts {
					keys[i] = r.Key
				}
				return fmt.Errorf("--runtime must be one of %s", strings.Join(keys, ", "))
			}
			target := dir
			if target == "" {
				target = args[0]
			}
			if entries, err := os.ReadDir(target); err == nil && len(entries) > 0 {
				return fmt.Errorf("%s is not empty: pass --dir with an empty or new folder", target)
			}
			var sv Service
			body := map[string]any{"name": args[0], "source": map[string]string{"type": "code", "runtime": runtime}, "starter": starter}
			if err := tg.client.Do(ctx, http.MethodPost, "/projects/"+tg.project.ID+"/services", body, &sv); err != nil {
				return err
			}
			var code functionCode
			if err := tg.client.Do(ctx, http.MethodGet, "/services/"+sv.ID+"/code"+tg.envQ(), nil, &code); err != nil {
				return err
			}
			if err := writeFunctionDir(target, code.Files); err != nil {
				return err
			}
			fmt.Fprintf(besideJSON(asJSON), "%s %s (%s), its files in %s\n", green("✔ Created function"), bold(sv.Name), runtime, target)
			var d Deployment
			if err := tg.client.Do(ctx, http.MethodPost, "/services/"+sv.ID+"/deployments"+tg.envQ(), nil, &d); err != nil {
				return err
			}
			last, err := followBuild(ctx, tg.client, d.ID, asJSON)
			if err != nil {
				return err
			}
			fmt.Fprintln(besideJSON(asJSON), dim("Change the files, then: servera functions push --service "+sv.Name+" --dir "+target))
			return deployOutcome(last)
		}}
	newCmd.Flags().StringVar(&runtime, "runtime", "bun", "bun, node, python, deno, go or php")
	newCmd.Flags().StringVar(&starter, "starter", "http", "What it starts as: http, webhook or cron")

	pull := &cobra.Command{Use: "pull", Short: "Write the function's files into a folder", RunE: func(cmd *cobra.Command, _ []string) error {
		tg, err := resolveFunction(cmd.Context(), t)
		if err != nil {
			return err
		}
		var code functionCode
		if err := tg.client.Do(cmd.Context(), http.MethodGet, "/services/"+tg.service.Service.ID+"/code"+tg.envQ(), nil, &code); err != nil {
			return err
		}
		target := firstNonEmpty(dir, ".")
		if err := writeFunctionDir(target, code.Files); err != nil {
			return err
		}
		fmt.Printf("%s %d file(s) of %s into %s\n", green("✔ Wrote"), len(code.Files), bold(tg.service.Service.Name), target)
		return nil
	}}

	push := &cobra.Command{Use: "push", Short: "Save a folder's files as the function's and deploy them (--watch: on every change)", RunE: func(cmd *cobra.Command, _ []string) error {
		ctx := cmd.Context()
		tg, err := resolveFunction(ctx, t)
		if err != nil {
			return err
		}
		src := firstNonEmpty(dir, ".")
		once := func(ctx context.Context) error {
			files, err := readFunctionDir(src)
			if err != nil {
				return err
			}
			var saved functionCode
			if err := tg.client.Do(ctx, http.MethodPut, "/services/"+tg.service.Service.ID+"/code"+tg.envQ(), map[string]any{"files": files}, &saved); err != nil {
				return err
			}
			var d Deployment
			if err := tg.client.Do(ctx, http.MethodPost, "/services/"+tg.service.Service.ID+"/deployments"+tg.envQ(), nil, &d); err != nil {
				return err
			}
			fmt.Fprintf(besideJSON(asJSON), "%s %d file(s) to %s\n", green("↑ Pushed"), len(files), bold(tg.service.Service.Name))
			last, err := followBuild(ctx, tg.client, d.ID, asJSON)
			if err != nil {
				return err
			}
			return deployOutcome(last)
		}
		if !watch {
			return once(ctx)
		}
		ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
		defer stop()
		last := ""
		for {
			// The folder's state: a change to any file's size or time pushes again, once it settles.
			if state := folderState(src); state != last {
				if last != "" {
					time.Sleep(300 * time.Millisecond)
				}
				last = folderState(src)
				if err := once(ctx); err != nil && ctx.Err() == nil {
					fmt.Fprintln(os.Stderr, red("✖ "+err.Error()))
				}
				fmt.Fprintln(besideJSON(asJSON), dim("Watching "+src+" for changes (Ctrl+C to stop)"))
			}
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(500 * time.Millisecond):
			}
		}
	}}
	push.Flags().BoolVarP(&watch, "watch", "w", false, "Push again whenever a file changes")

	invoke := &cobra.Command{Use: "invoke [PATH]", Short: "Send one request to the running function, without a domain, and print its answer", Args: takes(0, 1, ""),
		RunE: func(cmd *cobra.Command, args []string) error {
			tg, err := resolveFunction(cmd.Context(), t)
			if err != nil {
				return err
			}
			path := "/"
			if len(args) == 1 {
				path = "/" + strings.TrimPrefix(args[0], "/")
			}
			hs := map[string]string{}
			for _, h := range headers {
				k, v, ok := strings.Cut(h, ":")
				if !ok {
					return fmt.Errorf("-H %q: use Name: value", h)
				}
				hs[strings.TrimSpace(k)] = strings.TrimSpace(v)
			}
			m := strings.ToUpper(method)
			if m == "" {
				m = http.MethodGet
				if data != "" {
					m = http.MethodPost
				}
			}
			var ans struct {
				Status     int               `json:"status"`
				Headers    map[string]string `json:"headers"`
				Body       string            `json:"body"`
				Truncated  bool              `json:"truncated"`
				DurationMS int64             `json:"durationMs"`
			}
			req := map[string]any{"method": m, "path": path, "headers": hs, "body": data}
			if err := tg.client.Do(cmd.Context(), http.MethodPost, "/services/"+tg.service.Service.ID+"/invoke"+tg.envQ(), req, &ans); err != nil {
				return err
			}
			if asJSON {
				return printJSON(ans)
			}
			fmt.Fprintln(os.Stderr, dim(fmt.Sprintf("%d · %d ms", ans.Status, ans.DurationMS)))
			fmt.Print(ans.Body)
			if !strings.HasSuffix(ans.Body, "\n") {
				fmt.Println()
			}
			if ans.Status >= 400 {
				return errors.New("the function answered " + fmt.Sprint(ans.Status))
			}
			return nil
		}}
	invoke.Flags().StringVarP(&method, "request", "X", "", "HTTP method (default GET, or POST with --data)")
	invoke.Flags().StringVarP(&data, "data", "d", "", "Request body")
	invoke.Flags().StringArrayVarP(&headers, "header", "H", nil, "Request header, Name: value (repeatable)")

	for _, sub := range []*cobra.Command{list, newCmd, pull, push, invoke} {
		addTargetFlags(sub, &t, sub != list && sub != newCmd)
		sub.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
		if sub == newCmd || sub == pull || sub == push {
			sub.Flags().StringVar(&dir, "dir", "", "The function's folder (pull and push: the current one; new: one named after it)")
		}
		c.AddCommand(sub)
	}
	return c
}

// resolveFunction resolves the target service and checks it is a function.
func resolveFunction(ctx context.Context, t targetFlags) (*target, error) {
	tg, err := resolve(ctx, t, true)
	if err != nil {
		return nil, err
	}
	if !isFunction(*tg.service) {
		return nil, fmt.Errorf("%s is not a function: its source is not code", tg.service.Service.Name)
	}
	return tg, nil
}

// folderState is the names, sizes and times of a function's files, to notice a change.
func folderState(dir string) string {
	var b strings.Builder
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if path != dir && (strings.HasPrefix(d.Name(), ".") || slices.Contains(skipInFolder, d.Name())) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if info, err := d.Info(); err == nil && !d.IsDir() {
			fmt.Fprintf(&b, "%s %d %d\n", path, info.Size(), info.ModTime().UnixNano())
		}
		return nil
	})
	return b.String()
}

// deployOutcome turns a followed deployment's end into the command's result.
func deployOutcome(d *Deployment) error {
	switch d.Status {
	case "active", "":
		return nil
	default:
		return fmt.Errorf("the deployment ended %s: %s", d.Status, words.Why(d.StatusDetail))
	}
}

// registerFunctionTools adds the MCP tools for functions, under Railway's names where it has them.
func registerFunctionTools(s *mcp.Server) {
	type createIn struct {
		projectIn
		Name    string            `json:"name" jsonschema:"The function's service name"`
		Runtime string            `json:"runtime,omitempty" jsonschema:"bun (default), node, python, deno, go or php"`
		Starter string            `json:"starter,omitempty" jsonschema:"Without files: http (default), webhook or cron. One that starts as cron is deployed only in the environment asked for, or else the linked one"`
		Files   []codebundle.File `json:"files,omitempty" jsonschema:"The function's files; without them, the runtime's starter."`
		Repo    string            `json:"repo,omitempty" jsonschema:"Instead of files: a repository (owner/name or URL) whose folder holds them; a push deploys it again"`
		Branch  string            `json:"branch,omitempty" jsonschema:"With repo: its branch (default: the repository's)"`
		RootDir string            `json:"rootDir,omitempty" jsonschema:"With repo: the folder, such as functions/hello"`
	}
	tool(s, "create-function", "Create a function: a service whose source is a few files of code on Bun, Node, Python, Deno, Go or PHP, run without a build, and deploy it. An HTTP function default-exports { fetch(request) } (Bun, Node, Deno, from index.ts or main.ts), defines handler(request) or an ASGI/WSGI app (Python, main.py), Handle(w, r) (Go, main.go) or is index.php (PHP); a cron one exports scheduled() (Scheduled() in Go, scheduled.php in PHP). One that answers requests scales to zero.", func(ctx context.Context, in createIn) (any, error) {
		tg, err := resolve(ctx, in.flags(), false)
		if err != nil {
			return nil, err
		}
		src := map[string]any{"type": "code", "runtime": firstNonEmpty(in.Runtime, "bun")}
		if in.Repo != "" {
			src["repo"], src["branch"], src["rootDir"], src["autoDeploy"] = in.Repo, in.Branch, in.RootDir, true
		}
		body := map[string]any{"name": in.Name, "source": src, "starter": in.Starter, "files": in.Files, "deploy": true}
		return createService(ctx, tg, body)
	})

	tool(s, "get-function-source-code", "A function's files in an environment, with its runtime.", func(ctx context.Context, in serviceIn) (any, error) {
		tg, err := resolveFunction(ctx, in.flags())
		if err != nil {
			return nil, err
		}
		var code functionCode
		return code, tg.client.Do(ctx, http.MethodGet, "/services/"+tg.service.Service.ID+"/code"+tg.envQ(), nil, &code)
	}, readOnly)

	type updateIn struct {
		serviceIn
		Files  []codebundle.File `json:"files" jsonschema:"Every file of the function: a file left out is removed"`
		Deploy *bool             `json:"deploy,omitempty" jsonschema:"Deploy the new files at once (default true)"`
	}
	tool(s, "update-function-source-code", "Replace a function's files in an environment and deploy them.", func(ctx context.Context, in updateIn) (any, error) {
		tg, err := resolveFunction(ctx, in.flags())
		if err != nil {
			return nil, err
		}
		var saved functionCode
		if err := tg.client.Do(ctx, http.MethodPut, "/services/"+tg.service.Service.ID+"/code"+tg.envQ(), map[string]any{"files": in.Files}, &saved); err != nil {
			return nil, err
		}
		if in.Deploy != nil && !*in.Deploy {
			return saved, nil
		}
		var d Deployment
		if err := tg.client.Do(ctx, http.MethodPost, "/services/"+tg.service.Service.ID+"/deployments"+tg.envQ(), nil, &d); err != nil {
			return nil, err
		}
		return waitDeployment(ctx, tg.client, d.ID, waitLimit)
	})

	type invokeIn struct {
		serviceIn
		Method  string            `json:"method,omitempty" jsonschema:"GET by default"`
		Path    string            `json:"path,omitempty" jsonschema:"Starts with /, may carry a query"`
		Headers map[string]string `json:"headers,omitempty"`
		Body    string            `json:"body,omitempty"`
	}
	tool(s, "invoke-function", "Send one HTTP request to a running function, without a domain, and return its status, headers and body.", func(ctx context.Context, in invokeIn) (any, error) {
		tg, err := resolveFunction(ctx, in.flags())
		if err != nil {
			return nil, err
		}
		var out map[string]any
		req := map[string]any{"method": in.Method, "path": in.Path, "headers": in.Headers, "body": in.Body}
		return out, tg.client.Do(ctx, http.MethodPost, "/services/"+tg.service.Service.ID+"/invoke"+tg.envQ(), req, &out)
	})
}
