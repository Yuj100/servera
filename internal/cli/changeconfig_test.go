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
