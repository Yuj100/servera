package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/servera-build/servera/internal/words"
)

// Backups and restores take as long as the data is large, and a proxy gives up on a request after a
// minute or two. So each is begun, and asked after until it has ended; it goes on when the command is
// broken off.

// followEvery is how often what was begun is asked after.
var followEvery = 2 * time.Second

// follow looks until look says that it is over. Servera away for a while (a restart, a network that
// goes) does not end it, and an agent's client hears that it goes on.
func follow(ctx context.Context, look func() (over bool, err error)) error {
	start := time.Now()
	for failed := 0; ; {
		over, err := look()
		var ae *APIError
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case err == nil && over:
			return nil
		case err == nil:
			failed = 0
		case errors.As(err, &ae) && ae.Status < 500 && ae.Status != http.StatusTooManyRequests:
			return err
		default:
			if failed++; failed > 150 {
				return err
			}
		}
		if tell := callerOf(ctx).waiting; tell != nil {
			tell("Still under way", time.Since(start))
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(followEvery):
		}
	}
}

// backedUp is a backup as the list has it.
type backedUp struct {
	ID           string  `json:"id"`
	Status       string  `json:"status"`
	StatusDetail string  `json:"statusDetail"`
	SizeBytes    float64 `json:"sizeBytes"`

	whole map[string]any
}

func listBackups(ctx context.Context, tg *target) ([]backedUp, error) {
	var raw []map[string]any
	if err := tg.client.Do(ctx, http.MethodGet, "/services/"+tg.service.Service.ID+"/backups"+tg.envQ(), nil, &raw); err != nil {
		return nil, err
	}
	out := make([]backedUp, 0, len(raw))
	for _, b := range raw {
		str := func(k string) string { s, _ := b[k].(string); return s }
		size, _ := b["sizeBytes"].(float64)
		out = append(out, backedUp{str("id"), str("status"), str("statusDetail"), size, b})
	}
	return out, nil
}

// backUp backs up a database, or every volume of an app, and returns what became of each. The error is
// why the first one failed that did.
func backUp(ctx context.Context, tg *target, base bool) ([]backedUp, error) {
	path := "/services/" + tg.service.Service.ID + "/backups"
	if base {
		path = "/services/" + tg.service.Service.ID + "/base-backups"
	}
	var begun struct {
		Backups []string `json:"backups"`
	}
	if err := tg.client.Do(ctx, http.MethodPost, path+tg.envQ(), nil, &begun); err != nil {
		return nil, err
	}
	if len(begun.Backups) == 0 {
		return nil, errors.New("the backup has begun, but this Servera is too old to say how it goes: see servera backup list")
	}
	var made []backedUp
	err := follow(ctx, func() (bool, error) {
		list, err := listBackups(ctx, tg)
		if err != nil {
			return false, err
		}
		made = nil
		for _, id := range begun.Backups {
			for _, b := range list {
				if b.ID == id && b.Status != "pending" && b.Status != "running" {
					made = append(made, b)
				}
			}
		}
		return len(made) == len(begun.Backups), nil
	})
	if err != nil {
		return nil, err
	}
	for _, b := range made {
		if b.Status == "failed" {
			return made, errors.New(words.Why(b.StatusDetail).String())
		}
	}
	return made, nil
}

// restoreAnswer is what the server says to a restore: that it runs or, from one that waited for its end,
// the new database.
type restoreAnswer struct {
	Service
	Status        string `json:"status"`
	ServiceID     string `json:"serviceId"`
	EnvironmentID string `json:"environmentId"`
}

// restoreAt begins a restore and follows it to its end. It returns the id of the database that a restore
// to a moment made.
func restoreAt(ctx context.Context, cl *Client, path string, in any) (string, error) {
	var begun restoreAnswer
	if err := cl.Do(ctx, http.MethodPost, path, in, &begun); err != nil {
		return "", err
	}
	if begun.Status != "pending" {
		return begun.ID, nil // a server that answers when it is done
	}
	var made string
	err := follow(ctx, func() (bool, error) {
		var now struct {
			Restore *struct {
				FinishedAt *time.Time `json:"finishedAt"`
				Error      string     `json:"error"`
				ServiceID  string     `json:"serviceId"`
			} `json:"restore"`
		}
		if err := cl.Do(ctx, http.MethodGet, "/services/"+begun.ServiceID+"/recovery"+q("environment", begun.EnvironmentID), nil, &now); err != nil {
			return false, err
		}
		switch {
		case now.Restore == nil:
			return true, &APIError{Status: http.StatusConflict, Message: "Servera restarted while the data was being restored: restore it again"}
		case now.Restore.FinishedAt == nil:
			return false, nil
		case now.Restore.Error != "":
			return true, &APIError{Status: http.StatusConflict, Message: now.Restore.Error}
		}
		made = now.Restore.ServiceID
		return true, nil
	})
	return made, err
}

func restoreBackup(ctx context.Context, cl *Client, id string) error {
	_, err := restoreAt(ctx, cl, "/backups/"+id+"/restore?wait=false", nil)
	return err
}

// restoreMoment makes a new database as this one was at a moment.
func restoreMoment(ctx context.Context, tg *target, at time.Time) (Service, error) {
	id, err := restoreAt(ctx, tg.client, "/services/"+tg.service.Service.ID+"/pitr"+q("environment", tg.env.ID, "wait", "false"),
		map[string]string{"targetTime": at.UTC().Format(time.RFC3339)})
	if err != nil {
		return Service{}, err
	}
	var sv Service
	err = tg.client.Do(ctx, http.MethodGet, "/services/"+id, nil, &sv)
	return sv, err
}

// testRestore restores the newest backup into a throwaway database and returns what it found.
func testRestore(ctx context.Context, tg *target) (map[string]any, error) {
	path := "/services/" + tg.service.Service.ID + "/backups/drills"
	var begun struct {
		ID string `json:"id"`
	}
	if err := tg.client.Do(ctx, http.MethodPost, path+tg.envQ(), nil, &begun); err != nil {
		return nil, err
	}
	if begun.ID == "" {
		return nil, errors.New("the test restore has begun, but this Servera is too old to say how it goes: see servera backup drills")
	}
	var found map[string]any
	seen := false
	err := follow(ctx, func() (bool, error) {
		var all []map[string]any
		if err := tg.client.Do(ctx, http.MethodGet, path+tg.envQ(), nil, &all); err != nil {
			return false, err
		}
		for _, d := range all {
			if d["id"] == begun.ID {
				seen, found = true, d
				return d["status"] != "running", nil
			}
		}
		if seen {
			return true, &APIError{Status: http.StatusConflict, Message: "Servera restarted during the test restore: test it again"}
		}
		return false, nil
	})
	return found, err
}

// ---- download ------------------------------------------------------------------------------

func backupDownloadCmd(t *targetFlags) *cobra.Command {
	var to string
	c := &cobra.Command{Use: "download BACKUP_ID", Short: "Download a backup's file", Args: which("servera backup list"),
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, id, err := backupNamed(cmd.Context(), *t, args[0])
			if err != nil {
				return err
			}
			name, size, err := downloadBackup(cmd.Context(), cl, id, to)
			if err != nil {
				return err
			}
			if name != "-" {
				fmt.Printf("Downloaded, %s: %s\n", words.Bytes(float64(size)), name)
			}
			return nil
		}}
	c.Flags().StringVarP(&to, "output", "o", "", "The file or folder to write to; - writes to standard output")
	return c
}

// backupNamed reads a backup's id, whole or its beginning as the list shows it.
func backupNamed(ctx context.Context, t targetFlags, typed string) (*Client, string, error) {
	cl, err := apiClient()
	if err != nil {
		return nil, "", err
	}
	id, err := wholeID(typed, "backup", "servera backup list", func() ([]string, error) {
		tg, err := resolve(ctx, t, true)
		if err != nil {
			return nil, err
		}
		bs, err := listBackups(ctx, tg)
		return idsOf(bs, func(b backedUp) string { return b.ID }), err
	})
	return cl, id, err
}

// downloadBackup writes a backup's file under the name the server gives it, or to the file or folder
// named. A connection that breaks is taken up where it broke; what is not the whole file never gets
// its name.
func downloadBackup(ctx context.Context, cl *Client, id, to string) (string, int64, error) {
	resp, err := backupFrom(ctx, cl, id, 0)
	if err != nil {
		return "", 0, err
	}
	defer func() { resp.Body.Close() }()
	size, sum := resp.ContentLength, sha256.New()

	if to == "-" {
		n, err := io.Copy(os.Stdout, resp.Body)
		return to, n, err
	}
	name := id
	if _, p, err := mime.ParseMediaType(resp.Header.Get("Content-Disposition")); err == nil && p["filename"] != "" {
		name = filepath.Base(p["filename"])
	}
	if st, err := os.Stat(to); err == nil && st.IsDir() {
		to = filepath.Join(to, name)
	} else if to == "" {
		to = name
	}
	if _, err := os.Lstat(to); err == nil {
		return "", 0, fmt.Errorf("%s is there already: name another file with -o", to)
	}
	f, err := os.OpenFile(to+".part", os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600) // it holds a database
	if err != nil {
		return "", 0, err
	}
	defer os.Remove(f.Name())
	defer f.Close()

	var at int64
	for stuck := 0; ; {
		n, err := io.Copy(io.MultiWriter(f, sum), resp.Body)
		at += n
		if err == nil && (size < 0 || at == size) {
			break
		}
		if ctx.Err() != nil {
			return "", 0, ctx.Err()
		}
		var pe *os.PathError
		if errors.As(err, &pe) {
			return "", 0, err // this disk, not the connection
		}
		if n > 0 {
			stuck = 0
		}
		for {
			if stuck++; stuck > 5 {
				return "", 0, fmt.Errorf("the download broke off at %s of %s", words.Bytes(float64(at)), words.Bytes(float64(size)))
			}
			time.Sleep(followEvery)
			next, err := backupFrom(ctx, cl, id, at)
			if err == nil {
				resp.Body.Close()
				resp = next
				break
			}
		}
	}
	if want := resp.Header.Get("X-Content-SHA256"); want != "" && want != hex.EncodeToString(sum.Sum(nil)) {
		return "", 0, errors.New("the file is not the backup that was made: its checksum differs. Download it again")
	}
	if err := f.Close(); err != nil {
		return "", 0, err
	}
	return to, at, os.Rename(f.Name(), to)
}

// backupFrom asks for a backup's file from a byte on.
func backupFrom(ctx context.Context, cl *Client, id string, at int64) (*http.Response, error) {
	h := http.Header{}
	want := http.StatusOK
	if at > 0 {
		h.Set("Range", "bytes="+strconv.FormatInt(at, 10)+"-")
		want = http.StatusPartialContent
	}
	resp, err := cl.req(ctx, http.MethodGet, "/backups/"+id+"/download", nil, "", h)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == want {
		return resp, nil
	}
	if err := readJSON(resp, nil); err != nil {
		return nil, err
	}
	return nil, fmt.Errorf("the server answered %s", strings.ToLower(resp.Status))
}
