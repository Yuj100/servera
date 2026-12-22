package server

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// fakeMailServer takes mail from "ops", unencrypted, and hands over what it was given.
func fakeMailServer(t *testing.T, password string) (host string, port int, mail chan string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	mail = make(chan string, 10)
	signIn := base64.StdEncoding.EncodeToString([]byte("\x00ops\x00" + password))
	serve := func(c net.Conn) {
		defer c.Close()
		in := bufio.NewScanner(c)
		say := func(line string) { _, _ = fmt.Fprint(c, line+"\r\n") }
		say("220 mail.test ESMTP")
		var letter strings.Builder
		for in.Scan() {
			line := in.Text()
			switch verb, _, _ := strings.Cut(line, " "); verb {
			case "EHLO":
				say("250-mail.test\r\n250 AUTH PLAIN")
			case "AUTH":
				if line == "AUTH PLAIN "+signIn {
					say("235 2.7.0 Accepted")
				} else {
					say("535 5.7.8 Username and Password not accepted")
				}
			case "DATA":
				say("354 Go ahead")
				for in.Scan() && in.Text() != "." {
					letter.WriteString(in.Text() + "\n")
				}
				mail <- letter.String()
				say("250 2.0.0 OK")
			case "QUIT":
				say("221 2.0.0 Bye")
				return
			default:
				letter.WriteString(line + "\n")
				say("250 2.1.0 OK")
			}
		}
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go serve(c)
		}
	}()
	at := ln.Addr().(*net.TCPAddr)
	return at.IP.String(), at.Port, mail
}

// The email server is tried out before it is saved: a test goes to whoever sets it up, with the
// stored password where the form left it empty, but never for another account.
func TestCheckSMTP(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()
	owner, _, err := store.CreateOwner(ctx, "owner@example.com", "Owner", hashPassword("correct-horse-battery"))
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{store: store, log: slog.New(slog.DiscardHandler), loginLimiter: newLimiter(100, time.Minute),
		accountLimiter: newLimiter(100, time.Minute), cfg: Config{Version: "v-test", PanelDomain: "servera.test"}}
	mux := s.routes()
	sess := "session-" + uuid.NewString()
	if err := store.CreateSession(ctx, hashToken(sess), owner.ID, time.Now().Add(time.Hour), "test", "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	host, port, mail := fakeMailServer(t, "mail-1")
	call := func(method, path, username, password string) *httptest.ResponseRecorder {
		t.Helper()
		body, _ := json.Marshal(putSMTPRequest{Host: host, Port: port, Username: username, Password: password, From: "servera@example.com", TLS: "none"})
		req := httptest.NewRequestWithContext(ctx, method, "/api/v1"+path, strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: sess})
		req.Header.Set("Origin", "http://"+req.Host)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	check := func(username, password string) checkChannelResponse {
		t.Helper()
		rec := call(http.MethodPost, "/settings/smtp/check", username, password)
		var out checkChannelResponse
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
			t.Fatalf("check: %d %s", rec.Code, rec.Body.String())
		}
		return out
	}
	stored := func() (st smtpSettings, ok bool) {
		t.Helper()
		ok, err := s.loadSealed(ctx, settingSMTP, &st)
		if err != nil {
			t.Fatal(err)
		}
		return st, ok
	}

	if out := check("ops", "mail-1"); out.Error != "" || out.Problem != nil {
		t.Fatalf("a working server was refused: %+v", out)
	}
	if got := <-mail; !strings.Contains(got, "RCPT TO:<owner@example.com>") || !strings.Contains(got, "Subject: [Servera] This email server works") {
		t.Errorf("the test was not sent to the person setting it up:\n%s", got)
	}
	if _, ok := stored(); ok {
		t.Error("a check saved the settings")
	}
	if out := check("ops", "wrong"); out.Problem == nil || out.Problem.Summary != "The email server refused the sign-in" {
		t.Errorf("a wrong password: %+v", out)
	}

	if rec := call(http.MethodPut, "/settings/smtp", "ops", "mail-1"); rec.Code != http.StatusNoContent {
		t.Fatalf("save: %d %s", rec.Code, rec.Body.String())
	}
	if out := check("ops", ""); out.Error != "" {
		t.Errorf("the stored password was not used: %+v", out)
	}
	if out := check("someone", ""); out.Error == "" {
		t.Error("the stored password was used for another account")
	}
	if rec := call(http.MethodPut, "/settings/smtp", "ops", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("save again: %d %s", rec.Code, rec.Body.String())
	}
	if st, _ := stored(); st.Password != "mail-1" {
		t.Error("an empty password did not keep the stored one")
	}
}
