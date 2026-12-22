package server

import (
	"strings"
	"testing"
)

func TestReferencedService(t *testing.T) {
	got := []string{}
	for _, m := range referencedService.FindAllStringSubmatch("postgres://u:${{postgres.POSTGRES_PASSWORD}}@${{ Ghost Postgres.PGHOST }}/${{shared.DB}} ${{NAME}}", -1) {
		got = append(got, m[1])
	}
	if strings.Join(got, "|") != "postgres|Ghost Postgres|shared" {
		t.Errorf("references: %q", got)
	}
}

// A queued deployment says what it waits for only while every slot is taken.
func TestSayWhyQueued(t *testing.T) {
	d := &deployer{sem: make(chan struct{}, maxConcurrentBuilds)}
	d.started.Store(true)
	d.sem <- struct{}{}
	queued, building := Deployment{Status: StatusQueued}, Deployment{Status: StatusBuilding}
	d.sayWhyQueued(&queued, &building, nil)
	if queued.StatusDetail != "" {
		t.Errorf("a slot is free, and it says %q", queued.StatusDetail)
	}
	d.sem <- struct{}{}
	d.sayWhyQueued(&queued, &building, nil)
	if queued.StatusDetail != "Waiting for 2 other deployments" || building.StatusDetail != "" {
		t.Errorf("queued says %q, building %q", queued.StatusDetail, building.StatusDetail)
	}
	(*deployer)(nil).sayWhyQueued(&queued)
}
