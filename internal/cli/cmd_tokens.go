package cli

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/spf13/cobra"

	"github.com/servera-build/servera/internal/words"
)

type apiToken struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Prefix     string   `json:"prefix"`
	Role       *string  `json:"role"`
	Projects   []string `json:"projects"`
	CreatedAt  string   `json:"createdAt"`
	LastUsedAt *string  `json:"lastUsedAt"`
	ExpiresAt  *string  `json:"expiresAt"`
	Asks       bool     `json:"asks"`
}

func tokenCmd() *cobra.Command {
	var asJSON, yes bool
	var role string
	var projects []string
	var days int
	c := &cobra.Command{Use: "token", Aliases: []string{"tokens"}, Short: "Manage API tokens (for CI, scripts and AI agents)"}
	list := &cobra.Command{Use: "list", Aliases: []string{"ls"}, Short: "List your API tokens", RunE: func(cmd *cobra.Command, _ []string) error {
		cl, err := apiClient()
		if err != nil {
			return err
		}
		var ts []apiToken
		if err := cl.Do(cmd.Context(), http.MethodGet, "/tokens", nil, &ts); err != nil {
			return err
		}
		if asJSON {
			return printJSON(ts)
		}
		rows := [][]string{{dim("ID"), dim("NAME"), dim("SCOPE"), dim("ASKS FIRST"), dim("LAST USED"), dim("EXPIRES")}}
		for _, t := range ts {
			scope := "full access"
			if t.Role != nil || t.Projects != nil {
				p := "all projects"
				if t.Projects != nil {
					p = words.Plural(len(t.Projects), "project", "projects")
				}
				r := "user's role"
				if t.Role != nil {
					r = *t.Role
				}
				scope = p + ", " + r
			}
			last, exp := "never", "never"
			if t.LastUsedAt != nil {
				last = ago(*t.LastUsedAt)
			}
			if t.ExpiresAt != nil {
				exp = (*t.ExpiresAt)[:10]
			}
			asks := "no"
			if t.Asks {
				asks = "yes"
			}
			rows = append(rows, []string{t.ID[:8], t.Name, scope, asks, last, exp})
		}
		listed(rows, "No tokens. Make one with: servera token create <name>")
		return nil
	}}
	create := &cobra.Command{Use: "create NAME", Short: "Create a token; restrict it with --project, --role and --expires-in", Args: takes(1, 1, "what should it be called?"),
		Long: "What would lose data or open it to strangers waits for a person's yes when this token asks for it. A token that only deploys apps never waits.\nOnly a person can turn that off, in the dashboard.",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := apiClient()
			if err != nil {
				return err
			}
			var res struct {
				ID        string  `json:"id"`
				Token     string  `json:"token"`
				ExpiresAt *string `json:"expiresAt"`
			}
			body := map[string]any{"name": args[0], "role": role, "projects": projects, "expiresInDays": days}
			if err := cl.Do(cmd.Context(), http.MethodPost, "/tokens", body, &res); err != nil {
				return err
			}
			if asJSON {
				return printJSON(res)
			}
			fmt.Println(res.Token)
			fmt.Fprintln(cmd.ErrOrStderr(), dim("Shown once. Use it as SERVERA_TOKEN (with SERVERA_URL) in CI or for `servera mcp`."))
			if res.ExpiresAt != nil { // may be sooner than asked for: never after the token signed in with
				fmt.Fprintln(cmd.ErrOrStderr(), dim("Works until "+(*res.ExpiresAt)[:10]+"."))
			}
			return nil
		}}
	create.Flags().StringVar(&role, "role", "", "Role ceiling: viewer, member or admin (default: your role)")
	create.Flags().StringArrayVar(&projects, "project", nil, "Limit to this project (ID or name, repeatable)")
	create.Flags().IntVar(&days, "expires-in", 0, "Expire after this many days (default: never, or when the token you are signed in with does)")
	revoke := &cobra.Command{Use: "revoke ID", Aliases: []string{"delete", "rm"}, Short: "Revoke a token", Args: which("servera token list"),
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := apiClient()
			if err != nil {
				return err
			}
			var ts []apiToken
			if err := cl.Do(cmd.Context(), http.MethodGet, "/tokens", nil, &ts); err != nil {
				return err
			}
			for _, t := range ts {
				if t.ID == args[0] || len(args[0]) >= 8 && strings.HasPrefix(t.ID, args[0]) {
					if err := confirm("Revoke token "+t.Name+"? Anything using it stops working.", yes); err != nil {
						return err
					}
					if err := cl.Do(cmd.Context(), http.MethodDelete, "/tokens/"+t.ID, nil, nil); err != nil {
						return err
					}
					fmt.Println("Revoked", t.Name)
					return nil
				}
			}
			return fmt.Errorf("token %q not found", args[0])
		}}
	revoke.Flags().BoolVarP(&yes, "yes", "y", false, "Skip confirmation")
	for _, sc := range []*cobra.Command{list, create} {
		sc.Flags().BoolVar(&asJSON, "json", false, "Output in JSON format")
	}
	c.AddCommand(list, create, revoke)
	return c
}
