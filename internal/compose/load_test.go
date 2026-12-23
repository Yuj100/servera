package compose

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/compose-spec/compose-go/v2/types"
)

// inAFile is what the files of these tests hold: it must never be in an answer.
const inAFile = "text-of-a-local-file"

// localFiles writes files that show themselves when anything reads them: as variables, as labels, as
// a Compose file, or by what a parser says about them.
func localFiles(t *testing.T) map[string]string {
	t.Helper()
	dir, out := t.TempDir(), map[string]string{"DIR": t.TempDir()}
	for name, text := range map[string]string{
		"VARS":    "FIRST=" + inAFile + "\n",
		"BROKEN":  "X=${NOPE:?it says ${FIRST}}\n",
		"COMPOSE": "services:\n  base:\n    image: alpine\n    environment: {FROM: " + inAFile + "}\n    labels: {from: " + inAFile + "}\n",
	} {
		out[name] = filepath.Join(dir, name)
		if err := os.WriteFile(out[name], []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// TestAFileOpensNoOther gives each file a path in every place that takes one. Whether the path leads
// to something makes no difference, and nothing of it is in the answer.
func TestAFileOpensNoOther(t *testing.T) {
	files := localFiles(t)
	for name, text := range map[string]string{
		"label_file":                      "services: {a: {image: x, label_file: [VARS, BROKEN]}}",
		"label_file, one":                 "services: {a: {image: x, label_file: BROKEN}}",
		"label_file by a variable":        "services: {a: {image: x, label_file: ['${F}', BROKEN]}}",
		"label_file by an anchor":         "x-a: &a {label_file: [VARS, BROKEN]}\nservices: {a: {<<: *a, image: x}}",
		"label_file by extends":           "services: {b: {image: x, label_file: [VARS, BROKEN]}, a: {extends: b}}",
		"label_file in another document":  "services: {a: {image: x}}\n---\nservices: {a: {label_file: [VARS, BROKEN]}}",
		"label_file of a hook":            "services: {a: {image: x, pre_start: [{command: y, label_file: [VARS, BROKEN]}]}}",
		"label_file of a disabled one":    "services: {a: {image: x}, b: {image: x, profiles: [p], label_file: [VARS, BROKEN]}}",
		"env_file":                        "services: {a: {image: x, env_file: [VARS, BROKEN]}}",
		"env_file, long":                  "services: {a: {image: x, env_file: [{path: VARS, required: true}, {path: BROKEN, format: raw}]}}",
		"env_file of a hook":              "services: {a: {image: x, pre_start: [{command: y, env_file: [VARS, BROKEN]}]}}",
		"extends":                         "services: {a: {extends: {service: base, file: COMPOSE}}}",
		"extends, with an image":          "services: {a: {image: x, extends: {service: base, file: COMPOSE}}}",
		"extends a file that is none":     "services: {a: {image: x, extends: {service: base, file: BROKEN}}}",
		"extends a directory":             "services: {a: {image: x, extends: {service: base, file: DIR}}}",
		"extends by a variable":           "services: {a: {image: x, extends: {service: base, file: '${F}'}}}",
		"extends by an anchor":            "x-e: &e {service: base, file: COMPOSE}\nservices: {a: {image: x, extends: *e}, b: {image: x, extends: *e}}",
		"extends by a merged anchor":      "x-e: &e {file: COMPOSE}\nservices: {a: {image: x, extends: {<<: *e, service: base}}}",
		"extends by a list of anchors":    "x-e: &e {file: COMPOSE}\nservices: {a: {image: x, extends: {<<: [*e], service: base}}}",
		"extends by a service's anchor":   "x-s: &s {extends: {service: base, file: COMPOSE}}\nservices: {a: {<<: *s, image: x}}",
		"extends by a named key":          "x-k: &k extends\nservices: {a: {image: x, *k : {service: base, file: COMPOSE}}}",
		"extends in another document":     "services: {a: {image: x}}\n---\nservices: {a: {extends: {service: base, file: COMPOSE}}}",
		"extends of a job":                "services: {a: {image: x}}\njobs: {j: {extends: {service: base, file: COMPOSE}}}",
		"extends, overriding":             "services: {a: {image: x, extends: !override {service: base, file: COMPOSE}}}",
		"include":                         "include: [COMPOSE]\nservices: {a: {image: x}}",
		"include, long":                   "include: [{path: [COMPOSE], env_file: BROKEN, project_directory: DIR}]\nservices: {a: {image: x}}",
		"include in another document":     "services: {a: {image: x}}\n---\ninclude: [COMPOSE]\n",
		"a secret":                        "services: {a: {image: x, secrets: [s]}}\nsecrets: {s: {file: VARS}}",
		"a config":                        "services: {a: {image: x, configs: [s]}}\nconfigs: {s: {file: VARS}}",
		"develop":                         "services: {a: {image: x, develop: {watch: [{path: DIR, action: sync, target: /y}]}}}",
		"x-develop":                       "services: {a: {image: x, x-develop: {watch: [{path: DIR, action: sync, target: /y}]}}}",
		"credential_spec":                 "services: {a: {image: x, credential_spec: {file: VARS}}}",
		"a build":                         "services: {a: {build: {context: DIR, dockerfile: VARS, additional_contexts: {y: DIR}}}}",
		"a build's secret":                "services: {a: {build: {context: ., secrets: [s]}}}\nsecrets: {s: {file: VARS}}",
		"a volume":                        "services: {a: {image: x, volumes: ['VARS:/y', 'DIR:/z']}}",
		"a volume's driver":               "services: {a: {image: x, volumes: ['v:/y']}}\nvolumes: {v: {driver_opts: {type: none, o: bind, device: DIR}}}",
		"security_opt":                    "services: {a: {image: x, security_opt: ['seccomp:VARS']}}",
		"everything another service has":  "x-a: &a {label_file: VARS, env_file: VARS}\nservices: {b: {<<: *a, image: x}, a: {extends: {service: b}}}",
		"extends and label_file together": "services: {b: {image: x, label_file: BROKEN, extends: {service: base, file: COMPOSE}}, a: {extends: b}}",
	} {
		t.Run(name, func(t *testing.T) {
			answer := func(there bool) string {
				text, values := text, map[string]string{}
				for name, file := range files {
					if !there {
						file += "-gone"
					}
					text = strings.ReplaceAll(text, name, file)
					if name == "COMPOSE" || strings.Contains(text, "label_file: ['${F}'") && name == "VARS" {
						values["F"] = file
					}
				}
				p, err := Parse(context.Background(), []byte(text), values, opts())
				if err != nil && !strings.Contains(err.Error(), "no image here") && !strings.Contains(err.Error(), "jobs.j") {
					t.Errorf("not imported: %v", err)
				}
				out, _ := json.Marshal(p)
				return strings.ReplaceAll(fmt.Sprint(string(out), err), "-gone", "")
			}
			got, gone := answer(true), answer(false)
			if strings.Contains(got, inAFile) {
				t.Errorf("a local file was read: %s", got)
			}
			if got != gone {
				t.Errorf("a path that leads somewhere answers otherwise:\n%s\n%s", got, gone)
			}
		})
	}
}

// TestTheLibraryIsRefusedFiles goes past the first step: what it missed is still not opened.
func TestTheLibraryIsRefusedFiles(t *testing.T) {
	files := localFiles(t)
	src := &source{content: []byte("services: {a: {image: x, extends: {service: base, file: " + files["COMPOSE"] + "}}}")}
	if _, _, err := src.load(t.Context(), types.Mapping{}); err == nil || strings.Contains(err.Error(), files["COMPOSE"]) || !strings.Contains(err.Error(), "not part of the import") {
		t.Errorf("another file is refused: %v", err)
	}
	src.content = []byte("services: {a: {image: x, label_file: " + files["VARS"] + ", env_file: " + files["VARS"] + ", pre_start: [{command: y, label_file: " + files["VARS"] + "}]}}")
	p, left, err := src.load(t.Context(), types.Mapping{})
	if err != nil {
		t.Fatal(err)
	}
	if a := p.Services["a"]; len(a.LabelFiles)+len(a.EnvFiles)+len(a.PreStart) > 0 || len(left["a"]) != 3 {
		t.Errorf("the library is still given files to read: %+v, said %v", a.ContainerSpec, left)
	}
}

func TestWhatIsInFilesIsSaid(t *testing.T) {
	p, err := Parse(context.Background(), []byte(`
include: [./monitoring.yml]
x-logging: &logging
  # how much is kept
  logging: {driver: json-file}
services:
  base:
    image: ghcr.io/example/app:1.2
    environment: {TZ: UTC}
    ports: ["3000:3000"]
  web:
    <<: *logging
    extends: base
    environment: {MODE: web}
    label_file: ./web.labels
    env_file: [.env]
  worker:
    extends: {service: base}
    ports: !reset []
    command: >-
      node
      worker.js
  api:
    image: ghcr.io/example/api:2
    extends: {file: common.yml, service: logged}
    environment: {MODE: api}
    pre_start: [{command: ./migrate}]
`), nil, opts())
	if err != nil {
		t.Fatal(err)
	}
	web, worker, api := service(t, p, "web"), service(t, p, "worker"), service(t, p, "api")
	if web.Image != "ghcr.io/example/app:1.2" || web.Variables["TZ"] != "UTC" || web.Variables["MODE"] != "web" || web.Port != 3000 {
		t.Errorf("a service extends another of its own file: %+v", web)
	}
	if !hasNote(web, "label_file") || !hasNote(web, "env_file") || hasNote(web, "extends") {
		t.Errorf("notes of web: %v", web.NotCarried)
	}
	if worker.Port != 0 || strings.Join(worker.Command, " ") != "node worker.js" || len(worker.NotCarried) > 0 {
		t.Errorf("worker: %+v", worker)
	}
	if api.Variables["MODE"] != "api" || !hasNote(api, "extends: common.yml") || !hasNote(api, "pre_start") {
		t.Errorf("a service that extends one of another file keeps its own: %+v", api)
	}
	if len(p.Notes) != 1 || !strings.Contains(p.Notes[0], "includes") {
		t.Errorf("notes of the file: %v", p.Notes)
	}

	_, err = Parse(context.Background(), []byte("services: {web: {extends: {file: common.yml, service: app}}}"), nil, opts())
	if err == nil || !strings.Contains(err.Error(), "the service web has no image here: it extends one of common.yml") {
		t.Errorf("a service that is all in another file: %v", err)
	}

	// What a service misses through another is said of it too, also where that one is not imported.
	p, err = Parse(context.Background(), []byte(`
services:
  base: {image: x, profiles: [never], extends: {service: logged, file: common.yml}}
  middle: {extends: base, profiles: !reset []}
  web: {extends: middle}
  other: {image: y}
`), nil, opts())
	if err != nil {
		t.Fatal(err)
	}
	if !hasNote(service(t, p, "middle"), "extends: common.yml") || !hasNote(service(t, p, "web"), "extends: common.yml") || hasNote(service(t, p, "other"), "extends") {
		t.Errorf("notes: %+v", p.Services)
	}
}

// A config or a secret is called what its author likes.
func TestAConfigCalledExtends(t *testing.T) {
	for _, text := range []string{
		"services: {web: {image: x, configs: [extends]}}\nconfigs: {extends: {file: ./a}}",
		"services: {web: {image: x, secrets: [extends]}}\nsecrets: {extends: {file: ./a}}",
		"x-a: &a {extends: {file: ./a}}\nservices: {web: {image: x, configs: [extends], extends: {service: b, file: c.yml}}}\nconfigs: *a",
	} {
		if _, err := Parse(t.Context(), []byte(text), nil, opts()); err != nil {
			t.Errorf("%s: %v", text, err)
		}
	}
}

// TestVariablesAreThePersonsOwn: the environment of the process is nobody's value.
func TestVariablesAreThePersonsOwn(t *testing.T) {
	t.Setenv("OF_THE_PROCESS", inAFile)
	for _, text := range []string{
		"services: {a: {image: x, environment: {B: '${OF_THE_PROCESS}'}}}",
		"services: {a: {image: x, environment: {B: '${OF_THE_PROCESS:-none}', C: '${OF_THE_PROCESS:+some}'}}}",
		"services: {a: {image: x, environment: {B: '${NOPE:?it says ${OF_THE_PROCESS}}'}}}",
		"services: {a: {image: x, environment: [OF_THE_PROCESS]}}",
		"services: {a: {image: x, environment: {OF_THE_PROCESS: }}}",
		"services: {a: {image: x}}\n---\nservices: {a: {environment: {B: '${OF_THE_PROCESS}'}}}",
		"services: {a: {build: {context: ., args: [OF_THE_PROCESS]}}}",
		"services: {a: {image: x, secrets: [s]}}\nsecrets: {s: {environment: OF_THE_PROCESS}}",
		"services: {a: {image: x, configs: [s]}}\nconfigs: {s: {environment: OF_THE_PROCESS}}",
		"services: {a: {image: x, ports: ['${OF_THE_PROCESS}:80']}}",
	} {
		p, err := Parse(context.Background(), []byte(text), nil, opts())
		out, _ := json.Marshal(p)
		if got := fmt.Sprint(string(out), err); strings.Contains(got, inAFile) || strings.Contains(got, `"some"`) {
			t.Errorf("%s\nhas a variable of the process: %s", text, got)
		}
	}
}

func TestASmallFileStaysSmall(t *testing.T) {
	list := func(what string, n int) string {
		return "[" + strings.TrimSuffix(strings.Repeat(what+", ", n), ", ") + "]"
	}
	const web = "services: {web: {image: x, environment: {A: 1}}}\n"
	variables, extending, keys, marked := "", "", "", ""
	for i := range 2000 {
		variables += fmt.Sprintf("$V%d ", i)
		extending += fmt.Sprintf("  s%d: {extends: base}\n", i)
	}
	for i := range 7000 {
		keys += fmt.Sprintf("  b%d: 1\n", i)
	}
	for i := range 1000 {
		marked += fmt.Sprintf("  k%d: *e\n", i)
	}
	marked = "x-b:\n" + keys + "---\nx-e: &e {extends: {file: f}}\nx-a:\n" + marked
	for name, text := range map[string]string{
		"aliases of aliases":                     web + "x-a: &a " + list("1", 100) + "\nx-b: &b " + list("*a", 100) + "\nx-c: " + list("*b", 100),
		"aliases of a text":                      web + "x-a: &a " + strings.Repeat("y", 50_000) + "\nx-b: " + list("*a", 1000),
		"an anchor in itself":                    web + "x-a: &a {b: *a}",
		"extends of extends":                     "services:\n  base: {image: x, environment: " + list("A=1", 100) + "}\n" + extending,
		"deep lists":                             web + "x-a: " + strings.Repeat("[", 500) + strings.Repeat("]", 500),
		"many documents":                         web + strings.Repeat("---\nx-a: 1\n", 100),
		"a long list, many documents":            web + "x-a: " + list("1", 40_000) + "\n" + strings.Repeat("---\nx-b: 1\n", 7),
		"many resets":                            web + "x-a: " + list("!reset 1", 1000),
		"many extends of other files":            web + marked,
		"many extends of other files, unfilled":  "services: {web: {environment: {A: $UNSET}}}\n" + marked,
		"resets, and much to compare them with":  web + "x-b: " + list("1", 23_000) + "\n---\nx-a: " + list("!reset 1", 190),
		"resets, and ports to compare them with": "services: {web: {image: x, ports: ['1-30000']}}\n---\nx-a: " + list("!reset 1", 190),
		"many aliases of nothing":                web + "x-a: &a {}\nx-b: " + list("*a", 40_000),
		"many variables":                         "services: {web: {image: x, environment: {A: '" + variables + "'}}}",
		"defaults in defaults": "services: {web: {image: x, environment: {A: '" + strings.Repeat("${A:-", 3000) + strings.Repeat("}", 3000) +
			"'}}}",
		"a long value many times": "services: {web: {image: x, environment: {A: '" + strings.Repeat("$LONG", 1000) + "'}}}",
		"many ports":              "services: {web: {image: x, ports: " + list("1-60000", 20) + "}}",
		"many ports by a value":   "services: {web: {image: x, ports: " + list("'${PORTS}'", 20) + "}}",
		"many ports by extends":   "services: {b: {image: x, ports: [1-20000]}, c: {extends: b}, d: {extends: c}, e: {extends: d}}",
		"many ports by documents": "services: {web: {image: x, ports: [1-20000]}}\n" + strings.Repeat("---\nx-a: 1\n", 7),
	} {
		_, err := Parse(context.Background(), []byte(text), map[string]string{"LONG": strings.Repeat("y", 50_000), "PORTS": "1-60000/udp"}, opts())
		if err == nil || len(err.Error()) > 2*maxProblem {
			t.Errorf("%s: %.300v", name, err)
		} else if strings.HasPrefix(name, "many ports") && !strings.Contains(err.Error(), "too many ports") {
			t.Errorf("%s: the ports are not named: %v", name, err)
		} else if (strings.HasPrefix(name, "many extends") || strings.HasPrefix(name, "resets")) && !strings.Contains(err.Error(), "too many !reset") {
			t.Errorf("%s: refused for another reason: %v", name, err)
		}
	}

	// And what real files have is taken: a range of media ports, a long script, a certificate.
	p, err := Parse(context.Background(), []byte("services: {web: {image: x, ports: ['80:80', '16384-32768:16384-32768/udp'], environment: {A: $CERT, B: '"+
		strings.Repeat("echo ${NAME:-you}\n\n", 2000)+"'}}}"), map[string]string{"CERT": strings.Repeat("y", 100_000)}, opts())
	if err != nil || len(service(t, p, "web").Variables["A"]) != 100_000 || service(t, p, "web").Port != 80 {
		t.Errorf("a large file: %v", err)
	}

	// A relay's whole range counts for the services that have it, not for those that extend others.
	p, err = Parse(context.Background(), []byte(`
services:
  base: {image: x}
  web: {extends: base}
  worker: {extends: base}
  cron: {extends: base}
  api: {image: x, extends: {file: common.yml, service: api}, ports: !reset []}
  turn: {image: coturn/coturn, ports: ["3478:3478", "49152-65535:49152-65535/udp"]}
  turn2: {extends: turn}
`), nil, opts())
	if err != nil || len(p.Services) != 7 {
		t.Errorf("a relay beside services that extend one another: %v", err)
	}
}
