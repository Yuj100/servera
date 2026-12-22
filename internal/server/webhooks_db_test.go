package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/servera-build/servera/internal/netguard"
)

// A webhook is tried out before it is kept, new or changed, and the check itself keeps nothing.
func TestCheckWebhook(t *testing.T) {
	t.Parallel()
	store := newTestStore(t)
	ctx := t.Context()
	owner, workspace, err := store.CreateOwner(ctx, "owner@example.com", "Owner", "unused-password-hash")
	if err != nil {
		t.Fatal(err)
	}
	shop, _, err := store.CreateProject(ctx, workspace.ID, "Shop", "")
	if err != nil {
		t.Fatal(err)
	}
	blog, _, err := store.CreateProject(ctx, workspace.ID, "Blog", "")
	if err != nil {
		t.Fatal(err)
	}
	tok, hash := newToken(tokenPrefix)
	if _, err := store.CreateAPIToken(ctx, owner.ID, "test", hash, tok[:8]); err != nil {
		t.Fatal(err)
	}
	got := make(chan string, 4)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got <- r.Header.Get("X-Key") + " " + string(body)
		if r.URL.Path != "/ok" {
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(receiver.Close)
	s := &Server{store: store, log: slog.New(slog.DiscardHandler), cfg: Config{PanelDomain: "servera.test", AllowPrivateDestinations: true},
		outbound: netguard.Client(5*time.Second, true, false)}
	mux := s.routes()
	call := func(method, path string, body map[string]any, into any) int {
		t.Helper()
		raw, _ := json.Marshal(body)
		req := httptest.NewRequestWithContext(ctx, method, "/api/v1"+path, strings.NewReader(string(raw)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if into != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), into); err != nil {
				t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
			}
		}
		return rec.Code
	}
	hooks := "/projects/" + shop.ID.String() + "/webhooks"

	var res checkChannelResponse
	if code := call("POST", hooks+"/check", map[string]any{"url": receiver.URL + "/gone"}, &res); code != http.StatusOK || !strings.HasPrefix(res.Error, "404") || res.Problem == nil {
		t.Errorf("not there: %d %+v", code, res)
	}
	<-got
	res = checkChannelResponse{}
	if code := call("POST", hooks+"/check", map[string]any{"url": receiver.URL + "/ok", "headers": map[string]string{"X-Key": "one"}}, &res); code != http.StatusOK || res.Error != "" || res.Problem != nil {
		t.Errorf("there: %d %+v", code, res)
	}
	if msg := <-got; !strings.HasPrefix(msg, "one ") || !strings.Contains(msg, "for project Shop") {
		t.Errorf("it got %q", msg)
	}
	if list, err := store.ListWebhooks(ctx, shop.ID); err != nil || len(list) != 0 {
		t.Errorf("a check kept something: %+v, %v", list, err)
	}
	if code := call("POST", hooks+"/check", nil, nil); code != http.StatusUnprocessableEntity {
		t.Errorf("without a url: %d", code)
	}

	var made createWebhookResponse
	if code := call("POST", hooks, map[string]any{"url": receiver.URL + "/gone", "headers": map[string]string{"X-Key": "two"}}, &made); code != http.StatusCreated || made.Webhook.LastDeliveryAt != nil {
		t.Fatalf("added unchecked: %d %+v", code, made)
	}
	// A saved one is checked with what changed; the rest of it stays as it is kept.
	res = checkChannelResponse{}
	if call("POST", hooks+"/check", map[string]any{"webhookId": made.Webhook.ID, "url": receiver.URL + "/ok"}, &res); res.Error != "" {
		t.Errorf("changed: %+v", res)
	}
	if msg := <-got; !strings.HasPrefix(msg, "two ") {
		t.Errorf("it got %q", msg)
	}
	if code := call("POST", "/projects/"+blog.ID.String()+"/webhooks/check", map[string]any{"webhookId": made.Webhook.ID}, nil); code != http.StatusNotFound {
		t.Errorf("through another project: %d", code)
	}

	var saved Webhook
	if code := call("PATCH", "/webhooks/"+made.Webhook.ID.String(), map[string]any{"url": receiver.URL + "/ok", "checked": true}, &saved); code != http.StatusOK || saved.LastStatus != "ok" || saved.LastDeliveryAt == nil {
		t.Errorf("saved after a check: %d %+v", code, saved)
	}
}
