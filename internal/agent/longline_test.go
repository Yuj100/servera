package agent

import (
	"bytes"
	"encoding/binary"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/client"

	"github.com/servera-build/servera/internal/protocol"
	"github.com/servera-build/servera/internal/wire"
)

// An answer of a cron job's request is often one line of any length: all of it arrives, and what is
// printed after it.
func TestALineOfAnyLength(t *testing.T) {
	const at = "2026-12-23T08:00:00.5Z "
	stamp, _ := time.Parse(time.RFC3339Nano, strings.TrimSpace(at))
	for name, tc := range map[string]struct {
		line   string
		pieces int
	}{
		"short":                   {"ok", 1},
		"empty":                   {"", 1},
		"over a megabyte":         {strings.Repeat("a", 1100<<10), 2},
		"several":                 {strings.Repeat("abc", 1<<20), 4},
		"characters cut in two":   {"a" + strings.Repeat("ğ€", 500_000), 3},
		"ends where it is cut":    {strings.Repeat("a", logLineMax-len(at)), 1},
		"nothing but odd bytes":   {strings.Repeat("\x80", 1100<<10), 2},
		"one byte more than that": {strings.Repeat("a", logLineMax-len(at)+1), 2},
	} {
		printed := at + tc.line + "\n" + at + "HTTP 200 in 0.1 s\n"
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasSuffix(r.URL.Path, "/containers/c1/logs") {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/vnd.docker.multiplexed-stream")
			for b := []byte(printed); len(b) > 0; { // as Docker sends it: in frames of stdout
				n := min(len(b), 16<<10)
				head := [8]byte{1}
				binary.BigEndian.PutUint32(head[4:], uint32(n))
				_, _ = io.Copy(w, io.MultiReader(bytes.NewReader(head[:]), bytes.NewReader(b[:n])))
				b = b[n:]
			}
		}))
		docker, err := client.New(client.WithHost("tcp://"+srv.Listener.Addr().String()), client.WithHTTPClient(srv.Client()))
		if err != nil {
			t.Fatal(err)
		}
		var got []protocol.LogLine
		err = NewRuntime(docker, slog.New(slog.DiscardHandler), nil).StreamLogsByID(t.Context(), "c1", "job", func(l protocol.LogLine) { got = append(got, l) })
		srv.Close()
		if err != nil || len(got) != tc.pieces+1 {
			t.Errorf("%s: %d lines, want %d (%v)", name, len(got), tc.pieces+1, err)
			continue
		}
		whole := ""
		for _, l := range got[:tc.pieces] {
			whole += l.Line
			if !l.TS.Equal(stamp) || name == "characters cut in two" && strings.ToValidUTF8(l.Line, "") != l.Line {
				t.Errorf("%s: a piece of %d bytes at %s", name, len(l.Line), l.TS)
			}
		}
		if last := got[tc.pieces].Line; whole != tc.line || last != "HTTP 200 in 0.1 s" {
			t.Errorf("%s: %d bytes of %d, then %.40q", name, len(whole), len(tc.line), last)
		}
	}
}

// Long lines go out before they are more than one message may hold.
func TestLongLinesAreSentInTime(t *testing.T) {
	sent := 0
	b := &batcher{current: func() *wire.Conn { sent++; return nil }}
	for range 5 {
		b.add(protocol.LogLine{Line: strings.Repeat("a", batchBytes/2)})
	}
	if sent != 2 || len(b.buf) != 1 || b.size != batchBytes/2 {
		t.Errorf("sent %d times, %d lines and %d bytes wait", sent, len(b.buf), b.size)
	}
}
