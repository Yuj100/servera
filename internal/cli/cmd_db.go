package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/servera-build/servera/internal/words"
)

// Tables that disappeared from a database, and the way back (ADR 0107, 0126).

type dataLoss struct {
	ID         string    `json:"id"`
	ServiceID  string    `json:"serviceId"`
	Service    string    `json:"service"`
	State      string    `json:"state"`
	Quiet      bool      `json:"quiet"`
	Title      string    `json:"title"`
	Detail     string    `json:"detail"`
	HappenedAt time.Time `json:"happenedAt"`
	Exact      bool      `json:"exact"`
	Problem    string    `json:"problem"`
	EndedWhy   string    `json:"endedWhy"`
	During     []struct {
		Kind string `json:"kind"`
	} `json:"during"`
	Copy *struct {
		State     string     `json:"state"`
		ServiceID string     `json:"serviceId"`
		Name      string     `json:"name"`
		Detail    string     `json:"detail"`
		UpTo      *time.Time `json:"upTo"`
	} `json:"copy"`
	BringBack *struct {
		State  string `json:"state"`
		Detail string `json:"detail"`
	} `json:"bringBack"`
}

// short is enough of the ID to name it: the end, for its beginning is a time, and what went together was
// noticed together.
func (l dataLoss) short() string { return l.ID[max(0, len(l.ID)-8):] }

// at is when it happened, as exactly as it is known.
func (l dataLoss) at(layout string) string {
	if l.Exact {
		return "at " + l.HappenedAt.Local().Format(layout)
	}
	return "around " + l.HappenedAt.Local().Format(layout)
}

// where says what has become of a loss, in a few words.
func (l dataLoss) where() string {
	switch {
	case l.BringBack != nil && l.BringBack.State == "running":
		return "being brought back"
	case l.EndedWhy == "back":
		return "back"
	case l.EndedWhy == "meant":
		return "meant"
	case l.EndedWhy == "expired":
		return "past the recovery window"
	case l.Copy != nil && l.Copy.State == "preparing":
		return "being opened again"
	case l.Copy != nil && l.Copy.State == "ready":
		return "open again in " + l.Copy.Name
	case l.Quiet && len(l.During) > 0 && l.During[0].Kind == "deployment":
		return "dropped by a deploy"
	case l.Quiet:
		return "known to happen"
	case l.Problem != "":
		return "cannot be opened again"
	}
	return "missing"
}

type backPlan struct {
	Tables []struct {
		Database string `json:"database"`
		Schema   string `json:"schema"`
		Name     string `json:"name"`
		Action   string `json:"action"`
		Why      string `json:"why"`
	} `json:"tables"`
	Others []struct {
		Kind string `json:"kind"`
		Name string `json:"name"`
	} `json:"others"`
	Bytes   int64  `json:"bytes"`
	Problem string `json:"problem"`
}

func (t *target) losses(ctx context.Context) ([]dataLoss, error) {
	var out []dataLoss
	err := t.client.Do(ctx, http.MethodGet, "/projects/"+t.project.ID+"/losses"+t.envQ()+serviceQ(t), nil, &out)
	return out, err
}

// unwatched says why nothing is known of the service that is asked for: "no tables are missing" would be a
// promise that nobody keeps.
func (t *target) unwatched(ctx context.Context) string {
	if t.service == nil {
		return ""
	}
	var r struct {
		PITR      bool                    `json:"pitr"`
		Archiving *bool                   `json:"archiving"`
		Binlog    *struct{ Enabled bool } `json:"binlog"` // MySQL's
	}
	if err := t.client.Do(ctx, http.MethodGet, "/services/"+t.service.Service.ID+"/recovery"+t.envQ(), nil, &r); err != nil || r.Binlog != nil && r.Binlog.Enabled || r.PITR && r.Binlog == nil && (r.Archiving == nil || *r.Archiving) {
		return ""
	}
	return "Servera does not watch the tables of " + t.service.Service.Name + ": only those of Postgres, MySQL and MariaDB databases with point-in-time recovery"
}

// missing: nobody has dealt with it yet.
func (l dataLoss) missing() bool { return l.State == "open" && !l.Quiet }

// canBringBack: they are not back. Without a copy, whoever asks is told to open them again first.
func (l dataLoss) canBringBack() bool {
	return l.missing() || l.Copy != nil && l.Copy.State == "ready" && l.EndedWhy != "back"
}

// loss picks the one that is meant: by its ID or the beginning of it, or the only one that fits.
func (t *target) loss(ctx context.Context, args []string, fits func(dataLoss) bool) (dataLoss, error) {
	all, err := t.losses(ctx)
	if err != nil {
		return dataLoss{}, err
	}
	var found []dataLoss
	for _, l := range all {
		if len(args) > 0 && len(args[0]) >= 4 && strings.HasSuffix(l.ID, args[0]) || len(args) == 0 && fits(l) {
			found = append(found, l)
		}
	}
	switch {
	case len(found) == 1:
		return found[0], nil
	case len(found) > 1:
		return dataLoss{}, errors.New("there are several: pass an ID (servera db missing lists them)")
	case len(args) > 0:
		return dataLoss{}, fmt.Errorf("no missing tables with the ID %s (servera db missing lists them)", args[0])
	}
	return dataLoss{}, errors.New("no tables are missing")
}

func (t *target) lossDo(ctx context.Context, method, id, action string) (dataLoss, error) {
	var l dataLoss
	err := t.client.Do(ctx, method, "/losses/"+id+action, nil, &l)
	return l, err
}

// followLoss asks until done says so.
func (t *target) followLoss(ctx context.Context, l dataLoss, done func(dataLoss) bool) (dataLoss, error) {
	for !done(l) {
		select {
		case <-ctx.Done():
			return l, ctx.Err()
		case <-time.After(2 * time.Second):
		}
		next, err := t.lossDo(ctx, http.MethodGet, l.ID, "")
		if err != nil {
			return l, err
		}
		l = next
	}
	return l, nil
}

func dbCmd() *cobra.Command {
	c := &cobra.Command{Use: "db", Short: "Find tables that disappeared from a Postgres, MySQL or MariaDB database, and open them again"}
	c.AddCommand(dbMissingCmd(), dbReopenCmd(), dbBringBackCmd())
	return c
}

func dbMissingCmd() *cobra.Command {
	var t targetFlags
	var asJSON bool
	c := &cobra.Command{Use: "missing", Short: "List tables that disappeared or were emptied in the last 30 days", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		tg, err := resolve(cmd.Context(), t, t.service != "")
		if err != nil {
			return err
		}
		all, err := tg.losses(cmd.Context())
		if err != nil {
			return err
		}
		if asJSON {
			if err := printJSON(all); err != nil {
				return err
			}
		}
		if len(all) == 0 {
			if why := tg.unwatched(cmd.Context()); why != "" {
				return errors.New(why)
			}
		}
		if asJSON {
			return nil
		}
		if len(all) == 0 {
			fmt.Println("No tables are missing")
			return nil
		}
		for i, l := range all {
			if i > 0 {
				fmt.Println()
			}
			fmt.Printf("%s  %s %s\n", l.short(), bold(l.Title), l.at("15:04:05 on 2 January"))
			for _, line := range []string{l.Detail, l.Problem} {
				if line != "" {
					fmt.Println("  " + line)
				}
			}
			fmt.Println("  Now: " + l.where())
		}
		return nil
	}}
	addTargetFlags(c, &t, true)
	c.Flags().BoolVar(&asJSON, "json", false, "Output in JSON format")
	return c
}

func dbReopenCmd() *cobra.Command {
	var t targetFlags
	var detach, asJSON bool
	c := &cobra.Command{Use: "reopen [ID]", Short: "Open missing tables again, in a copy beside the database",
		Long: "Makes a copy of the database as it was right before its tables disappeared, beside the running one, which is not touched. Without an ID it takes the only ones that are missing.",
		Args: takes(0, 1, "which ones?", "servera db missing"), RunE: func(cmd *cobra.Command, args []string) error {
			tg, err := resolve(cmd.Context(), t, t.service != "")
			if err != nil {
				return err
			}
			l, err := tg.loss(cmd.Context(), args, dataLoss.missing)
			if err != nil {
				return err
			}
			if l, err = tg.lossDo(cmd.Context(), http.MethodPost, l.ID, "/reopen"); err != nil {
				return err
			}
			if !detach {
				if !asJSON {
					fmt.Println("Making a copy of " + l.Service + " as it was right before, " + l.at("15:04:05 on 2 January"))
				}
				if l, err = tg.followLoss(cmd.Context(), l, func(l dataLoss) bool { return l.Copy == nil || l.Copy.State != "preparing" }); err != nil {
					return err
				}
			}
			if asJSON {
				if err := printJSON(l); err != nil {
					return err
				}
			}
			switch {
			case l.Copy == nil || l.Copy.State == "failed":
				detail := "it was deleted"
				if l.Copy != nil {
					detail = l.Copy.Detail
				}
				return errors.New("the copy could not be made: " + detail)
			case asJSON:
				return nil
			case l.Copy.State == "preparing":
				fmt.Println("The copy is being made. See: servera db missing")
				return nil
			}
			fmt.Println("They are open again in " + bold(l.Copy.Name))
			if l.Copy.Detail != "" {
				fmt.Println("  " + l.Copy.Detail)
			}
			fmt.Println("  Look at them:    servera connect " + quoted(l.Copy.Name))
			fmt.Println("  Bring them back: servera db bring-back " + l.short())
			return nil
		}}
	addTargetFlags(c, &t, true)
	c.Flags().BoolVarP(&detach, "detach", "d", false, "Do not wait until the copy is ready")
	c.Flags().BoolVar(&asJSON, "json", false, "Output in JSON format")
	return c
}

func dbBringBackCmd() *cobra.Command {
	var t targetFlags
	var yes, dry, asJSON bool
	c := &cobra.Command{Use: "bring-back [ID]", Short: "Copy missing tables from the copy back into the live database",
		Long: "Creates the tables that are not there and fills those that are there and empty. A table that has rows is left alone. All or nothing: a failure leaves the database as it was. Says what it would do and asks first.",
		Args: takes(0, 1, "which ones?", "servera db missing"), RunE: func(cmd *cobra.Command, args []string) error {
			tg, err := resolve(cmd.Context(), t, t.service != "")
			if err != nil {
				return err
			}
			l, err := tg.loss(cmd.Context(), args, dataLoss.canBringBack)
			if err != nil {
				return err
			}
			if l.Copy == nil || l.Copy.State != "ready" {
				return errors.New("open them again first: servera db reopen " + l.short())
			}
			var plan backPlan
			if err := tg.client.Do(cmd.Context(), http.MethodGet, "/losses/"+l.ID+"/bring-back", nil, &plan); err != nil {
				return err
			}
			if dry && asJSON {
				if err := printJSON(plan); err != nil {
					return err
				}
			}
			if !asJSON {
				printBackPlan(l, plan)
			}
			if plan.Problem != "" {
				return errors.New(plan.Problem)
			}
			if dry {
				return nil
			}
			if err := confirm("Bring them back into "+l.Service+"?", yes); err != nil {
				return err
			}
			if l, err = tg.lossDo(cmd.Context(), http.MethodPost, l.ID, "/bring-back"); err != nil {
				return err
			}
			if l, err = tg.followLoss(cmd.Context(), l, func(l dataLoss) bool { return l.BringBack == nil || l.BringBack.State != "running" }); err != nil {
				return err
			}
			if asJSON {
				if err := printJSON(l); err != nil {
					return err
				}
			}
			if l.BringBack == nil || l.BringBack.State == "failed" {
				detail := "it was cut off"
				if l.BringBack != nil {
					detail = l.BringBack.Detail
				}
				return errors.New("they could not be brought back: " + detail)
			}
			if asJSON {
				return nil
			}
			fmt.Println("They are back in " + bold(l.Service))
			if l.BringBack.Detail != "" {
				fmt.Println("  " + l.BringBack.Detail)
			}
			return nil
		}}
	addTargetFlags(c, &t, true)
	c.Flags().BoolVarP(&yes, "yes", "y", false, "Do not ask")
	c.Flags().BoolVar(&dry, "dry-run", false, "Only say what it would do")
	c.Flags().BoolVar(&asJSON, "json", false, "Output in JSON format")
	return c
}

func printBackPlan(l dataLoss, plan backPlan) {
	what := map[string]string{"create": "create", "fill": "fill", "skip": "leave alone"}
	rows := [][]string{{"TABLE", "WHAT", ""}}
	for _, t := range plan.Tables {
		name := t.Name
		if t.Schema != "public" && t.Schema != "" { // MySQL has none
			name = t.Schema + "." + name
		}
		rows = append(rows, []string{name, what[t.Action], t.Why})
	}
	table(rows)
	for i, o := range plan.Others {
		if i == 12 {
			fmt.Printf("  and %s more\n", words.Count(len(plan.Others)-i))
			break
		}
		fmt.Printf("  with it: %s %s\n", o.Kind, o.Name)
	}
	if plan.Bytes > 0 {
		fmt.Printf("About %s, from %s\n", words.Bytes(float64(plan.Bytes)), l.Copy.Name)
	}
}
