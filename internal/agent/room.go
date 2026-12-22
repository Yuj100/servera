package agent

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/servera-build/servera/internal/words"
)

// A full disk stops every database on the server, so no restore may fill it: not one that a person
// asked for, and even less the weekly test nobody watches.

// spareRoom is what a restore leaves free on the disk.
const spareRoom = 1 << 30

// roomLook is how often a restore that runs looks at the disk.
var roomLook = 2 * time.Second

// diskRoom watches the disk that a restore writes to.
type diskRoom struct {
	free  func() (int64, bool) // false when it cannot be read: then nothing is stopped
	floor int64
	parts bool                  // the tool restores without a transaction: what it did until it is stopped stays
	said  atomic.Pointer[error] // why the restore was stopped
}

// roomFor refuses a restore that certainly does not fit, need being the least it takes, before anything
// is changed. dir is where the database keeps its data in the container, $PGDATA when it is empty.
func (r *Runtime) roomFor(ctx context.Context, container, dir string, need int64) (*diskRoom, error) {
	return newDiskRoom(func() (int64, bool) {
		var out strings.Builder
		code, err := r.execIn(ctx, container, []string{"sh", "-c", `df -Pk "${1:-$PGDATA}"`, "sh", dir}, nil, &out, io.Discard)
		if err != nil || code != 0 {
			return 0, false
		}
		return dfFree(out.String())
	}, need)
}

func newDiskRoom(free func() (int64, bool), need int64) (*diskRoom, error) {
	d := &diskRoom{free: free}
	have, ok := free()
	if !ok {
		return d, nil
	}
	// On a disk that is nearly full already, a small database can still be brought back.
	d.floor = min(spareRoom, have/2)
	if have-d.floor < need {
		return nil, fmt.Errorf("the backup needs at least %s and the server's disk has %s free. Free up space on the server, then restore again",
			words.Bytes(float64(need)), words.Bytes(float64(have)))
	}
	return d, nil
}

// reader hands out what is restored while there is room for it. Without, it breaks off, and with it the
// command that reads: a backup says no size of what becomes of it, indexes included.
func (d *diskRoom) reader(in io.Reader) io.Reader {
	return &roomReader{in: in, room: d, last: time.Now()}
}

type roomReader struct {
	in   io.Reader
	room *diskRoom
	last time.Time
}

func (r *roomReader) Read(p []byte) (int, error) {
	d := r.room
	if d.said.Load() == nil && d.floor > 0 && time.Since(r.last) >= roomLook {
		if have, ok := d.free(); ok && have < d.floor {
			partly := ""
			if d.parts {
				partly = " The database holds only a part of the backup now."
			}
			err := fmt.Errorf("the restore was stopped before it filled the server's disk, which has %s left.%s Free up space on the server, then restore again", words.Bytes(float64(have)), partly)
			d.said.Store(&err)
		}
		r.last = time.Now()
	}
	if said := d.said.Load(); said != nil {
		return 0, *said
	}
	return r.in.Read(p)
}

// or is why a restore failed: that there was no room, before what the command made of it.
func (d *diskRoom) or(err error) error {
	if said := d.said.Load(); said != nil {
		return *said
	}
	return err
}

// dataDirs is where a database keeps its data; Postgres says so itself, in $PGDATA.
var dataDirs = map[string]string{"mysql": "/var/lib/mysql", "mongo": "/data/db", "redis": "/tmp"}

func fileSize(f *os.File) int64 {
	if st, err := f.Stat(); err == nil {
		return st.Size()
	}
	return 0
}
