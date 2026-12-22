package agent

import (
	"errors"
	"io"
	"strings"
	"testing"
)

func TestNoRestoreFillsTheDisk(t *testing.T) {
	was := roomLook
	roomLook = 0
	defer func() { roomLook = was }()
	const gb = 1 << 30
	disk := func(free ...int64) func() (int64, bool) {
		return func() (int64, bool) {
			now := free[0]
			if len(free) > 1 {
				free = free[1:]
			}
			return now, now >= 0
		}
	}
	if _, err := newDiskRoom(disk(10*gb), 20*gb); err == nil || !strings.Contains(err.Error(), "needs at least 20 GB") || !strings.Contains(err.Error(), "10 GB free") {
		t.Errorf("a backup larger than the disk's room: %v", err)
	}
	for name, c := range map[string]struct {
		free    []int64
		stopped bool
	}{
		"there is room":                        {[]int64{10 * gb, 8 * gb, 6 * gb}, false},
		"it grows until there is none":         {[]int64{10 * gb, 4 * gb, gb / 2}, true},
		"small, on a disk that is full nearly": {[]int64{gb / 2, gb / 2, gb / 3}, false},
		"nobody can read the disk":             {[]int64{-1, 0}, false},
		"it cannot be read once":               {[]int64{10 * gb, -1, 6 * gb}, false},
	} {
		room, err := newDiskRoom(disk(c.free...), 1000)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		_, err = io.Copy(io.Discard, io.LimitReader(room.reader(strings.NewReader(strings.Repeat("x", 100_000))), 100_000))
		if c.stopped != (err != nil) {
			t.Errorf("%s: %v", name, err)
		}
		tool := errors.New("unexpected end of file")
		if got := room.or(tool); c.stopped != strings.Contains(got.Error(), "before it filled the server's disk") {
			t.Errorf("%s, in words: %v", name, got)
		}
	}

	// MySQL and MongoDB restore piece by piece: what is there then is not what was there before.
	room, err := newDiskRoom(disk(10*gb, gb/2), 1000)
	if err != nil {
		t.Fatal(err)
	}
	room.parts = true
	if _, err := io.ReadAll(room.reader(strings.NewReader("x"))); err == nil || !strings.Contains(err.Error(), "only a part of the backup") {
		t.Errorf("without a transaction: %v", err)
	}
}
