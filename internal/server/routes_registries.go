package server

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

// The workspace's registry credentials (ADR 0050). Members see which registries have credentials
// and what they pull; admins add, change and remove them. The token is never returned.
var registryRoutes = []route{
	{Method: http.MethodGet, Path: "/workspaces/{workspaceID}/registries", Access: accessMember,
		Request: workspaceParams{}, Response: registriesResponse{}, Handler: (*Server).listRegistries},
	{Method: http.MethodPost, Path: "/workspaces/{workspaceID}/registries", Access: accessAdmin, NoAsk: onlyAdds,
		Description: "Signs in to the registry with the credentials first, unless skipCheck is set; a refused sign-in is reported in problem and nothing is saved.",
		Request:     saveRegistryRequest{}, Response: saveRegistryResponse{}, Handler: (*Server).createRegistry},
	{Method: http.MethodPatch, Path: "/workspaces/{workspaceID}/registries/{registryID}", Access: accessAdmin, NoAsk: enteredAgain,
		Description: "Changes the username or the token; a token left empty keeps the saved one. Checked like a new set.",
		Request:     updateRegistryRequest{}, Response: saveRegistryResponse{}, Handler: (*Server).updateRegistry},
	{Method: http.MethodDelete, Path: "/workspaces/{workspaceID}/registries/{registryID}", Access: accessAdmin, NoAsk: enteredAgain,
		Description: "Containers that run keep running; a new server or a redeploy can no longer pull the images it covered.",
		Request:     registryParams{}, Status: http.StatusNoContent, Handler: (*Server).deleteRegistry},
}

type registryParams struct {
	workspaceParams
	RegistryID uuid.UUID `path:"registryID" json:"-"`
}

type registriesResponse struct {
	Registries []RegistryCredential `json:"registries" nullable:"false"`
}

type saveRegistryRequest struct {
	workspaceParams
	Registry  string `json:"registry"`
	Username  string `json:"username"`
	Password  string `json:"password" description:"The password or an access token; never returned."`
	SkipCheck bool   `json:"skipCheck,omitempty" description:"Save without signing in to the registry first."`
}

type updateRegistryRequest struct {
	registryParams
	Username  string `json:"username,omitempty"`
	Password  string `json:"password,omitempty"`
	SkipCheck bool   `json:"skipCheck,omitempty"`
}

// saveRegistryResponse is the saved set, or, when the registry refused the sign-in, why (and nothing
// is saved).
type saveRegistryResponse struct {
	Registry *RegistryCredential `json:"registry"`
	Error    string              `json:"error,omitempty" description:"The registry's answer to a refused sign-in."`
	Problem  *channelProblem     `json:"problem,omitempty" description:"error said plainly, with what to do."`
}

func (s *Server) listRegistries(w http.ResponseWriter, r *http.Request) {
	ws, err := s.workspaceFromURL(r, routeAccess(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	creds, err := s.store.RegistryCredentials(r.Context(), ws)
	if err != nil {
		s.fail(w, err)
		return
	}
	if err := s.countRegistryUse(r.Context(), ws, creds); err != nil {
		s.fail(w, err)
		return
	}
	if creds == nil {
		creds = []RegistryCredential{}
	}
	writeJSON(w, http.StatusOK, registriesResponse{Registries: creds})
}

// countRegistryUse fills in UsedBy: the services whose image each set pulls (the longest match wins,
// as on a pull).
func (s *Server) countRegistryUse(ctx context.Context, ws uuid.UUID, creds []RegistryCredential) error {
	images, err := s.store.workspaceImages(ctx, ws)
	if err != nil {
		return err
	}
	for _, img := range images {
		if c := credentialFor(creds, img); c != nil {
			c.UsedBy++
		}
	}
	return nil
}

func (s *Server) createRegistry(w http.ResponseWriter, r *http.Request) {
	ws, err := s.workspaceFromURL(r, routeAccess(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	var in saveRegistryRequest
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	reg, err := normalizeRegistry(in.Registry)
	if err != nil {
		s.fail(w, err)
		return
	}
	c := RegistryCredential{workspaceID: ws, Registry: reg, Username: strings.TrimSpace(in.Username), secret: strings.TrimSpace(in.Password)}
	if err := validRegistryCredential(c); err != nil {
		s.fail(w, err)
		return
	}
	existing, err := s.store.RegistryCredentials(r.Context(), ws)
	if err != nil {
		s.fail(w, err)
		return
	}
	if slices.ContainsFunc(existing, func(e RegistryCredential) bool { return e.Registry == reg }) {
		writeError(w, http.StatusConflict, "this workspace has credentials for "+reg+" already: change those instead")
		return
	}
	s.saveRegistry(w, r, c, in.SkipCheck, "registry.create")
}

func (s *Server) updateRegistry(w http.ResponseWriter, r *http.Request) {
	ws, err := s.workspaceFromURL(r, routeAccess(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	id, err := uuidParam(r, "registryID")
	if err != nil {
		s.fail(w, err)
		return
	}
	var in updateRegistryRequest
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	c, err := s.store.GetRegistryCredential(r.Context(), ws, id)
	if err != nil {
		s.fail(w, err)
		return
	}
	if u := strings.TrimSpace(in.Username); u != "" {
		c.Username = u
	}
	if p := strings.TrimSpace(in.Password); p != "" {
		c.secret = p
	}
	if err := validRegistryCredential(c); err != nil {
		s.fail(w, err)
		return
	}
	s.saveRegistry(w, r, c, in.SkipCheck, "registry.update")
}

func validRegistryCredential(c RegistryCredential) error {
	switch {
	case c.Username == "" || c.secret == "":
		return validationError{errors.New("a username and a password or token are needed")}
	case len(c.Username) > 255 || len(c.secret) > 16<<10:
		return validationError{errors.New("the username or the token is too long")}
	case strings.ContainsAny(c.Username+c.secret, "\r\n"):
		return validationError{errors.New("the username and the token are one line each")}
	}
	return nil
}

// saveRegistry signs in to the registry with c (unless skipCheck), then saves it.
func (s *Server) saveRegistry(w http.ResponseWriter, r *http.Request, c RegistryCredential, skipCheck bool, action string) {
	if !skipCheck {
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		err := s.registry.login(ctx, c.Registry, c.Username, c.secret)
		cancel()
		if err != nil {
			writeJSON(w, http.StatusOK, saveRegistryResponse{Error: err.Error(), Problem: explainRegistryError(c.Registry, err.Error())})
			return
		}
	}
	saved, err := s.store.SaveRegistryCredential(r.Context(), c)
	if err != nil {
		s.fail(w, err)
		return
	}
	// What it pulls, counted among the workspace's other sets: a longer match takes an image from it.
	if all, err := s.store.RegistryCredentials(r.Context(), saved.workspaceID); err == nil && s.countRegistryUse(r.Context(), saved.workspaceID, all) == nil {
		for _, a := range all {
			if a.ID == saved.ID {
				saved.UsedBy = a.UsedBy
			}
		}
	}
	s.audit(r, nil, action, "workspace", &saved.workspaceID, map[string]any{"registry": saved.Registry, "username": saved.Username, "checked": !skipCheck})
	writeJSON(w, http.StatusOK, saveRegistryResponse{Registry: &saved})
}

func (s *Server) deleteRegistry(w http.ResponseWriter, r *http.Request) {
	ws, err := s.workspaceFromURL(r, routeAccess(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	id, err := uuidParam(r, "registryID")
	if err != nil {
		s.fail(w, err)
		return
	}
	c, err := s.store.GetRegistryCredential(r.Context(), ws, id)
	if err != nil {
		s.fail(w, err)
		return
	}
	if err := s.store.DeleteRegistryCredential(r.Context(), ws, id); err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, nil, "registry.delete", "workspace", &ws, map[string]any{"registry": c.Registry})
	w.WriteHeader(http.StatusNoContent)
}
