package server

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Every status, with every set it belongs to. A new status needs a row here, so that the sets it
// belongs to are decided, not left to whichever queries happen to list it.
var deploymentStatusTable = []struct {
	status DeploymentStatus
	sets   []string
}{
	{StatusWaiting, []string{"retiredOnDelete", "shownAsDeploying"}},
	{StatusMoving, []string{"inUse", "retiredOnDelete", "shownAsDeploying"}},
	{StatusQueued, []string{"inProgress", "beforeStart", "inUse", "retiredOnDelete", "shownAsDeploying"}},
	{StatusBuilding, []string{"inProgress", "beforeStart", "inUse", "retiredOnDelete", "shownAsDeploying"}},
	{StatusDeploying, []string{"inProgress", "liveOrStarting", "running", "inUse", "retiredOnDelete", "shownAsDeploying"}},
	{StatusActive, []string{"liveOrStarting", "current", "running", "inUse", "retiredOnDelete"}},
	{StatusFailed, []string{"ended", "shownAsFailing"}},
	{StatusCrashed, []string{"current", "running", "inUse", "retiredOnDelete", "ended", "shownAsFailing"}},
	{StatusRemoved, []string{"ended"}},
	{StatusCancelled, []string{"ended"}},
	{StatusSkipped, nil},
}

var deploymentStatusSets = map[string]func() []DeploymentStatus{
	"inProgress":       inProgressStatuses,
	"beforeStart":      beforeStartStatuses,
	"liveOrStarting":   liveOrStartingStatuses,
	"current":          currentStatuses,
	"running":          runningStatuses,
	"inUse":            inUseStatuses,
	"retiredOnDelete":  retiredOnDeleteStatuses,
	"ended":            endedStatuses,
	"shownAsDeploying": shownAsDeployingStatuses,
	"shownAsFailing":   shownAsFailingStatuses,
}

func TestDeploymentStatusSets(t *testing.T) {
	var every []DeploymentStatus
	for _, row := range deploymentStatusTable {
		every = append(every, row.status)
	}
	var enum []DeploymentStatus
	for _, v := range DeploymentStatus("").Enum() {
		enum = append(enum, v.(DeploymentStatus))
	}
	if !slices.Equal(sortedStatuses(enum), sortedStatuses(every)) {
		t.Errorf("Enum() = %v, the table has %v", enum, every)
	}
	for _, row := range deploymentStatusTable {
		for _, name := range row.sets {
			if _, ok := deploymentStatusSets[name]; !ok {
				t.Errorf("%s: no set named %s", row.status, name)
			}
		}
	}
	for name, set := range deploymentStatusSets {
		var want []DeploymentStatus
		for _, row := range deploymentStatusTable {
			if slices.Contains(row.sets, name) {
				want = append(want, row.status)
			}
		}
		got := set()
		if !slices.Equal(sortedStatuses(got), sortedStatuses(want)) {
			t.Errorf("%s() = %v, the table puts %v in it", name, got, want)
		}
		// A caller that changes its slice must not change the set for the next one.
		got[0] = "changed"
		if set()[0] == "changed" {
			t.Errorf("%s() returns a slice that callers share", name)
		}
	}
}

// The table lists exactly the statuses that the newest deployments_status_check allows.
func TestDeploymentStatusTableMatchesSchema(t *testing.T) {
	files, err := filepath.Glob("../db/migrations/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("migrations: %v (%d files)", err, len(files))
	}
	check := regexp.MustCompile(`(?s)ADD CONSTRAINT deployments_status_check\s+CHECK \(status IN \(([^)]*)\)\)`)
	var allowed string
	for _, f := range files { // in migration order
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		up, _, _ := strings.Cut(string(b), "-- +goose Down")
		if m := check.FindAllStringSubmatch(up, -1); m != nil {
			allowed = m[len(m)-1][1]
		}
	}
	if allowed == "" {
		t.Fatal("no migration sets deployments_status_check")
	}
	var schema, table []DeploymentStatus
	for _, m := range regexp.MustCompile(`'([a-z]+)'`).FindAllStringSubmatch(allowed, -1) {
		schema = append(schema, DeploymentStatus(m[1]))
	}
	for _, row := range deploymentStatusTable {
		table = append(table, row.status)
	}
	if !slices.Equal(sortedStatuses(schema), sortedStatuses(table)) {
		t.Errorf("the schema allows %v, the table lists %v", schema, table)
	}
}

func TestSQLIn(t *testing.T) {
	if got, want := sqlIn(beforeStartStatuses()), "IN ('queued','building')"; got != want {
		t.Errorf("sqlIn(beforeStartStatuses()) = %s, want %s", got, want)
	}
}

func sortedStatuses(s []DeploymentStatus) []DeploymentStatus {
	s = slices.Clone(s)
	slices.Sort(s)
	return s
}
