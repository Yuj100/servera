package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/offsite"
)

// A binary log file from before there was a storage elsewhere, or one it did not take, follows; and
// what does not arrive is said, on the database and in the settings.
func TestBinlogsFollowElsewhere(t *testing.T) {
	f := newKeptFixture(t)
	ctx, svc, env := t.Context(), f.service.ID, f.env.ID
	if err := f.s.saveSealed(ctx, settingBackupTarget, offsite.Target{Type: "s3", S3: &offsite.S3Config{Endpoint: "s3.example.com", Bucket: "one"}}); err != nil {
		t.Fatal(err)
	}
	away, err := f.store.CreateNode(ctx, "away", []byte("another-unused-hash"), true)
	if err != nil {
		t.Fatal(err)
	}
	for n, status := range map[int]string{1: "", 2: "failed", 3: "uploaded", 4: "", 11: ""} {
		node := *f.deployment.NodeID
		if n == 4 {
			node = away.ID
		}
		f.exec(t, `INSERT INTO binlog_files (service_id, environment_id, name, node_id, location, size_bytes, sha256, offsite_status) VALUES ($1,$2,$3,$4,$5,1,'x',$6)`,
			svc, env, fmt.Sprintf("binlog.%06d", n), node, fmt.Sprintf("log/binlog.%06d", n), status)
	}
	round := func(refused string) []string {
		var asked []string
		f.s.copyBinlogs(ctx, svc, env, "s3://s3.example.com/one/", func(node uuid.UUID, location, key string) error {
			if node == away.ID {
				return ErrNodeOffline
			}
			if path.Base(key) != path.Base(location)+".age" {
				t.Errorf("%s goes to %s", location, key)
			}
			asked = append(asked, path.Base(location))
			if path.Base(location) == refused {
				return errors.New("i/o timeout")
			}
			return nil
		})
		return asked
	}
	overview := func() (o backupOverview) {
		t.Helper()
		rec := httptest.NewRecorder()
		f.s.getBackupOverview(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/settings/backups/overview", nil))
		if err := json.Unmarshal(rec.Body.Bytes(), &o); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		return o
	}

	if got, want := round("binlog.000002"), []string{"binlog.000001", "binlog.000002", "binlog.000011"}; !slices.Equal(got, want) {
		t.Errorf("copied %v, want %v", got, want)
	}
	const why = "binlog.000002: i/o timeout"
	if w, err := f.store.GetWALShipping(ctx, svc, env); err != nil || w == nil || w.LastError != why || w.LastShipped != "binlog.000011" || w.LastShippedAt == nil {
		t.Errorf("after one was refused: %+v (%v)", w, err)
	}
	if o := overview(); o.LogsFailed != 1 || o.FailedReason != why || o.Failed != 0 {
		t.Errorf("the settings say %+v", o)
	}
	if got, want := round(""), []string{"binlog.000002"}; !slices.Equal(got, want) {
		t.Errorf("then %v, want %v", got, want)
	}
	if w, _ := f.store.GetWALShipping(ctx, svc, env); w == nil || w.LastError != "" || w.LastShipped != "binlog.000011" {
		t.Errorf("once it is there: %+v", w)
	}
	if o := overview(); o.LogsFailed != 0 || o.FailedReason != "" {
		t.Errorf("then the settings say %+v", o)
	}
	var left int
	f.one(t, &left, `SELECT count(*) FROM binlog_files WHERE offsite_status <> 'uploaded'`)
	if left != 1 {
		t.Errorf("%d are not there, want only the one whose server is away", left)
	}
}

// Servera's own newest backup follows to a storage that was set up after it, or did not take it.
func TestOwnBackupFollowsElsewhere(t *testing.T) {
	f := newKeptFixture(t)
	ctx := t.Context()
	list := []controlPlaneBackup{{Location: "control-plane/c.dump", Offsite: "none", Error: "no node online"}, {Location: "control-plane/b.dump", Offsite: "none"}, {Location: "control-plane/a.dump", Offsite: "none"}}
	if err := f.store.SetSetting(ctx, settingControlPlaneBackups, list); err != nil {
		t.Fatal(err)
	}
	round := func(answer error) (asked string) {
		f.s.copyOwnBackup(ctx, "", func(location, key string) error {
			if key != location+".age" {
				t.Errorf("%s goes to %s", location, key)
			}
			asked = location
			return answer
		})
		return asked
	}
	expect := func(when string, want ...string) {
		t.Helper()
		list = nil
		if err := f.store.GetSetting(ctx, settingControlPlaneBackups, &list); err != nil {
			t.Fatal(err)
		}
		for i, b := range list {
			if got := b.Offsite + " " + b.Error; got != want[i] {
				t.Errorf("%s: %s is %q, want %q", when, b.Location, got, want[i])
			}
		}
	}
	if got := round(ErrNodeOffline); got != "control-plane/b.dump" {
		t.Errorf("copied %q, want the newest good one", got)
	}
	expect("while its server is away", "none no node online", "none ", "none ")
	round(errors.New("i/o timeout"))
	expect("after it was refused", "none no node online", "failed i/o timeout", "none ")
	round(nil)
	expect("once it is there", "none no node online", "uploaded ", "none ")
	if got := round(nil); got != "" {
		t.Errorf("%s was copied twice", got)
	}
}
