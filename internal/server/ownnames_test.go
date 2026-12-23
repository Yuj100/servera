package server

import (
	"encoding/json"
	"slices"
	"testing"
)

// A service from before the names were refused keeps its long names, which its project calls it by,
// and is not found under Servera's.
func TestPlannerLeavesOutServerasNames(t *testing.T) {
	got := serviceAliases("servera-server", []string{"web", "servera-agent"}, true)
	want := []string{"servera-server.servera.internal", "servera-server.railway.internal", "web", "web.servera.internal", "web.railway.internal",
		"servera-agent.servera.internal", "servera-agent.railway.internal"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v", got)
	}
}

func TestRailwayImportSkipsServerasNames(t *testing.T) {
	var rs rwService
	if err := json.Unmarshal([]byte(`{"source":{"repo":"o/r"},"networking":{"privateNetworkEndpoint":"servera-server"}}`), &rs); err != nil {
		t.Fatal(err)
	}
	sp := mapRailwayService("api", rs)
	if len(sp.Config.Networking.Aliases) != 0 || len(sp.Warnings) == 0 {
		t.Errorf("aliases %v, warnings %v", sp.Config.Networking.Aliases, sp.Warnings)
	}
}
