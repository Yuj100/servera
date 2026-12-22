package server

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestChannelWants(t *testing.T) {
	p1, p2 := uuid.New(), uuid.New()
	c := NotificationChannel{Enabled: true, Events: []string{EventNodeOffline, EventDeploymentFailed}, Projects: []uuid.UUID{p1}}
	cases := []struct {
		ev   *Event
		want bool
	}{
		{&Event{Type: EventNodeOffline}, true},                      // platform event: no project
		{&Event{Type: EventDeploymentFailed, projectID: p1}, true},  // subscribed project
		{&Event{Type: EventDeploymentFailed, projectID: p2}, false}, // other project
		{&Event{Type: EventBackupFailed, projectID: p1}, false},     // not subscribed
		{&Event{Type: EventTest}, true},                             // tests always go out
	}
	for _, tc := range cases {
		if got := c.wants(tc.ev); got != tc.want {
			t.Errorf("%s/%v: got %v", tc.ev.Type, tc.ev.projectID, got)
		}
	}
	c.Enabled = false
	if c.wants(&Event{Type: EventNodeOffline}) {
		t.Error("a disabled channel received an event")
	}
	all := NotificationChannel{Enabled: true, Events: channelEvents()}
	if !all.wants(&Event{Type: EventDrillFailed, projectID: p2}) {
		t.Error("a channel for all projects missed a project event")
	}
}

func TestSMTPValidate(t *testing.T) {
	ok := smtpSettings{Host: "smtp.example.com", Port: 587, From: "a@example.com"}
	if ok.validate() != nil {
		t.Fatal("valid settings rejected")
	}
	for _, bad := range []smtpSettings{{Port: 587, From: "a@b"}, {Host: "h", From: "a@b"}, {Host: "h", Port: 25, From: "nobody"}, {Host: "h", Port: 25, From: "a@b", TLS: "ssl3"}} {
		if bad.validate() == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
}

func TestProblemEvents(t *testing.T) {
	problems := problemEvents()
	for _, e := range phoneCatalog() {
		if e.Severity != "info" && !slices.Contains(problems, e.Type) {
			t.Errorf("%s (%s) is not told to a channel for problems", e.Type, e.Severity)
		}
	}
	// It is over: told as well. All as it was asked to go: not told.
	for _, e := range []string{EventNodeOnline, EventNodeDiskOK, EventDeploymentRecovered, EventMonitorResolved} {
		if !slices.Contains(problems, e) {
			t.Errorf("%s is not told to a channel for problems", e)
		}
	}
	for _, e := range routineEvents {
		if slices.Contains(problems, e) {
			t.Errorf("%s is told to a channel for problems", e)
		}
	}
	if len(channelEvents()) != len(problems)+len(routineEvents) {
		t.Errorf("%d events, of which %d problems and %d routine", len(channelEvents()), len(problems), len(routineEvents))
	}
}

func TestExplainChannelError(t *testing.T) {
	cases := []struct{ kind, raw, want string }{
		{"telegram", `telegram: 400 Bad Request: {"ok":false,"error_code":400,"description":"Bad Request: chat not found"}`, "The bot cannot see this chat"},
		{"telegram", `telegram: 401 Unauthorized: {"ok":false,"error_code":401,"description":"Unauthorized"}`, "Telegram did not accept the bot token"},
		{"telegram", `telegram: 403 Forbidden: {"ok":false,"error_code":403,"description":"Forbidden: bot was kicked from the supergroup chat"}`, "The bot is no longer in this chat"},
		{"telegram", `telegram: 400 Bad Request: {"ok":false,"description":"Bad Request: something new"}`, "The receiver refused the message (HTTP 400): something new"},
		{"slack", `404 Not Found: no_service`, "This Slack webhook no longer exists"},
		{"discord", `404 Not Found: {"message": "Unknown Webhook", "code": 10015}`, "This Discord webhook was deleted"},
		{"email", `535 5.7.8 Username and Password not accepted`, "The email server refused the sign-in"},
		{"email", `535 5.7.8 Username and Password not accepted. For more information, go to https://support.google.com/mail/?p=BadCredentials a1-2 - gsmtp`, "Google refused the sign-in"},
		{"email", `535 5.7.139 Authentication unsuccessful, SmtpClientAuthentication is disabled for the Tenant.`, "Microsoft 365 does not let this account send"},
		{"email", `unencrypted connection`, "The password would be sent unencrypted"},
		{"email", `530 5.7.0 Must issue a STARTTLS command first`, "The email server wants an encrypted connection"},
		{"email", `tls: first record does not look like a TLS handshake`, "This port does not start with TLS"},
		{"email", `the SMTP server does not offer STARTTLS; set tls to "tls" or, for a local relay, "none"`, "The email server does not offer encryption on this port"},
		{"email", `tls: failed to verify certificate: x509: certificate signed by unknown authority`, "The email server's certificate is not trusted"},
		{"email", `dial tcp: lookup smtp.example.com: no such host`, "The email server's address does not exist"},
		{"email", `dial tcp 192.0.2.1:465: i/o timeout`, "The email server did not answer in time"},
		{"email", `EOF`, "The email server closed the connection"},
		{"email", `550 5.1.1 The email account that you tried to reach does not exist`, "The email server would not deliver to this address"},
		{"telegram", `telegram: Post api.telegram.org: context deadline exceeded (Client.Timeout exceeded while awaiting headers)`, "Servera cannot reach Telegram"},
		{"discord", `Post discord.com: tls: failed to verify certificate: x509: certificate is valid for blocked.example.com, not discord.com`, "Servera cannot reach Discord"},
		{"discord", `404 Not Found: no page of discord.com: gone`, "This Discord webhook was deleted"},
		{"slack", `Post hooks.slack.com: dial tcp: lookup hooks.slack.com: no such host`, "Servera cannot reach Slack"},
		{"slack", `Post chat.example.com: dial tcp 192.0.2.1:443: connect: connection refused`, "Nothing answers at that address"},
		{"webhook", `Post example.com: dial tcp: lookup example.com: no such host`, "The address does not exist"},
		{"webhook", `503 Service Unavailable: down`, "The receiver failed while taking the message"},
		{"webhook", `something odd happened`, "Something odd happened"},
	}
	for _, tc := range cases {
		got := explainChannelError(tc.kind, tc.raw)
		if got == nil || got.Summary != tc.want {
			t.Errorf("%s %q: got %+v, want %q", tc.kind, tc.raw, got, tc.want)
		}
	}
	if explainChannelError("slack", "") != nil {
		t.Error("no error explained as a problem")
	}
}

func TestCheckTelegramChatID(t *testing.T) {
	for _, ok := range []string{"-1001234567890", "123456789", "@servera_alerts"} {
		if err := checkTelegramChatID(ok); err != nil {
			t.Errorf("%s rejected: %v", ok, err)
		}
	}
	for _, bad := range []string{"Sgft_jhz96BkNTVk", "https://t.me/+Sgft_jhz96BkNTVk", "+Sgft_jhz96BkNTVk", "@ab", "chat id"} {
		if checkTelegramChatID(bad) == nil {
			t.Errorf("%s accepted", bad)
		}
	}
	for _, invite := range []string{"t.me/+abc", "Sgft_jhz96BkNTVk"} { // both say what an invite code is
		if err := checkTelegramChatID(invite); err == nil || !strings.Contains(err.Error(), "invite link") {
			t.Errorf("%s: invite link not named: %v", invite, err)
		}
	}
}

// A fake Bot API: one bot, a person who wrote to it, a group it was added to (which then became a
// supergroup, so it has an old ID too) and one it left.
func fakeTelegram(t *testing.T, sent *[]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch {
		case strings.HasSuffix(r.URL.Path, "/getMe"):
			_, _ = io.WriteString(w, `{"ok":true,"result":{"id":1,"is_bot":true,"first_name":"Ops","username":"ops_bot"}}`)
		case strings.HasSuffix(r.URL.Path, "/getUpdates"):
			_, _ = io.WriteString(w, `{"ok":true,"result":[
				{"update_id":1,"message":{"chat":{"id":42,"type":"private","first_name":"Ada","last_name":"L"}}},
				{"update_id":2,"my_chat_member":{"chat":{"id":-100777,"type":"supergroup","title":"Ops"},"new_chat_member":{"status":"member"}}},
				{"update_id":3,"my_chat_member":{"chat":{"id":-100888,"type":"group","title":"Old"},"new_chat_member":{"status":"member"}}},
				{"update_id":4,"my_chat_member":{"chat":{"id":-100888,"type":"group","title":"Old"},"new_chat_member":{"status":"left"}}},
				{"update_id":5,"message":{"chat":{"id":-555,"type":"group","title":"Ops"},"migrate_to_chat_id":-100777}},
				{"update_id":6,"message":{"chat":{"id":-100777,"type":"supergroup","title":"Ops"},"migrate_from_chat_id":-555}}]}`)
		case strings.HasSuffix(r.URL.Path, "/sendMessage"):
			*sent = append(*sent, string(body))
			if strings.Contains(string(body), `"chat_id":"-5"`) {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"ok":false,"error_code":400,"description":"Bad Request: group chat was upgraded to a supergroup chat","parameters":{"migrate_to_chat_id":-1005}}`)
				return
			}
			_, _ = io.WriteString(w, `{"ok":true,"result":{}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv("SERVERA_TELEGRAM_API", srv.URL)
	return srv
}

func TestLookupTelegram(t *testing.T) {
	var sent []string
	srv := fakeTelegram(t, &sent)
	s := &Server{outbound: srv.Client()}
	out := s.lookupTelegram(context.Background(), "123456:AAHabcdefghijklmnopqrstuvwxyz")
	if out.Bot == nil || out.Bot.Username != "ops_bot" {
		t.Fatalf("bot: %+v", out)
	}
	chats := out.Chats
	want := []telegramChat{{ID: "-100777", Title: "Ops", Type: "supergroup"}, {ID: "42", Title: "Ada L", Type: "private"}}
	if !slices.Equal(chats, want) {
		t.Fatalf("chats: got %+v, want %+v", chats, want)
	}
	if out := s.lookupTelegram(context.Background(), "not a token"); out.Problem == nil || out.Bot != nil {
		t.Errorf("a malformed token was looked up: %+v", out)
	}
}

func TestSendTelegramFollowsSupergroup(t *testing.T) {
	var sent []string
	srv := fakeTelegram(t, &sent)
	s := &Server{outbound: srv.Client()}
	c := NotificationChannel{Kind: "telegram", cfg: channelConfig{BotToken: "123456:AAH", ChatID: "-5"}}
	if err := s.sendTelegram(context.Background(), &c, "hello"); err != nil {
		t.Fatal(err)
	}
	if c.cfg.ChatID != "-1005" || len(sent) != 2 || !strings.Contains(sent[1], `"chat_id":"-1005"`) {
		t.Fatalf("chat %s, sent %v", c.cfg.ChatID, sent)
	}
}
