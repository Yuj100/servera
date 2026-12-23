package server

import (
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/servera-build/servera/internal/model"
)

// forbiddenError is a request the caller's role does not allow; its message says what it takes (403).
type forbiddenError struct{ error }

var (
	errWeakensBackups  = errors.New("only a project admin can lower what is kept: the backup schedule, how long backups are kept, point-in-time recovery or how often restores are tested")
	errRunsOnDatabase  = errors.New("only a project admin can change what runs on a database's data: its image or source, its commands, its user, its working directory or its schedule")
	runsOnDatabaseData = []string{
		"source.type", "source.repo", "source.branch", "source.rootDir", "source.image", "source.runtime", "source.runtimeVersion", "source.bundle", "source.mode",
		"build.",
		"deploy.startCommand", "deploy.healthcheckCommand", "deploy.preDeployCommand", "deploy.user", "deploy.workingDir", "deploy.cronSchedule",
	}
)

// decidesWhatRuns says whether a setting chooses what runs in a service's container. On a database that
// is what runs on its data, as its superuser: an admin's change, as its version and the browser's writes
// are (ADR 0042). A health check or a pre-deploy command is a shell in the database's container as much
// as the terminal is.
func decidesWhatRuns(path string) bool {
	return slices.ContainsFunc(runsOnDatabaseData, func(p string) bool {
		return path == p || strings.HasSuffix(p, ".") && strings.HasPrefix(path, p)
	})
}

// mayConfigure refuses settings the caller may not give a service, whichever way they come: saved in its
// settings, copied from another environment, or put back.
func (s *Server) mayConfigure(r *http.Request, sv Service, cur, next model.ServiceConfig) error {
	if next.Source.Type == model.SourceImage {
		if err := mayRunImage(next.Source.Image, sv.ID); err != nil {
			return validationError{err}
		}
	}
	var why error
	switch {
	case sv.Kind == "database" && slices.ContainsFunc(settingChanges(cur, next), func(c SettingChange) bool { return decidesWhatRuns(c.Path) }):
		why = errRunsOnDatabase
	// What can be recovered later is an admin's to lower, whoever holds the member's token: thinner
	// backups are deleted within the hour, off-site copies too, and nothing brings them back.
	case cur.Weakens(next):
		why = errWeakensBackups
	default:
		return nil
	}
	err := s.authorizeProject(r, sv.ProjectID, "admin")
	if errors.Is(err, errForbidden) {
		return forbiddenError{why}
	}
	return err
}
