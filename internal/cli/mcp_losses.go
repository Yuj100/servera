package cli

import (
	"context"
	"errors"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Missing tables for agents (ADR 0107): an agent may see them and open them again in a copy. What
// touches production is for when a person has said so.
func registerLossTools(s *mcp.Server) {
	at := func(ctx context.Context, in serviceIn) (*target, error) {
		return resolve(ctx, in.flags(), in.Service != "")
	}

	tool(s, "list-missing-tables", "Tables that disappeared from Postgres, MySQL and MariaDB databases, or were emptied, in the last 30 days: which, about how many rows, when (to the second when exact is true), what else happened then, until when they can be opened again, and what became of each. Look here first when an app says that a relation or table does not exist, or when a table is suddenly empty.", func(ctx context.Context, in serviceIn) (any, error) {
		tg, err := at(ctx, in)
		if err != nil {
			return nil, err
		}
		var out []map[string]any
		if err = tg.client.Do(ctx, http.MethodGet, "/projects/"+tg.project.ID+"/losses"+tg.envQ()+serviceQ(tg), nil, &out); err != nil {
			return nil, err
		}
		if why := tg.unwatched(ctx); len(out) == 0 && why != "" {
			return nil, errors.New(why)
		}
		return out, nil
	}, readOnly)

	type lossIn struct {
		serviceIn
		ID string `json:"id,omitempty" jsonschema:"The loss's ID, from list-missing-tables. Defaults to the only one there is."`
	}
	pick := func(ctx context.Context, in lossIn, fits func(dataLoss) bool) (*target, dataLoss, error) {
		tg, err := at(ctx, in.serviceIn)
		if err != nil {
			return nil, dataLoss{}, err
		}
		var args []string
		if in.ID != "" {
			args = []string{in.ID}
		}
		l, err := tg.loss(ctx, args, fits)
		return tg, l, err
	}

	tool(s, "reopen-missing-tables", "Opens missing tables again: makes a copy of the database as it was right before they went, as a new service beside the running one, which is not touched. Safe to do on your own. It takes a minute or more: ask list-missing-tables until copy.state is ready, then tell the person where the copy is and what is in it. Do not connect an app to the copy, and do not bring the tables back, until the person has told you to.", func(ctx context.Context, in lossIn) (any, error) {
		tg, l, err := pick(ctx, in, dataLoss.missing)
		if err != nil {
			return nil, err
		}
		var out map[string]any
		err = tg.client.Do(ctx, http.MethodPost, "/losses/"+l.ID+"/reopen", nil, &out)
		return out, err
	})

	type backIn struct {
		lossIn
		ToldTo bool `json:"toldTo" jsonschema:"True only when the person has told you to bring these tables back after seeing the plan. False returns the plan and changes nothing."`
	}
	tool(s, "bring-tables-back", "Copies missing tables from their copy back into the live database. It writes to production, so it is for a person to decide: call it first with toldTo false, show the plan (which tables are created, which are filled, which are left alone and why), and call it with toldTo true only when the person has said yes to it. A table that has rows is never touched, and a failure leaves the database as it was. Runs in the background: ask list-missing-tables for bringBack.state.", func(ctx context.Context, in backIn) (any, error) {
		tg, l, err := pick(ctx, in.lossIn, dataLoss.canBringBack)
		if err != nil {
			return nil, err
		}
		if l.Copy == nil || l.Copy.State != "ready" {
			return nil, errors.New("open them again first, with reopen-missing-tables")
		}
		method := http.MethodGet
		if in.ToldTo {
			method = http.MethodPost
		}
		var out map[string]any
		err = tg.client.Do(ctx, method, "/losses/"+l.ID+"/bring-back", nil, &out)
		return out, err
	}, destructive)
}

func serviceQ(t *target) string {
	if t.service == nil {
		return ""
	}
	return "&service=" + t.service.Service.ID
}
