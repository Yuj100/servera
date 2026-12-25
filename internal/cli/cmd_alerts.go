package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/servera-build/servera/internal/words"
)

// Webhooks (per project) and monitors (per service): CLI commands and MCP tools.

type webhookInfo struct {
	ID             string   `json:"id"`
	URL            string   `json:"url"`
	Format         string   `json:"format"`
	Events         []string `json:"events"`
	Enabled        bool     `json:"enabled"`
	LastStatus     string   `json:"lastStatus"`
	LastError      string   `json:"lastError"`
	LastDeliveryAt string   `json:"lastDeliveryAt"`
}

func listWebhooks(ctx context.Context, tg *target) ([]webhookInfo, []string, error) {
	var res struct {
		Webhooks []webhookInfo `json:"webhooks"`
		Events   []string      `json:"events"`
	}
	err := tg.client.Do(ctx, http.MethodGet, "/projects/"+tg.project.ID+"/webhooks", nil, &res)
	return res.Webhooks, res.Events, err
}

func findWebhook(ctx context.Context, tg *target, ref string) (webhookInfo, error) {
	hs, _, err := listWebhooks(ctx, tg)
	if err != nil {
		return webhookInfo{}, err
	}
	if ref == "" {
		if len(hs) == 1 {
			return hs[0], nil
		}
		return webhookInfo{}, fmt.Errorf("%s has %d webhooks: name one by its ID (servera webhook list shows them)", tg.project.Name, len(hs))
	}
	id, err := wholeID(ref, "webhook", "servera webhook list", func() ([]string, error) {
		return idsOf(hs, func(h webhookInfo) string { return h.ID }), nil
	})
	if err != nil {
		return webhookInfo{}, err
	}
	for _, h := range hs {
		if strings.EqualFold(h.ID, id) {
			return h, nil
		}
	}
	return webhookInfo{}, fmt.Errorf("no webhook %s: servera webhook list shows them", ref)
}

type monitorInfo struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Metric          string   `json:"metric"`
	Comparison      string   `json:"comparison"`
	Threshold       float64  `json:"threshold"`
	DurationMinutes int      `json:"durationMinutes"`
	Enabled         bool     `json:"enabled"`
	State           string   `json:"state"`
	LastValue       *float64 `json:"lastValue"`
}

func webhookCmd() *cobra.Command {
	var t targetFlags
	var asJSON, yes bool
	var events []string
	c := &cobra.Command{Use: "webhook", Aliases: []string{"webhooks"}, Short: "Send deployment, backup and alert events to a URL (Slack and Discord supported)"}
	list := &cobra.Command{Use: "list", Aliases: []string{"ls"}, Short: "List the project's webhooks", RunE: func(cmd *cobra.Command, _ []string) error {
		tg, err := resolve(cmd.Context(), t, false)
		if err != nil {
			return err
		}
		hs, all, err := listWebhooks(cmd.Context(), tg)
		if err != nil {
			return err
		}
		if asJSON {
			return printJSON(hs)
		}
		rows := [][]string{{dim("ID"), dim("URL"), dim("FORMAT"), dim("EVENTS"), dim("LAST")}}
		for _, h := range hs {
			ev := strings.Join(h.Events, ",")
			if len(h.Events) == len(all) {
				ev = "all"
			}
			last := h.LastStatus
			if h.LastError != "" {
				last = red(words.Cut(h.LastError, 40))
			}
			if !h.Enabled {
				last = dim("Paused")
			}
			rows = append(rows, []string{h.ID[:8], h.URL, h.Format, ev, last})
		}
		listed(rows, "No webhooks. Add one with: servera webhook add <address>")
		return nil
	}}
	add := &cobra.Command{Use: "add URL", Short: "Add a webhook (all events unless --event is given)", Args: takes(1, 1, "to which address?"), RunE: func(cmd *cobra.Command, args []string) error {
		tg, err := resolve(cmd.Context(), t, false)
		if err != nil {
			return err
		}
		var res struct {
			Webhook webhookInfo `json:"webhook"`
			Secret  string      `json:"secret"`
		}
		if err := tg.client.Do(cmd.Context(), http.MethodPost, "/projects/"+tg.project.ID+"/webhooks", map[string]any{"url": args[0], "events": events}, &res); err != nil {
			return err
		}
		if asJSON {
			return printJSON(res)
		}
		fmt.Printf("Added webhook %s (%s)\n", res.Webhook.ID[:8], res.Webhook.Format)
		fmt.Printf("Signing secret (shown once): %s\n", bold(res.Secret))
		fmt.Println(dim("Verify X-Servera-Signature = sha256=HMAC_SHA256(secret, X-Servera-Timestamp + \".\" + body)."))
		return nil
	}}
	add.Flags().StringArrayVar(&events, "event", nil, "Event to send (repeatable): deployment.succeeded, deployment.failed, deployment.crashed, deployment.recovered, deployment.restored, backup.failed, monitor.triggered, monitor.resolved")
	test := &cobra.Command{Use: "test [ID]", Short: "Send a test event", Args: takes(0, 1, ""), RunE: func(cmd *cobra.Command, args []string) error {
		tg, err := resolve(cmd.Context(), t, false)
		if err != nil {
			return err
		}
		h, err := findWebhook(cmd.Context(), tg, strings.Join(args, ""))
		if err != nil {
			return err
		}
		var d struct {
			StatusCode int    `json:"statusCode"`
			Error      string `json:"error"`
			DurationMS int    `json:"durationMs"`
		}
		if err := tg.client.Do(cmd.Context(), http.MethodPost, "/webhooks/"+h.ID+"/test", nil, &d); err != nil {
			return err
		}
		if asJSON {
			if err := printJSON(d); err != nil {
				return err
			}
		}
		if d.Error != "" {
			return errors.New("delivery failed: " + d.Error)
		}
		if asJSON {
			return nil
		}
		fmt.Printf("Delivered (HTTP %d, %d ms)\n", d.StatusCode, d.DurationMS)
		return nil
	}}
	del := &cobra.Command{Use: "delete ID", Aliases: []string{"rm", "remove"}, Short: "Delete a webhook", Args: which("servera webhook list"), RunE: func(cmd *cobra.Command, args []string) error {
		tg, err := resolve(cmd.Context(), t, false)
		if err != nil {
			return err
		}
		h, err := findWebhook(cmd.Context(), tg, args[0])
		if err != nil {
			return err
		}
		if err := confirm("Delete webhook to "+h.URL+"?", yes); err != nil {
			return err
		}
		return tg.client.Do(cmd.Context(), http.MethodDelete, "/webhooks/"+h.ID, nil, nil)
	}}
	del.Flags().BoolVarP(&yes, "yes", "y", false, "Skip confirmation")
	for _, sc := range []*cobra.Command{list, add, test, del} {
		addTargetFlags(sc, &t, false)
		sc.Flags().BoolVar(&asJSON, "json", false, "Output in JSON format")
	}
	c.AddCommand(list, add, test, del)
	return c
}

func monitorCmd() *cobra.Command {
	var t targetFlags
	var asJSON, yes, below bool
	var name string
	var threshold float64
	var duration int
	c := &cobra.Command{Use: "alert", Aliases: []string{"alerts", "monitor", "monitors"}, Short: "Be told when something about a service crosses a limit"}
	list := &cobra.Command{Use: "list", Aliases: []string{"ls"}, Short: "List the service's alerts", RunE: func(cmd *cobra.Command, _ []string) error {
		tg, err := resolve(cmd.Context(), t, true)
		if err != nil {
			return err
		}
		var res struct {
			Monitors []monitorInfo     `json:"monitors"`
			Metrics  map[string]string `json:"metrics"`
		}
		if err := tg.client.Do(cmd.Context(), http.MethodGet, "/services/"+tg.service.Service.ID+"/monitors"+tg.envQ(), nil, &res); err != nil {
			return err
		}
		if asJSON {
			return printJSON(res.Monitors)
		}
		rows := [][]string{{dim("ID"), dim("NAME"), dim("CONDITION"), dim("STATE"), dim("LAST VALUE")}}
		for _, m := range res.Monitors {
			v := "–"
			if m.LastValue != nil {
				v = fmt.Sprintf("%.4g", *m.LastValue)
			}
			st := stateWord(m.State)
			if !m.Enabled {
				st = dim("Paused")
			}
			rows = append(rows, []string{m.ID[:8], m.Name, fmt.Sprintf("%s %s %g for %d min", m.Metric, m.Comparison, m.Threshold, m.DurationMinutes), st, v})
		}
		listed(rows, "No alerts. Add one with: servera alert add <metric> --threshold <value>")
		return nil
	}}
	add := &cobra.Command{Use: "add METRIC", Short: "Add an alert: cpu_percent, memory_mb, memory_percent, restarts, http_error_rate, http_p95_ms, http_requests",
		Args: takes(1, 1, "which one?"), RunE: func(cmd *cobra.Command, args []string) error {
			tg, err := resolve(cmd.Context(), t, true)
			if err != nil {
				return err
			}
			cmp := "above"
			if below {
				cmp = "below"
			}
			var m monitorInfo
			if err := tg.client.Do(cmd.Context(), http.MethodPost, "/services/"+tg.service.Service.ID+"/monitors"+tg.envQ(),
				map[string]any{"name": name, "metric": args[0], "comparison": cmp, "threshold": threshold, "durationMinutes": duration}, &m); err != nil {
				return err
			}
			if asJSON {
				return printJSON(m)
			}
			fmt.Printf("Added alert %s: %s %s %g for %d minute(s)\n", m.ID[:8], m.Metric, m.Comparison, m.Threshold, m.DurationMinutes)
			if unheard(cmd.Context(), tg) {
				fmt.Println("Nobody is told of it yet. " + howToHear)
			}
			return nil
		}}
	add.Flags().Float64Var(&threshold, "threshold", 0, "Threshold value")
	add.Flags().IntVar(&duration, "for", 5, "Minutes the condition must hold (or the window for http_* and restarts)")
	add.Flags().BoolVar(&below, "below", false, "Alert when the value is below the threshold (default: above)")
	add.Flags().StringVar(&name, "name", "", "Name shown in alerts")
	_ = add.MarkFlagRequired("threshold")
	del := &cobra.Command{Use: "delete ID", Aliases: []string{"rm", "remove"}, Short: "Delete an alert", Args: which("servera alert list"), RunE: func(cmd *cobra.Command, args []string) error {
		tg, err := resolve(cmd.Context(), t, true)
		if err != nil {
			return err
		}
		var res struct {
			Monitors []monitorInfo `json:"monitors"`
		}
		if err := tg.client.Do(cmd.Context(), http.MethodGet, "/services/"+tg.service.Service.ID+"/monitors"+tg.envQ(), nil, &res); err != nil {
			return err
		}
		id, err := wholeID(args[0], "alert", "servera alert list", func() ([]string, error) {
			return idsOf(res.Monitors, func(m monitorInfo) string { return m.ID }), nil
		})
		if err != nil {
			return err
		}
		for _, m := range res.Monitors {
			if strings.EqualFold(m.ID, id) {
				if err := confirm("Delete the alert "+m.Name+"?", yes); err != nil {
					return err
				}
				return tg.client.Do(cmd.Context(), http.MethodDelete, "/monitors/"+m.ID, nil, nil)
			}
		}
		return fmt.Errorf("no alert %s: servera alert list shows them", args[0])
	}}
	del.Flags().BoolVarP(&yes, "yes", "y", false, "Skip confirmation")
	for _, sc := range []*cobra.Command{list, add, del} {
		addTargetFlags(sc, &t, true)
		sc.Flags().BoolVar(&asJSON, "json", false, "Output in JSON format")
	}
	c.AddCommand(list, add, del)
	return c
}

// howToHear names both ways an alert reaches someone.
const howToHear = "Add a channel in Settings → Notifications, or a webhook: servera webhook add URL"

// unheard says whether an alert here would reach nobody. A server that does not tell is not doubted.
func unheard(ctx context.Context, tg *target) bool {
	var res struct {
		Heard *bool `json:"heard"`
	}
	err := tg.client.Do(ctx, http.MethodGet, "/services/"+tg.service.Service.ID+"/monitors"+tg.envQ(), nil, &res)
	return err == nil && res.Heard != nil && !*res.Heard
}

func registerAlertTools(s *mcp.Server) {
	tool(s, "list-webhooks", "Webhooks of a project, with the events they receive and their last delivery result.", func(ctx context.Context, in projectIn) (any, error) {
		tg, err := resolve(ctx, in.flags(), false)
		if err != nil {
			return nil, err
		}
		hs, events, err := listWebhooks(ctx, tg)
		return map[string]any{"webhooks": hs, "availableEvents": events}, err
	}, readOnly)

	type createHookIn struct {
		projectIn
		URL    string   `json:"url" jsonschema:"Receiver URL; Slack and Discord webhook URLs get their own message format"`
		Events []string `json:"events,omitempty" jsonschema:"Events to send (default: all): deployment.succeeded, deployment.failed, deployment.crashed, deployment.recovered, deployment.restored, backup.failed, monitor.triggered, monitor.resolved"`
	}
	tool(s, "create-webhook", "Add a webhook to a project. Returns the signing secret once.", func(ctx context.Context, in createHookIn) (any, error) {
		tg, err := resolve(ctx, in.flags(), false)
		if err != nil {
			return nil, err
		}
		var res map[string]any
		return res, tg.client.Do(ctx, http.MethodPost, "/projects/"+tg.project.ID+"/webhooks", map[string]any{"url": in.URL, "events": in.Events}, &res)
	})

	type updateHookIn struct {
		projectIn
		Webhook string   `json:"webhook" jsonschema:"Webhook ID"`
		URL     string   `json:"url,omitempty"`
		Events  []string `json:"events,omitempty"`
		Enabled *bool    `json:"enabled,omitempty"`
	}
	tool(s, "update-webhook", "Change a webhook's URL, events or enabled state.", func(ctx context.Context, in updateHookIn) (any, error) {
		tg, err := resolve(ctx, in.flags(), false)
		if err != nil {
			return nil, err
		}
		h, err := findWebhook(ctx, tg, in.Webhook)
		if err != nil {
			return nil, err
		}
		body := map[string]any{"url": in.URL, "enabled": in.Enabled}
		if in.Events != nil {
			body["events"] = in.Events
		}
		var out map[string]any
		return out, tg.client.Do(ctx, http.MethodPatch, "/webhooks/"+h.ID, body, &out)
	})

	type hookRefIn struct {
		projectIn
		Webhook string `json:"webhook" jsonschema:"Webhook ID"`
	}
	tool(s, "delete-webhook", "Delete a webhook.", func(ctx context.Context, in hookRefIn) (any, error) {
		tg, err := resolve(ctx, in.flags(), false)
		if err != nil {
			return nil, err
		}
		h, err := findWebhook(ctx, tg, in.Webhook)
		if err != nil {
			return nil, err
		}
		return "deleted", tg.client.Do(ctx, http.MethodDelete, "/webhooks/"+h.ID, nil, nil)
	}, destructive)

	tool(s, "test-webhook", "Send a test event to a webhook and report the receiver's response.", func(ctx context.Context, in hookRefIn) (any, error) {
		tg, err := resolve(ctx, in.flags(), false)
		if err != nil {
			return nil, err
		}
		h, err := findWebhook(ctx, tg, in.Webhook)
		if err != nil {
			return nil, err
		}
		var out map[string]any
		return out, tg.client.Do(ctx, http.MethodPost, "/webhooks/"+h.ID+"/test", nil, &out)
	})

	tool(s, "list-monitors", "Monitors of a service with their state and last measured value, plus the available metrics.", func(ctx context.Context, in serviceIn) (any, error) {
		tg, err := resolve(ctx, in.flags(), true)
		if err != nil {
			return nil, err
		}
		var out map[string]any
		return out, tg.client.Do(ctx, http.MethodGet, "/services/"+tg.service.Service.ID+"/monitors"+tg.envQ(), nil, &out)
	}, readOnly)

	tool(s, "create-monitor", "Alert when a service metric crosses a threshold: on the notification channels, the paired phones and the project's webhooks. The answer says so when nobody would be told.", func(ctx context.Context, in mcpMonitorIn) (any, error) {
		tg, err := resolve(ctx, in.flags(), true)
		if err != nil {
			return nil, err
		}
		var out map[string]any
		return out, tg.client.Do(ctx, http.MethodPost, "/services/"+tg.service.Service.ID+"/monitors"+tg.envQ(), in.body(), &out)
	})

	type updateMonitorIn struct {
		mcpMonitorIn
		Monitor string `json:"monitor" jsonschema:"Monitor ID"`
	}
	tool(s, "update-monitor", "Change a monitor's threshold, window, metric, name or enabled state.", func(ctx context.Context, in updateMonitorIn) (any, error) {
		cl, err := apiClient()
		if err != nil {
			return nil, err
		}
		var out map[string]any
		return out, cl.Do(ctx, http.MethodPatch, "/monitors/"+in.Monitor, in.body(), &out)
	})

	type monitorRefIn struct {
		Monitor string `json:"monitor" jsonschema:"Monitor ID"`
	}
	tool(s, "delete-monitor", "Delete a monitor.", func(ctx context.Context, in monitorRefIn) (any, error) {
		cl, err := apiClient()
		if err != nil {
			return nil, err
		}
		return "deleted", cl.Do(ctx, http.MethodDelete, "/monitors/"+in.Monitor, nil, nil)
	}, destructive)
}

type mcpMonitorIn struct {
	serviceIn
	Name            string   `json:"name,omitempty"`
	Metric          string   `json:"metric,omitempty" jsonschema:"cpu_percent, memory_mb, memory_percent, restarts, http_error_rate (%), http_p95_ms, http_requests (per minute)"`
	Comparison      string   `json:"comparison,omitempty" jsonschema:"above (default) or below"`
	Threshold       *float64 `json:"threshold,omitempty"`
	DurationMinutes int      `json:"durationMinutes,omitempty" jsonschema:"Minutes the condition must hold; the window for http_* and restarts (default 5)"`
	Enabled         *bool    `json:"enabled,omitempty"`
}

func (in mcpMonitorIn) body() map[string]any {
	b := map[string]any{"name": in.Name, "metric": in.Metric, "comparison": in.Comparison, "durationMinutes": in.DurationMinutes}
	if in.Threshold != nil {
		b["threshold"] = *in.Threshold
	}
	if in.Enabled != nil {
		b["enabled"] = *in.Enabled
	}
	return b
}
