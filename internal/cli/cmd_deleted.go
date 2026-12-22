package cli

import (
	"context"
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

// restoreHint follows "Deleted NAME": the command that puts it back.
func restoreHint(name string) string {
	if strings.ContainsAny(name, " '\"$`\\") {
		name = "'" + strings.ReplaceAll(name, "'", `'\''`) + "'"
	}
	return "\nPut it back with: servera restore " + name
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

func restoreCmd() *cobra.Command {
	return &cobra.Command{Use: "restore NAME|ID", Short: "Put a deleted project, environment, service or volume back, with its data", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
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
