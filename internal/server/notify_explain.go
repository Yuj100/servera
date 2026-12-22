package server

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/servera-build/servera/internal/words"
)

// channelProblem is a failed delivery said plainly: what went wrong and what to do about it. The raw
// error stays in lastError for whoever needs the details; the dashboard leads with this.
type channelProblem struct {
	Summary string `json:"summary"`
	Fix     string `json:"fix,omitempty"`
}

// serviceHosts are the addresses the services' messages go to. Slack's format is also understood by
// receivers of one's own, so the kind of a channel does not say which address it has.
var serviceHosts = map[string]string{"api.telegram.org": "Telegram", "hooks.slack.com": "Slack", "discord.com": "Discord"}

var httpStatusRe = regexp.MustCompile(`^(\d{3}) `)

// explainChannelError turns the error a channel's last delivery returned into a channelProblem. It
// knows the answers Telegram, Slack, Discord and mail servers give for the common mistakes, the
// network failures any receiver can have, and otherwise lifts the message out of a JSON reply.
func explainChannelError(kind, raw string) *channelProblem {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	low := strings.ToLower(raw)
	has := func(subs ...string) bool {
		for _, s := range subs {
			if strings.Contains(low, s) {
				return true
			}
		}
		return false
	}
	p := func(summary, fix string) *channelProblem { return &channelProblem{Summary: summary, Fix: fix} }
	status := 0
	if m := httpStatusRe.FindStringSubmatch(strings.TrimPrefix(raw, kind+": ")); m != nil {
		status, _ = strconv.Atoi(m[1])
	}

	// What the services themselves say.
	switch kind {
	case "telegram":
		rest := strings.TrimPrefix(raw, "telegram: ")
		switch {
		case status == 401 || status == 404:
			return p("Telegram did not accept the bot token", "Copy the token again from @BotFather. It changes when the token is revoked.")
		case has("chat not found"):
			return p("The bot cannot see this chat", "Send the bot a message, or add it to the group, and pick the chat again.")
		case has("upgraded to a supergroup"):
			return p("The group became a supergroup and has a new ID", "Pick the group again.")
		case has("bot was blocked"):
			return p("The bot is blocked in this chat", "Unblock the bot in Telegram, or pick another chat.")
		case has("bot was kicked", "bot is not a member", "user is deactivated"):
			return p("The bot is no longer in this chat", "Add the bot to the group again.")
		case has("not enough rights", "have no rights", "need administrator rights"):
			return p("The bot cannot post in this chat", "Let it send messages. In a channel, make it an administrator.")
		case status == 429:
			return p("Telegram is limiting how often the bot posts", "Alerts go through again in a moment.")
		}
		raw, low = rest, strings.ToLower(rest)
	case "slack":
		switch {
		case has("no_service", "no_team") || status == 404:
			return p("This Slack webhook no longer exists", "Add a new incoming webhook to your Slack app and paste its URL.")
		case has("channel_is_archived"):
			return p("The Slack channel is archived", "Unarchive it, or add a webhook for another channel.")
		case has("channel_not_found") || status == 410:
			return p("The Slack channel was deleted", "Add a webhook for another channel and paste its URL.")
		case has("invalid_token", "action_prohibited") || status == 403:
			return p("Slack refused the webhook", "The app may have been removed from the workspace. Add a new incoming webhook.")
		}
	case "discord":
		switch {
		case has("unknown webhook") || status == 404:
			return p("This Discord webhook was deleted", "In the channel's settings, open Integrations → Webhooks, make a new one and paste its URL.")
		case has("invalid webhook token") || status == 401:
			return p("The Discord webhook URL is incomplete", "Copy the whole URL from Integrations → Webhooks → Copy Webhook URL.")
		case status == 429:
			return p("Discord is limiting how often the webhook posts", "Alerts go through again in a moment.")
		}
	case "email":
		switch {
		case has("set up smtp"):
			return p("The email server is not set up", "Set it up in Settings → Notifications.")
		case has("gsmtp") && has("534", "535"):
			return p("Google refused the sign-in", "It wants an app password, made at https://myaccount.google.com/apppasswords, instead of the account's own.")
		case has("smtpclientauthentication"):
			return p("Microsoft 365 does not let this account send", "Turn on Authenticated SMTP for it in the Microsoft 365 admin center.")
		case has("unencrypted connection"):
			return p("The password would be sent unencrypted", "Choose STARTTLS or TLS. A local relay without encryption needs no username.")
		case has("must issue a starttls"):
			return p("The email server wants an encrypted connection", "Choose STARTTLS.")
		case has("does not look like a tls handshake"):
			return p("This port does not start with TLS", "Choose STARTTLS, or use port 465.")
		case has("x509", "certificate"):
			return p("The email server's certificate is not trusted", "Use the name its certificate is made out to as the host.")
		case has("no such host"):
			return p("The email server's address does not exist", "Check the host.")
		case has("connection refused"):
			return p("Nothing answers at the email server's address", "Check the host and the port.")
		case has("deadline exceeded", "timeout"):
			return p("The email server did not answer in time", "Check the host and the port. Hosting providers often block 25 and 465, while 587 works.")
		case low == "eof", has("connection reset"):
			return p("The email server closed the connection", "Check the port and its security.")
		case has("535", "534", "530 ", "authentication", "auth "):
			return p("The email server refused the sign-in", "Check the username and password of the email server.")
		case has("starttls"):
			return p("The email server does not offer encryption on this port", "Use port 465 with TLS, or STARTTLS on 587.")
		case has("550", "551", "553", "mailbox", "recipient", "relay"):
			return p("The email server would not deliver to this address", "Check the address, and that the server may send to other domains.")
		}
	}

	// A service's own address is right and up: when it cannot be reached, the way there is closed.
	if status == 0 {
		for host, name := range serviceHosts {
			if has(" " + host + ":") {
				return p("Servera cannot reach "+name, "The network Servera's own server is on may block it.")
			}
		}
	}

	// Network failures any receiver can have.
	switch {
	case has("destination is on a private or local network"):
		return p("The address is on a private network", "Servera only sends to public addresses.")
	case has("no such host"):
		return p("The address does not exist", "Check the host name in the URL.")
	case has("connection refused"):
		return p("Nothing answers at that address", "Check that the receiver is running and reachable from the internet.")
	case has("deadline exceeded", "timeout", "i/o timeout"):
		return p("The receiver did not answer in time", "Check that it is up and reachable from the internet.")
	case has("x509", "certificate", "tls:"):
		return p("The receiver's TLS certificate is not trusted", "Give it a valid certificate, or use a URL with one.")
	}

	detail := jsonMessage(raw)
	if code := status; code != 0 {
		switch {
		case code == 401 || code == 403:
			return p("The receiver refused the message"+withDetail(detail), "Check the URL and any key it needs.")
		case code == 404 || code == 410:
			return p("Nothing is at that URL any more"+withDetail(detail), "Check the URL.")
		case code >= 500:
			return p("The receiver failed while taking the message"+withDetail(detail), "This is on the receiver's side. Alerts are retried twice.")
		default:
			return p("The receiver refused the message (HTTP "+strconv.Itoa(code)+")"+withDetail(detail), "")
		}
	}
	if detail != "" {
		return p(sentence(detail), "")
	}
	return p(sentence(raw), "")
}

// jsonMessage finds the message in a JSON reply inside an error ("400 Bad Request: {…}").
func jsonMessage(raw string) string {
	i := strings.IndexByte(raw, '{')
	if i < 0 {
		return ""
	}
	var body map[string]any
	if json.Unmarshal([]byte(raw[i:]), &body) != nil {
		return ""
	}
	for _, k := range []string{"description", "message", "error_description", "error"} {
		if s, ok := body[k].(string); ok && s != "" {
			return strings.TrimPrefix(s, "Bad Request: ")
		}
	}
	return ""
}

func withDetail(d string) string {
	if d == "" {
		return ""
	}
	return ": " + d
}

// sentence makes an error string read as one: capitalised, and short.
func sentence(s string) string {
	s = strings.TrimSpace(strings.SplitN(s, "\n", 2)[0])
	s = words.Cut(s, 160)
	_, first := utf8.DecodeRuneInString(s)
	return strings.ToUpper(s[:first]) + s[first:]
}
