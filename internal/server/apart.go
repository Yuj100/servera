package server

import (
	"context"
	"time"
)

// loopsApart keeps the periodic loops from waking in the same instant.
const loopsApart = 190 * time.Millisecond

// apart starts each loop a moment after the one before it. Their intervals are multiples of each other,
// so loops started together wake together for good, and each wake then needs a database connection of its
// own: PostgreSQL keeps a process with several megabytes for every one of them. Loops that have to look
// at once after a start (deployments, a server that is gone, a takeover) are not started here.
func apart(ctx context.Context, gap time.Duration, loops ...func(context.Context)) {
	for i, loop := range loops {
		go func() {
			select {
			case <-ctx.Done():
			case <-time.After(time.Duration(i) * gap):
				loop(ctx)
			}
		}()
	}
}
