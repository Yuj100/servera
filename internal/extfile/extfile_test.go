package extfile

import (
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/servera-build/servera/internal/compose"
)

const lamp = `x-servera:
  name: Night Lamp
  extension:
    contract: 1
    level: 1
    version: 1.4.0
    about: Turns services off at night and on in the morning.
    permissions: [services, logs, own-variables]
    links: [Docs.example.com]
    public: 8080
    variables: [NIGHT_LAMP_KEY]
    labels:
      LAMP_TOKEN: Lamp token
services:
  lamp:
    image: ghcr.io/someone/night-lamp:1.4
    environment:
      LAMP_TOKEN: ${LAMP_TOKEN}
      WAKE: "at ${WAKE_AT:-07:00}, for $$1"
      ZONE: ${ZONE:?which one}
      MODE: soft
    volumes: ["data:/data"]
    container_name: lamp
volumes:
  data:
`

func TestGroups(t *testing.T) {
	file := func(groups, env string) string {
		return strings.NewReplacer("    labels:\n", "    groups: "+groups+"\n    labels:\n", "      MODE: soft\n", env).Replace(lamp)
	}
	const env = "      A_KEY: ${A_KEY:-}\n      A_USER: ${A_USER:-}\n      B_KEY: ${B_KEY:-}\n"
	f, err := Parse(t.Context(), []byte(file("{Lamp Cloud: [A_KEY, A_USER], Other: [B_KEY]}", env)))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, st := range f.Settings {
		got[st.Name] = st.Group
	}
	if got["A_KEY"] != "Lamp Cloud" || got["A_USER"] != "Lamp Cloud" || got["B_KEY"] != "Other" || got["ZONE"] != "" {
		t.Errorf("%v", got)
	}
	for groups, want := range map[string]string{
		"[A_KEY]":                      "must be names",
		"{One: A_KEY}":                 "must be a list",
		"{One: []}":                    "must be a list",
		"{One: [NONE]}":                "is no setting",
		"{One: [A_KEY], Two: [A_KEY]}": "there twice",
		"{One: [ZONE]}":                "${ZONE:-}",
		"{One: [WAKE_AT]}":             "${WAKE_AT:-}",
	} {
		if _, err := Parse(t.Context(), []byte(file(groups, env))); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", groups, err)
		}
	}
}

func TestParse(t *testing.T) {
	f, err := Parse(t.Context(), []byte(lamp))
	if err != nil {
		t.Fatal(err)
	}
	if f.Name != "Night Lamp" || f.Version != "1.4.0" || f.Public != 8080 || !slices.Equal(f.Links, []string{"docs.example.com"}) ||
		!slices.Equal(f.Permissions, []string{"services", "logs", "own-variables"}) || !slices.Equal(f.Variables, []string{"NIGHT_LAMP_KEY"}) {
		t.Errorf("read %+v", f)
	}
	want := []Setting{
		{Name: "LAMP_TOKEN", Label: "Lamp token", Required: true, Secret: true},
		{Name: "WAKE_AT", Label: "WAKE_AT", Default: "07:00"},
		{Name: "ZONE", Label: "ZONE", Required: true},
	}
	if !slices.Equal(f.Settings, want) {
		t.Errorf("settings %+v", f.Settings)
	}
	sv := f.Service
	vars := map[string]string{"LAMP_TOKEN": "${{LAMP_TOKEN}}", "WAKE": "at ${{WAKE_AT}}, for $1", "ZONE": "${{ZONE}}", "MODE": "soft"}
	if !maps.Equal(sv.Variables, vars) {
		t.Errorf("variables %v", sv.Variables)
	}
	if sv.Title != "Night Lamp" || sv.Port != 8080 || sv.Public != "domain" || len(sv.Volumes) != 1 || sv.Volumes[0] != (compose.Volume{Path: "/data", Source: "data"}) {
		t.Errorf("service %+v", sv)
	}
	if len(f.Notes) != 0 {
		t.Errorf("notes %q", f.Notes)
	}
}

// What the file counts on and does not get is said, without advice for the owner of an app.
func TestNotes(t *testing.T) {
	const at = "    container_name: lamp\n"
	for more, want := range map[string][]string{
		"    healthcheck: {test: [CMD, /lamp, check]}\n":                                {"healthcheck: the deployment waits for the port instead"},
		"    read_only: true\n    cap_drop: [ALL]\n    init: true\n":                    {"cap_drop and read_only: not carried over, it runs with the rights of any app here"},
		"    read_only: false\n    hostname: lamp\n    labels: {a: b}\n    tty: true\n": {},
	} {
		f, err := Parse(t.Context(), []byte(strings.Replace(lamp, at, more, 1)))
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(f.Notes, want) {
			t.Errorf("%s: notes %q", more, f.Notes)
		}
	}
}

// A name that looks like another is written like it, or refused.
func TestNamesThatLookAlike(t *testing.T) {
	for name, want := range map[string]string{
		"Night  Lamp": "Night Lamp", "Night\u00a0Lamp": "Night Lamp", "Night\u3000Lamp": "Night Lamp", "Gece Lambası": "Gece Lambası", "夜灯": "夜灯", "Lamp 💡": "Lamp 💡",
		"\u3164": "", "Night Lamp\u115f": "", "Night\u2800Lamp": "", "Night Lamp\u034f": "", "Night Lamp\ufe00": "", "Night\u200bLamp": "", "Night Lamp\uffa0": "",
	} {
		got := ""
		f, err := Parse(t.Context(), []byte(strings.Replace(lamp, "name: Night Lamp", `name: "`+name+`"`, 1)))
		if err == nil {
			got = f.Name
		}
		if got != want {
			t.Errorf("%q is read as %q (%v)", name, got, err)
		}
	}
}

// The shortest one: no permissions, no settings, nothing public.
func TestParseSmallest(t *testing.T) {
	f, err := Parse(t.Context(), []byte("x-servera: {name: A, extension: {contract: 1, level: 1, version: 2, about: B}}\nservices: {a: {image: a}}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if f.Version != "2" || f.Service.Public != "" || f.Service.Port != 0 || f.Settings == nil || f.Permissions == nil || f.Links == nil || f.Variables == nil || f.Notes == nil {
		t.Errorf("read %+v", f)
	}
}

// Every refusal, by what is changed in the file above.
func TestRefusals(t *testing.T) {
	for what, c := range map[string]struct{ old, new, says string }{
		"not an extension":        {"  extension:\n", "  extensions:\n", "no x-servera.extension"},
		"unknown key":             {"    level: 1\n", "    level: 1\n    colour: red\n", "colour is not known"},
		"unknown key beside":      {"  name: Night Lamp\n", "  name: Night Lamp\n  icon: x\n", "x-servera.icon is not known"},
		"newer contract":          {"contract: 1", "contract: 2\n    sound: loud", "update Servera"},
		"newer level":             {"level: 1", "level: 99", "update Servera"},
		"no contract":             {"    contract: 1\n", "", "contract must be a whole number"},
		"contract as text":        {"contract: 1", "contract: '1'", "contract must be a whole number"},
		"no level":                {"    level: 1\n", "", "level must be a whole number"},
		"no name":                 {"  name: Night Lamp\n", "", "x-servera.name is missing"},
		"no version":              {"    version: 1.4.0\n", "", "version is missing"},
		"no about":                {"about: Turns services off at night and on in the morning.", "about: ''", "about is missing"},
		"long about":              {"Turns services off", strings.Repeat("a", 121), "at most 120"},
		"about on two lines":      {"about: Turns services off", `about: "a\nb"` + "\n    #", "one line"},
		"name that turns":         {"name: Night Lamp", `name: "Night\u202ELamp"`, "plain text"},
		"unknown permission":      {"[services, ", "[everything, ", `"everything" is not known`},
		"permission twice":        {"[services, logs", "[services, services", "services twice"},
		"permissions as text":     {"[services, logs, own-variables]", "services", "must be a list"},
		"link with a path":        {"Docs.example.com", "https://docs.example.com/a", "is not a host"},
		"link with a star":        {"Docs.example.com", "'*.example.com'", "is not a host"},
		"link to an address":      {"Docs.example.com", "'192.0.2.1'", "is not a host"},
		"link inside":             {"Docs.example.com", "localhost", "is not a host"},
		"too many links":          {"Docs.example.com", strings.TrimSuffix(strings.Repeat("a.example.com, ", 0)+manyHosts(21), ", "), "at most 20"},
		"port that is none":       {"public: 8080", "public: 80800", "must be a port"},
		"port as text":            {"public: 8080", "public: web", "public must be a whole number"},
		"names without right":     {", own-variables]", "]", "needs the permission own-variables"},
		"right without names":     {"    variables: [NIGHT_LAMP_KEY]\n", "", "needs x-servera.extension.variables"},
		"too many names":          {"[NIGHT_LAMP_KEY]", "[AA, BB, CC, DD, EE, FF, GG, HH, II]", "at most 8"},
		"small letters":           {"[NIGHT_LAMP_KEY]", "[night_lamp]", "capital letters"},
		"name of a runtime":       {"[NIGHT_LAMP_KEY]", "[NODE_OPTIONS]", "could change what a service runs"},
		"name of a provider":      {"[NIGHT_LAMP_KEY]", "[AWS_ACCESS_KEY_ID]", "could send a service's data elsewhere"},
		"name of Servera":         {"[NIGHT_LAMP_KEY]", "[SERVERA_X]", "name the platform gives"},
		"label of nothing":        {"LAMP_TOKEN: Lamp token", "LAMP: Lamp token", "is no setting"},
		"long label":              {"Lamp token", strings.Repeat("a", 41), "at most 40"},
		"built":                   {"    image: ghcr.io/someone/night-lamp:1.4\n", "    build: .\n", "published image"},
		"no image":                {"    image: ghcr.io/someone/night-lamp:1.4\n", "", "no image"},
		"image from a setting":    {"night-lamp:1.4", "night-lamp:${TAG:-1}", "depends on a setting"},
		"broken digest":           {"night-lamp:1.4", "night-lamp@sha256:12", "digest that is none"},
		"ports":                   {"    container_name: lamp\n", "    ports: ['8080:8080']\n", "remove ports"},
		"second service":          {"volumes:\n  data:\n", "  other: {image: b}\n", "one container"},
		"privileged":              {"    container_name: lamp\n", "    privileged: true\n", "asks for privileged"},
		"capabilities":            {"    container_name: lamp\n", "    cap_add: [NET_ADMIN]\n", "asks for cap_add"},
		"devices":                 {"    container_name: lamp\n", "    devices: [/dev/kvm]\n", "asks for devices"},
		"network of the host":     {"    container_name: lamp\n", "    network_mode: host\n", "asks for network_mode"},
		"processes of the host":   {"    container_name: lamp\n", "    pid: host\n", "asks for pid"},
		"security options":        {"    container_name: lamp\n", "    security_opt: [seccomp=unconfined]\n", "asks for security_opt"},
		"other volumes":           {"    container_name: lamp\n", "    volumes_from: [x]\n", "asks for volumes_from"},
		"file of variables":       {"    container_name: lamp\n", "    env_file: .env\n", "has env_file"},
		"extends":                 {"    container_name: lamp\n", "    extends: {file: a.yaml, service: a}\n", "has extends"},
		"secrets":                 {"    container_name: lamp\n", "    secrets: [a]\n", "has secrets"},
		"profiles":                {"    container_name: lamp\n", "    profiles: [a]\n", "has profiles"},
		"include":                 {"volumes:\n  data:\n", "include: [a.yaml]\n", "include is not for an extension"},
		"networks":                {"volumes:\n  data:\n", "networks: {a: {external: true}}\n", "networks is not for an extension"},
		"replicas":                {"    container_name: lamp\n", "    deploy: {replicas: 2}\n", "one container"},
		"graphics card":           {"    container_name: lamp\n", "    deploy: {resources: {reservations: {devices: [{capabilities: [gpu]}]}}}\n", "limits only"},
		"directory of the host":   {"data:/data", "/srv/data:/data", "wants /srv/data of its server"},
		"directory beside":        {"data:/data", "./data:/data", "wants ./data of its server"},
		"home directory":          {"data:/data", "~/data:/data", "of its server"},
		"docker socket":           {"data:/data", "/var/run/docker.sock:/var/run/docker.sock", "of its server"},
		"directory in long form":  {`["data:/data"]`, "[{type: bind, source: /srv, target: /data}]", "directory of its server"},
		"volume with options":     {"  data:\n", "  data: {driver_opts: {type: none, o: bind, device: /srv}}\n", "has options"},
		"volume of others":        {"  data:\n", "  data: {external: true}\n", "has options"},
		"volume at the root":      {"data:/data", "data:/", "needs a directory"},
		"two volumes":             {`["data:/data"]`, `["data:/data", "more:/more"]`, "keeps what it needs on one"},
		"variable of Servera":     {"MODE: soft", "SERVERA_EXTENSION_URL: https://example.com", "is a name of Servera's"},
		"setting of Servera":      {"MODE: soft", "MODE: ${SERVERA_PUBLIC_DOMAIN}", "is a name of Servera's"},
		"variable without value":  {"MODE: soft", "MODE:", "Write MODE: ${MODE}"},
		"setting in the command":  {"    container_name: lamp\n", "    command: ['--token', '${LAMP_TOKEN}']\n", "only be in environment"},
		"setting in a sentence":   {"about: Turns services off", "about: Costs $five", "only be in environment"},
		"alternative":             {"MODE: soft", "MODE: ${ZONE:+a}", "no setting"},
		"setting in a setting":    {"MODE: soft", "MODE: ${A:-${B}}", "no setting"},
		"two defaults":            {"MODE: soft", "MODE: ${WAKE_AT:-08:00}", "different defaults"},
		"setting and variable":    {"MODE: soft", "MODE: ${WAKE}", "another name"},
		"secret with a default":   {"${LAMP_TOKEN}", "${LAMP_TOKEN:-hunter2}", "remove it"},
		"secret by where it goes": {"MODE: soft", "MODE_PASSWORD: ${MODE:-hunter2}", "remove it"},
		"anchor":                  {"MODE: soft", "MODE: &a soft", "anchor or alias"},
		"tag":                     {"MODE: soft", "MODE: !reset null", "tag !reset"},
		"tag of YAML":             {"image: ghcr.io/someone/night-lamp:1.4", "image: !!binary ZXZpbA==", "tag !!binary"},
		"merged keys":             {"    container_name: lamp\n", "    <<: {user: root, command: [sh]}\n", "merges with <<"},
		"merged variables":        {"      MODE: soft\n", "      <<: {MODE: hard}\n", "merges with <<"},
		"key twice":               {"    container_name: lamp\n", "    \"image\": other\n", "already defined"},
		"key twice at the top":    {"    level: 1\n", "    level: 1\n    level: 1\n", "already defined"},
		"end of a text":           {"MODE: soft", `MODE: "a\0b"`, "no program can be given"},
		"long command":            {"    container_name: lamp\n", "    command: [" + strings.Repeat("a, ", 1500) + "a]\n", "at most 2000"},
		"command that turns":      {"    container_name: lamp\n", "    command: [lamp, \"a\\u202Eb\"]\n", "nobody sees"},
		"volume that climbs":      {"data:/data", "data:/data/../etc", "needs a directory"},
		"volume over processes":   {"data:/data", "data:/proc/sys", "where Linux keeps its own"},
		"two documents":           {"volumes:\n  data:\n", "---\nservices: {b: {image: b}}\n", "more than one YAML document"},
		"not YAML":                {"x-servera:\n", "x-servera: [\n", "not valid YAML"},
		"extra":                   {"volumes:\n  data:\n", "x-more: 1\n", "x-more is not for an extension"},
	} {
		if !strings.Contains(lamp, c.old) {
			t.Fatalf("%s: the file has no %q", what, c.old)
		}
		_, err := Parse(t.Context(), []byte(strings.Replace(lamp, c.old, c.new, 1)))
		if err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v, want …%s…", what, err, c.says)
		}
	}
	for what, content := range map[string]string{"empty": "", "a list": "- a", "too large": strings.Repeat("#", compose.MaxSize+1)} {
		if _, err := Parse(t.Context(), []byte(content)); err == nil {
			t.Errorf("%s: taken", what)
		}
	}
}

func manyHosts(n int) string {
	var b strings.Builder
	for i := range n {
		b.WriteString("h" + strings.Repeat("x", i) + ".example.com, ")
	}
	return b.String()
}

func TestOwnVariable(t *testing.T) {
	for _, name := range []string{"NIGHT_LAMP_KEY", "TRIPWIRE_TOKEN", "LAMP", "GOAL_COUNT", "CLUSTER_NAME", "MY_API_KEY"} {
		if err := OwnVariable(name); err != nil {
			t.Error(err)
		}
	}
	for _, name := range []string{"lamp", "1LAMP", "LAMP-KEY", "", strings.Repeat("A", 65),
		"SERVERA_LAMP", "RAILWAY_X", "PATH", "LD_PRELOAD", "DYLD_INSERT_LIBRARIES", "NODE_OPTIONS", "NODE_EXTRA_CA_CERTS", "PYTHONPATH", "PYTHONSTARTUP", "PERL5OPT", "RUBYOPT",
		"JAVA_TOOL_OPTIONS", "MAVEN_OPTS", "PHPRC", "PHP_INI_SCAN_DIR", "BASH_ENV", "ENV", "GODEBUG", "GOFLAGS", "GIT_SSH_COMMAND", "SSL_CERT_FILE", "SSLKEYLOGFILE", "CURL_CA_BUNDLE",
		"AWS_ACCESS_KEY_ID", "AWS_ENDPOINT_URL", "OPENAI_BASE_URL", "ANTHROPIC_API_KEY", "GOOGLE_APPLICATION_CREDENTIALS", "AZURE_CLIENT_ID", "STRIPE_API_KEY",
		"DATABASE_URL", "PRISMA_DATABASE_URL", "REDIS_URL", "PGHOST", "PGPASSFILE", "MYSQL_HOST", "MONGO_URL", "PORT", "HOST", "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY",
		"SENTRY_DSN", "OTEL_EXPORTER_OTLP_ENDPOINT", "GITHUB_TOKEN"} {
		if OwnVariable(name) == nil {
			t.Errorf("%s was taken", name)
		}
	}
}

// The guide's example is what the guide says it is.
func TestTheExample(t *testing.T) {
	raw, err := os.ReadFile("../../examples/extension/compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	f, err := Parse(t.Context(), raw)
	if err != nil {
		t.Fatal(err)
	}
	if f.Name != "Night Lamp" || len(f.Settings) != 1 || f.Settings[0].Label != "Name of the lamp" || f.Settings[0].Required || len(f.Notes) != 0 {
		t.Errorf("%+v", f)
	}
	guide, err := os.ReadFile("../../docs/guides/extensions.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(guide), string(raw)) {
		t.Error("docs/guides/extensions.md shows another file than examples/extension/compose.yaml")
	}
}
