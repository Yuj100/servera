package server

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// How long a name may be, in the characters a person counts. Making and renaming ask the same.
const (
	projectNameMax     = 80
	environmentNameMax = 60
	serviceNameMax     = 64
	workspaceNameMax   = 60
	personNameMax      = 80
	tokenNameMax       = 100
	otherNameMax       = 80 // webhooks, channels, monitors, connected accounts
	providerNameMax    = 40
)

// givenName is a name as it is kept: without the space and the invisible characters around it, there,
// and not longer than limit.
func givenName(name string, limit int) (string, error) {
	name = strings.TrimFunc(name, unseen)
	if name == "" {
		return "", validationError{errors.New("name is required")}
	}
	if utf8.RuneCountInString(name) > limit {
		return "", validationError{fmt.Errorf("name must be at most %d characters", limit)}
	}
	if strings.ContainsFunc(name, unicode.IsControl) {
		return "", validationError{errors.New("name has a character that cannot be shown, such as a line break")}
	}
	return name, nil
}

// unseen are the characters that take no ink: spaces, zero-width ones, and the letters that are blank.
func unseen(r rune) bool {
	return unicode.IsSpace(r) || unicode.In(r, unicode.Cc, unicode.Cf) || strings.ContainsRune("\u115f\u1160\u2800\u3164\uffa0", r)
}

// serviceNameFree refuses a name that another service of the project has: the command line and agents
// find a service by its name, and would stop, or delete, the wrong one.
func (s *Server) serviceNameFree(ctx context.Context, projectID, except uuid.UUID, name string) error {
	services, err := s.store.ListServices(ctx, projectID)
	if err != nil {
		return err
	}
	for _, sv := range services {
		if sv.ID != except && strings.EqualFold(sv.Name, name) {
			return conflictError{fmt.Errorf("there is already a service called %s", sv.Name)}
		}
	}
	return nil
}

var plainName = regexp.MustCompile(`^[a-z0-9._-]+$`)

// freeServiceName is the name, or the first one after it that no service of the project has: "api-2",
// "MySQL 2". For the names nobody typed: a template's, an import's, what comes back after a delete.
func freeServiceName(ctx context.Context, tx pgx.Tx, projectID uuid.UUID, name string) (string, error) {
	rows, err := tx.Query(ctx, `SELECT lower(name) FROM services WHERE project_id=$1 AND deleted_at IS NULL`, projectID)
	if err != nil {
		return "", err
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return "", err
	}
	used := map[string]bool{}
	for _, n := range names {
		used[n] = true
	}
	join := " "
	if plainName.MatchString(name) {
		join = "-"
	}
	free := name
	for n := 2; used[strings.ToLower(free)]; n++ {
		end := fmt.Sprintf("%s%d", join, n)
		base := []rune(name)
		if room := serviceNameMax - len(end); len(base) > room {
			base = base[:room]
		}
		free = string(base) + end
	}
	return free, nil
}
