// Package home is what the control plane, the agent and the programs that move the home share
// (ADR 0115): the files that say which mode a control plane is in, the signature under a home's
// term, and the program that passes connections on to the home of today.
package home

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

// Files in the control plane's data directory.
const (
	RetiredFile  = "retired.json" // the home moved away: this control plane never acts again
	WaitingFile  = "waiting.json" // a new home, ready, that may not act yet
	ProgressFile = "moving.json"  // what the page says while the control plane has stepped aside
	LockFile     = "moving.lock"  // held shared by a control plane that runs, alone by the mover
	DoorSocket   = "home.sock"    // the home's door, passed on from the mesh
)

// Retired is the content of RetiredFile.
type Retired struct {
	To      string    `json:"to"`      // the new home's name
	Address string    `json:"address"` // its door on the mesh; empty: not known
	Term    int64     `json:"term"`
	Attempt string    `json:"attempt,omitempty"`
	At      time.Time `json:"at"`
	// Found: this control plane learned of a newer home and stopped; it was not moved away from here.
	Found bool `json:"found,omitempty"`
}

// Waiting is the content of WaitingFile.
type Waiting struct {
	Attempt string `json:"attempt"`
	Term    int64  `json:"term"`
}

// Progress is the content of ProgressFile.
type Progress struct {
	To      string    `json:"to"`
	Step    string    `json:"step"`
	Percent int       `json:"percent,omitempty"`
	Since   time.Time `json:"since"`
	// Expected is how long the switch takes, measured with the trial copy.
	ExpectedSeconds int `json:"expectedSeconds,omitempty"`
}

// Read reads one of the files. The second result says whether it is there: one that is there but
// cannot be understood still counts, since somebody meant to stop this control plane.
func Read[T any](dir, name string) (T, bool, error) {
	var v T
	b, err := os.ReadFile(filepath.Join(dir, name))
	if errors.Is(err, os.ErrNotExist) {
		return v, false, nil
	}
	if err != nil {
		return v, false, err
	}
	_ = json.Unmarshal(b, &v)
	return v, true, nil
}

// Write replaces a file so that a power cut leaves the old one or the new one, and returns when it
// is on the disk.
func Write(dir, name string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, name)
	f, err := os.OpenFile(path+".tmp", os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	if err := os.Rename(path+".tmp", path); err != nil {
		return err
	}
	return SyncDir(dir)
}

// Remove removes a file, and returns when that is on the disk.
func Remove(dir, name string) error {
	if err := os.Remove(filepath.Join(dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return SyncDir(dir)
}

// SyncDir makes the names in a directory durable.
func SyncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// ErrHeld: the mover holds the lock.
var ErrHeld = errors.New("Servera is moving to another server")

// Run takes the lock as a control plane that runs, or says ErrHeld. The lock lasts as long as the
// process: whatever ends it gives the lock back.
func Run(dir string) (*os.File, error) {
	f, err := openLock(dir)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrHeld
		}
		return nil, err
	}
	return f, nil
}

// Hold takes the lock alone, for the mover. It waits for a running control plane to end, so while it
// is held none runs, whoever starts its container.
func Hold(ctx context.Context, dir string) (*os.File, error) {
	f, err := openLock(dir)
	if err != nil {
		return nil, err
	}
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return f, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			f.Close()
			return nil, err
		}
		select {
		case <-ctx.Done():
			f.Close()
			return nil, ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func openLock(dir string) (*os.File, error) {
	// Both users open it: the control plane (its own user) and the mover (root).
	f, err := os.OpenFile(filepath.Join(dir, LockFile), os.O_RDONLY|os.O_CREATE, 0o644)
	if err != nil {
		return nil, fmt.Errorf("the lock of a move: %w", err)
	}
	return f, nil
}

// Key is what homes sign their term with, made from the installation's secret key.
func Key(secret []byte) []byte {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte("servera home term v1"))
	return m.Sum(nil)
}

// Prove signs a term of an installation.
func Prove(key []byte, installation string, term int64) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(installation + "\x00" + strconv.FormatInt(term, 10)))
	return hex.EncodeToString(m.Sum(nil))
}

// Proven reports whether a home of the installation really had that term.
func Proven(key []byte, installation string, term int64, proof string) bool {
	return hmac.Equal([]byte(Prove(key, installation, term)), []byte(proof))
}
