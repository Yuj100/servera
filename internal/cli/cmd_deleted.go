package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

// Deleted things can be put back (ADR 0100).

type deletedItem struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"`
	Name      string    `json:"name"`
	Project   string    `json:"project"`
	DeletedAt time.Time `json:"deletedAt"`
	KeptUntil time.Time `json:"keptUntil"`
	DeletedBy string    `json:"deletedBy,omitempty"`
	ByToken   bool      `json:"byToken"`
	Services  int       `json:"services"`
	Bytes     int64     `json:"bytes"`
}

type restoredItem struct {
	Kind          string   `json:"kind"`
	ProjectID     string   `json:"projectId"`
	EnvironmentID string   `json:"environmentId,omitempty"`
	ServiceID     string   `json:"serviceId,omitempty"`
	Starting      int      `json:"starting"`
	Notes         []string `json:"notes"`
}

func listDeleted(ctx context.Context, cl *Client) ([]deletedItem, error) {
	var out struct {
		Items []deletedItem `json:"items"`
	}
	return out.Items, cl.Do(ctx, http.MethodGet, "/deleted", nil, &out)
}

// findDeleted picks one by its id or its name: the last one deleted when several share it and are of
// one kind.
func findDeleted(items []deletedItem, want string) (deletedItem, error) {
	var found []deletedItem
	for _, d := range items {
		if d.ID == want || strings.EqualFold(d.Name, want) || len(want) >= 8 && strings.HasPrefix(d.ID, want) {
			found = append(found, d)
		}
	}
	if len(found) == 0 {
		return deletedItem{}, fmt.Errorf("nothing called %q can be put back (servera deleted lists what can)", want)
	}
	for _, d := range found[1:] {
		if d.Kind != found[0].Kind || d.Project != found[0].Project {
			return deletedItem{}, fmt.Errorf("%q names more than one deleted thing: pass its ID (servera deleted --json)", want)
		}
	}
	return found[0], nil
}

// putBackHint follows "Deleted NAME": the command that puts it back, where it can be put back. A pull
// request's preview is not kept, nor is anything where the installation keeps nothing.
func putBackHint(ctx context.Context, cl *Client, id, name string) string {
	items, err := listDeleted(ctx, cl)
	if err != nil {
		return ""
	}
	for _, d := range items {
		if d.ID != id {
			continue
		}
		return fmt.Sprintf("\nIt is kept until %s. Put it back with: servera put-back %s", d.KeptUntil.Local().Format("2 Jan 15:04"), quoted(name))
	}
	return ""
}

// skipBackup is the flag of the commands that delete: the way past a final backup that failed.
func skipBackup(c *cobra.Command, skip *bool) {
	c.Flags().BoolVar(skip, "skip-final-backup", false, "Delete even when a database cannot be backed up first: only what is kept with the deletion is left of its data")
}

// deleteNamed deletes what is at path. How to go on when a database's final backup failed is said by
// skipHow: a flag here, a field for an agent.
func deleteNamed(ctx context.Context, cl *Client, path, name string, skip bool, skipHow string) error {
	body := map[string]any{"confirmName": name}
	if skip {
		body["skipFinalBackup"] = true
	}
	err := cl.Do(ctx, http.MethodDelete, path, body, nil)
	var api *APIError
	if errors.As(err, &api) && api.Code == "final_backup_failed" {
		return fmt.Errorf("%w\nTo delete it without that backup: %s", err, skipHow)
	}
	return err
}

// deletedAnswer tells an agent what became of what it deleted: until when it can be put back, or that it
// cannot.
func deletedAnswer(ctx context.Context, cl *Client, id, name string) map[string]any {
	out := map[string]any{"deleted": name}
	items, err := listDeleted(ctx, cl)
	if err != nil {
		return out
	}
	out["canBePutBack"] = false
	for _, d := range items {
		if d.ID == id {
			out["canBePutBack"], out["keptUntil"], out["putBackWith"] = true, d.KeptUntil, "put-back-deleted"
		}
	}
	return out
}

func putBack(ctx context.Context, cl *Client, d deletedItem) (restoredItem, error) {
	var out restoredItem
	return out, cl.Do(ctx, http.MethodPost, "/deleted/"+d.ID+"/restore", nil, &out)
}

func deletedCmd() *cobra.Command {
	var asJSON bool
	c := &cobra.Command{Use: "deleted", Short: "List what was deleted and can still be put back", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		cl, err := apiClient()
		if err != nil {
			return err
		}
		items, err := listDeleted(cmd.Context(), cl)
		if err != nil {
			return err
		}
		if asJSON {
			return printJSON(items)
		}
		if len(items) == 0 {
			fmt.Println("Nothing deleted recently")
			return nil
		}
		rows := [][]string{{"NAME", "KIND", "PROJECT", "DELETED", "KEPT UNTIL"}}
		for _, d := range items {
			project := d.Project
			if d.Kind == "project" {
				project = ""
			}
			rows = append(rows, []string{d.Name, d.Kind, project, d.DeletedAt.Local().Format("2 Jan 15:04"), d.KeptUntil.Local().Format("2 Jan 15:04")})
		}
		table(rows)
		return nil
	}}
	c.Flags().BoolVar(&asJSON, "json", false, "Output in JSON format")
	return c
}

// restoreCmd is what put-back was called; `servera backup restore` is the one that restores.
func restoreCmd() *cobra.Command {
	c := putBackCmd()
	c.Use, c.Hidden = "restore NAME|ID", true
	c.Deprecated = "it is `servera put-back` now. `servera backup restore` restores a backup."
	return c
}

func putBackCmd() *cobra.Command {
	return &cobra.Command{Use: "put-back NAME|ID", Short: "Put a deleted project, environment, service or volume back, with its data", Args: which("servera deleted"), RunE: func(cmd *cobra.Command, args []string) error {
		cl, err := apiClient()
		if err != nil {
			return err
		}
		items, err := listDeleted(cmd.Context(), cl)
		if err != nil {
			return err
		}
		d, err := findDeleted(items, args[0])
		if err != nil {
			return err
		}
		back, err := putBack(cmd.Context(), cl, d)
		if err != nil {
			return err
		}
		fmt.Printf("%s is back", d.Name)
		switch {
		case back.Starting == 1:
			fmt.Print(", starting now")
		case back.Starting > 1:
			fmt.Printf(", %d services starting now", back.Starting)
		}
		fmt.Println()
		for _, n := range back.Notes {
			fmt.Println("  " + n)
		}
		return nil
	}}
}
