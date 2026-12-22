package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/offsite"
	"github.com/servera-build/servera/internal/protocol"
)

// A backup's file, as a person handles it: downloaded through the control plane, or deleted
// before its time.

// backupFromURL loads the backup in the URL and its service, for someone with at least role min.
func (s *Server) backupFromURL(r *http.Request, min string) (Backup, Service, error) {
	id, err := uuidParam(r, "backupID")
	if err != nil {
		return Backup{}, Service{}, err
	}
	b, err := s.store.GetBackup(r.Context(), id)
	if err != nil {
		return b, Service{}, err
	}
	sv, err := s.store.GetService(r.Context(), b.ServiceID)
	if err != nil {
		return b, sv, err
	}
	return b, sv, s.authorizeProject(r, sv.ProjectID, min)
}

// deleteBackup removes a backup here and its copy elsewhere.
func (s *Server) deleteBackup(w http.ResponseWriter, r *http.Request) {
	// Nothing brings a backup back: as with what is deleted for good, no token may do it.
	if !s.requireOwner(w, r) {
		return
	}
	b, sv, err := s.backupFromURL(r, routeAccess(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	if err := s.removeBackup(r.Context(), b); err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, &sv.ProjectID, "backup.delete", "service", &sv.ID, map[string]string{"createdAt": b.CreatedAt.UTC().Format(time.RFC3339), "kind": b.Kind})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) removeBackup(ctx context.Context, b Backup) error {
	if b.Status == "pending" || b.Status == "running" {
		return conflictError{errors.New("this backup is still being made")}
	}
	if s.exists(ctx, `SELECT 1 FROM projects p, jsonb_array_elements(coalesce(p.previews->'seeds', '[]'::jsonb)) sd
		WHERE p.deleted_at IS NULL AND sd->>'backupId' = $1`, b.ID.String()) {
		return conflictError{errors.New("previews of this project start with this backup: choose another one for them first")}
	}
	req := protocol.DeleteBackupRequest{Location: b.Location}
	target, err := s.backupTarget(ctx)
	if err != nil {
		return err
	}
	if target != nil && b.OffsiteKey != "" {
		req.Offsite, req.OffsiteKey = target, b.OffsiteKey
	}
	// A backup that failed may have left nothing to remove.
	if req.Location != "" || req.OffsiteKey != "" {
		node := s.backupNode(ctx, b)
		if node == uuid.Nil || !s.hub.Online(node) {
			return conflictError{s.keeperOffline(ctx, node)}
		}
		if err := s.hub.RequestOK(ctx, node, protocol.RequestDeleteBackup, req, nil, nil); err != nil {
			return conflictError{fmt.Errorf("the backup could not be deleted: %w", err)}
		}
	}
	if target == nil && b.OffsiteKey != "" {
		if err := s.leaveCopy(ctx, b.OffsiteKey); err != nil {
			return err
		}
	}
	return s.store.DeleteBackupRow(ctx, b.ID)
}

// keeperOffline names the server a backup waits for.
func (s *Server) keeperOffline(ctx context.Context, id uuid.UUID) error {
	if n, err := s.store.GetNode(ctx, id); err == nil {
		return fmt.Errorf("%s keeps this backup and is offline", n.Name)
	}
	return errors.New("the server that keeps this backup is offline")
}

// downloadBackup sends a backup's file: from the server that keeps it, else its copy elsewhere,
// decrypted here. A browser can stop and go on (Range).
func (s *Server) downloadBackup(w http.ResponseWriter, r *http.Request) {
	b, sv, err := s.backupFromURL(r, routeAccess(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	if b.Status != "succeeded" {
		s.fail(w, conflictError{errors.New("only a finished backup can be downloaded")})
		return
	}
	f, err := s.openBackup(r.Context(), b)
	if err != nil {
		s.fail(w, conflictError{err})
		return
	}
	defer f.Close()
	// The dashboard asks for the first byte only, to say what is wrong before the browser takes over.
	if r.Header.Get("Range") != "bytes=0-0" {
		s.audit(r, &sv.ProjectID, "backup.download", "service", &sv.ID, map[string]string{"createdAt": b.CreatedAt.UTC().Format(time.RFC3339), "kind": b.Kind})
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": backupFileName(sv, b)}))
	w.Header().Set("Cache-Control", "no-store")
	if b.SHA256 != "" {
		w.Header().Set("X-Content-SHA256", b.SHA256) // for who puts it together from pieces
	}
	http.ServeContent(w, r, "", b.CreatedAt, f)
}

// backupFileName is what a downloaded backup is called: the service, when it was made (UTC), and
// what kind of file it is.
func backupFileName(sv Service, b Backup) string {
	ext := ""
	if _, rest, ok := strings.Cut(path.Base(b.Location), "."); ok {
		ext = "." + rest
	}
	return fmt.Sprintf("%s-%s%s", sv.Slug, b.CreatedAt.UTC().Format("2006-01-02-1504Z"), ext)
}

// openBackup opens a backup's file and reads its beginning, so that what cannot be read is known
// before anything is sent.
func (s *Server) openBackup(ctx context.Context, b Backup) (*backupFile, error) {
	f := &backupFile{want: b.SHA256, sum: sha256.New(), next: 512 << 10}
	node := s.backupNode(ctx, b)
	f.piece = func(off int64, n int) ([]byte, int64, error) {
		pctx, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		var res protocol.ReadBackupResult
		err := s.hub.RequestOK(pctx, node, protocol.RequestReadBackup, protocol.ReadBackupRequest{Location: b.Location, Offset: off, Length: n}, nil, &res)
		return res.Data, res.Size, err
	}
	err := f.load()
	if err == nil {
		return f, nil
	}
	ref := s.offsiteRef(ctx, b)
	if ref == nil {
		switch {
		case errors.Is(err, ErrNodeOffline):
			return nil, s.keeperOffline(ctx, node)
		case strings.Contains(err.Error(), "unknown request kind"):
			return nil, errors.New("the server that keeps this backup runs an older Servera: update it under Settings → Updates, then download the backup")
		}
		return nil, err
	}
	st, serr := offsite.Open(ctx, ref.Target)
	if serr != nil {
		return nil, fmt.Errorf("the copy elsewhere cannot be read: %w", serr)
	}
	copied := &offsiteFile{open: func() io.ReadCloser {
		pr, pw := io.Pipe()
		go func() {
			_, err := offsite.Download(ctx, st, ref.Identity, ref.Key, pw)
			pw.CloseWithError(err)
		}()
		return pr
	}}
	f.closers = append(f.closers, copied, st)
	f.piece = func(off int64, n int) ([]byte, int64, error) {
		data, err := copied.readAt(off, n)
		return data, b.SizeBytes, err
	}
	if err := f.load(); err != nil {
		f.Close()
		return nil, fmt.Errorf("the copy elsewhere cannot be read: %w", err)
	}
	return f, nil
}

// backupFile reads a file a piece at a time, each once the last was taken: a slow browser holds up
// its own download and nothing else on the server's connection. Read from its beginning to its end,
// the file is checked against the backup's checksum, and the last piece of a wrong one is not given
// out: a download is whole or it fails.
type backupFile struct {
	piece   func(off int64, n int) (data []byte, size int64, err error)
	closers []io.Closer

	size, at int64
	buf      []byte
	bufAt    int64
	next     int // the next piece's size: they grow while the download goes on

	want   string
	sum    hash.Hash
	summed int64
}

func (f *backupFile) load() error {
	data, size, err := f.piece(f.at, f.next)
	if err != nil {
		return err
	}
	if len(data) == 0 && f.at < size {
		return io.ErrUnexpectedEOF
	}
	f.size, f.buf, f.bufAt = size, data, f.at
	f.next = min(f.next*2, protocol.ReadBackupMax)
	if f.at == f.summed {
		f.sum.Write(data)
		f.summed += int64(len(data))
		if f.summed == size && f.want != "" && hex.EncodeToString(f.sum.Sum(nil)) != f.want {
			f.buf = nil
			return errors.New("the backup's file is damaged: its checksum is not the one it was made with")
		}
	}
	return nil
}

func (f *backupFile) Read(p []byte) (int, error) {
	if f.at >= f.size {
		return 0, io.EOF
	}
	if f.at < f.bufAt || f.at >= f.bufAt+int64(len(f.buf)) {
		if err := f.load(); err != nil {
			return 0, err
		}
	}
	n := copy(p, f.buf[f.at-f.bufAt:])
	f.at += int64(n)
	return n, nil
}

func (f *backupFile) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekCurrent:
		offset += f.at
	case io.SeekEnd:
		offset += f.size
	}
	if offset < 0 {
		return 0, errors.New("seek before the start")
	}
	f.at = offset
	return offset, nil
}

func (f *backupFile) Close() {
	for _, c := range f.closers {
		_ = c.Close()
	}
}

// offsiteFile reads a copy elsewhere, which only comes from its beginning: going back opens it again.
type offsiteFile struct {
	open func() io.ReadCloser
	rc   io.ReadCloser
	at   int64
}

func (o *offsiteFile) readAt(off int64, n int) ([]byte, error) {
	if o.rc == nil || off < o.at {
		_ = o.Close()
		o.rc, o.at = o.open(), 0
	}
	skipped, err := io.CopyN(io.Discard, o.rc, off-o.at)
	o.at += skipped
	if err != nil {
		return nil, err
	}
	buf := make([]byte, n)
	read, err := io.ReadFull(o.rc, buf)
	o.at += int64(read)
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		err = nil // the end of the file: a short piece
	}
	return buf[:read], err
}

func (o *offsiteFile) Close() error {
	if o.rc == nil {
		return nil
	}
	return o.rc.Close()
}
