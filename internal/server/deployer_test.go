package server

import (
	"testing"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/model"
)

func TestServiceReferencesByAnyName(t *testing.T) {
	web := uuid.New()
	db := Service{ID: uuid.New(), Name: "Ghost Postgres", Slug: "postgres"}
	api := Service{ID: uuid.New(), Name: "api.example.com", Slug: "api-example-com"}
	for value, want := range map[string][]uuid.UUID{
		"postgres://u:${{postgres.POSTGRES_PASSWORD}}@${{ ghost postgres.PGHOST }}/${{shared.DB}} ${{NAME}}": {db.ID},
		"${{api.example.com.URL}}":      {api.ID},
		`${{"api.example.com".URL}}`:    {api.ID},
		"${{gone.URL}} ${{shared.URL}}": nil,
	} {
		got := serviceReferences([]Variable{{ServiceID: &web, Value: value}, {Value: value}}, []Service{db, api})
		if len(got[web]) != len(want) || len(want) == 1 && !got[web][want[0]] {
			t.Errorf("%s: %v, want %v", value, got[web], want)
		}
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
