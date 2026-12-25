package agent

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/distribution/reference"
	"github.com/moby/moby/client"

	"github.com/servera-build/servera/internal/model"
	"github.com/servera-build/servera/internal/protocol"
)

// fakeImages answers for images as Docker does: a name leads to the image that has it, and a word that
// is no name to the image whose ID begins with it.
type fakeImages struct {
	names    map[string]string   // full name → ID
	registry map[string]string   // what a pull brings
	holds    map[string][]string // the images of an index, by its ID
	refusal  map[string]string   // what the registry says to who has not signed in
	classic  bool                // the store whose IDs are not the registry's digests
	noList   bool
	created  []string // the image of each container
	removed  []string
}

func fullName(ref string) string {
	named, err := reference.ParseNormalizedNamed(ref)
	if err != nil {
		return ref
	}
	return reference.TagNameOnly(named).String()
}

func (f *fakeImages) find(ref string) (string, bool) {
	if id, ok := f.names[fullName(ref)]; ok {
		return id, true
	}
	if repo, digest, ok := strings.Cut(fullName(ref), "@"); ok {
		for name, id := range f.names {
			if id == digest && strings.HasPrefix(name, strings.Split(repo, ":")[0]+":") {
				return id, true
			}
		}
	}
	for _, id := range f.names {
		if strings.HasPrefix(id, ref) || strings.HasPrefix(id, "sha256:"+ref) {
			return id, true
		}
	}
	return "", false
}

// manifests are the images that id is or, when it is an index, holds. Only the containerd store has them.
func (f *fakeImages) manifests(r *http.Request, id string) []map[string]any {
	if r.URL.Query().Get("manifests") != "1" || f.classic {
		return nil
	}
	held := f.holds[id]
	if held == nil {
		held = []string{id}
	}
	list := []map[string]any{}
	for _, m := range held {
		list = append(list, map[string]any{"ID": m, "Kind": "image", "Available": true})
	}
	return list
}

func (f *fakeImages) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	_, path, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/") // without the API's version
	w.Header().Set("Content-Type", "application/json")
	notFound := func() {
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"message":"no such image"}`)
	}
	switch {
	case path == "images/create":
		q := r.URL.Query()
		ref := q.Get("fromImage")
		if tag := q.Get("tag"); strings.HasPrefix(tag, "sha256:") {
			ref += "@" + tag
		} else if tag != "" {
			ref += ":" + tag
		}
		if msg := f.refusal[fullName(ref)]; msg != "" && r.Header.Get("X-Registry-Auth") == "" {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]string{"message": msg})
			return
		}
		id, ok := f.registry[fullName(ref)]
		if !ok {
			notFound()
			return
		}
		f.names[fullName(ref)] = id
		_, _ = io.WriteString(w, `{}`)
	case path == "images/json" && f.noList:
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"message":"no list"}`)
	case path == "images/json":
		tags := map[string][]string{}
		for name, id := range f.names {
			tags[id] = append(tags[id], strings.TrimPrefix(name, "docker.io/"))
		}
		list := []map[string]any{}
		for id, names := range tags {
			if slices.ContainsFunc(names, func(n string) bool { return strings.HasPrefix(n, "servera/") }) {
				list = append(list, map[string]any{"Id": id, "RepoTags": names, "Manifests": f.manifests(r, id)})
			}
		}
		_ = json.NewEncoder(w).Encode(list)
	case strings.HasPrefix(path, "images/"):
		ref, _ := url.PathUnescape(strings.TrimSuffix(strings.TrimPrefix(path, "images/"), "/json"))
		id, ok := f.find(ref)
		if !ok {
			notFound()
			return
		}
		if r.Method == http.MethodDelete {
			f.removed = append(f.removed, ref)
			delete(f.names, fullName(ref))
			_, _ = io.WriteString(w, `[]`)
			return
		}
		tags, digests := []string{}, []string{}
		for _, name := range slices.Sorted(maps.Keys(f.names)) {
			if f.names[name] != id {
				continue
			}
			repo, digest, pinned := strings.Cut(strings.TrimPrefix(name, "docker.io/"), "@")
			if !pinned {
				tags = append(tags, repo)
				repo, digest = repo[:strings.LastIndex(repo, ":")], id
				if f.classic {
					digest = "sha256:" + strings.Repeat("f", 64)
				}
			}
			digests = append(digests, repo+"@"+digest)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"Id": id, "RepoTags": tags, "RepoDigests": digests, "Manifests": f.manifests(r, id), "Architecture": runtime.GOARCH,
			"Config": map[string]any{"ExposedPorts": map[string]any{"80/tcp": map[string]any{}}}})
	case path == "containers/create":
		var in struct{ Image string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		f.created = append(f.created, in.Image)
		w.WriteHeader(http.StatusConflict) // far enough: nothing has to run
		_, _ = io.WriteString(w, `{"message":"stop here"}`)
	default:
		_, _ = io.WriteString(w, `{}`)
	}
}

const (
	svcA, svcB = "01a2617f-d163-72e1-b2d5-00000000000a", "01a2617f-d163-72e1-b2d5-00000000000b"
	depA, depB = "01a2617f-d163-72e1-b2d5-0000000000a1", "01a2617f-d163-72e1-b2d5-0000000000b1"
)

func newFakeImages(t *testing.T) (*fakeImages, *Runtime) {
	t.Helper()
	sum := func(s string) string { return "sha256:" + s + strings.Repeat("0", 64-len(s)) }
	f := &fakeImages{
		names: map[string]string{
			"docker.io/servera/" + svcA + ":" + depA: sum("ab7b"),
			"docker.io/servera/" + svcB + ":" + depB: sum("beef"),
			"docker.io/servera/postgres:18-dev":      sum("51"),
			"docker.io/acme/bundled:1":               sum("52"), // loaded from an offline bundle
			"docker.io/library/nginx:1":              sum("53"),
		},
		registry: map[string]string{
			"docker.io/library/nginx:1":                     sum("54"),
			"docker.io/library/dead:latest":                 sum("55"),
			"example.com/x:1":                               sum("ab7b"),
			"example.com/x@" + sum("ab7b"):                  sum("ab7b"),
			"docker.io/servera/" + svcA + "@" + sum("ab7b"): sum("ab7b"),
			"example.com/index:1":                           sum("61"),
			"example.com/index@" + sum("61"):                sum("61"),
			"example.com/ordinary:1":                        sum("62"),
		},
		holds: map[string][]string{
			sum("61"): {sum("63"), sum("ab7b")}, // one of another platform, and the build
			sum("62"): {sum("63"), sum("64")},
		},
	}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	c, err := client.New(client.WithHost("tcp://"+srv.Listener.Addr().String()), client.WithAPIVersion("1.48"))
	if err != nil {
		t.Fatal(err)
	}
	return f, NewRuntime(c, slog.New(slog.DiscardHandler), nil)
}

func TestImagesAServiceMayRun(t *testing.T) {
	digestA := "@sha256:ab7b" + strings.Repeat("0", 60)
	for _, c := range []struct {
		name, ref, service string
		refused            error // nil: it runs
		missing            bool  // refused because there is no such image
		ownElsewhere       bool  // a probe, which does not say the service, refuses it
	}{
		{name: "an ID", ref: digestA[1:], service: svcB, refused: model.ErrImageByID},
		{name: "an ID without its algorithm", ref: digestA[8:], service: svcB, refused: model.ErrImageByID},
		{name: "a short ID", ref: digestA[8:20], service: svcB, refused: model.ErrImageByID},
		{name: "the beginning of an ID", ref: "ab7b", service: svcB, missing: true},
		{name: "a word of hex digits that is an image", ref: "dead", service: svcB},
		{name: "another's build", ref: "servera/" + svcA + ":" + depA, service: svcB, refused: errOthersBuild},
		{name: "in full", ref: "docker.io/servera/" + svcA + ":" + depA, service: svcB, refused: errOthersBuild},
		{name: "with its digest", ref: "servera/" + svcA + ":" + depA + digestA, service: svcB, refused: errOthersBuild},
		{name: "a registry's name for another's build", ref: "example.com/x:1", service: svcB, refused: errOthersBuild},
		{name: "and with its digest", ref: "example.com/x" + digestA, service: svcB, refused: errOthersBuild},
		{name: "a registry's index that holds another's build", ref: "example.com/index:1", service: svcB, refused: errOthersBuild},
		{name: "and with the index's digest", ref: "example.com/index@sha256:61" + strings.Repeat("0", 62), service: svcB, refused: errOthersBuild},
		{name: "a registry's index of its own images", ref: "example.com/ordinary:1", service: svcB},
		{name: "a registry's index that holds its own build", ref: "example.com/index:1", service: svcA, ownElsewhere: true},
		{name: "its own build", ref: "servera/" + svcA + ":" + depA, service: svcA},
		{name: "a build, from an older control plane", ref: "servera/" + svcA + ":" + depA},
		{name: "a build's digest, from an older control plane", ref: "servera/" + svcA + digestA, refused: errOthersBuild},
		{name: "a registry's image", ref: "nginx:1", service: svcB},
		{name: "an offline bundle's image", ref: "acme/bundled:1", service: svcB},
		{name: "Servera's own image", ref: "servera/postgres:18-dev", service: svcB},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel() // a refused start waits before its second try
			check := func(how string, err error) {
				switch {
				case c.refused != nil:
					if !errors.Is(err, c.refused) {
						t.Errorf("%s: %v, want %v", how, err, c.refused)
					}
				case c.missing:
					if err == nil || errors.Is(err, errOthersBuild) || strings.Contains(err.Error(), "stop here") {
						t.Errorf("%s: %v, want no such image", how, err)
					}
				case err != nil && !strings.Contains(err.Error(), "stop here"):
					t.Errorf("%s: %v", how, err)
				}
			}
			for _, pull := range []bool{true, false} {
				_, r := newFakeImages(t)
				_, err := r.InspectImage(t.Context(), protocol.InspectImageRequest{Image: c.ref, ServiceID: c.service, Pull: pull}, func(string, string) {})
				check("inspect", err)
			}
			f, r := newFakeImages(t)
			check("exec", func() error {
				_, err := r.Exec(t.Context(), protocol.ExecRequest{Name: "job", Image: c.ref, ServiceID: c.service, Timeout: 1}, func(protocol.LogLine) {})
				return err
			}())
			check("probe", func() error {
				if c.ownElsewhere {
					return nil
				}
				if c.service != "" && c.refused == errOthersBuild && !strings.Contains(c.ref, "@") && strings.Contains(c.ref, "servera/") {
					return errOthersBuild // a probe follows the inspection and does not say the service
				}
				_, _, err := r.runProbe(t.Context(), c.ref, nil, "true", "", time.Minute)
				return err
			}())
			if c.service != "" {
				check("start", r.createWorkload(t.Context(), protocol.Workload{Name: "w", Image: c.ref, ServiceID: c.service, Command: []string{"true"}}))
			}
			if (c.refused != nil || c.missing) && len(f.created) > 0 {
				t.Errorf("containers of %q were made", f.created)
			}
			for _, img := range f.created {
				if model.NamedImage(img) != img {
					t.Errorf("Docker was given %q, which it can read as an ID", img)
				}
			}
		})
	}
}

// Docker keeps one copy of an image for all workspaces: one that the registry gives only to who signs in
// runs for the workspaces that can, and for one that ran that image before.
func TestCopyAnotherWorkspaceBrought(t *testing.T) {
	const (
		tag     = "example.com/private/api:1"
		denied  = "pull access denied for example.com/private/api, repository does not exist or may require 'docker login': denied"
		limited = "toomanyrequests: You have reached your pull rate limit"
		down    = "Get \"https://example.com/v2/\": dial tcp 192.0.2.1:443: connect: no route to host"
	)
	backoff := pullBackoff
	pullBackoff = nil
	t.Cleanup(func() { pullBackoff = backoff })
	digest := "sha256:71" + strings.Repeat("0", 62)
	pinned := "example.com/private/api@" + digest
	known := &protocol.ImageCopies{Known: []string{"sha256:other", digest}}
	for _, c := range []struct {
		name, ref, says, auth string
		copies                *protocol.ImageCopies
		runs                  bool
	}{
		{name: "one workspace", ref: tag, says: denied, runs: true},
		{name: "one workspace, a digest", ref: pinned, says: denied, runs: true},
		{name: "refused", ref: tag, says: denied, copies: &protocol.ImageCopies{}},
		{name: "refused, a digest", ref: pinned, says: denied, copies: &protocol.ImageCopies{}},
		{name: "refused, whoever else signs in", ref: tag, says: denied, copies: &protocol.ImageCopies{Unasked: true}},
		{name: "refused, another digest known", ref: tag, says: denied, copies: &protocol.ImageCopies{Known: []string{"sha256:other"}}},
		{name: "signed in", ref: tag, says: denied, auth: "x", copies: &protocol.ImageCopies{}, runs: true},
		{name: "signed in, a digest", ref: pinned, says: denied, auth: "x", copies: &protocol.ImageCopies{}, runs: true},
		{name: "ran before", ref: tag, says: denied, copies: known, runs: true},
		{name: "ran before, a digest", ref: pinned, says: denied, copies: known, runs: true},
		{name: "a limit, nobody signs in", ref: tag, says: limited, copies: &protocol.ImageCopies{Unasked: true}, runs: true},
		{name: "a limit, another signs in", ref: tag, says: limited, copies: &protocol.ImageCopies{}},
		{name: "out of reach, nobody signs in", ref: pinned, says: down, copies: &protocol.ImageCopies{Unasked: true}, runs: true},
		{name: "out of reach, another signs in", ref: pinned, says: down, copies: &protocol.ImageCopies{}},
		{name: "a failure nobody knows", ref: tag, says: "something else", copies: &protocol.ImageCopies{Unasked: true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, r := newFakeImages(t)
			f.names[tag], f.registry[tag], f.registry[pinned] = digest, digest, digest
			f.refusal = map[string]string{tag: c.says, pinned: c.says}
			_, err := r.InspectImage(t.Context(), protocol.InspectImageRequest{Image: c.ref, ServiceID: svcB, Pull: true, PullAuth: c.auth, Copies: c.copies}, func(string, string) {})
			if (err == nil) != c.runs {
				t.Errorf("runs: %v (%v), want %v", err == nil, err, c.runs)
			}
			if err != nil && f.names[tag] != digest {
				t.Error("the other workspace's copy is gone")
			}
		})
	}
}

// A name a refused pull left would lead to the image after its own service has let it go.
func TestRefusedPullLeavesNoName(t *testing.T) {
	for _, pull := range []bool{true, false} {
		f, r := newFakeImages(t)
		_, err := r.InspectImage(t.Context(), protocol.InspectImageRequest{Image: "example.com/x:1", ServiceID: svcB, Pull: pull}, func(string, string) {})
		if !errors.Is(err, errOthersBuild) || !slices.Equal(f.removed, []string{"example.com/x:1"}) {
			t.Errorf("pull %v: %v, removed %q", pull, err, f.removed)
		}
		if _, ok := f.names["docker.io/servera/"+svcA+":"+depA]; !ok {
			t.Error("the build itself is gone")
		}
	}
}

// Docker's classic store names an image by its config, which a registry's manifest can name too: the
// digests of the two names differ, and the image is one.
func TestBuildUnderARegistrysNameInTheClassicStore(t *testing.T) {
	for service, want := range map[string]error{svcA: nil, svcB: errOthersBuild, "": errOthersBuild} {
		f, r := newFakeImages(t)
		f.classic = true
		if _, err := r.serviceImage(t.Context(), "example.com/x:1", "", service); !errors.Is(err, want) {
			t.Errorf("for %q: %v, want %v", service, err, want)
		}
		if _, err := r.serviceImage(t.Context(), "nginx:1", "", service); err != nil {
			t.Errorf("a registry's own image for %q: %v", service, err)
		}
	}
}

// Without the list of what is here, nothing says whose image it is.
func TestImageListFails(t *testing.T) {
	f, r := newFakeImages(t)
	f.noList = true
	if _, err := r.serviceImage(t.Context(), "nginx:1", "", svcB); err == nil {
		t.Error("the image was allowed")
	}
}
