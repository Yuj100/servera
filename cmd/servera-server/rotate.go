package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/servera-build/servera/internal/env"
	"github.com/servera-build/servera/internal/secretbox"
	"github.com/servera-build/servera/internal/server"
)

// exitUnchanged says that a rotation ended with the database as it was, for certain. After any other
// failure the caller runs the same attempt again to learn it.
const exitUnchanged = 3

// rotateSecrets is the part of rotate-secrets.sh (ADR 0116) that works on the database. Secrets come on
// standard input, one NAME=value a line, so that no list of processes shows them:
//
//	servera-server rotate-secrets check    OLD_SECRET_KEY, OLD_DB_PASSWORD; STORAGE_ADMIN_TOKEN to ask the storage too
//	servera-server rotate-secrets apply    these, NEW_SECRET_KEY, NEW_DB_PASSWORD, ATTEMPT and SIGN_OUT (1 or 0)
//	servera-server rotate-secrets verify   nothing: the running control plane's own environment
//
// An object storage that does not take its token is said on a line of its own and is no failure: the
// secrets do not wait for it.
func rotateSecrets(args []string, in io.Reader, out io.Writer) error {
	if len(args) != 1 {
		return errors.New("usage: servera-server rotate-secrets check | apply | verify (rotate-secrets.sh runs it)")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
	defer cancel()
	dbURL, err := env.Required("SERVERA_DATABASE_URL")
	if err != nil {
		return err
	}
	switch args[0] {
	case "check":
		given, err := readSecrets(in, "OLD_SECRET_KEY", "OLD_DB_PASSWORD")
		if err != nil {
			return err
		}
		key, err := secretbox.FromBase64(given["OLD_SECRET_KEY"])
		if err != nil {
			return errors.New("SERVERA_SECRET_KEY in .env is not a key")
		}
		db, err := connectForRotation(ctx, dbURL, given["OLD_DB_PASSWORD"])
		if err != nil {
			return err
		}
		defer db.Close(context.Background())
		n, err := server.CheckSecrets(ctx, db, dataDir(), key)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "%d sealed values, all open\n", n)
		askStorage(ctx, out, given["STORAGE_ADMIN_TOKEN"], storageWaitBefore)
		return nil
	case "apply":
		given, err := readSecrets(in, "OLD_SECRET_KEY", "OLD_DB_PASSWORD", "NEW_SECRET_KEY", "NEW_DB_PASSWORD", "ATTEMPT")
		if err != nil {
			return err
		}
		r := server.SecretsRotation{Attempt: given["ATTEMPT"], DBPassword: given["NEW_DB_PASSWORD"], SignOut: given["SIGN_OUT"] == "1"}
		if r.OldKey, err = secretbox.FromBase64(given["OLD_SECRET_KEY"]); err != nil {
			return errors.New("the old secret key is not a key")
		}
		if r.NewKey, err = secretbox.FromBase64(given["NEW_SECRET_KEY"]); err != nil {
			return errors.New("the new secret key is not a key")
		}
		db, err := connectForRotation(ctx, dbURL, given["OLD_DB_PASSWORD"], given["NEW_DB_PASSWORD"])
		if err != nil {
			return err
		}
		defer db.Close(context.Background())
		res, err := server.RotateSecrets(ctx, db, dataDir(), r)
		if err != nil {
			return err
		}
		if res.Before {
			fmt.Fprintln(out, "the database had been changed already")
		} else {
			fmt.Fprintf(out, "%d values sealed with the new key\n", res.Values)
		}
		if res.SignedOut {
			fmt.Fprintf(out, "%d browsers and %d paired apps signed out\n", res.Sessions, res.Apps)
		}
		return nil
	case "verify":
		key, err := secretbox.FromBase64(os.Getenv("SERVERA_SECRET_KEY"))
		if err != nil {
			return errors.New("SERVERA_SECRET_KEY is missing or not valid: run this inside the servera-server container")
		}
		db, err := connectForRotation(ctx, dbURL)
		if err != nil {
			return err
		}
		defer db.Close(context.Background())
		n, err := server.VerifySecrets(ctx, db, key)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "%d sealed values, all open\n", n)
		askStorage(ctx, out, env.String("SERVERA_STORAGE_ADMIN_TOKEN", ""), storageWaitAfter)
		theirs, err := server.SecretsFromElsewhere(ctx, db)
		if err != nil {
			return err
		}
		for _, t := range theirs {
			fmt.Fprintf(out, "from elsewhere: %s\n", t)
		}
		freeName := ""
		if env.String("SERVERA_FREE_NAME_KEY", "") != "" {
			freeName = env.String("SERVERA_FREE_NAME", "")
		}
		stay, err := server.SecretsThatStay(ctx, db, freeName)
		if err != nil {
			return err
		}
		for _, s := range stay {
			fmt.Fprintf(out, "stays: %s\n", s)
		}
		copies, err := server.OldCopies(ctx, db)
		if err != nil {
			return err
		}
		for _, c := range copies {
			fmt.Fprintf(out, "old copy: %s\n", c)
		}
		return nil
	}
	return fmt.Errorf("unknown: rotate-secrets %s", args[0])
}

// How long the storage has to answer: before, it runs already; after, it has just started again.
var storageWaitBefore, storageWaitAfter = 10 * time.Second, time.Minute

func askStorage(ctx context.Context, out io.Writer, token string, wait time.Duration) {
	if token == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	if err := server.StorageTakes(ctx, env.String("SERVERA_STORAGE_ADMIN_URL", "http://servera-storage:3903"), token); err != nil {
		fmt.Fprintf(out, "storage: %s\n", strings.Join(strings.Fields(err.Error()), " "))
	}
}

func connectForRotation(ctx context.Context, url string, passwords ...string) (*pgx.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return server.ConnectForRotation(ctx, url, passwords...)
}

// readSecrets reads NAME=value lines and makes sure that every wanted one has a value.
func readSecrets(in io.Reader, want ...string) (map[string]string, error) {
	out := map[string]string{}
	lines := bufio.NewScanner(in)
	for lines.Scan() {
		if k, v, ok := strings.Cut(lines.Text(), "="); ok {
			out[k] = v
		}
	}
	if err := lines.Err(); err != nil {
		return nil, err
	}
	for _, k := range want {
		if out[k] == "" {
			return nil, fmt.Errorf("%s is missing on standard input", k)
		}
	}
	return out, nil
}
