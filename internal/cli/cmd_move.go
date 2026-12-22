package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/servera-build/servera/internal/cli/tui"
)

// moveCmd moves a service, and its volume, to another server (ADR 0089, 0090): the same move as
// Settings → Scale → Server in the dashboard and the MCP server's move-service.
func moveCmd() *cobra.Command {
	var t targetFlags
	var server string
	var yes, asJSON, detach bool
	c := &cobra.Command{Use: "move", Short: "Move a service (and its data) to another server",
		Long: "Moves the service to another server of the installation. A service with a volume stops while\n" +
			"its data is copied; if it does not start on the new server, it goes back where it was.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			tg, err := resolve(ctx, t, true)
			if err != nil {
				return err
			}
			var ns []struct {
				ID          string `json:"id"`
				Name        string `json:"name"`
				Online      bool   `json:"online"`
				Schedulable bool   `json:"schedulable"`
				Public      bool   `json:"public"`
			}
			if err := tg.client.Do(ctx, http.MethodGet, "/nodes", nil, &ns); err != nil {
				return err
			}
			from := ""
			if d := tg.service.Deployment; d != nil {
				from = d.NodeID
			}
			var target struct{ ID, Name string }
			if server == "" {
				var names, details []string
				var ids []string
				for _, n := range ns {
					if n.ID == from || !n.Online || !n.Schedulable {
						continue
					}
					where := "public address"
					if !n.Public {
						where = "behind a router"
					}
					names, details, ids = append(names, n.Name), append(details, where), append(ids, n.ID)
				}
				if len(names) == 0 {
					return errors.New("no other server can take it")
				}
				i, err := chooseWith("Move "+tg.service.Service.Name+" to", names, details)
				if err != nil {
					return err
				}
				target.ID, target.Name = ids[i], names[i]
			} else {
				for _, n := range ns {
					if n.ID == server || strings.EqualFold(n.Name, server) {
						target.ID, target.Name = n.ID, n.Name
					}
				}
				if target.ID == "" {
					_, err := resolveServer(ctx, tg.client, server)
					return err
				}
			}
			if target.ID == from {
				return fmt.Errorf("%s already runs on %s", tg.service.Service.Name, target.Name)
			}
			if err := confirm(fmt.Sprintf("Move %s to %s? It stops while its data is copied.", tg.service.Service.Name, target.Name), yes || !isTTY(stdin())); err != nil {
				return err
			}
			var res struct {
				Status       string  `json:"status"`
				Node         string  `json:"node"`
				DeploymentID *string `json:"deploymentId"`
			}
			if err := tg.client.Do(ctx, http.MethodPost, "/services/"+tg.service.Service.ID+"/move"+tg.envQ(), map[string]any{"nodeId": target.ID}, &res); err != nil {
				return err
			}
			if asJSON && (detach || res.DeploymentID == nil) {
				return printJSON(res)
			}
			if res.DeploymentID == nil {
				// Nothing to copy: it starts again on the new server at once.
				if forPeople() {
					show(tui.Done(tg.service.Service.Name+" starts on "+target.Name, ""))
				} else {
					fmt.Printf("%s starts on %s\n", tg.service.Service.Name, target.Name)
				}
				return nil
			}
			if detach {
				fmt.Printf("Moving %s to %s (deployment %s)\n", tg.service.Service.Name, target.Name, *res.DeploymentID)
				return nil
			}
			return followMove(ctx, tg, *res.DeploymentID, target.Name, asJSON)
		}}
	addTargetFlags(c, &t, true)
	c.Flags().StringVar(&server, "server", "", "The server to move it to: name or ID (asked when omitted)")
	c.Flags().BoolVarP(&yes, "yes", "y", false, "Skip confirmation")
	c.Flags().BoolVarP(&detach, "detach", "d", false, "Return once the move has started")
	c.Flags().BoolVar(&asJSON, "json", false, "Output the final deployment as JSON")
	return c
}

var copied = regexp.MustCompile(`: ([\d.]+ [KMGT]?B) of ([\d.]+ [KMGT]?B)$`)

// followMove watches a move's deployment: its step (statusDetail) while it is moving, then its
// start on the new server.
func followMove(ctx context.Context, tg *target, depID, to string, asJSON bool) error {
	var p *process
	if moving() && !asJSON {
		p = newProcess("Moving "+tg.service.Service.Name+" to "+to, []string{tg.project.Name + " · " + tg.env.Name, hostOf(tg.client.URL)},
			"Checking "+to, "Backing up", "Stopping", "Copying the data", "Starting on "+to)
		defer p.stop()
	}
	var share float64
	var amount string
	if p != nil {
		p.extra = func() string {
			if amount == "" {
				return ""
			}
			return tui.Bar(share, 40, amount)
		}
	}
	last := ""
	for {
		var res struct {
			Deployment Deployment `json:"deployment"`
		}
		if err := tg.client.Do(ctx, http.MethodGet, "/deployments/"+depID, nil, &res); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		d := res.Deployment
		detail := d.StatusDetail
		if detail != last {
			last = detail
			if p == nil && !asJSON && detail != "" {
				fmt.Fprintln(os.Stderr, detail)
			}
		}
		if p != nil {
			switch {
			case d.Status == "moving" && strings.HasPrefix(detail, "Checking"):
				p.at(0, "")
			case d.Status == "moving" && strings.HasPrefix(detail, "Backing up"):
				p.label(0, "Checked")
				p.at(1, "")
			case d.Status == "moving" && strings.HasPrefix(detail, "Stopping"):
				p.label(1, "Backed up")
				p.label(2, detail)
				p.at(2, "")
			case d.Status == "moving" && strings.HasPrefix(detail, "Copying"):
				if m := copied.FindStringSubmatch(detail); m != nil {
					amount, share = m[1]+" of "+m[2], ratio(m[1], m[2])
				}
				p.at(3, "")
			case d.Status == "building" || d.Status == "deploying" || d.Status == "queued":
				amount = ""
				p.label(3, "Copied the data")
				p.at(4, "")
			}
			p.live.Refresh()
		}
		switch d.Status {
		case "active":
			if asJSON {
				return printJSON(d)
			}
			if p != nil {
				p.label(0, "Checked")
				p.label(1, "Backed up")
				p.label(3, "Copied the data")
				p.label(4, "Started on "+to)
				for i, s := range p.steps {
					if strings.HasPrefix(s.Label, "Stopping") {
						p.label(i, strings.Replace(s.Label, "Stopping", "Stopped", 1))
					}
				}
				p.done("  "+tui.Done(tg.service.Service.Name+" runs on "+to, ""), "")
			} else {
				fmt.Printf("%s runs on %s\n", tg.service.Service.Name, to)
			}
			return nil
		case "failed", "crashed", "cancelled", "removed":
			why := d.StatusDetail
			if why == "" {
				why = "The move ended " + d.Status + "."
			}
			if asJSON {
				_ = printJSON(d)
			} else if p != nil {
				p.fail(tui.Failed("Not moved", why), tui.Note("What happened:", "servera logs -b "+depID))
			} else {
				fmt.Fprintln(os.Stderr, "not moved: "+why)
			}
			return &exitError{code: 1}
		}
		select {
		case <-ctx.Done():
			if p != nil {
				p.stop()
				showErr(tui.Note("Stopped watching; the move goes on. Its state:", "servera status"))
			}
			return nil
		case <-time.After(time.Second):
		}
	}
}

// ratio is how much of total sent is, from two sizes as the server writes them.
func ratio(sent, total string) float64 {
	b := func(s string) float64 {
		var n float64
		var unit string
		fmt.Sscanf(s, "%f %s", &n, &unit)
		switch unit {
		case "KB":
			n *= 1 << 10
		case "MB":
			n *= 1 << 20
		case "GB":
			n *= 1 << 30
		case "TB":
			n *= 1 << 40
		}
		return n
	}
	if t := b(total); t > 0 {
		return b(sent) / t
	}
	return 0
}
