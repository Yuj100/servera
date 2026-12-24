package agent

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/moby/moby/client"

	"github.com/servera-build/servera/internal/protocol"
)

// The edge answers to the names it is told to in every environment network, and to no others once they
// are gone: a bucket's name leads out when the installation is published (ADR 0113). Its address stays.
func TestEdgeNamesInNetworks(t *testing.T) {
	const s3 = "s3.k7f3q.servera.run"
	joined := map[string][]string{} // the edge's names by network
	addrs, taken := map[string]string{"env-1": "10.129.1.7", "env-2": "10.129.2.7"}, ""
	var log []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		if r.Method == http.MethodGet {
			nets := map[string]any{}
			for n, names := range joined {
				nets[n] = map[string]any{"Aliases": append([]string{"0123456789ab"}, names...), "IPAddress": addrs[n]}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"Id": "e", "Name": "/" + edgeContainer, "NetworkSettings": map[string]any{"Networks": nets}})
			return
		}
		var in struct {
			Container      string
			EndpointConfig struct {
				Aliases    []string
				IPAMConfig *struct{ IPv4Address string }
			}
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &in)
		network, action := parts[len(parts)-2], parts[len(parts)-1]
		if _, there := joined[network]; action == "connect" && there {
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, `{"message":"endpoint with name servera-edge already exists in network"}`)
			return
		}
		if at := in.EndpointConfig.IPAMConfig; action == "connect" && at != nil {
			if at.IPv4Address == taken {
				w.WriteHeader(http.StatusForbidden)
				_, _ = io.WriteString(w, `{"message":"Address already in use"}`)
				return
			}
			network += "@" + at.IPv4Address
		}
		log = append(log, action+" "+network)
		network, _, _ = strings.Cut(network, "@")
		if action == "connect" {
			joined[network] = in.EndpointConfig.Aliases
		} else {
			delete(joined, network)
		}
		_, _ = io.WriteString(w, `{}`)
	}))
	defer srv.Close()
	c, err := client.New(client.WithHost("tcp://"+srv.Listener.Addr().String()), client.WithAPIVersion("1.44"))
	if err != nil {
		t.Fatal(err)
	}
	r := NewRuntime(c, slog.New(slog.DiscardHandler), nil)
	nets := []protocol.Network{{Name: "env-1"}, {Name: "env-2"}}
	for _, step := range []struct {
		when string
		want []string
		log  string
		gone string // an address that somebody else has by then
	}{
		{"private", []string{s3}, "connect env-1 connect env-2", ""},
		{"private still", []string{s3}, "", ""},
		{"published", nil, "disconnect env-1 connect env-1@10.129.1.7 disconnect env-2 connect env-2@10.129.2.7", ""},
		{"published still", nil, "", ""},
		{"private again", []string{s3}, "disconnect env-1 connect env-1@10.129.1.7 disconnect env-2 connect env-2", "10.129.2.7"},
	} {
		log, taken = nil, step.gone
		if err := r.joinSystem(t.Context(), protocol.DesiredState{Networks: nets, EdgeAliases: step.want}, []string{edgeContainer}); err != nil {
			t.Errorf("%s: %v", step.when, err)
		}
		if got := strings.Join(log, " "); got != step.log {
			t.Errorf("%s: %s, want %s", step.when, got, step.log)
		}
		for n, names := range joined {
			if !slices.Equal(names, step.want) {
				t.Errorf("%s: %s has %v", step.when, n, names)
			}
		}
	}
}
