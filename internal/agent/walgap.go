package agent

import (
	"context"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/servera-build/servera/internal/offsite"
	"github.com/servera-build/servera/internal/protocol"
)

// archivedScript prints the segment the oldest base backup in the archive starts at, which its label
// names, then every segment that is there.
const archivedScript = `cd "$1" 2>/dev/null || exit 0
all=$(ls -1 . .shipped 2>/dev/null)
from=$(printf '%s\n' "$all" | sed -n 's/^\([0-9A-F]\{24\}\)\.[0-9A-F]\{8\}\.backup.*/\1/p' | sort | head -1)
[ -n "$from" ] || exit 0
echo "$from"
printf '%s\n' "$all" | sed -n 's/^\([0-9A-F]\{24\}\)\(\.gz\)\{0,1\}$/\1/p'`

// archivedAtScript prints when a segment was archived, in Unix seconds: its file keeps that time.
const archivedAtScript = `cd "$1" || exit 1
for f in "./$2" "./$2.gz" "./.shipped/$2" "./.shipped/$2.gz"; do [ -f "$f" ] && exec date -u -r "$f" +%s; done
exit 1`

// walGaps remembers for an hour, by off-site prefix, what was missing here and what of it is not
// there either: a gap stays as it is, and listing a storage costs requests.
var walGaps sync.Map

type walGap struct {
	here, everywhere string
	seen             time.Time
}

// wholeSince looks for a gap in the archive after its oldest base backup. Replay stops at a gap, so only
// a base backup made after it leads up to now. It returns when the first segment after the last
// gap was archived; nil without a gap, or while the storage that may hold the missing part does not say.
func wholeSince(ctx context.Context, sh func(script string, args ...string) (string, error), dir string, req protocol.ShipWALRequest) *time.Time {
	out, err := sh(archivedScript, dir)
	names := strings.Fields(out)
	if err != nil || len(names) == 0 {
		return nil
	}
	_, missing := walRun(names[1:], names[0], nil)
	if len(missing) > 0 && req.Offsite != nil {
		here := strings.Join(missing, " ")
		known, _ := walGaps.Load(req.Prefix)
		gap, _ := known.(walGap)
		if gap.here != here || time.Since(gap.seen) > time.Hour {
			st, err := offsite.Open(ctx, *req.Offsite)
			if err != nil {
				return nil
			}
			defer st.Close()
			keys, err := st.List(ctx, req.Prefix)
			if err != nil {
				return nil
			}
			for _, k := range directChildren(keys, req.Prefix) {
				missing = slices.DeleteFunc(missing, func(m string) bool { return m == walBase(path.Base(k)) })
			}
			gap = walGap{here, strings.Join(missing, " "), time.Now()}
			walGaps.Store(req.Prefix, gap)
		}
		missing = strings.Fields(gap.everywhere)
	}
	if len(missing) == 0 {
		return nil
	}
	_, last, _ := walOrdinal(missing[len(missing)-1])
	next, at := "", uint64(0)
	for _, n := range names[1:] {
		if _, o, ok := walOrdinal(n); ok && o > last && (next == "" || o < at) {
			next, at = n, o
		}
	}
	out, err = sh(archivedAtScript, dir, next)
	sec, perr := strconv.ParseInt(strings.TrimSpace(out), 10, 64)
	if err != nil || perr != nil {
		return nil
	}
	since := time.Unix(sec, 0).UTC()
	return &since
}
