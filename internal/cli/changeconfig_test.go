package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

// Settings are saved whole. When somebody changes another one between the read and the save, they are
// read again, and both changes stand; a server from before this takes the first save.
func TestChangeConfigKeepsWhatOthersChange(t *testing.T) {
	for _, old := range []bool{false, true} {
		state, cfg, saves := 1, map[string]any{"deploy": map[string]any{"replicas": 1.0}, "source": map[string]any{"type": "image", "image": "a"}}, 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !old {
				w.Header().Set(settingsHeader, strconv.Itoa(state))
			}
			if r.Method == http.MethodPut {
				saves++
				if saves == 1 && !old {
					state, cfg["backup"] = 2, map[string]any{"retentionDays": 90.0}
				}
				if h := r.Header.Get(settingsHeader); h != "" && h != strconv.Itoa(state) {
					w.WriteHeader(http.StatusPreconditionFailed)
					return
				}
				cfg = nil
				_ = json.NewDecoder(r.Body).Decode(&cfg)
			}
			_ = json.NewEncoder(w).Encode(cfg)
		}))
		c := &Client{URL: srv.URL, Token: "t", HTTP: srv.Client()}
		_, err := c.changeConfig(context.Background(), "s1", "?environment=e1", map[string]any{"deploy": map[string]any{"replicas": 3}, "source": replaced{"type": "repo"}})
		srv.Close()
		got, _ := json.Marshal(cfg)
		want := `{"backup":{"retentionDays":90},"deploy":{"replicas":3},"source":{"type":"repo"}}`
		if old {
			want = `{"deploy":{"replicas":3},"source":{"type":"repo"}}`
		}
		if err != nil || string(got) != want {
			t.Errorf("old server %v: %v, %s", old, err, got)
		}
	}
}

// A start command and arguments that run without a shell take each other's place, whichever a change gives. The
// server keeps a list that it is not sent, so one that goes is sent empty.
func TestAStartCommandAndArgumentsTakeEachOthersPlace(t *testing.T) {
	const text, list = `{"deploy":{"startCommand":"npm start"}}`, `{"deploy":{"startArgs":["/app","-v"]}}`
	for _, tc := range []struct{ live, patch, want string }{
		{text, list, list},
		{list, text, `{"deploy":{"startArgs":[],"startCommand":"npm start"}}`},
		{list, `{"deploy":{"startArgs":["/app"]}}`, `{"deploy":{"startArgs":["/app"]}}`},
		{list, `{"deploy":{"replicas":2}}`, `{"deploy":{"replicas":2,"startArgs":["/app","-v"]}}`},
		{list, `{"deploy":{"startCommand":""}}`, `{"deploy":{"startArgs":["/app","-v"],"startCommand":""}}`},
		// A file with both says what the server makes of it: the command wins.
		{text, `{"deploy":{"startArgs":["/app"],"startCommand":"npm start"}}`, text},
		// Taken away, by itself or with everything around it.
		{list, `{"deploy":{"startArgs":null}}`, `{"deploy":{"startArgs":[]}}`},
		{list, `{"deploy":{"startArgs":[]}}`, `{"deploy":{"startArgs":[]}}`},
		{list, `{"deploy":null}`, `{"deploy":{"startArgs":[]}}`},
		{text, `{"deploy":null}`, `{}`},
	} {
		var live, patch any
		_, _ = json.Unmarshal([]byte(tc.live), &live), json.Unmarshal([]byte(tc.patch), &patch)
		if got, _ := json.Marshal(mergeSettings(live, patch)); string(got) != tc.want {
			t.Errorf("%s with %s is %s, want %s", tc.live, tc.patch, got, tc.want)
		}
	}
}
