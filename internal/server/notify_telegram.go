package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/netguard"
	"github.com/servera-build/servera/internal/words"
)

// Telegram has no webhook URL to paste: a bot posts to a chat by its ID. Finding that ID is where
// people get stuck, so Servera finds it for them: given the bot's token it asks Telegram who the
// bot is (getMe) and which chats have talked to it or added it lately (getUpdates), and the owner
// picks one. Nothing is confirmed back to Telegram, so a bot that another program also reads is
// left as it was.

var (
	telegramChatIDRe   = regexp.MustCompile(`^-?\d{1,20}$`)
	telegramChannelRe  = regexp.MustCompile(`^@[A-Za-z][A-Za-z0-9_]{3,31}$`)
	telegramBotTokenRe = regexp.MustCompile(`^\d{3,20}:[A-Za-z0-9_-]{20,}$`)
)

// errTelegram is a reply from the Bot API that was not ok, with the fields Servera acts on.
type errTelegram struct {
	Status      string
	Code        int
	Description string
	MigrateTo   int64 // a group that became a supergroup has a new ID
	raw         string
}

func (e *errTelegram) Error() string { return fmt.Sprintf("telegram: %s: %s", e.Status, e.raw) }

func telegramAPI() string {
	if base := os.Getenv("SERVERA_TELEGRAM_API"); base != "" { // tests point this at a fake server
		return strings.TrimSuffix(base, "/")
	}
	return telegramAPIDefault
}

// telegramCall calls one Bot API method and decodes its result into out.
func (s *Server) telegramCall(ctx context.Context, token, method string, in, out any) error {
	body, _ := json.Marshal(in)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, telegramAPI()+"/bot"+token+"/"+method, bytes.NewReader(body))
	if err != nil {
		return errors.New("telegram: the bot token is not valid")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.outbound.Do(req)
	if err != nil {
		// The URL contains the bot token: never let it reach logs.
		return errors.New("telegram: " + strings.ReplaceAll(netguard.Redact(err), token, "<token>"))
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var r struct {
		OK          bool            `json:"ok"`
		Result      json.RawMessage `json:"result"`
		ErrorCode   int             `json:"error_code"`
		Description string          `json:"description"`
		Parameters  struct {
			MigrateTo int64 `json:"migrate_to_chat_id"`
		} `json:"parameters"`
	}
	if json.Unmarshal(raw, &r) != nil || !r.OK || resp.StatusCode != http.StatusOK {
		short := words.Cut(strings.TrimSpace(string(raw)), 300)
		return &errTelegram{Status: resp.Status, Code: resp.StatusCode, Description: r.Description, MigrateTo: r.Parameters.MigrateTo, raw: short}
	}
	if out != nil {
		return json.Unmarshal(r.Result, out)
	}
	return nil
}

// sendTelegram posts text to the channel's chat. A group that became a supergroup moved to a new
// ID: Telegram says which, so the message is sent there and a saved channel keeps the new ID.
func (s *Server) sendTelegram(ctx context.Context, c *NotificationChannel, text string) error {
	msg := func() error {
		return s.telegramCall(ctx, c.cfg.BotToken, "sendMessage", map[string]any{"chat_id": c.cfg.ChatID, "text": words.Cut(text, 4000), "disable_web_page_preview": true}, nil)
	}
	err := msg()
	var te *errTelegram
	if errors.As(err, &te) && te.MigrateTo != 0 {
		c.cfg.ChatID = strconv.FormatInt(te.MigrateTo, 10)
		if c.ID != uuid.Nil {
			if serr := s.store.setChannelConfig(ctx, c.ID, c.cfg); serr != nil {
				s.log.Warn("save a supergroup's new chat id", "channel", c.Name, "err", serr)
			}
		}
		err = msg()
	}
	return err
}

func (s *Store) setChannelConfig(ctx context.Context, id uuid.UUID, cfg channelConfig) error {
	raw, _ := json.Marshal(cfg)
	_, err := s.db.Exec(ctx, `UPDATE notification_channels SET config_enc=$2 WHERE id=$1`, id, s.box.Seal(raw, id[:]))
	return err
}

type telegramChat struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Type  string `json:"type" enum:"private,group,supergroup,channel"`
}

type telegramBot struct {
	Username string `json:"username"`
	Name     string `json:"name"`
}

type telegramLookupRequest struct {
	BotToken  string `json:"botToken,omitempty"`
	ChannelID string `json:"channelId,omitempty" format:"uuid" description:"A saved channel whose bot token to use when botToken is empty."`
}

type telegramLookup struct {
	Bot     *telegramBot    `json:"bot"`
	Chats   []telegramChat  `json:"chats" nullable:"false"`
	Problem *channelProblem `json:"problem,omitempty"`
	// ListUnavailable: another program reads the bot's updates, so its chats cannot be listed.
	ListUnavailable bool `json:"listUnavailable,omitempty" description:"The bot has a webhook set elsewhere, so its chats cannot be listed."`
}

type tgChat struct {
	ID        int64  `json:"id"`
	Type      string `json:"type"`
	Title     string `json:"title"`
	Username  string `json:"username"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
}

func (c tgChat) out() telegramChat {
	title := c.Title
	if title == "" {
		title = strings.TrimSpace(c.FirstName + " " + c.LastName)
	}
	if title == "" && c.Username != "" {
		title = "@" + c.Username
	}
	return telegramChat{ID: strconv.FormatInt(c.ID, 10), Title: title, Type: c.Type}
}

// telegramChats is what the add dialog shows: who the bot is and which chats it can write to.
func (s *Server) telegramChats(w http.ResponseWriter, r *http.Request) {
	var in telegramLookupRequest
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	token := strings.TrimSpace(in.BotToken)
	if token == "" && in.ChannelID != "" {
		id, err := uuid.Parse(in.ChannelID)
		if err != nil {
			writeError(w, http.StatusUnprocessableEntity, "invalid channelId")
			return
		}
		c, err := s.store.GetChannel(r.Context(), id)
		if err != nil {
			s.fail(w, err)
			return
		}
		token = c.cfg.BotToken
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	writeJSON(w, http.StatusOK, s.lookupTelegram(ctx, token))
}

// lookupTelegram asks Telegram who the bot is and which chats it can write to, newest first.
func (s *Server) lookupTelegram(ctx context.Context, token string) telegramLookup {
	out := telegramLookup{Chats: []telegramChat{}}
	if !telegramBotTokenRe.MatchString(token) {
		out.Problem = &channelProblem{Summary: "This is not a bot token", Fix: "It looks like 123456789:AAH…, and @BotFather gives it when you make the bot."}
		return out
	}
	var bot struct {
		Username  string `json:"username"`
		FirstName string `json:"first_name"`
	}
	if err := s.telegramCall(ctx, token, "getMe", map[string]any{}, &bot); err != nil {
		out.Problem = explainChannelError("telegram", err.Error())
		return out
	}
	out.Bot = &telegramBot{Username: bot.Username, Name: bot.FirstName}

	var updates []struct {
		Message *struct {
			Chat tgChat
			// A group that became a supergroup: Telegram posts both ends of the move.
			MigrateTo   int64 `json:"migrate_to_chat_id"`
			MigrateFrom int64 `json:"migrate_from_chat_id"`
		} `json:"message"`
		EditedMessage     *struct{ Chat tgChat } `json:"edited_message"`
		ChannelPost       *struct{ Chat tgChat } `json:"channel_post"`
		EditedChannelPost *struct{ Chat tgChat } `json:"edited_channel_post"`
		MyChatMember      *struct {
			Chat          tgChat
			NewChatMember struct {
				Status string `json:"status"`
			} `json:"new_chat_member"`
		} `json:"my_chat_member"`
	}
	err := s.telegramCall(ctx, token, "getUpdates", map[string]any{"timeout": 0, "limit": 100}, &updates)
	var te *errTelegram
	if errors.As(err, &te) && te.Code == http.StatusConflict {
		// The bot already has a webhook (another program reads it): Servera cannot list its chats.
		out.ListUnavailable = true
		return out
	} else if err != nil {
		out.Problem = explainChannelError("telegram", err.Error())
		return out
	}
	// The latest word on each chat wins: a bot removed from a group is not offered it. A group that
	// became a supergroup has a new ID, so its old one is not offered either.
	seen := map[string]int{}
	var chats []telegramChat
	gone := map[string]bool{}
	moved := map[string]bool{}
	add := func(c tgChat) {
		tc := c.out()
		if i, ok := seen[tc.ID]; ok {
			chats[i] = tc
			return
		}
		seen[tc.ID] = len(chats)
		chats = append(chats, tc)
	}
	for _, u := range updates {
		switch {
		case u.Message != nil:
			add(u.Message.Chat)
			delete(gone, strconv.FormatInt(u.Message.Chat.ID, 10))
			if u.Message.MigrateTo != 0 {
				moved[strconv.FormatInt(u.Message.Chat.ID, 10)] = true
			}
			if u.Message.MigrateFrom != 0 {
				moved[strconv.FormatInt(u.Message.MigrateFrom, 10)] = true
			}
		case u.EditedMessage != nil:
			add(u.EditedMessage.Chat)
		case u.ChannelPost != nil:
			add(u.ChannelPost.Chat)
		case u.EditedChannelPost != nil:
			add(u.EditedChannelPost.Chat)
		case u.MyChatMember != nil:
			add(u.MyChatMember.Chat)
			id := strconv.FormatInt(u.MyChatMember.Chat.ID, 10)
			gone[id] = slices.Contains([]string{"left", "kicked"}, u.MyChatMember.NewChatMember.Status)
		}
	}
	for i := len(chats) - 1; i >= 0; i-- { // newest first
		if !gone[chats[i].ID] && !moved[chats[i].ID] {
			out.Chats = append(out.Chats, chats[i])
		}
	}
	return out
}

// checkTelegramChatID says why a typed chat ID cannot work, before anything is sent.
func checkTelegramChatID(id string) error {
	switch {
	case telegramChatIDRe.MatchString(id), telegramChannelRe.MatchString(id):
		return nil
	case strings.Contains(id, "t.me/") || strings.HasPrefix(id, "+"):
		return errors.New("that is an invite link, not a chat ID: pick the chat from the list, or use a numeric ID such as -1001234567890")
	default:
		// Often the code from the end of an invite link (t.me/+Sgft_jhz96BkNTVk).
		return errors.New("a chat ID is a number such as -1001234567890, or a public channel's @name; the code in an invite link is not one. Picking the chat from the list fills it in")
	}
}
