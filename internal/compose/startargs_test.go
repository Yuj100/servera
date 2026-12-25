package compose

import (
	"slices"
	"testing"
)

// A command written as a list runs as Docker runs it, without a shell; one written as text stays a
// start command, and so does what mixes the two.
func TestCommandWrittenAsAList(t *testing.T) {
	p, err := Parse(t.Context(), []byte(`
services:
  list: {image: a, entrypoint: ["/app", "--name=$${HOME}"], command: ["two words", "*"]}
  lines:
    image: a
    entrypoint:
      - /app
      - ${VALUE}
  text: {image: a, entrypoint: /app --all}
  mixed: {image: a, entrypoint: ["/app"], command: serve now}
  command: {image: a, command: ["serve", "$${HOME}"]}
  emptied: {image: a, entrypoint: [], command: ["/app", "serve"]}
  emptytext: {image: a, entrypoint: "", command: ["/app", "serve"]}
  emptyword: {image: a, entrypoint: [""], command: ["/app", "serve"]}
  emptiedtext: {image: a, entrypoint: [], command: /app serve}
  nocommand: {image: a, entrypoint: ["/app"], command: ""}
  commandtext: {image: a, command: serve now}
  none: {image: a}
`), map[string]string{"VALUE": "a b"}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for i := range p.Services { // as the server does with an image whose entrypoint is /entry
		if sv := &p.Services[i]; sv.NeedsEntrypoint {
			sv.Start(append([]string{"/entry"}, sv.Command...))
		}
	}
	for name, want := range map[string][]string{
		"list": {"/app", "--name=${HOME}", "two words", "*"}, "lines": {"/app", "a b"}, "command": {"/entry", "serve", "${HOME}"},
		"emptied": {"/app", "serve"}, "emptytext": {"/app", "serve"}, "emptyword": {"/app", "serve"}, "nocommand": {"/app"},
		"text": nil, "mixed": nil, "commandtext": nil, "emptiedtext": nil, "none": nil,
	} {
		if got := service(t, p, name).StartArgs; !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	for name, want := range map[string]string{"text": "exec /app --all", "mixed": "exec /app serve now", "commandtext": "exec /entry serve now", "emptiedtext": "exec /app serve", "none": ""} {
		if got := service(t, p, name).StartCommand; got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}

// Docker runs the image's CMD alone where a file empties the entrypoint and writes no command. Servera does not
// know that one, so it says that the entrypoint still runs.
func TestAnEmptyEntrypointAloneIsNoted(t *testing.T) {
	p, err := Parse(t.Context(), []byte(`
services:
  list: {image: a, entrypoint: []}
  text: {image: a, entrypoint: ""}
  both: {image: a, entrypoint: [], command: [serve]}
  none: {image: a}
  "null": {image: a, entrypoint: null}
  db: {image: "postgres:17", entrypoint: []}
`), nil, Options{Offered: func(t string) []string { return offered[t] }})
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]int{"list": 1, "text": 1, "both": 0, "none": 0, "null": 0, "db": 0} {
		sv := service(t, p, name)
		if len(sv.NotCarried) != want || want > 0 && (sv.NotCarried[0].What != "an empty entrypoint" || sv.StartCommand != "") {
			t.Errorf("%s: %q, notes %v", name, sv.StartCommand, sv.NotCarried)
		}
	}
}
