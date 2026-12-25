package server

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/servera-build/servera/internal/ids"
)

// The installation's administrators (ADR 0128). The role is users.admin (ADR 0042); here it is given and
// taken. One administrator always remains who is active and can sign in without an identity provider: with
// one that fails, or shuts everybody out, the installation still has somebody who can change that.

// InstallationPerson is somebody with an account, as the administrators see them.
type InstallationPerson struct {
	UserID   uuid.UUID `json:"userId"`
	Name     string    `json:"name"`
	Email    string    `json:"email"`
	Avatar   string    `json:"avatar,omitempty"`
	Disabled bool      `json:"disabled,omitempty" description:"Deactivated by the identity provider: they cannot sign in."`
	Needed   bool      `json:"needed,omitempty" description:"No other administrator is active and can sign in with a password or a passkey: the role cannot be taken from them."`
	admin    bool
	recovers bool // active, and signs in without a provider
}

type administratorsResponse struct {
	Administrators []InstallationPerson `json:"administrators" nullable:"false"`
	People         []InstallationPerson `json:"people" nullable:"false" description:"Everybody else with an active account: who can be made an administrator."`
}

type administratorParams struct {
	UserID uuid.UUID `path:"userID" json:"-"`
}

type addAdministratorRequest struct {
	administratorParams
	Password string `json:"password,omitempty" description:"The caller's own. A paired app confirms it with POST /me/confirm instead."`
	Code     string `json:"code,omitempty" description:"Authenticator or recovery code, required while two-step sign-in is enabled."`
}

var errLastAdministrator = conflictError{errors.New("an administrator who can sign in with a password or a passkey has to remain: make somebody else one first")}

// ownSignIn is true for a user (u) who is active and needs no identity provider to sign in. A passkey
// works at the dashboard's present addresses only ($1).
const ownSignIn = `(u.disabled_at IS NULL AND (u.password_hash<>'' OR EXISTS (SELECT 1 FROM passkeys k WHERE k.user_id=u.id AND k.host = ANY($1))))`

func (s *Store) installationPeople(ctx context.Context, hosts []string) ([]InstallationPerson, error) {
	rows, err := s.db.Query(ctx, `SELECT u.id, u.name, u.email, u.avatar_updated_at, u.disabled_at IS NOT NULL, u.admin, `+ownSignIn+`
		FROM users u ORDER BY lower(coalesce(nullif(u.name, ''), u.email)), lower(u.email)`, hosts)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (InstallationPerson, error) {
		var p InstallationPerson
		var avatar *time.Time
		err := r.Scan(&p.UserID, &p.Name, &p.Email, &avatar, &p.Disabled, &p.admin, &p.recovers)
		if avatar != nil {
			p.Avatar = userAvatarURL(p.UserID, *avatar)
		}
		return p, err
	})
}

// makeAdministrator gives an active account the role; false when it has it already.
func (s *Store) makeAdministrator(ctx context.Context, uid uuid.UUID) (bool, error) {
	var was, disabled bool
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT admin, disabled_at IS NOT NULL FROM users WHERE id=$1 FOR UPDATE`, uid).Scan(&was, &disabled); err != nil {
			return mapErr(err)
		}
		if disabled {
			return conflictError{errors.New("this account is deactivated: its identity provider has to activate it first")}
		}
		_, err := tx.Exec(ctx, `UPDATE users SET admin=true, updated_at=now() WHERE id=$1 AND NOT admin`, uid)
		return err
	})
	return err == nil && !was, err
}

// endAdministrator takes the role from an account, and with deactivate shuts it out as well, also one that
// is no administrator. It says whether it was one. The last who can sign in without a provider keeps both.
func (s *Store) endAdministrator(ctx context.Context, uid uuid.UUID, hosts []string, deactivate bool) (was bool, err error) {
	err = s.tx(ctx, func(tx pgx.Tx) error {
		// Two at once wait for each other here, in the same order: neither counts on the one the other ends.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE admin OR id=$1 ORDER BY id FOR UPDATE`, uid); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT admin FROM users WHERE id=$1`, uid).Scan(&was); err != nil {
			return mapErr(err)
		}
		if was {
			var other bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users u WHERE u.admin AND u.id<>$2 AND `+ownSignIn+`)`, hosts, uid).Scan(&other); err != nil {
				return err
			}
			if !other {
				return errLastAdministrator
			}
		} else if !deactivate {
			return ErrNotFound
		}
		_, err := tx.Exec(ctx, `UPDATE users SET admin=false, disabled_at=CASE WHEN $2 THEN now() ELSE disabled_at END, updated_at=now() WHERE id=$1`, uid, deactivate)
		return err
	})
	return was && err == nil, err
}

// MakeAdministrator is for the server's own command: whoever runs it has the server already. It says
// whether the account can sign in with a password.
func MakeAdministrator(ctx context.Context, st *Store, email string) (password bool, err error) {
	u, err := st.UserByEmail(ctx, email)
	if err != nil {
		return false, st.noAccount(ctx, email, err)
	}
	added, err := st.makeAdministrator(ctx, u.ID)
	if err != nil {
		return false, err
	}
	if !added {
		return false, errors.New(email + " is an administrator already")
	}
	st.Audit(ctx, nil, nil, "system", "signin.administrator.add", "user", &u.ID, map[string]string{"via": "server"})
	return u.hash != "", nil
}

// administratorsChanged tells those who hear of the installation's own events.
func (s *Server) administratorsChanged(ctx context.Context, message string) {
	s.dispatchChannels(ctx, &Event{ID: ids.New(), Type: EventAdministrators, Timestamp: time.Now().UTC(), Message: message,
		URL: s.publicURL() + "/settings/administrators"})
}

func (s *Server) getAdministrators(w http.ResponseWriter, r *http.Request) {
	all, err := s.store.installationPeople(r.Context(), s.passkeyHosts())
	if err != nil {
		s.fail(w, err)
		return
	}
	out := administratorsResponse{Administrators: []InstallationPerson{}, People: []InstallationPerson{}}
	recovers := 0
	for _, p := range all {
		switch {
		case p.admin:
			out.Administrators = append(out.Administrators, p)
			if p.recovers {
				recovers++
			}
		case !p.Disabled:
			out.People = append(out.People, p)
		}
	}
	for i := range out.Administrators {
		p := &out.Administrators[i]
		p.Needed = recovers == 0 || recovers == 1 && p.recovers
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) addAdministrator(w http.ResponseWriter, r *http.Request) {
	if !s.requireSession(w, r) {
		return
	}
	uid, err := uuidParam(r, "userID")
	if err != nil {
		s.fail(w, err)
		return
	}
	var in addAdministratorRequest
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	// It gives everything on every server: a browser that was left open is not enough (ADR 0128). A
	// paired app has just confirmed the password (ADR 0079).
	p := principal(r.Context())
	if !p.device() && !s.confirmIdentity(w, r, p.UserID, in.Password, in.Code) {
		return
	}
	added, err := s.store.makeAdministrator(r.Context(), uid)
	if err != nil {
		s.fail(w, err)
		return
	}
	if added {
		s.audit(r, nil, "signin.administrator.add", "user", &uid, nil)
		s.administratorsChanged(r.Context(), s.personName(r.Context(), p.UserID)+" made "+s.personName(r.Context(), uid)+" an administrator of this installation.")
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) removeAdministrator(w http.ResponseWriter, r *http.Request) {
	if !s.requireSession(w, r) {
		return
	}
	uid, err := uuidParam(r, "userID")
	if err != nil {
		s.fail(w, err)
		return
	}
	if _, err := s.store.endAdministrator(r.Context(), uid, s.passkeyHosts(), false); err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, nil, "signin.administrator.remove", "user", &uid, nil)
	by, who := principal(r.Context()).UserID, s.personName(r.Context(), uid)
	message := s.personName(r.Context(), by) + " took the administrator role from " + who + "."
	if by == uid {
		message = who + " is no longer an administrator of this installation, as they chose."
	}
	s.administratorsChanged(r.Context(), message)
	w.WriteHeader(http.StatusNoContent)
}

// personName is what a message calls somebody.
func (s *Server) personName(ctx context.Context, uid uuid.UUID) string {
	u, err := s.store.UserByID(ctx, uid)
	if err != nil {
		return "Somebody"
	}
	return firstNonEmpty(u.Name, u.Email)
}

var administratorRoutes = []route{
	{Method: http.MethodGet, Path: "/settings/administrators", Access: accessInstanceAdmin,
		Description: "The installation's administrators, and who else has an account.",
		Response:    administratorsResponse{}, Handler: (*Server).getAdministrators},
	{Method: http.MethodPut, Path: "/settings/administrators/{userID}", Access: accessInstanceAdmin, NoAsk: personOnly,
		Description: "Makes somebody with an account an administrator of the installation. Requires a dashboard session and its account's password, or a paired app that confirmed it (POST /me/confirm).",
		Request:     addAdministratorRequest{}, Status: http.StatusNoContent, Handler: (*Server).addAdministrator},
	{Method: http.MethodDelete, Path: "/settings/administrators/{userID}", Access: accessInstanceAdmin, NoAsk: personOnly,
		Description: "Takes the role from an administrator; their account and workspaces stay. Requires a dashboard session or a paired app that confirmed its password (POST /me/confirm). 409 when no other administrator could sign in with a password or a passkey.",
		Request:     administratorParams{}, Status: http.StatusNoContent, Handler: (*Server).removeAdministrator},
}
