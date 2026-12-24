package agent

import (
	"slices"
	"strings"
	"testing"

	"github.com/servera-build/servera/internal/dbengine"
)

// A MongoDB backup holds the accounts of the database it was taken from. They come back into that
// database, and stay out of another environment's, whose own password they would replace.
func TestRestoreKeepsAnotherEnvironmentsAccounts(t *testing.T) {
	const leftOut = "--nsExclude 'admin.*'"
	command := func(engine string, keepAccounts bool) []string {
		t.Helper()
		cmd, err := restoreCommand(engine, keepAccounts)
		if err != nil {
			t.Fatal(err)
		}
		return cmd
	}
	if got := command(dbengine.Mongo, false)[2]; strings.Contains(got, "--nsExclude") {
		t.Errorf("into the same database: %s", got)
	}
	if got := command(dbengine.Mongo, true)[2]; !strings.Contains(got, leftOut) || !strings.Contains(got, "--drop") {
		t.Errorf("into another environment's: %s", got)
	}
	// Their backups hold no accounts.
	for _, engine := range []string{dbengine.Postgres, dbengine.MySQL} {
		if a, b := command(engine, false), command(engine, true); !slices.Equal(a, b) {
			t.Errorf("%s: %q became %q", engine, a, b)
		}
	}
}
