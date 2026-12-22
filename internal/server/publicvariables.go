package server

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/pagecheck"
)

// Variables meant to be public (ADR 0105): a key for a map, a public token. The check of new versions
// holds one back whose secret everybody can read; saying this once for a name keeps it quiet for good.

type publicVariableRequest struct {
	serviceParams
	Name string `json:"name" description:"The variable, as the check named it."`
	// Public is a pointer so that leaving it out means yes.
	Public *bool `json:"public,omitempty" default:"true" description:"False takes it back."`
}

// PublicVariables are the names of a service's variables that are meant to be public.
type PublicVariables struct {
	Names []string `json:"names" nullable:"false"`
}

var publicVariableRoutes = []route{
	{Method: http.MethodPost, Path: "/services/{serviceID}/public-variables", Access: accessMember, Ask: askPublicVariable,
		Description: "Says that a variable is meant to be public, in every environment: the check of new versions no longer holds a deployment back because everybody can read it.",
		Request:     publicVariableRequest{}, Response: PublicVariables{}, Handler: (*Server).setPublicVariable},
}

func (s *Server) setPublicVariable(w http.ResponseWriter, r *http.Request) {
	sv, _, err := s.serviceCtx(r, routeAccess(r), false)
	if err != nil {
		s.fail(w, err)
		return
	}
	var in publicVariableRequest
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	if len(in.Name) > 200 || !varKeyRe.MatchString(in.Name) && in.Name != pagecheck.GitName {
		writeError(w, http.StatusUnprocessableEntity, "name must be the name of a variable")
		return
	}
	public := in.Public == nil || *in.Public
	names, err := s.store.SetVariablePublic(r.Context(), sv.ID, in.Name, public)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, &sv.ProjectID, "service.public_variable", "service", &sv.ID, map[string]any{"name": in.Name, "public": public})
	writeJSON(w, http.StatusOK, PublicVariables{Names: names})
}

// PublicVariables are the names somebody said are meant to be public.
func (s *Store) PublicVariables(ctx context.Context, serviceID uuid.UUID) ([]string, error) {
	names := []string{}
	err := s.db.QueryRow(ctx, `SELECT public_variables FROM services WHERE id=$1`, serviceID).Scan(&names)
	return names, mapErr(err)
}

func (s *Store) SetVariablePublic(ctx context.Context, serviceID uuid.UUID, name string, public bool) ([]string, error) {
	names := []string{}
	err := s.db.QueryRow(ctx, `UPDATE services SET public_variables = array_remove(public_variables, $2) ||
		CASE WHEN $3 THEN ARRAY[$2]::text[] ELSE '{}'::text[] END WHERE id=$1 RETURNING public_variables`, serviceID, name, public).Scan(&names)
	return names, mapErr(err)
}
