package plan

import (
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The variables an app reads: what its example file says about them, which of them the person's own
// .env sets, and what the sources read and stop without.

// exampleFiles, the most telling one first.
var exampleFiles = []string{".env.example", ".env.sample", ".env.template", ".env.dist", ".env.production.example", ".env.local.example", ".env.example.local",
	"env.example", "example.env", "sample.env", ".env.schema", ".env.defaults"}

// ownFiles are the person's own values, the one that counts most first. Only their names come here.
var ownFiles = []string{".env.production.local", ".env.local", ".env.production", ".env", ".env.development.local", ".env.development"}

// written reads the example and the own files of one folder.
func written(t *Tree, dir string) (out []envKnown) {
	at := map[string]int{}
	for _, f := range exampleFiles {
		for _, l := range parseEnv(t.Text(join(dir, f))) {
			if i, ok := at[l.Key]; ok {
				if out[i].Off && !l.Off { // shown first, set later
					out[i].envLine = l
				}
				continue
			}
			at[l.Key] = len(out)
			out = append(out, envKnown{envLine: l, file: join(dir, f)})
		}
	}
	expand(out)
	examples := len(out)
	mine := map[string]bool{}
	for _, f := range ownFiles {
		if !t.Has(join(dir, f)) {
			continue
		}
		for _, l := range parseEnv(NamesOnly(t.Text(join(dir, f)))) {
			if mine[l.Key] {
				continue
			}
			mine[l.Key] = true
			own := envKnown{envLine: l, file: join(dir, f), own: true, kept: l.Value == keptMark}
			if own.kept {
				own.Value = ""
			}
			if s := scheme.FindString(l.Value); s != "" && !strings.HasPrefix(l.Value, "http") && !strings.HasSuffix(l.Value, "localhost") && !sqlitePath.MatchString(l.Value) {
				own.elsewhere, own.kept = true, true
			} else if own.kept && regexp.MustCompile(`HOST(?:NAME)?$`).MatchString(l.Key) {
				own.elsewhere = true
			}
			i, ok := at[l.Key]
			if !ok {
				at[l.Key] = len(out)
				out = append(out, own)
				continue
			}
			e := out[i]
			own.Comment, own.file = e.Comment, e.file
			if scheme.FindString(own.Value) == "" && !tellsNothing(e.Value) {
				own.Value = e.Value
			}
			out[i] = own
		}
	}
	if len(mine) > 0 {
		for i := range out[:examples] { // the example's, and this computer does without it
			if !mine[out[i].Key] {
				out[i].own = true
			}
		}
	}
	return out
}

// expand fills in ${NAME} in the values of a file from its other lines, as the libraries that read
// such files do.
func expand(lines []envKnown) {
	for i := range lines {
		lines[i].Value = shellVar.ReplaceAllStringFunc(lines[i].Value, func(ref string) string {
			name := shellVar.FindStringSubmatch(ref)[1]
			for _, l := range lines {
				if l.Key == name && !strings.Contains(l.Value, "$") {
					return l.Value
				}
			}
			return ref
		})
	}
}

var shellVar = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

// read is one variable the sources read.
type read struct {
	key      string
	fallback string // what the code uses without it
	hasElse  bool   // there is something it uses without it
	required bool   // the code stops without it
	file     string
}

var (
	notScanned = regexp.MustCompile(`(?i)(?:^|/)(?:tests?|__tests__|__mocks__|spec|e2e|cypress|playwright|scripts?|seeds?|examples?|docs?|fixtures|stories|benchmarks?)/|\.(?:test|spec|stories|d)\.[a-z]+$|(?:^|/)(?:test_[^/]*|[^/]*_test|conftest|seed|seeds|gulpfile|(?:playwright|jest|vitest|cypress|eslint|prettier|commitlint|tailwind|postcss)\.config)\.[a-z]+$`)
	commented  = map[string]*regexp.Regexp{
		"slash": regexp.MustCompile(`(?m)^\s*(?://|\*|/\*).*$`),
		"hash":  regexp.MustCompile(`(?m)^\s*#.*$`),
	}

	jsRead  = regexp.MustCompile(`(?:process\.env|import\.meta\.env|Bun\.env)(?:\.([A-Z][A-Z0-9_]*)|\[['"]([A-Z][A-Z0-9_]*)['"]\])\s*(?:(!)[^=]|(as string)|(\|\||\?\?|\?|&&)\s*(?:['"` + "`" + `]([^'"` + "`" + `$]*)['"` + "`" + `])?)?`)
	jsStops = regexp.MustCompile(`if\s*\(\s*!\s*process\.env(?:\.([A-Z][A-Z0-9_]*)|\[['"]([A-Z][A-Z0-9_]*)['"]\])\s*\)\s*\{?\s*(?:throw|process\.exit|console\.(?:error|log)\([^\n]*\);?\s*process\.exit)`)
	jsKit   = regexp.MustCompile(`import\s*\{([^}]*)\}\s*from\s*['"]\$env/static/(?:private|public)['"]`)
	jsShape = regexp.MustCompile(`(?m)^\s*([A-Z][A-Z0-9_]+):\s*(z\.[^\n]*)`)
	denoGet = regexp.MustCompile(`Deno\.env\.get\(\s*['"]([A-Z][A-Z0-9_]*)['"]\s*\)\s*(?:(!)|(\|\||\?\?)\s*(?:['"]([^'"]*)['"])?)?`)
	envCall = regexp.MustCompile(`\benv\(\s*['"]([A-Z][A-Z0-9_]*)['"]\s*\)`)

	pyIndex = regexp.MustCompile(`environ\[\s*['"]([A-Z][A-Z0-9_]*)['"]\s*\]`)
	pyGet   = regexp.MustCompile(`(?:environ\.get|getenv)\(\s*['"]([A-Z][A-Z0-9_]*)['"]\s*(?:,\s*(?:['"]([^'"]*)['"])?|\))`)
	pyConf  = regexp.MustCompile(`\b(?:env|config)(?:\.(?:str|bool|int|url|db|db_url|list|json|float|path))?\(\s*['"]([A-Z][A-Z0-9_]*)['"]\s*(,\s*(?:default\s*=\s*)?(?:['"]([^'"]*)['"])?)?`)
	pyClass = regexp.MustCompile(`(?m)^class\s+\w+\([^)]*BaseSettings[^)]*\):\s*\n((?:[ \t]+.*\n|\s*\n)+)`)
	pyField = regexp.MustCompile(`(?m)^[ \t]+([A-Za-z_][A-Za-z0-9_]*)\s*:\s*([^=\n]+?)\s*(=\s*(?:['"]([^'"]*)['"])?.*)?$`)

	rbFetch = regexp.MustCompile(`ENV\.fetch\(\s*['"]([A-Z][A-Z0-9_]*)['"]\s*(?:(,)\s*(?:['"]([^'"]*)['"])?[^)]*)?\)\s*(\{|do\b)?`)
	rbIndex = regexp.MustCompile(`ENV\[\s*['"]([A-Z][A-Z0-9_]*)['"]\s*\]\s*(?:(\|\|)\s*(?:['"]([^'"]*)['"])?)?`)

	goGet = regexp.MustCompile(`os\.(?:Getenv|LookupEnv)\(\s*"([A-Z][A-Z0-9_]*)"\s*\)`)
	goTag = regexp.MustCompile("(?:env|envconfig):\"([A-Z][A-Z0-9_]*)(,required|,notEmpty)?[^\"]*\"([^`\n]*)")

	phpGet = regexp.MustCompile(`\b(?:env|getenv)\(\s*['"]([A-Z][A-Z0-9_]*)['"]\s*(?:(,)\s*(?:['"]([^'"]*)['"])?[^)]*)?\)\s*(\?\?|\?:|\|\|)?\s*(?:['"]([^'"]*)['"])?`)
	phpVar = regexp.MustCompile(`\$_(?:ENV|SERVER)\[\s*['"]([A-Z][A-Z0-9_]*)['"]\s*\]\s*(?:(\?\?|\?:)\s*(?:['"]([^'"]*)['"])?)?`)

	rsGet = regexp.MustCompile(`(?:env::var|env::var_os|dotenvy::var|dotenv::var)\(\s*"([A-Z][A-Z0-9_]*)"\s*\)\s*(?:\.(unwrap\(\)|expect\()|(\?)|\.(unwrap_or\w*)\(\s*(?:\|_\|\s*)?(?:"([^"]*)")?)?`)

	springVar = regexp.MustCompile(`\$\{([A-Z][A-Z0-9_]*)(:[^}]*)?\}`)
	javaGet   = regexp.MustCompile(`System\.getenv\(\s*"([A-Z][A-Z0-9_]*)"\s*\)`)
	csGet     = regexp.MustCompile(`GetEnvironmentVariable\(\s*"([A-Z][A-Z0-9_]*)"\s*\)\s*(\?\?)?\s*(?:"([^"]*)")?`)
	exFetch   = regexp.MustCompile(`System\.fetch_env!\(\s*"([A-Z][A-Z0-9_]*)"\s*\)`)
	exGet     = regexp.MustCompile(`System\.get_env\(\s*"([A-Z][A-Z0-9_]*)"\s*(,\s*"([^"]*)")?\s*\)\s*(\|\|\s*raise|\|\|)?`)
)

// maxScan is how much source of one app is read for the variables in it.
const maxScan = 6 << 20

// source gives the source files of an app, without what only tests or builds it.
func source(t *Tree, dirs []string, others []string, each func(file, text string)) {
	left := maxScan
	for _, dir := range dirs {
		for _, f := range t.Under(dir) {
			text := t.Text(f)
			if text == "" || notScanned.MatchString(strings.TrimPrefix(f, dir+"/")) || !(sourceExts[strings.ToLower(path.Ext(f))] || strings.HasSuffix(f, ".prisma") || strings.HasPrefix(path.Base(f), "application.")) {
				continue
			}
			if slices.ContainsFunc(others, func(o string) bool {
				return o != dir && strings.HasPrefix(f, o+"/") && !strings.HasPrefix(dir, o+"/") && (dir == "" || strings.HasPrefix(o, dir+"/"))
			}) {
				continue
			}
			if left -= len(text); left < 0 {
				return
			}
			style := "slash"
			if ext := path.Ext(f); ext == ".py" || ext == ".rb" || ext == ".ru" || ext == ".ex" || ext == ".exs" {
				style = "hash"
			}
			each(f, commented[style].ReplaceAllString(text, ""))
		}
	}
}

// reads lists the variables one file reads.
func reads(file, text string) (out []read) {
	add := func(key, fallback string, hasElse, required bool) {
		if key != "" {
			out = append(out, read{key: key, fallback: fallback, hasElse: hasElse, required: required && !hasElse, file: file})
		}
	}
	all := func(re *regexp.Regexp, each func(m []string)) {
		for _, m := range re.FindAllStringSubmatch(text, -1) {
			each(m)
		}
	}
	switch path.Ext(file) {
	case ".py":
		all(pyIndex, func(m []string) { add(m[1], "", false, true) })
		all(pyGet, func(m []string) { add(m[1], m[2], strings.Contains(m[0], ","), false) })
		if strings.Contains(text, "decouple") || strings.Contains(text, "environ.Env") || strings.Contains(text, "environs") || strings.Contains(text, "starlette.config") {
			all(pyConf, func(m []string) { add(m[1], m[3], m[2] != "", true) })
		}
		if strings.Contains(text, "dj_database_url.config(") {
			add("DATABASE_URL", "", false, false)
		}
		for _, c := range pyClass.FindAllStringSubmatch(text+"\n", -1) {
			prefix := ""
			if m := regexp.MustCompile(`env_prefix\s*=\s*['"]([^'"]*)['"]`).FindStringSubmatch(c[1]); m != nil {
				prefix = m[1]
			}
			for _, m := range pyField.FindAllStringSubmatch(c[1], -1) {
				if m[1] == "model_config" || strings.Contains(m[2], "ClassVar") {
					continue
				}
				add(strings.ToUpper(prefix+m[1]), m[4], m[3] != "" || strings.Contains(m[2], "None") || strings.Contains(m[2], "Optional"), true)
			}
		}
	case ".rb", ".ru":
		all(rbFetch, func(m []string) { add(m[1], m[3], m[2] != "" || m[4] != "", true) })
		all(rbIndex, func(m []string) { add(m[1], m[3], m[2] != "", false) })
	case ".go":
		all(goGet, func(m []string) { add(m[1], "", false, false) })
		all(goTag, func(m []string) {
			add(m[1], "", strings.Contains(m[3], "efault"), m[2] != "" || strings.Contains(m[3], `required:"true"`))
		})
	case ".php":
		all(phpGet, func(m []string) { add(m[1], m[3]+m[5], m[2] != "" || m[4] != "", false) })
		all(phpVar, func(m []string) { add(m[1], m[3], m[2] != "", false) })
	case ".rs":
		all(rsGet, func(m []string) { add(m[1], m[5], m[4] != "", m[2] != "" || m[3] != "") })
	case ".java", ".kt":
		all(javaGet, func(m []string) { add(m[1], "", false, false) })
	case ".properties", ".yml", ".yaml":
		all(springVar, func(m []string) { add(m[1], strings.TrimPrefix(m[2], ":"), m[2] != "", true) })
	case ".cs":
		all(csGet, func(m []string) { add(m[1], m[3], m[2] != "", false) })
	case ".ex", ".exs":
		all(exFetch, func(m []string) { add(m[1], "", false, true) })
		all(exGet, func(m []string) { add(m[1], m[3], m[2] != "" || m[4] == "||", strings.Contains(m[4], "raise")) })
	case ".prisma":
		all(envCall, func(m []string) { add(m[1], "", false, true) })
	default:
		all(jsRead, func(m []string) { add(m[1]+m[2], m[6], m[5] != "", m[3] != "" || m[4] != "") })
		all(jsStops, func(m []string) { add(m[1]+m[2], "", false, true) })
		all(denoGet, func(m []string) { add(m[1], m[4], m[3] != "", m[2] != "") })
		all(jsKit, func(m []string) {
			for _, k := range strings.Split(m[1], ",") {
				k, _, _ = strings.Cut(strings.TrimSpace(k), " ")
				add(k, "", false, true)
			}
		})
		if strings.HasPrefix(path.Base(file), "prisma.config.") {
			all(envCall, func(m []string) { add(m[1], "", false, true) })
		}
		if strings.Contains(text, "createEnv(") || strings.Contains(text, "process.env)") && strings.Contains(text, "z.object(") {
			all(jsShape, func(m []string) {
				soft := strings.Contains(m[2], ".optional()") || strings.Contains(m[2], ".default(") || strings.Contains(m[2], ".nullish()")
				add(m[1], "", soft, true)
			})
		}
	}
	return out
}

var (
	jsListen    = regexp.MustCompile(`\.listen\(\s*(?:\{[^}]*?port:\s*)?(\d{2,5})\b([^;\n]*)`)
	jsPortConst = regexp.MustCompile(`(?mi)^\s*(?:export\s+)?(?:const|let|var)\s+port\s*(?::\s*number)?\s*=\s*(\d{2,5})\b`)
	jsServePort = regexp.MustCompile(`\b(?:Bun\.serve|serve|Deno\.serve)\(\s*\{[^}]*?\bport:\s*(\d{2,5})\b`)
	exportPort  = regexp.MustCompile(`export default\s*\{[^}]*?\bport:\s*(\d{2,5})\b`)
	goListen    = regexp.MustCompile(`(?:ListenAndServe|\.Run|\.Listen|\.Start|Addr:)\s*\(?\s*"([^"]*):(\d{2,5})"`)
	rsListen    = regexp.MustCompile(`"(0\.0\.0\.0|127\.0\.0\.1|localhost|\[::\]):(\d{2,5})"|\(\s*"(0\.0\.0\.0|127\.0\.0\.1|localhost)"\s*,\s*(\d{2,5})\s*\)|\(\s*\[(0, 0, 0, 0|127, 0, 0, 1)\]\s*,\s*(\d{2,5})\s*\)`)
	readsPort   = regexp.MustCompile(`(?:process\.env|import\.meta\.env|Bun\.env)(?:\.PORT\b|\[['"]PORT['"]\])|['"]PORT['"]|\bPORT:\s*z\.|\{[^}\n]*\bPORT\b[^}\n]*\}\s*=\s*process\.env`)
)

var fastifyHost = regexp.MustCompile(`\bhost\b\s*[:,}]|0\.0\.0\.0`)

// known gathers what an app reads, from its own folder.
func known(t *Tree, a *App) []envKnown {
	lines := a.settled
	if lines == nil {
		lines = written(t, a.Dir)
	}
	return a.gather(t, lines, []string{a.Dir}, nil)
}

// gather joins what is written about the variables with what the sources read.
func (a *App) gather(t *Tree, lines []envKnown, dirs, others []string) []envKnown {
	at := map[string]int{}
	for i, l := range lines {
		at[l.Key] = i
	}
	a.reads = map[string]bool{}
	portRead, port, local := false, 0, ""
	source(t, dirs, others, func(file, text string) {
		ext := path.Ext(file)
		if a.Stack == "Laravel" && strings.HasPrefix(strings.TrimPrefix(file, a.Dir+"/"), "config/") {
			return // every setting has its default there; .env.example is what counts
		}
		portRead = portRead || readsPort.MatchString(text)
		listen := func(host string, p string) {
			n, _ := strconv.Atoi(p)
			if port == 0 {
				port = n
			}
			if strings.Contains(host, "127") || strings.Contains(host, "localhost") {
				local = file
			}
		}
		switch ext {
		case ".js", ".mjs", ".cjs", ".ts", ".mts", ".cts", ".tsx", ".jsx":
			if m := jsListen.FindStringSubmatch(text); m != nil {
				listen(m[2], m[1])
			} else if m := jsServePort.FindStringSubmatch(text); m != nil {
				listen("", m[1])
			} else if m := exportPort.FindStringSubmatch(text); m != nil {
				listen("", m[1])
			} else if m := jsPortConst.FindStringSubmatch(text); m != nil && strings.Contains(text, "listen(") {
				listen("", m[1])
			}
			if a.Stack == "Fastify" && strings.Contains(text, ".listen(") && !fastifyHost.MatchString(text) {
				local = file
			}
		case ".go":
			if m := goListen.FindStringSubmatch(text); m != nil {
				listen(m[1], m[2])
			}
		case ".rs":
			if m := rsListen.FindStringSubmatch(text); m != nil {
				listen(m[1]+m[3]+strings.ReplaceAll(m[5], ", ", "."), m[2]+m[4]+m[6])
			}
		}
		for _, r := range reads(file, text) {
			a.reads[r.key] = true
			if i, ok := at[r.key]; ok {
				if r.required && !lines[i].required {
					lines[i].required = true
				}
				if lines[i].Off && r.required {
					lines[i].Off = false
				}
				if lines[i].Value == "" && !lines[i].kept && r.fallback != "" && (localURL.MatchString(r.fallback) || webLocal.MatchString(r.fallback)) {
					lines[i].Value = r.fallback
				}
				continue
			}
			if !a.fromSource(r) {
				continue
			}
			at[r.key] = len(lines)
			lines = append(lines, envKnown{envLine: envLine{Key: r.key, Value: r.fallback}, file: file, required: r.required, inSource: true})
		}
	})
	if !a.static() && (a.Builder != "dockerfile" || a.dev == 0) {
		if !portRead && port != 0 {
			a.Port = port
		} else if a.Stack == "Deno" && !portRead {
			a.Port = 8000
		}
	}
	if port != 0 && a.dev == 0 {
		a.dev = port
	}
	if local != "" && a.Answers {
		a.notes = append(a.notes, path.Base(local)+" listens on localhost, where only the app itself can reach it. Listen on 0.0.0.0.")
	}
	return lines
}

// fromSource says whether a variable that only the sources name is worth settling: a database, an
// address or a secret Servera can give, or something the code stops without.
func (a *App) fromSource(r read) bool {
	if given.MatchString(r.key) || testOnly.MatchString(r.key) {
		return false
	}
	local := localURL.MatchString(r.fallback) || webLocal.MatchString(r.fallback)
	if r.required {
		return true
	}
	if r.hasElse && r.fallback != "" && !local && !sqlitePath.MatchString(r.fallback) {
		return false // it has a value of its own
	}
	if _, _, ok := databaseVariable(r.key, r.fallback, Postgres); ok {
		return true
	}
	if ownSecret.MatchString(r.key) || local {
		return true
	}
	if ownAddress.MatchString(publicPrefix.ReplaceAllString(r.key, "")) && !r.hasElse {
		return true
	}
	return !r.hasElse && hides(r.key) && !publicPrefix.MatchString(r.key)
}

var composeDatabase = regexp.MustCompile(`(?m)^\s*image:\s*["']?(?:docker\.io/|library/|bitnami/|bitnamilegacy/)*(postgres|postgis|pgvector|timescale|mysql|mariadb|mongo|redis|valkey)`)

// hinted are the databases a project's Compose file has: what DB_HOST means when nothing else says.
func hinted(t *Tree, root string) (out []string) {
	for _, m := range composeDatabase.FindAllStringSubmatch(t.Text(composeFile(t, root)), -1) {
		kind := kindOfWord(m[1])
		if m[1] == "postgis" || m[1] == "pgvector" || m[1] == "timescale" {
			kind = Postgres
		}
		if kind != "" && !slices.Contains(out, kind) {
			out = append(out, kind)
		}
	}
	return out
}
