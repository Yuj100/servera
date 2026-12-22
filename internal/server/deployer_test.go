package server

import (
	"strings"
	"testing"

	"github.com/servera-build/servera/internal/model"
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

// A queued deployment says what it waits for only while as many are built as may be, and only when it
// builds something itself.
func TestSayWhyQueued(t *testing.T) {
	d := newDeployer(nil)
	d.builds <- struct{}{}
	code := model.ServiceConfig{Source: model.SourceConfig{Type: model.SourceRepo}}
	queued, image, building := Deployment{Status: StatusQueued, Config: code}, Deployment{Status: StatusQueued}, Deployment{Status: StatusBuilding, Config: code}
	d.sayWhyQueued(&queued, &image, &building, nil)
	if queued.StatusDetail != "" {
		t.Errorf("there is room for one more, and it says %q", queued.StatusDetail)
	}
	d.builds <- struct{}{}
	d.sayWhyQueued(&queued, &image, &building, nil)
	if queued.StatusDetail != "Waiting for 2 other builds" || image.StatusDetail != "" || building.StatusDetail != "" {
		t.Errorf("queued says %q, an image %q, building %q", queued.StatusDetail, image.StatusDetail, building.StatusDetail)
	}
	(*deployer)(nil).sayWhyQueued(&queued)
}
