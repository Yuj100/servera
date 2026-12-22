// Command servera-names hands out free names under servera.run to installations without a domain
// of their own (ADR 0094). It runs on the project's own installation; anyone may run their own and
// point installations at it with SERVERA_NAMES_URL.
//
//	servera-names                  serve the API (SERVERA_NAMES_LISTEN, default :8080)
//	servera-names list             every name, newest first
//	servera-names suspend NAME WHY take a name's records away after an abuse report
//	servera-names unsuspend NAME   let it renew again
//
// Settings, from the environment:
//
//	DATABASE_URL                    PostgreSQL
//	CLOUDFLARE_API_TOKEN            DNS Edit and Zone Read for the zone, nothing else
//	SERVERA_NAMES_ZONE              the zone names are handed out under (servera.run)
//	SERVERA_NAMES_TRUSTED_PROXIES   CIDRs whose X-Forwarded-For is believed (the private ranges:
//	                                the edge in front of the service)
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/servera-build/servera/internal/names"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "servera-names:", err)
		os.Exit(1)
	}
}

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))

	dbURL := env("DATABASE_URL", "")
	if dbURL == "" {
		return errors.New("DATABASE_URL is required")
	}
	db, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		return err
	}
	defer db.Close()
	var proxies []netip.Prefix
	for _, c := range strings.Split(env("SERVERA_NAMES_TRUSTED_PROXIES", "10.0.0.0/8,172.16.0.0/12,192.168.0.0/16,fc00::/7"), ",") {
		p, err := netip.ParsePrefix(strings.TrimSpace(c))
		if err != nil {
			return fmt.Errorf("SERVERA_NAMES_TRUSTED_PROXIES: %w", err)
		}
		proxies = append(proxies, p)
	}
	svc := &names.Service{DB: db, Zone: env("SERVERA_NAMES_ZONE", "servera.run"), TrustedProxies: proxies, Log: log}
	if err := svc.Migrate(ctx); err != nil {
		return fmt.Errorf("prepare the database: %w", err)
	}
	args := os.Args[1:]
	cmd := "serve"
	if len(args) > 0 {
		cmd = args[0]
	}
	if cmd == "list" {
		list, err := svc.List(ctx)
		if err != nil {
			return err
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "NAME\tSTATE\tADDRESSES\tCLAIMED FROM\tCLAIMED\tRENEWED\tNOTE")
		for _, e := range list {
			state := "live"
			if e.Released {
				state = "released"
			} else if e.Suspended {
				state = "suspended"
			} else if e.Held {
				state = "held"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", e.Name, state, e.Addresses, e.ClaimedFrom,
				e.ClaimedAt.Format(time.DateOnly), e.RenewedAt.Format(time.DateOnly), e.Note)
		}
		return tw.Flush()
	}
	token := env("CLOUDFLARE_API_TOKEN", "")
	if token == "" {
		return errors.New("CLOUDFLARE_API_TOKEN is required")
	}
	cf, err := names.NewCloudflare(ctx, token, svc.Zone)
	if err != nil {
		return err
	}
	svc.DNS = cf
	switch cmd {
	case "suspend":
		if len(args) < 3 {
			return errors.New("usage: servera-names suspend NAME WHY")
		}
		return svc.Suspend(ctx, args[1], strings.Join(args[2:], " "))
	case "unsuspend":
		if len(args) < 2 {
			return errors.New("usage: servera-names unsuspend NAME")
		}
		return svc.Unsuspend(ctx, args[1])
	case "serve":
	default:
		return fmt.Errorf("unknown command %q", cmd)
	}

	go func() {
		t := time.NewTicker(10 * time.Minute)
		defer t.Stop()
		for {
			if err := svc.EnsureRest(ctx); err != nil {
				log.Warn("names: the record for all other names", "err", err)
			}
			if err := svc.Sweep(ctx); err != nil {
				log.Warn("names: sweep", "err", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
	srv := &http.Server{Addr: env("SERVERA_NAMES_LISTEN", ":8080"), Handler: svc.Handler(),
		ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 60 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	log.Info("names: serving", "zone", svc.Zone, "listen", srv.Addr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
