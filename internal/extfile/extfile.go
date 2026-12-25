// Package extfile reads the Compose file of an extension (ADR 0129): one container, and in
// x-servera.extension what it is and what it wants. It reads strictly. What Servera would leave out of an
// imported file refuses an extension's, so that what a person agreed to is all there is.
package extfile

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"net/netip"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.yaml.in/yaml/v4"

	"github.com/servera-build/servera/internal/compose"
	"github.com/servera-build/servera/internal/extui"
)

// Contract is the version of the API for extensions that this Servera has.
const Contract = 1

const (
	maxName      = 60
	maxVersion   = 40
	maxAbout     = 120
	maxLabel     = 40
	maxLinks     = 20
	maxSettings  = 20
	maxVariables = 8
	maxCommand   = 2000 // short enough to be read by whoever agrees to it
)

// permissions are those a file may ask for; the server has the sentences (extensionPermissions).
var permissions = []string{"services", "logs", "needs", "own-variables", "build-servers"}

// Permissions are the names a file may ask for.
func Permissions() []string { return slices.Clone(permissions) }

// File is an extension's file, checked.
type File struct {
	Name        string
	About       string
	Version     string
	Contract    int
	Level       int
	Permissions []string
	Links       []string // hosts, in lower case
	Public      int      // the port that wants a public address; 0 is none
	Variables   []string // own-variables: the names it may add
	Settings    []Setting
	// Service is its one container. A variable that takes a setting holds a reference to it, ${{NAME}}:
	// settings are variables of the service under their own names.
	Service compose.Service
	Notes   []string // what the file says that Servera does another way
}

// Setting is a ${VARIABLE} of the file, which a person fills in.
type Setting struct {
	Name     string
	Label    string
	Default  string
	Required bool
	Secret   bool
	Group    string // filled in together with the others of its group, or not at all
}

var (
	variableName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	upperName    = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)
	hostName     = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{0,61}[a-z0-9]$`)
	digest       = regexp.MustCompile(`@sha256:[0-9a-f]{64}$`)
)

// Parse reads and checks a file. Each error is a sentence about the file for the person who installs or
// writes it.
func Parse(ctx context.Context, content []byte) (*File, error) {
	doc, err := one(content)
	if err != nil {
		return nil, err
	}
	f := &File{}
	if err := f.head(doc); err != nil {
		return nil, err
	}
	service, err := container(doc)
	if err != nil {
		return nil, err
	}
	if err := f.environment(service, wordsOf(doc, "labels"), wordsOf(doc, "groups")); err != nil {
		return nil, err
	}
	if err := outside(doc, service); err != nil {
		return nil, err
	}
	if err := f.plan(ctx, content, service); err != nil {
		return nil, err
	}
	return f, nil
}

// one is the file's only document. Compose's own reader checks its size before anything is written out.
func one(content []byte) (map[string]any, error) {
	if len(content) > compose.MaxSize {
		return nil, fmt.Errorf("the file is larger than %d KiB", compose.MaxSize>>10)
	}
	dec := yaml.NewDecoder(bytes.NewReader(content))
	var n yaml.Node
	if err := dec.Decode(&n); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, errors.New("the file is empty")
		}
		return nil, fmt.Errorf("the file is not valid YAML: %s", strings.TrimPrefix(err.Error(), "yaml: "))
	}
	if err := dec.Decode(new(yaml.Node)); !errors.Is(err, io.EOF) {
		return nil, errors.New("the file has more than one YAML document: an extension is one")
	}
	if err := plain(&n); err != nil {
		return nil, err
	}
	var doc map[string]any
	if err := n.Decode(&doc); err != nil {
		return nil, fmt.Errorf("the file is not a Compose file: %s", strings.TrimPrefix(err.Error(), "yaml: "))
	}
	return doc, nil
}

// plain refuses what makes a file read differently from how it looks: tags such as !reset and !!binary, the
// merge key, and anchors, which can also write a small file out into an endless one.
func plain(n *yaml.Node) error {
	if n.Kind == yaml.AliasNode || n.Anchor != "" {
		return fmt.Errorf("line %d uses a YAML anchor or alias: write the value out", n.Line)
	}
	if strings.HasPrefix(n.Tag, "!") && !strings.HasPrefix(n.Tag, "!!") {
		return fmt.Errorf("line %d has the tag %s: an extension's file has none", n.Line, n.Tag)
	}
	if n.Style&yaml.TaggedStyle != 0 {
		return fmt.Errorf("line %d has the tag %s: an extension's file has none", n.Line, n.ShortTag())
	}
	if n.Kind == yaml.ScalarNode && strings.ContainsRune(n.Value, 0) {
		return fmt.Errorf("line %d has a character that no program can be given", n.Line)
	}
	if n.Kind == yaml.MappingNode {
		for i := 0; i < len(n.Content); i += 2 {
			if n.Content[i].Value == "<<" {
				return fmt.Errorf("line %d merges with <<: write the keys out", n.Content[i].Line)
			}
		}
	}
	for _, c := range n.Content {
		if err := plain(c); err != nil {
			return err
		}
	}
	return nil
}

// ---- x-servera -------------------------------------------------------------------------------

var headKeys = []string{"contract", "level", "version", "about", "permissions", "links", "public", "variables", "labels", "groups"}

// head reads x-servera, which says what the extension is and wants.
func (f *File) head(doc map[string]any) error {
	x, _ := doc["x-servera"].(map[string]any)
	if x["extension"] == nil {
		return errors.New("this file is not an extension's: it has no x-servera.extension")
	}
	e, ok := x["extension"].(map[string]any)
	if !ok {
		return errors.New("x-servera.extension must have keys, such as contract and about")
	}
	for _, k := range slices.Sorted(maps.Keys(x)) {
		if k != "name" && k != "extension" {
			return fmt.Errorf("x-servera.%s is not known: an extension's file has name and extension there", k)
		}
	}
	// The version first: a file for a newer Servera may well have keys this one does not know.
	var err error
	if f.Contract, err = number(e, "contract"); err != nil {
		return err
	}
	if f.Contract > Contract {
		return errors.New("this extension needs a newer Servera: update Servera, then install it")
	}
	if f.Level, err = number(e, "level"); err != nil {
		return err
	}
	if f.Level > extui.Level {
		return errors.New("this extension's pages need a newer Servera: update Servera, then install it")
	}
	for _, k := range slices.Sorted(maps.Keys(e)) {
		if !slices.Contains(headKeys, k) {
			return fmt.Errorf("x-servera.extension.%s is not known: the keys are %s", k, strings.Join(headKeys, ", "))
		}
	}
	if f.Name, err = said("x-servera.name", x["name"], maxName); err != nil {
		return err
	}
	if f.About, err = said("x-servera.extension.about", e["about"], maxAbout); err != nil {
		return err
	}
	if f.Version, err = said("x-servera.extension.version", e["version"], maxVersion); err != nil {
		return err
	}
	if f.Permissions, err = texts(e, "permissions"); err != nil {
		return err
	}
	for _, p := range f.Permissions {
		if !slices.Contains(permissions, p) {
			return fmt.Errorf("the permission %q is not known: there are %s. A newer Servera may have it", p, strings.Join(permissions, ", "))
		}
	}
	if err := f.links(e); err != nil {
		return err
	}
	if e["public"] != nil {
		if f.Public, err = number(e, "public"); err != nil {
			return err
		}
		if f.Public > math.MaxUint16 {
			return fmt.Errorf("x-servera.extension.public must be a port, and %d is none", f.Public)
		}
	}
	return f.variables(e)
}

func (f *File) links(e map[string]any) error {
	var err error
	if f.Links, err = texts(e, "links"); err != nil {
		return err
	}
	if len(f.Links) > maxLinks {
		return fmt.Errorf("x-servera.extension.links has %d hosts, at most %d", len(f.Links), maxLinks)
	}
	for i, l := range f.Links {
		host := strings.ToLower(l)
		if _, err := netip.ParseAddr(host); err == nil || !hostName.MatchString(host) {
			return fmt.Errorf("x-servera.extension.links: %q is not a host. Write only the name, such as docs.example.com", l)
		}
		f.Links[i] = host
	}
	return nil
}

func (f *File) variables(e map[string]any) error {
	var err error
	if f.Variables, err = texts(e, "variables"); err != nil {
		return err
	}
	wants := slices.Contains(f.Permissions, "own-variables")
	switch {
	case !wants && len(f.Variables) > 0:
		return errors.New("x-servera.extension.variables needs the permission own-variables")
	case wants && len(f.Variables) == 0:
		return errors.New("the permission own-variables needs x-servera.extension.variables: the names it may add")
	case len(f.Variables) > maxVariables:
		return fmt.Errorf("x-servera.extension.variables has %d names, at most %d", len(f.Variables), maxVariables)
	}
	for _, name := range f.Variables {
		if err := OwnVariable(name); err != nil {
			return err
		}
	}
	return nil
}

func number(e map[string]any, key string) (int, error) {
	n, ok := e[key].(int)
	if !ok || n < 1 {
		return 0, fmt.Errorf("x-servera.extension.%s must be a whole number from 1", key)
	}
	return n, nil
}

// said is one line of plain words. A version may be written as a number.
func said(at string, v any, most int) (string, error) {
	var s string
	switch v := v.(type) {
	case string:
		s = strings.TrimSpace(v)
	case int, float64:
		s = fmt.Sprint(v)
	case nil:
	default:
		return "", fmt.Errorf("%s must be text", at)
	}
	switch {
	case s == "":
		return "", fmt.Errorf("%s is missing", at)
	case utf8.RuneCountInString(s) > most:
		return "", fmt.Errorf("%s has %d letters, at most %d", at, utf8.RuneCountInString(s), most)
	case !Plain(s):
		return "", fmt.Errorf("%s must be plain text on one line", at)
	}
	return strings.Join(strings.Fields(s), " "), nil // two spaces, or a wider one, look like one
}

// Plain says whether a text shows all there is of it.
func Plain(s string) bool { return !strings.ContainsFunc(s, unwanted) }

// unwanted are characters that cannot be seen or that turn the direction of what follows: a name with one
// can look like another. Some of them count as letters, such as the Hangul filler.
func unwanted(r rune) bool {
	return !unicode.IsGraphic(r) || r == '\u2028' || r == '\u2029' || r == '\u2800' ||
		unicode.In(r, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector)
}

// texts is a list of different texts.
func texts(e map[string]any, key string) ([]string, error) {
	if e[key] == nil {
		return []string{}, nil
	}
	list, ok := e[key].([]any)
	if !ok {
		return nil, fmt.Errorf("x-servera.extension.%s must be a list", key)
	}
	out := make([]string, 0, len(list))
	for _, v := range list {
		s, ok := v.(string)
		if !ok || s == "" {
			return nil, fmt.Errorf("x-servera.extension.%s must be a list of names", key)
		}
		if slices.Contains(out, s) {
			return nil, fmt.Errorf("x-servera.extension.%s has %s twice", key, s)
		}
		out = append(out, s)
	}
	return out, nil
}

// ---- The container ---------------------------------------------------------------------------

// serviceKeys are what Servera does as the file says it.
var serviceKeys = []string{"image", "environment", "command", "entrypoint", "volumes", "expose", "healthcheck", "restart",
	"user", "working_dir", "shm_size", "stop_grace_period", "mem_limit", "cpus", "deploy"}

// left are what only a run by hand needs, or what makes a container smaller: nothing is lost without them.
var left = []string{"container_name", "hostname", "labels", "annotations", "logging", "init", "platform", "pull_policy", "read_only", "cap_drop", "stdin_open", "tty"}

// hostRights are what would give a container something of its server.
var hostRights = []string{"privileged", "cap_add", "devices", "device_cgroup_rules", "gpus", "runtime", "network_mode", "networks", "pid", "ipc", "uts",
	"userns_mode", "cgroup", "cgroup_parent", "security_opt", "sysctls", "ulimits", "volumes_from", "group_add", "extra_hosts", "dns", "dns_opt", "dns_search",
	"external_links", "links", "oom_kill_disable", "oom_score_adj", "use_api_socket", "credential_spec", "isolation", "blkio_config", "storage_opt", "mac_address"}

func container(doc map[string]any) (map[string]any, error) {
	for _, k := range slices.Sorted(maps.Keys(doc)) {
		if !slices.Contains([]string{"name", "version", "services", "volumes", "x-servera"}, k) {
			return nil, fmt.Errorf("%s is not for an extension: its file has services, volumes and x-servera", k)
		}
	}
	services, _ := doc["services"].(map[string]any)
	if len(services) != 1 {
		return nil, fmt.Errorf("the file has %d services: an extension is one container", len(services))
	}
	name := slices.Collect(maps.Keys(services))[0]
	sv, _ := services[name].(map[string]any)
	if sv == nil {
		return nil, fmt.Errorf("the service %s says nothing: it needs an image", name)
	}
	for _, k := range slices.Sorted(maps.Keys(sv)) {
		switch {
		case k == "build":
			return nil, errors.New("the service is built from source, and an extension runs a published image: publish it and name it under image")
		case k == "ports":
			return nil, errors.New("the service opens ports on its server: remove ports, and name the port that wants a public address in x-servera.extension.public")
		case slices.Contains(hostRights, k):
			return nil, fmt.Errorf("the service asks for %s, a right on its server that no extension gets", k)
		case !slices.Contains(serviceKeys, k) && !slices.Contains(left, k):
			return nil, fmt.Errorf("the service has %s, which an extension cannot use", k)
		}
	}
	image, _ := sv["image"].(string)
	switch {
	case image == "":
		return nil, errors.New("the service has no image")
	case strings.Contains(image, "$"):
		return nil, errors.New("the image depends on a setting: write its full name, so that everybody installs the same one")
	case strings.Contains(image, "@") && !digest.MatchString(image):
		return nil, fmt.Errorf("the image %s has a digest that is none: it ends with @sha256: and 64 letters", image)
	}
	if err := small(sv); err != nil {
		return nil, err
	}
	return sv, volumes(doc, sv)
}

// small lets deploy limit what it uses and nothing else: a second container would take the orders of the
// first, and a device is a right on the server.
func small(sv map[string]any) error {
	deploy, ok := sv["deploy"].(map[string]any)
	if !ok && sv["deploy"] != nil {
		return errors.New("deploy must have keys, such as resources")
	}
	for _, k := range slices.Sorted(maps.Keys(deploy)) {
		if k != "resources" {
			return fmt.Errorf("the service has deploy.%s: an extension runs as one container, and only its resources can be limited there", k)
		}
	}
	resources, _ := deploy["resources"].(map[string]any)
	for _, k := range slices.Sorted(maps.Keys(resources)) {
		if k != "limits" {
			return fmt.Errorf("the service has deploy.resources.%s: an extension can have limits only", k)
		}
	}
	limits, _ := resources["limits"].(map[string]any)
	for _, k := range slices.Sorted(maps.Keys(limits)) {
		if k != "cpus" && k != "memory" {
			return fmt.Errorf("the service has deploy.resources.limits.%s: cpus and memory can be limited", k)
		}
	}
	return nil
}

// volumes are named ones and nothing of the server.
func volumes(doc, sv map[string]any) error {
	if doc["volumes"] != nil {
		named, ok := doc["volumes"].(map[string]any)
		if !ok {
			return errors.New("volumes must name volumes")
		}
		for _, name := range slices.Sorted(maps.Keys(named)) {
			if named[name] == nil {
				continue
			}
			if m, ok := named[name].(map[string]any); !ok || len(m) > 0 {
				return fmt.Errorf("the volume %s has options: an extension gets a new, empty volume, so write only its name", name)
			}
		}
	}
	if sv["volumes"] == nil {
		return nil
	}
	list, ok := sv["volumes"].([]any)
	if !ok {
		return errors.New("the service's volumes must be a list")
	}
	if len(list) > 1 { // a service with more cannot go to another server
		return fmt.Errorf("the service has %d volumes: an extension keeps what it needs on one", len(list))
	}
	for _, v := range list {
		from, to := "", ""
		switch v := v.(type) {
		case string:
			parts := strings.Split(v, ":")
			if len(parts) == 1 {
				to = parts[0]
			} else {
				from, to = parts[0], parts[1]
			}
			if len(parts) > 2 && parts[2] != "rw" {
				return fmt.Errorf("the volume %s has options: write only its name and its directory", v)
			}
		case map[string]any:
			for _, k := range slices.Sorted(maps.Keys(v)) {
				if k != "type" && k != "source" && k != "target" {
					return fmt.Errorf("a volume has %s: write only its type, source and target", k)
				}
			}
			if v["type"] == "bind" {
				return errors.New("the service wants a directory of its server: no extension gets one, so use a named volume")
			}
			if v["type"] != "volume" {
				return errors.New("a volume must be of the type volume")
			}
			from, _ = v["source"].(string)
			to, _ = v["target"].(string)
		default:
			return errors.New("a volume must be a name and a directory, such as data:/data")
		}
		if strings.ContainsAny(from, `/\~.$`) {
			return fmt.Errorf("the service wants %s of its server: no extension gets a directory or file of one, so use a named volume", from)
		}
		if !strings.HasPrefix(to, "/") || to == "/" || strings.ContainsAny(to, "$:") || path.Clean(to) != strings.TrimSuffix(to, "/") {
			return fmt.Errorf("the volume at %q needs a directory in the container, such as /data", to)
		}
		if top, _, _ := strings.Cut(to[1:], "/"); top == "proc" || top == "sys" || top == "dev" {
			return fmt.Errorf("the volume at %s is where Linux keeps its own: use another directory, such as /data", to)
		}
	}
	return nil
}

// ---- Settings --------------------------------------------------------------------------------

// wordsOf is what x-servera.extension says about the settings under a key.
func wordsOf(doc map[string]any, key string) any {
	x, _ := doc["x-servera"].(map[string]any)
	e, _ := x["extension"].(map[string]any)
	return e[key]
}

// part is a dollar sign in a value: one that is meant, a setting, or anything else.
var part = regexp.MustCompile(`\$(?:(\$)|\{([A-Za-z_][A-Za-z0-9_]*)(?:(:?[-?])([^${}]*))?\}|([A-Za-z_][A-Za-z0-9_]*))?`)

// environment reads the service's variables: the ${NAMES} in them are the extension's settings.
func (f *File) environment(sv map[string]any, labels, groups any) error {
	values := map[string]string{}
	add := func(name, value string) error {
		switch {
		case !variableName.MatchString(name):
			return fmt.Errorf("environment: %q is not a variable's name", name)
		case ofServera(name):
			return fmt.Errorf("environment: %s is a name of Servera's, which gives the extension its own: use another name", name)
		}
		if _, twice := values[name]; twice {
			return fmt.Errorf("environment: %s is there twice", name)
		}
		values[name] = value
		return nil
	}
	missing := func(name string) error {
		return fmt.Errorf("environment: %s has no value. Write %s: ${%s} to ask for it at installing", name, name, name)
	}
	switch env := sv["environment"].(type) {
	case nil:
	case map[string]any:
		for _, name := range slices.Sorted(maps.Keys(env)) {
			if env[name] == nil {
				return missing(name)
			}
			switch env[name].(type) {
			case string, int, int64, uint64, float64, bool:
			default:
				return fmt.Errorf("environment: %s must be text or a number", name)
			}
			if err := add(name, fmt.Sprint(env[name])); err != nil {
				return err
			}
		}
	case []any:
		for _, line := range env {
			s, _ := line.(string)
			name, value, ok := strings.Cut(s, "=")
			if !ok {
				return missing(name)
			}
			if err := add(name, value); err != nil {
				return err
			}
		}
	default:
		return errors.New("environment must be a list of variables")
	}

	settings := map[string]*Setting{}
	for _, name := range slices.Sorted(maps.Keys(values)) {
		for _, m := range part.FindAllStringSubmatch(values[name], -1) {
			if m[1] != "" {
				continue // $$ is a dollar sign
			}
			st := Setting{Name: m[2] + m[5], Default: m[4], Required: !strings.HasSuffix(m[3], "-")}
			if st.Required {
				st.Default = "" // what stands there is Compose's message
			}
			switch {
			case st.Name == "":
				return fmt.Errorf("environment: %s has a $ that is no setting. Settings are ${NAME}, ${NAME:-default} and ${NAME:?}, and $$ is a dollar sign", name)
			case ofServera(st.Name):
				return fmt.Errorf("environment: ${%s} is a name of Servera's: a setting needs another", st.Name)
			}
			if same, there := values[st.Name]; there && same != m[0] {
				return fmt.Errorf("environment: %s is a setting and also a variable with another value: give one of them another name", st.Name)
			}
			// Where it goes can say that it is a secret when its own name does not.
			st.Secret = compose.SecretName(st.Name) || compose.SecretName(name)
			if was := settings[st.Name]; was != nil {
				if was.Default != st.Default || was.Required != st.Required {
					return fmt.Errorf("environment: ${%s} is there twice with different defaults", st.Name)
				}
				was.Secret = was.Secret || st.Secret
				continue
			}
			settings[st.Name] = &st
		}
	}
	if len(settings) > maxSettings {
		return fmt.Errorf("the extension has %d settings, at most %d", len(settings), maxSettings)
	}
	names, ok := labels.(map[string]any)
	if !ok && labels != nil {
		return errors.New("x-servera.extension.labels must be names and what they are called")
	}
	for _, name := range slices.Sorted(maps.Keys(names)) {
		if settings[name] == nil {
			return fmt.Errorf("x-servera.extension.labels names %s, which is no setting: no variable of the service has ${%s}", name, name)
		}
		label, err := said("x-servera.extension.labels."+name, names[name], maxLabel)
		if err != nil {
			return err
		}
		settings[name].Label = label
	}
	if err := grouped(settings, groups); err != nil {
		return err
	}
	f.Settings = []Setting{}
	for _, name := range slices.Sorted(maps.Keys(settings)) {
		st := *settings[name]
		if st.Secret && st.Default != "" {
			return fmt.Errorf("environment: the secret %s has a default, which everybody could read in the file: remove it", name)
		}
		if st.Label == "" {
			st.Label = name
		}
		f.Settings = append(f.Settings, st)
	}
	return nil
}

// grouped puts settings into the groups that a person adds one by one, such as one for each provider.
func grouped(settings map[string]*Setting, groups any) error {
	const at = "x-servera.extension.groups"
	names, ok := groups.(map[string]any)
	if !ok && groups != nil {
		return errors.New(at + " must be names, each with a list of settings")
	}
	for _, name := range slices.Sorted(maps.Keys(names)) {
		if _, err := said(at, name, maxLabel); err != nil {
			return err
		}
		of, err := texts(names, name)
		if err != nil || len(of) == 0 {
			return fmt.Errorf("%s: %s must be a list of settings", at, name)
		}
		for _, s := range of {
			switch st := settings[s]; {
			case st == nil:
				return fmt.Errorf("%s: %s names %s, which is no setting: no variable of the service has ${%s}", at, name, s, s)
			case st.Group != "":
				return fmt.Errorf("%s: %s is there twice", at, s)
			case st.Required || st.Default != "":
				return fmt.Errorf("%s: %s must be written ${%s:-}, since nobody has to add its group", at, s, s)
			default:
				st.Group = name
			}
		}
	}
	return nil
}

// outside refuses settings anywhere but in the environment: a command can be read by everybody who sees the
// service, and an image or a directory is something that was agreed to.
func outside(doc, sv map[string]any) error {
	var look func(at string, v any) error
	look = func(at string, v any) error {
		switch v := v.(type) {
		case string:
			for _, m := range part.FindAllStringSubmatch(v, -1) {
				if m[1] == "" {
					return fmt.Errorf("%s has %s: a setting can only be in environment, and a dollar sign is written $$", at, m[0])
				}
			}
		case []any:
			for _, x := range v {
				if err := look(at, x); err != nil {
					return err
				}
			}
		case map[string]any:
			for _, k := range slices.Sorted(maps.Keys(v)) {
				if err := look(at+"."+k, v[k]); err != nil {
					return err
				}
			}
		}
		return nil
	}
	for _, k := range slices.Sorted(maps.Keys(doc)) {
		if k != "services" {
			if err := look(k, doc[k]); err != nil {
				return err
			}
		}
	}
	for _, k := range slices.Sorted(maps.Keys(sv)) {
		if k != "environment" {
			if err := look(k, sv[k]); err != nil {
				return err
			}
		}
	}
	return nil
}

// ---- The plan --------------------------------------------------------------------------------

// standsFor is what a setting is while Compose reads the file: a reference would be read as a variable.
func standsFor(name string) string { return "servera-setting<" + name + ">" }

// plan lets the Compose import say what the container becomes.
func (f *File) plan(ctx context.Context, content []byte, service map[string]any) error {
	values := map[string]string{}
	for _, st := range f.Settings {
		values[st.Name] = standsFor(st.Name)
	}
	// No versions are offered and no buckets, so a database's image stays the plain container it is here.
	p, err := compose.Parse(ctx, content, values, compose.Options{})
	if err != nil {
		return err
	}
	if len(p.Services) != 1 {
		return errors.New("the file has no service that runs")
	}
	sv := p.Services[0]
	if sv.Managed {
		return errors.New("the service is a database: an extension is an app, and keeps what it needs on a volume")
	}
	for k, v := range sv.Variables {
		for _, st := range f.Settings {
			v = strings.ReplaceAll(v, standsFor(st.Name), "${{"+st.Name+"}}")
		}
		sv.Variables[k] = v
	}
	for _, v := range sv.Volumes {
		if v.Bind {
			return fmt.Errorf("the service wants %s of its server: no extension gets one, so use a named volume", v.Source)
		}
	}
	command := sv.StartCommand + compose.ShellJoin(sv.Command)
	if n := len(command); n > maxCommand {
		return fmt.Errorf("the command has %d letters, at most %d: put it into the image", n, maxCommand)
	}
	if !Plain(strings.NewReplacer("\n", " ", "\t", " ").Replace(command)) {
		return errors.New("the command has characters that nobody sees")
	}
	sv.Title, sv.Port = f.Name, f.Public
	sv.Public = ""
	if f.Public > 0 {
		sv.Public = "domain"
	}
	f.Notes = []string{}
	for _, n := range sv.NotCarried {
		if n.What == "container_name" {
			continue // nobody calls it by that name, and its card has the extension's
		}
		why, _, _ := strings.Cut(n.Why, "; ") // what follows is what an app's owner could set
		f.Notes = append(f.Notes, n.What+": "+why)
	}
	// Whoever reads the file may count on these, so it is said that they do not hold.
	var free []string
	for _, k := range []string{"cap_drop", "read_only"} {
		if service[k] != nil && service[k] != false {
			free = append(free, k)
		}
	}
	if len(free) > 0 {
		f.Notes = append(f.Notes, strings.Join(free, " and ")+": not carried over, it runs with the rights of any app here")
	}
	f.Service = sv
	return nil
}
