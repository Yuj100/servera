package home

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTheMarkIsReadBack(t *testing.T) {
	dir := t.TempDir()
	if _, there, err := Read[Retired](dir, RetiredFile); there || err != nil {
		t.Fatalf("nothing there: %v, %v", there, err)
	}
	if err := Write(dir, RetiredFile, Retired{To: "big", Term: 3}); err != nil {
		t.Fatal(err)
	}
	if r, there, err := Read[Retired](dir, RetiredFile); err != nil || !there || r.To != "big" || r.Term != 3 {
		t.Fatalf("%+v, %v, %v", r, there, err)
	}
	// A mark nobody can read still means that somebody stopped this home.
	if err := os.WriteFile(filepath.Join(dir, RetiredFile), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, there, err := Read[Retired](dir, RetiredFile); !there || err != nil {
		t.Fatalf("a broken mark: %v, %v; want it to count", there, err)
	}
	if err := errors.Join(Remove(dir, RetiredFile), Remove(dir, RetiredFile)); err != nil {
		t.Fatal(err)
	}
}

// While the mover holds the lock no control plane runs, and it gets it only when none does.
func TestOneOfThemHoldsTheLock(t *testing.T) {
	dir := t.TempDir()
	run, err := Run(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 80*time.Millisecond)
	defer cancel()
	if f, err := Hold(ctx, dir); err == nil {
		f.Close()
		t.Fatal("held while a control plane runs")
	}
	time.AfterFunc(50*time.Millisecond, func() { run.Close() })
	held, err := Hold(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Run(dir); !errors.Is(err, ErrHeld) {
		t.Fatalf("a control plane started while it was held: %v", err)
	}
	held.Close()
	again, err := Run(dir)
	if err != nil {
		t.Fatal(err)
	}
	again.Close()
}

func TestOnlyTheInstallationsKeyProvesATerm(t *testing.T) {
	key := Key([]byte("secret"))
	p := Prove(key, "i", 4)
	if !Proven(key, "i", 4, p) {
		t.Fatal("its own proof is refused")
	}
	if Proven(key, "i", 5, p) || Proven(key, "j", 4, p) || Proven(Key([]byte("other")), "i", 4, p) || Proven(key, "i", 4, "") {
		t.Fatal("a proof of something else is taken")
	}
}

func TestForwardPassesOnAndAnswersWhenNobodyIsThere(t *testing.T) {
	back := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_, _ = w.Write(append([]byte(r.Host+" "), b...))
	}))
	defer back.Close()
	to := back.Listener.Addr().String()
	serve := func(f *Forward) string {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		go func() { _ = f.Serve(t.Context(), ln) }()
		return ln.Addr().String()
	}
	ask := func(addr string) (int, string, error) {
		req, _ := http.NewRequest(http.MethodPost, "http://"+addr+"/x", strings.NewReader("body"))
		req.Host = "app.example.com"
		c := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
		resp, err := c.Do(req)
		if err != nil {
			return 0, "", err
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b), err
	}
	if s, b, err := ask(serve(&Forward{Dial: DialTo(to)})); err != nil || s != 200 || b != "app.example.com body" {
		t.Fatalf("%d %q %v", s, b, err)
	}
	away := Away(func() Progress { return Progress{To: "big"} })
	if s, _, err := ask(serve(&Forward{Dial: DialTo(""), Away: away})); err != nil || s != http.StatusServiceUnavailable {
		t.Fatalf("nobody there: %d %v", s, err)
	}
	if _, _, err := ask(serve(&Forward{Dial: DialTo(to), Allow: netip.MustParsePrefix("10.127.0.0/16")})); err == nil {
		t.Fatal("a connection from elsewhere was let through")
	}
}
