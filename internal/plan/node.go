package plan

import (
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type packageJSON struct {
	Name            string            `json:"name"`
	Main            string            `json:"main"`
	PackageManager  string            `json:"packageManager"`
	Scripts         map[string]string `json:"scripts"`
	Dependencies    map[string]string `json:"dependencies"`
	DevDependencies map[string]string `json:"devDependencies"`
	Workspaces      json.RawMessage   `json:"workspaces"`
	Prisma          struct {
		Schema string `json:"schema"`
	} `json:"prisma"`
}

func readPackage(t *Tree, dir string) *packageJSON {
	p := join(dir, "package.json")
	if !t.Has(p) {
		return nil
	}
	pkg := &packageJSON{}
	if t.JSON(p, pkg) != nil {
		// A field of another type is no reason to know nothing: read what is needed one by one.
		var raw map[string]json.RawMessage
		if t.JSON(p, &raw) != nil {
			return pkg
		}
		*pkg = packageJSON{Workspaces: raw["workspaces"]}
		for name, to := range map[string]any{"name": &pkg.Name, "main": &pkg.Main, "packageManager": &pkg.PackageManager,
			"scripts": &pkg.Scripts, "dependencies": &pkg.Dependencies, "devDependencies": &pkg.DevDependencies} {
			_ = json.Unmarshal(raw[name], to)
		}
	}
	return pkg
}

// has reports whether a package is depended on; a name that ends in "/" is a scope.
func (p *packageJSON) has(name string) bool {
	if !strings.HasSuffix(name, "/") {
		return p.Dependencies[name] != "" || p.DevDependencies[name] != ""
	}
	for _, m := range []map[string]string{p.Dependencies, p.DevDependencies} {
		for n := range m {
			if strings.HasPrefix(n, name) {
				return true
			}
		}
	}
	return false
}

var otherScript = regexp.MustCompile(`^(?:(?:npm|pnpm|yarn|bun)(?: run)?) ([\w:.-]+)$`)

// script is what a script does, past the scripts it is only another name for.
func (p *packageJSON) script(name string) string {
	s := strings.TrimSpace(p.Scripts[name])
	for range 3 {
		m := otherScript.FindStringSubmatch(s)
		if m == nil || p.Scripts[m[1]] == "" {
			break
		}
		s = strings.TrimSpace(p.Scripts[m[1]])
	}
	return s
}

// frameworks, the more telling ones first. out is where a build without a server leaves the pages.
var frameworks = []struct {
	dep, name string
	dev       int
	front     bool
	out       string
}{
	{"next", "Next.js", 3000, true, ""},
	{"nuxt", "Nuxt", 3000, true, ""},
	{"@remix-run/", "Remix", 5173, true, ""},
	{"@react-router/dev", "React Router", 5173, true, ""},
	{"@tanstack/react-start", "TanStack Start", 3000, true, ""},
	{"@sveltejs/kit", "SvelteKit", 5173, true, ""},
	{"astro", "Astro", 4321, true, "dist"},
	{"@nestjs/core", "NestJS", 3000, false, ""},
	{"@strapi/strapi", "Strapi", 1337, true, ""},
	{"@adonisjs/core", "AdonisJS", 3333, true, ""},
	{"@angular/core", "Angular", 4200, true, ""},
	{"gatsby", "Gatsby", 8000, true, "public"},
	{"@docusaurus/core", "Docusaurus", 3000, true, "build"},
	{"vitepress", "VitePress", 5173, true, ""},
	{"@11ty/eleventy", "Eleventy", 8080, true, "_site"},
	{"@vue/cli-service", "Vue", 8080, true, "dist"},
	{"react-scripts", "React", 3000, true, "build"},
	{"vite", "Vite", 5173, true, "dist"},
	{"parcel", "Parcel", 1234, true, "dist"},
}

// servers are what an app without pages of its own is written with.
var servers = []struct {
	dep, name string
	answers   bool
}{
	{"express", "Express", true}, {"fastify", "Fastify", true}, {"hono", "Hono", true}, {"koa", "Koa", true},
	{"elysia", "Elysia", true}, {"@hapi/hapi", "Hapi", true}, {"@apollo/server", "Apollo", true}, {"socket.io", "Socket.IO", true}, {"ws", "Node.js", true},
	{"discord.js", "Discord bot", false}, {"telegraf", "Telegram bot", false}, {"grammy", "Telegram bot", false},
	{"node-telegram-bot-api", "Telegram bot", false}, {"@slack/bolt", "Slack bot", true},
}

// nodeDrivers are the packages that talk to a database.
var nodeDrivers = []struct{ dep, kind string }{
	{"pg", Postgres}, {"postgres", Postgres}, {"pg-promise", Postgres}, {"@prisma/adapter-pg", Postgres},
	{"mysql2", MySQL}, {"mysql", MySQL}, {"mariadb", MariaDB},
	{"mongoose", Mongo}, {"mongodb", Mongo}, {"@typegoose/typegoose", Mongo},
	{"redis", Redis}, {"ioredis", Redis}, {"bullmq", Redis}, {"bull", Redis}, {"bee-queue", Redis},
	{"better-sqlite3", sqlite}, {"sqlite3", sqlite}, {"@libsql/client", foreign},
}

var (
	// devServer is a start script that is for writing the app: it serves unbuilt sources, slowly, and
	// often to this computer only.
	devServer = regexp.MustCompile(`(?:^|&&|\s)(?:vite(?:\s+(?:dev|serve|--\S+.*))?|vue-cli-service serve.*|react-scripts start|craco start|ng serve.*|astro dev.*|gatsby develop.*|docusaurus start.*|vitepress dev.*|eleventy\s.*--serve.*|(?:webpack-dev-server|webpack serve).*|parcel(?:\s+(?:serve\s+)?\S+\.html)?.*|next dev.*|nuxt dev.*|nuxi dev.*)$`)
	// previewServer shows a build of a site on this computer.
	previewServer = regexp.MustCompile(`(?:^|&&|\s)(?:vite preview|astro preview|serve\s+(?:-s\s+)?\S+|http-server|gatsby serve|docusaurus serve|vitepress preview|sirv\s)`)
	runsOthers    = regexp.MustCompile(`\b(?:concurrently|npm-run-all|run-p|turbo|nx|lerna|docker[ -]compose|foreman|honcho|pm2|make)\b|--(?:filter|workspace)|-r\s+(?:run|dev|start)`)
	devPort       = regexp.MustCompile(`(?:-p|--port|PORT=)[ =]?(\d{2,5})`)
	outDirRe      = regexp.MustCompile(`outDir:\s*['"]([^'"]+)['"]`)
)

// packageManager is the program a folder's lock file belongs to.
func packageManager(t *Tree, dir string, pkg *packageJSON) string {
	switch {
	case t.First(dir, "bun.lock", "bun.lockb") != "", strings.HasPrefix(pkg.PackageManager, "bun@"):
		return "bun"
	case t.First(dir, "pnpm-lock.yaml", "pnpm-workspace.yaml") != "", strings.HasPrefix(pkg.PackageManager, "pnpm@"):
		return "pnpm"
	case t.Has(join(dir, "yarn.lock")), strings.HasPrefix(pkg.PackageManager, "yarn@"):
		return "yarn"
	}
	return "npm"
}

// runner runs a program of the installed packages.
func runner(pm string) string {
	return map[string]string{"bun": "bunx", "pnpm": "pnpm exec", "yarn": "yarn"}[pm] + map[bool]string{true: "npx"}[pm == "npm"]
}

// nodeApp reads a package.json as an app; nil when nothing in it can be started or served.
func nodeApp(t *Tree, dir string, pkg *packageJSON) *App {
	a := &App{Dir: dir, RootDir: dir, Builder: "railpack", Stack: "Node.js", Answers: true}
	pm := packageManager(t, dir, pkg)
	for _, name := range []string{"start", "build"} {
		if s := pkg.script(name); s != "" {
			pkg.Scripts[name] = s
		}
	}
	start, build := pkg.Scripts["start"], pkg.Scripts["build"]
	a.helper = runsOthers.MatchString(start) || start == "" && runsOthers.MatchString(pkg.Scripts["dev"]+" "+build)
	config := configText(t, dir)

	known := false
	for _, f := range frameworks {
		if !pkg.has(f.dep) {
			continue
		}
		if f.dep == "vite" && t.First(dir, "index.html") == "" && f.name == "Vite" && !strings.Contains(config, "root:") && !strings.Contains(build, "vite") {
			break // vite only runs the tests here
		}
		// A start script of its own beside a bundler is the server that serves what it bundled.
		if f.out != "" && start != "" && !devServer.MatchString(start) && !previewServer.MatchString(start) {
			break
		}
		known = true
		a.Stack, a.front, a.dev = f.name, f.front, f.dev
		a.pages(t, dir, pkg, pm, config, f.out)
		break
	}
	if !known {
		for _, s := range servers {
			if pkg.has(s.dep) {
				a.Stack, a.Answers, known = s.name, s.answers, true
				break
			}
		}
		if pm == "bun" && a.Stack == "Node.js" {
			a.Stack = "Bun"
		}
		a.server(t, dir, pkg, pm)
	}
	if m := devPort.FindStringSubmatch(pkg.Scripts["dev"] + " " + start); m != nil {
		a.dev, _ = strconv.Atoi(m[1])
	}
	for _, d := range nodeDrivers {
		if pkg.Dependencies[d.dep] != "" && !slices.Contains(a.kinds, d.kind) {
			a.kinds = append(a.kinds, d.kind)
		}
	}
	a.run = pm + " run start"
	a.authSecrets(pkg)
	a.migrate(t, dir, pkg, pm)
	return a
}

// configText is what the frameworks' own settings files say.
func configText(t *Tree, dir string) string {
	var b strings.Builder
	for _, n := range t.In(dir) {
		if strings.Contains(n, ".config.") || n == "angular.json" {
			b.WriteString(t.Text(join(dir, n)) + "\n")
		}
	}
	return b.String()
}

// pages settles how a framework's site is served: by its own server, or as the files its build
// leaves behind.
func (a *App) pages(t *Tree, dir string, pkg *packageJSON, pm, config, out string) {
	start := pkg.Scripts["start"]
	run := runner(pm) + " "
	files := func(out string) { a.Env = map[string]string{"RAILPACK_SPA_OUTPUT_DIR": strings.TrimPrefix(out, "./")} }
	if m := outDirRe.FindStringSubmatch(config); m != nil && out != "" {
		out = m[1]
	}
	switch a.Stack {
	case "Next.js":
		switch {
		case regexp.MustCompile(`output:\s*['"]export['"]`).MatchString(config):
			files("out")
		case start == "" || devServer.MatchString(start):
			a.Start = run + "next start"
		}
	case "Nuxt":
		if devServer.MatchString(start) {
			a.Start = "node .output/server/index.mjs"
		}
	case "Remix", "React Router":
		switch {
		case regexp.MustCompile(`ssr:\s*false`).MatchString(config):
			files("build/client")
		case start == "" && pkg.has("@react-router/serve"):
			a.Start = run + "react-router-serve ./build/server/index.js"
		case start == "" && pkg.has("@remix-run/serve"):
			a.Start = run + "remix-serve ./build/server/index.js"
		}
	case "SvelteKit":
		switch {
		case pkg.has("@sveltejs/adapter-static"):
			files("build")
		case pkg.has("@sveltejs/adapter-node") && start == "":
			a.Start = "node build"
		case start == "" && !pkg.has("@sveltejs/adapter-auto"):
			a.AskStart = true
		}
	case "Astro":
		switch {
		case pkg.has("@astrojs/node"):
			if start == "" || devServer.MatchString(start) || previewServer.MatchString(start) {
				a.Start = "HOST=0.0.0.0 node ./dist/server/entry.mjs"
			}
		case regexp.MustCompile(`output:\s*['"]server['"]`).MatchString(config):
			a.AskStart = start == ""
		default:
			files(out)
		}
	case "NestJS":
		a.Answers = true
		if pkg.Scripts["start:prod"] != "" {
			a.Start = pm + " run start:prod"
		}
	case "Strapi", "AdonisJS", "TanStack Start":
	case "Angular": // the builder reads angular.json for the folder
		if start != "" && start != "ng serve" && devServer.MatchString(start) {
			files(angularOut(t, dir, pkg.Name))
		}
	case "VitePress":
		for _, d := range []string{"", "docs"} {
			if t.HasDir(join(join(dir, d), ".vitepress")) {
				files(join(d, ".vitepress/dist"))
			}
		}
	default:
		files(out)
	}
	if len(a.Env) > 0 && pkg.Scripts["build"] == "" {
		a.BuildCommand = map[string]string{"Vite": run + "vite build", "Astro": run + "astro build", "React": run + "react-scripts build", "Eleventy": run + "@11ty/eleventy",
			"Gatsby": run + "gatsby build", "Vue": run + "vue-cli-service build", "Next.js": run + "next build"}[a.Stack]
	}
}

func angularOut(t *Tree, dir, name string) string {
	var c struct {
		Projects map[string]json.RawMessage `json:"projects"`
	}
	if t.JSON(join(dir, "angular.json"), &c) == nil {
		for n := range c.Projects {
			name = n
		}
	}
	return "dist/" + name + "/browser"
}

// entries are where a server without a start script usually begins.
var entries = []string{"index", "server", "app", "main", "bot", "src/index", "src/server", "src/app", "src/main", "src/bot"}

// server finds how an app without a framework's own command starts.
func (a *App) server(t *Tree, dir string, pkg *packageJSON, pm string) {
	if s := pkg.Scripts["start"]; s != "" {
		return
	}
	if pkg.Main != "" && t.Has(join(dir, pkg.Main)) || t.First(dir, "index.js", "index.ts") != "" {
		if pkg.Main == "" || t.Has(join(dir, pkg.Main)) {
			return // the builder starts these by itself
		}
	}
	for _, e := range entries {
		for _, ext := range []string{".js", ".mjs", ".cjs", ".ts", ".mts"} {
			file := e + ext
			if !t.Has(join(dir, file)) {
				continue
			}
			if a.Stack == "Node.js" && !runsSomething.MatchString(t.Text(join(dir, file))) {
				continue // it only gives things to other code
			}
			switch {
			case pm == "bun":
				a.Start = "bun " + file
			case !strings.HasSuffix(ext, "ts"):
				a.Start = "node " + file
			case pkg.has("tsx"):
				a.Start = runner(pm) + " tsx " + file
			case pkg.has("ts-node"):
				a.Start = runner(pm) + " ts-node " + file
			case pkg.Scripts["build"] != "" && t.Has(join(dir, "tsconfig.json")):
				a.Start = "node " + compiled(t, dir, file)
			default:
				a.Start = "node " + file // Node reads the types away by itself
			}
			return
		}
	}
	a.AskStart = true
}

// runsSomething is code that does something by itself when it is started.
var runsSomething = regexp.MustCompile(`listen\(|serve\(|setInterval\(|setTimeout\(|process\.|console\.|await |\.then\(|createServer|\.on\(`)

// compiled is where tsc puts a source file.
func compiled(t *Tree, dir, file string) string {
	var c struct {
		CompilerOptions struct{ OutDir, RootDir string } `json:"compilerOptions"`
	}
	_ = t.JSON(join(dir, "tsconfig.json"), &c)
	out := strings.Trim(strings.TrimPrefix(c.CompilerOptions.OutDir, "./"), "/")
	if out == "" {
		out = "dist"
	}
	file = strings.TrimSuffix(file, path.Ext(file)) + ".js"
	if root := strings.Trim(strings.TrimPrefix(c.CompilerOptions.RootDir, "./"), "/"); root != "" && root != "." {
		file = strings.TrimPrefix(file, root+"/")
	} else {
		file = strings.TrimPrefix(file, "src/")
	}
	return out + "/" + file
}

// authSecrets adds what Auth.js stops without on a server, which its examples often leave out.
func (a *App) authSecrets(pkg *packageJSON) {
	v := pkg.Dependencies["next-auth"]
	if v == "" {
		return
	}
	if strings.Contains(v, "5") || strings.Contains(v, "beta") {
		a.lines = append(a.lines, envKnown{envLine: envLine{Key: "AUTH_SECRET"}, required: true, ofStack: true, file: join(a.Dir, "package.json")})
		a.Env = map[string]string{"AUTH_TRUST_HOST": "true"}
		return
	}
	a.lines = append(a.lines, envKnown{envLine: envLine{Key: "NEXTAUTH_SECRET"}, required: true, ofStack: true, file: join(a.Dir, "package.json")},
		envKnown{envLine: envLine{Key: "NEXTAUTH_URL"}, required: true, ofStack: true, file: join(a.Dir, "package.json")})
}

var migration = regexp.MustCompile(`\b(?:prisma (?:migrate|db push)|drizzle-kit (?:migrate|push)|knex migrate|sequelize(?:-cli)? db:migrate|typeorm migration:run)`)

// migrate finds how the tables get into a database: before each deployment, once, not while it
// builds (a build cannot reach the database) and not where the app does it as it starts.
func (a *App) migrate(t *Tree, dir string, pkg *packageJSON, pm string) {
	run := runner(pm) + " "
	build := pkg.Scripts["build"]
	atStart := migration.MatchString(pkg.Scripts["start"] + " " + pkg.Scripts["prestart"] + " " + a.Start + pkg.Scripts["start:prod"])
	command, generate := "", ""
	switch {
	case pkg.has("prisma") || pkg.has("@prisma/client"):
		schema := prismaSchema(t, dir, pkg)
		if schema == "" {
			break
		}
		flag := ""
		if schema != "prisma/schema.prisma" && schema != "schema.prisma" && pkg.Prisma.Schema == "" && t.First(dir, "prisma.config.ts", "prisma.config.js", "prisma.config.mjs") == "" {
			flag = " --schema " + schema
		}
		command = run + "prisma db push" + flag
		if kept := t.Under(join(dir, path.Join(path.Dir(schema), "migrations"))); len(kept) > 0 {
			command = run + "prisma migrate deploy" + flag
		}
		if text := t.Text(join(dir, schema)); regexp.MustCompile(`provider\s*=\s*"mongodb"`).MatchString(text) {
			command = run + "prisma db push" + flag
		} else if !strings.Contains(text, "datasource") {
			command = ""
		}
		if !strings.Contains(build+pkg.Scripts["postinstall"]+pkg.Scripts["prebuild"], "prisma generate") {
			generate = run + "prisma generate" + flag
		}
	case pkg.has("drizzle-kit") && t.First(dir, "drizzle.config.ts", "drizzle.config.js", "drizzle.config.mjs", "drizzle.config.json") != "":
		command = run + "drizzle-kit push --force"
		for _, f := range t.Under(dir) {
			if strings.HasSuffix(f, "/meta/_journal.json") {
				command = run + "drizzle-kit migrate"
			}
		}
	case pkg.has("knex") && len(t.Named(dir, "knexfile.*")) > 0 && t.HasDir(join(dir, "migrations")):
		command = run + "knex migrate:latest"
	case pkg.has("sequelize-cli") && t.HasDir(join(dir, "migrations")):
		command = run + "sequelize-cli db:migrate"
	}
	if migration.MatchString(build) {
		build = withoutMigration(build, pm)
		a.BuildCommand = build
	}
	if generate != "" && a.BuildCommand == "" {
		a.BuildCommand = generate
		if build != "" {
			a.BuildCommand += " && " + pm + " run build"
		}
	} else if generate != "" {
		a.BuildCommand = generate + " && " + a.BuildCommand
	}
	if command != "" && !atStart {
		a.PreDeploy = command
	}
}

// withoutMigration takes the steps out of a build script that need the database.
func withoutMigration(script, pm string) string {
	var keep []string
	for _, part := range strings.Split(script, "&&") {
		part = strings.TrimSpace(part)
		if part == "" || migration.MatchString(part) {
			continue
		}
		if word, _, _ := strings.Cut(part, " "); !slices.Contains([]string{"npm", "pnpm", "yarn", "bun", "bunx", "npx", "node", "cp", "mkdir", "rm", "echo", "cd"}, word) {
			part = runner(pm) + " " + part
		}
		keep = append(keep, part)
	}
	return strings.Join(keep, " && ")
}

// prismaSchema is where the schema is, from the app's folder.
func prismaSchema(t *Tree, dir string, pkg *packageJSON) string {
	if s := strings.TrimPrefix(pkg.Prisma.Schema, "./"); s != "" {
		return s
	}
	if f := t.First(dir, "prisma/schema.prisma", "schema.prisma"); f != "" {
		return f
	}
	if t.HasDir(join(dir, "prisma/schema")) {
		return "prisma/schema"
	}
	for _, f := range t.Under(dir) {
		if path.Base(f) == "schema.prisma" {
			return strings.TrimPrefix(f, dir+"/")
		}
	}
	return ""
}

// Workspaces.

// space is a repository whose packages are installed together, from its top.
type space struct {
	root    string
	pm      string
	turbo   bool
	members []string          // the folders of its packages
	names   map[string]string // package name to folder
	top     packageJSON
	pkgs    map[string]packageJSON // by folder
}

func workspace(t *Tree, dir string) *space {
	pkg := readPackage(t, dir)
	var globs []string
	switch {
	case t.Has(join(dir, "pnpm-workspace.yaml")):
		globs = yamlList(t.Text(join(dir, "pnpm-workspace.yaml")), "packages")
	case pkg != nil && len(pkg.Workspaces) > 0:
		var w struct {
			Packages []string `json:"packages"`
		}
		if json.Unmarshal(pkg.Workspaces, &globs) != nil && json.Unmarshal(pkg.Workspaces, &w) == nil {
			globs = w.Packages
		}
	case t.First(dir, "turbo.json", "nx.json", "lerna.json") != "":
		globs = []string{"apps/*", "packages/*", "services/*", "libs/*"}
	}
	if len(globs) == 0 {
		return nil
	}
	if pkg == nil {
		pkg = &packageJSON{}
	}
	ws := &space{root: dir, pm: packageManager(t, dir, pkg), turbo: t.First(dir, "turbo.json", "turbo.jsonc") != "" && pkg.has("turbo"),
		names: map[string]string{}, pkgs: map[string]packageJSON{}, top: *pkg}
	seen := map[string]bool{dir: true}
	for _, f := range t.names {
		if path.Base(f) != "package.json" && path.Base(f) != "Dockerfile" && path.Base(f) != "requirements.txt" && path.Base(f) != "pyproject.toml" && path.Base(f) != "go.mod" {
			continue
		}
		d := dirOf(f)
		rel := strings.TrimPrefix(strings.TrimPrefix(d, dir), "/")
		if seen[d] || dir != "" && !strings.HasPrefix(d, dir+"/") {
			continue
		}
		in := globbed(globs, rel)
		if path.Base(f) != "package.json" { // an app in another language beside the packages
			in = in || path.Dir(rel) == "apps" || path.Dir(rel) == "services"
		}
		if !in {
			continue
		}
		seen[d] = true
		ws.members = append(ws.members, d)
		if m := readPackage(t, d); m != nil {
			ws.pkgs[d] = *m
			if m.Name != "" {
				ws.names[m.Name] = d
			}
		}
	}
	return ws
}

func globbed(globs []string, rel string) bool {
	in := false
	for _, g := range globs {
		out := strings.HasPrefix(g, "!")
		g = strings.Trim(strings.TrimPrefix(strings.TrimPrefix(g, "!"), "./"), "/")
		ok, _ := path.Match(g, rel)
		if deep, found := strings.CutSuffix(g, "/**"); found && strings.HasPrefix(rel, deep+"/") {
			ok = true
		}
		if ok {
			in = !out
		}
	}
	return in
}

// yamlList reads a list of strings under one key, which is all pnpm-workspace.yaml needs.
func yamlList(text, key string) (out []string) {
	in := false
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, key+":"):
			in = true
			if rest := strings.TrimSpace(strings.TrimPrefix(line, key+":")); strings.HasPrefix(rest, "[") {
				for _, w := range strings.Split(strings.Trim(rest, "[] "), ",") {
					out = append(out, strings.Trim(strings.TrimSpace(w), `"'`))
				}
				return out
			}
		case in && strings.HasPrefix(trimmed, "-"):
			w, _, _ := strings.Cut(strings.TrimSpace(trimmed[1:]), " #")
			out = append(out, strings.Trim(strings.TrimSpace(w), `"'`))
		case in && trimmed != "" && !strings.HasPrefix(trimmed, "#"):
			return out
		}
	}
	return out
}

// starts reports whether a package of a workspace is an app: something in it starts, or is a site.
// A library has a build script and nothing to start.
func starts(t *Tree, ws *space, a *App) bool {
	if a.Builder != "railpack" || !t.Has(join(a.Dir, "package.json")) {
		return true
	}
	pkg := ws.pkgs[a.Dir]
	first, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(a.Dir, ws.root), "/"), "/")
	if first == "packages" || first == "libs" {
		return pkg.Scripts["start"] != "" && !a.helper
	}
	return pkg.Scripts["start"] != "" || a.Start != "" || a.static() || a.front
}

// inner lists the packages of the workspace an app is built from, the deepest first.
func (ws *space) inner(dir string) (out []string) {
	seen := map[string]bool{dir: true}
	var walk func(string)
	walk = func(d string) {
		pkg := ws.pkgs[d]
		var names []string
		for _, m := range []map[string]string{pkg.Dependencies, pkg.DevDependencies} {
			for n := range m {
				names = append(names, n)
			}
		}
		slices.Sort(names)
		for _, n := range names {
			if at, ok := ws.names[n]; ok && !seen[at] {
				seen[at] = true
				walk(at)
				out = append(out, at)
			}
		}
	}
	walk(dir)
	return out
}

// build makes an app of a workspace build and start from the workspace's top, where its lock file
// and the packages it shares are. Built in its own folder it would find neither.
func (ws *space) build(t *Tree, a *App) {
	pkg, isNode := ws.pkgs[a.Dir]
	if !isNode || a.Builder != "railpack" {
		if a.Builder == "dockerfile" && strings.Contains(t.Text(join(a.RootDir, a.Dockerfile)), strings.TrimPrefix(a.Dir, ws.root+"/")+"/") {
			// Its Dockerfile copies by paths from the top.
			a.Dockerfile = strings.TrimPrefix(strings.TrimPrefix(join(a.Dir, a.Dockerfile), ws.root), "/")
			a.RootDir = ws.root
		}
		return
	}
	at := strings.TrimPrefix(strings.TrimPrefix(a.Dir, ws.root), "/")
	inner := ws.inner(a.Dir)
	for _, d := range inner { // what its packages need, it needs
		if lib := look(t, d); lib != nil && !a.static() {
			a.take(lib)
		}
	}
	before := a.BuildCommand // what has to run in its own folder first (prisma generate)
	var steps []string
	schemaIn := ""
	for _, d := range inner {
		p := ws.pkgs[d]
		if p.has("prisma") && prismaSchema(t, d, &p) != "" {
			schemaIn = strings.TrimPrefix(strings.TrimPrefix(d, ws.root), "/")
			lib := &App{Dir: d, Builder: "railpack"}
			lib.migrate(t, d, &p, ws.pm)
			if a.PreDeploy == "" && lib.PreDeploy != "" {
				a.PreDeploy = "cd " + schemaIn + " && " + lib.PreDeploy
			}
			if strings.Contains(lib.BuildCommand, "prisma generate") {
				gen, _, _ := strings.Cut(lib.BuildCommand, " && ")
				steps = append(steps, "(cd "+schemaIn+" && "+gen+")")
			}
		}
	}
	script := pkg.Scripts["build"]
	switch {
	case before != "" && !strings.HasSuffix(before, "run build"):
		// The app's own build is not its script as it stands: run it where it belongs.
		steps = append(steps, ws.scripts(inner, "", "build")...)
		steps = append(steps, "(cd "+at+" && "+before+")")
	default:
		if gen, _, ok := strings.Cut(before, " && "); ok {
			steps = append(steps, "(cd "+at+" && "+gen+")")
		}
		if ws.turbo && script != "" {
			steps = append(steps, runner(ws.pm)+" turbo run build --filter="+ws.filter(a.Dir, pkg)+" --env-mode=loose")
			break
		}
		own := a.Dir
		if script == "" {
			own = ""
		}
		steps = append(steps, ws.scripts(inner, own, "build")...)
	}
	a.BuildCommand = strings.Join(steps, " && ")
	if a.BuildCommand == "" && ws.top.Scripts["build"] != "" {
		a.BuildCommand = "true" // nothing to build, and the top's build script would build every app
	}
	if out := a.Env["RAILPACK_SPA_OUTPUT_DIR"]; out != "" {
		a.Env["RAILPACK_SPA_OUTPUT_DIR"] = path.Join(at, out)
	} else if a.Start != "" {
		a.Start = "cd " + at + " && " + a.Start
	} else {
		a.Start = "cd " + at + " && " + ws.pm + " run start"
	}
	if a.PreDeploy != "" && !strings.HasPrefix(a.PreDeploy, "cd ") {
		a.PreDeploy = "cd " + at + " && " + a.PreDeploy
	}
	a.RootDir = ws.root
}

// take adds what a package of the workspace needs to the app that is built with it.
func (a *App) take(lib *App) {
	for _, k := range lib.kinds {
		if !slices.Contains(a.kinds, k) {
			a.kinds = append(a.kinds, k)
		}
	}
	for _, l := range lib.lines {
		if !slices.ContainsFunc(a.lines, func(k envKnown) bool { return k.Key == l.Key }) {
			a.lines = append(a.lines, l)
		}
	}
	for k := range lib.reads {
		a.reads[k] = true
	}
}

func (ws *space) filter(dir string, pkg packageJSON) string {
	if pkg.Name != "" {
		return pkg.Name
	}
	return "./" + strings.TrimPrefix(strings.TrimPrefix(dir, ws.root), "/")
}

// scripts runs one script of several packages, one after the other.
func (ws *space) scripts(inner []string, own, script string) (out []string) {
	if own != "" {
		inner = append(slices.Clone(inner), own)
	}
	for _, d := range inner {
		pkg := ws.pkgs[d]
		if pkg.Scripts[script] == "" {
			continue
		}
		name := ws.filter(d, pkg)
		switch ws.pm {
		case "pnpm":
			out = append(out, fmt.Sprintf("pnpm --filter %s run %s", name, script))
		case "yarn":
			out = append(out, fmt.Sprintf("yarn workspace %s run %s", name, script))
		case "bun":
			out = append(out, fmt.Sprintf("bun run --filter %s %s", name, script))
		default:
			out = append(out, fmt.Sprintf("npm run %s --workspace=%s", script, name))
		}
	}
	return out
}
