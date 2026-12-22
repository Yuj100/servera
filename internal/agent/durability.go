package agent

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/client"

	"github.com/servera-build/servera/internal/offsite"
	"github.com/servera-build/servera/internal/protocol"
)

// ---- off-site copies of backup files --------------------------------------------------

// uploadBackupFile encrypts a local backup file and stores it off-site.
func uploadBackupFile(ctx context.Context, backupDir, location, key string, target offsite.Target) error {
	f, err := os.Open(filepath.Join(backupDir, filepath.Clean("/"+location)))
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := offsite.Open(ctx, target)
	if err != nil {
		return err
	}
	defer st.Close()
	_, err = offsite.Upload(ctx, st, target.Recipient, key, f)
	return err
}

// fetchOffsite downloads and decrypts an off-site backup into a temporary file in
// backupDir and returns its path. The caller removes it.
func fetchOffsite(ctx context.Context, backupDir string, ref protocol.OffsiteRef, wantSHA string) (string, error) {
	st, err := offsite.Open(ctx, ref.Target)
	if err != nil {
		return "", err
	}
	defer st.Close()
	tmp, err := os.CreateTemp(backupDir, "offsite-restore-*")
	if err != nil {
		return "", err
	}
	h := sha256.New()
	_, err = offsite.Download(ctx, st, ref.Identity, ref.Key, io.MultiWriter(tmp, h))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil && wantSHA != "" && hex.EncodeToString(h.Sum(nil)) != wantSHA {
		err = errors.New("its checksum does not match")
	}
	if err != nil {
		os.Remove(tmp.Name())
		return "", err
	}
	return tmp.Name(), nil
}

// localOrOffsite returns a readable path for a backup: the local file when it exists and
// matches its checksum, else a verified download of the off-site copy.
func localOrOffsite(ctx context.Context, backupDir, location, sha string, ref *protocol.OffsiteRef) (string, func(), error) {
	local := filepath.Join(backupDir, filepath.Clean("/"+location))
	why := "the backup's file is not on this server"
	if location != "" {
		err := verifyChecksum(local, sha)
		if err == nil {
			return local, func() {}, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			why = err.Error()
		}
	}
	if ref == nil {
		return "", nil, errors.New(why + ", and no copy of it is kept elsewhere")
	}
	tmp, err := fetchOffsite(ctx, backupDir, *ref, sha)
	if err != nil {
		return "", nil, fmt.Errorf("%s, and its copy elsewhere could not be read: %w", why, err)
	}
	return tmp, func() { os.Remove(tmp) }, nil
}

// ---- WAL shipping -----------------------------------------------------------------------

var walNameRe = regexp.MustCompile(`^([0-9A-F]{24}(\.partial|\.backup|\.[0-9A-F]{8}\.backup)?|[0-9A-F]{8}\.history)(\.gz)?$`)

// allWAL as PruneThrough deletes the whole archive.
const allWAL = "FFFFFFFFFFFFFFFFFFFFFFFF"

// walBase is an archived file's name without the .gz of a compressed segment (ADR 0047).
func walBase(name string) string { return strings.TrimSuffix(name, ".gz") }

// compressWALScript compresses the complete segments of an archive (and of its .shipped
// directory) with gzip -1 (ADR 0047). A segment is complete once its file is a minute old:
// archive_command copies it in milliseconds. The .gz is written beside it and renamed into place,
// so a reader never sees half of one; the segment's time is kept, as pruning by age reads it.
// At most $2 segments a round, so a large archive is caught up over a few rounds.
const compressWALScript = `cd "$1" 2>/dev/null || exit 0
n=0
for d in . .shipped; do
  [ -d "$d" ] || continue
  for f in $(ls "$d" | grep -xE '[0-9A-F]{24}'); do
    p="$d/$f"
    [ -n "$(find "$p" -maxdepth 0 -mmin +1 2>/dev/null)" ] || continue
    gzip -1 -c "$p" > "$p.gz.tmp" && touch -r "$p" "$p.gz.tmp" && mv -f "$p.gz.tmp" "$p.gz" && rm -f "$p" || { rm -f "$p.gz.tmp"; continue; }
    n=$((n+1)); [ "$n" -lt "$2" ] || break 2
  done
done
find . -maxdepth 2 -name '*.gz.tmp' -mmin +10 -delete 2>/dev/null
echo "$n"`

// windowPruneScript deletes the WAL that no time inside the recovery window needs (ADR 0047): the
// segments and backup labels before the start of the newest base backup taken before the window
// began. With no such base backup, the archive is younger than the window and nothing goes. It
// prints the start segment it kept from, then how many files it deleted.
const windowPruneScript = `cd "$1" 2>/dev/null || exit 0
keep=$(find . -maxdepth 2 -type f -mmin +"$2" | sed -n 's#.*/\([0-9A-F]\{24\}\)\.[0-9A-F]\{8\}\.backup\(\.gz\)\{0,1\}$#\1#p' | sort | tail -1)
[ -n "$keep" ] || { echo; echo 0; exit 0; }
n=0
for d in $3; do
  [ -d "$d" ] || continue
  old=$(ls "$d" | grep -E '^[0-9A-F]{24}((\.[0-9A-F]{8})?\.backup)?(\.gz)?$' | awk -v k="$keep" '(substr($0, 1, 24) "") < (k "")')
  [ -n "$old" ] || continue
  printf '%s\n' "$old" | (cd "$d" && xargs rm -f --)
  n=$((n + $(printf '%s\n' "$old" | wc -l)))
done
echo "$keep"; echo "$n"`

// shipToScript notes beside the shipped files where they went ($2). When they went somewhere else than
// now, they are taken back into the archive, to be shipped there too: a new storage has none of them,
// and a base backup copied to it needs the WAL that came after it.
const shipToScript = `mkdir -p "$1/.shipped" && cd "$1" || exit 1
was=$(cat .shipped/.to 2>/dev/null)
[ "$was" = "$2" ] && exit 0
if [ -n "$was" ]; then
  for f in .shipped/*; do [ ! -f "$f" ] || [ -e "${f#.shipped/}" ] || mv "$f" "${f#.shipped/}" || exit 1; done
fi
printf %s "$2" > .shipped/.to`

// ShipWAL compresses the archive's complete segments, uploads archived WAL to off-site storage
// (oldest first), moves shipped files to <archive>/.shipped and prunes what is no longer needed:
// by the recovery window (WindowDays), by age (RetainDays, from older servers) or through a name
// (PruneThrough, a standby's archive).
func (r *Runtime) ShipWAL(ctx context.Context, req protocol.ShipWALRequest) (*protocol.ShipWALResult, error) {
	dir := path.Clean(req.ArchiveDir)
	res := &protocol.ShipWALResult{}
	sh := func(script string, args ...string) (string, error) {
		var out bytes.Buffer
		var stderr strings.Builder
		code, err := r.execIn(ctx, req.Container, append([]string{"sh", "-c", script, "sh"}, args...), nil, &out, &stderr)
		if err == nil && code != 0 {
			err = fmt.Errorf("%s", strings.TrimSpace(stderr.String()))
		}
		return out.String(), err
	}
	if req.PruneThrough == allWAL {
		// Point-in-time recovery is off (ADR 0047): the whole archive goes, shipped or not.
		out, err := sh(`cd "$1" 2>/dev/null || { echo 0; exit 0; }; n=$(find . -type f | wc -l); rm -rf .shipped; find . -maxdepth 1 -type f -delete; echo "$n"`, dir)
		if err != nil {
			return nil, err
		}
		res.Pruned, _ = strconv.Atoi(strings.TrimSpace(out))
		return res, nil
	}
	if out, err := sh(compressWALScript, dir, "3000"); err == nil {
		res.Compressed, _ = strconv.Atoi(strings.TrimSpace(out))
	}
	if req.Offsite != nil {
		to := sha256.Sum256([]byte(req.Offsite.Place()))
		if _, err := sh(shipToScript, dir, hex.EncodeToString(to[:8])); err != nil {
			return nil, err
		}
	}
	out, err := sh(`mkdir -p "$1/.shipped" && ls -1 "$1"`, dir)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, f := range strings.Split(out, "\n") {
		if f = strings.TrimSpace(f); walNameRe.MatchString(f) {
			files = append(files, f)
		}
	}
	sort.Slice(files, func(i, j int) bool { return walBase(files[i]) < walBase(files[j]) })

	if req.Offsite != nil && len(files) > 0 {
		st, err := offsite.Open(ctx, *req.Offsite)
		if err != nil {
			return nil, err
		}
		defer st.Close()
		for _, f := range files {
			pr, pw := io.Pipe()
			go func() {
				var stderr strings.Builder
				code, err := r.execIn(ctx, req.Container, []string{"cat", path.Join(dir, f)}, nil, pw, &stderr)
				if err == nil && code != 0 {
					err = fmt.Errorf("read %s: %s", f, strings.TrimSpace(stderr.String()))
				}
				pw.CloseWithError(err)
			}()
			if _, err := offsite.Upload(ctx, st, req.Offsite.Recipient, path.Join(req.Prefix, f), pr); err != nil {
				_ = pr.CloseWithError(err)
				return res, fmt.Errorf("upload %s: %w", f, err)
			}
			if _, err := r.execIn(ctx, req.Container, []string{"mv", path.Join(dir, f), path.Join(dir, ".shipped", f)}, nil, io.Discard, io.Discard); err != nil {
				return res, err
			}
			res.Shipped++
			res.LastShipped = walBase(f)
		}
	}

	if req.PruneThrough != "" {
		// A standby's archive holds only what its database has not shipped yet (ADR 0032).
		var old []string
		for _, f := range files {
			if b := walBase(f); walSegmentName.MatchString(b) && b <= req.PruneThrough {
				old = append(old, path.Join(dir, f))
			}
		}
		for len(old) > 0 {
			n := min(len(old), 200)
			if _, err := r.execIn(ctx, req.Container, append([]string{"rm", "-f"}, old[:n]...), nil, io.Discard, io.Discard); err != nil {
				return res, err
			}
			res.Pruned += n
			old = old[n:]
		}
	}

	// With an off-site target only shipped files are pruned; without one, the local archive is
	// the only copy.
	pruneDirs := ". .shipped"
	if req.Offsite != nil {
		pruneDirs = ".shipped"
	}
	switch {
	case req.WindowDays > 0:
		if out, err := sh(windowPruneScript, dir, strconv.Itoa(req.WindowDays*24*60), pruneDirs); err == nil {
			lines := strings.Split(strings.TrimSpace(out), "\n")
			n, _ := strconv.Atoi(strings.TrimSpace(lines[len(lines)-1]))
			res.Pruned += n
			// The off-site copy keeps the same window: what the local archive no longer needs
			// goes there too (ADR 0047, off-site amendment). Without a kept start nothing is known
			// to be outside the window, and nothing goes.
			if keep := strings.TrimSpace(lines[0]); req.Offsite != nil && len(lines) == 2 && walSegmentName.MatchString(keep) {
				// Listing off-site storage costs a request per thousand files: only when the kept
				// start moved (a base backup left the window, about daily), or once after start.
				if last, ok := offsitePrunedThrough.Load(req.Prefix); !ok || last.(string) != keep {
					n, err := pruneOffsiteWAL(ctx, *req.Offsite, req.Prefix, keep)
					res.OffsitePruned += n
					switch {
					case err != nil:
						res.OffsitePruneError = err.Error()
					case n < offsitePruneBatch:
						offsitePrunedThrough.Store(req.Prefix, keep)
					}
				}
			}
		}
	case req.RetainDays > 0:
		cmd := fmt.Sprintf(`cd "$1" && find %s -maxdepth 1 -type f -mtime +%d -print -delete | wc -l`, pruneDirs, req.RetainDays)
		if out, err := sh(cmd, dir); err == nil {
			n, _ := strconv.Atoi(strings.TrimSpace(out))
			res.Pruned += n
		}
	}
	if out, err := sh(`du -sk "$1" | cut -f1`, dir); err == nil {
		if kb, err := strconv.ParseInt(strings.TrimSpace(out), 10, 64); err == nil {
			res.ArchiveBytes = kb * 1024
		}
	}
	return res, nil
}

// ---- point-in-time recovery --------------------------------------------------------------

// PreparePITR fills an empty volume with a base backup and the WAL needed to replay it to
// TargetTime, and configures Postgres to recover and promote on its next start.
func (r *Runtime) PreparePITR(ctx context.Context, backupDir string, req protocol.PITRRequest, logf LogFunc) (*protocol.PITRResult, error) {
	target, err := time.Parse(time.RFC3339, req.TargetTime)
	if err != nil {
		return nil, fmt.Errorf("invalid target time: %w", err)
	}
	// Postgres expects "YYYY-MM-DD HH:MM:SS[.ffffff]+00", not RFC 3339.
	pgTarget := target.UTC().Format("2006-01-02 15:04:05.999999") + "+00"
	if err := r.ensureVolume(ctx, req.Volume); err != nil {
		return nil, err
	}
	if err := r.ensureImage(ctx, req.Image); err != nil {
		return nil, err
	}
	name := "srv-pitr-" + strings.TrimPrefix(req.Volume, "servera-vol-")
	_, _ = r.docker.ContainerRemove(ctx, name, client.ContainerRemoveOptions{Force: true, RemoveVolumes: true})
	created, err := r.docker.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name:  name,
		Image: req.Image,
		Config: &container.Config{
			Entrypoint: []string{"sh", "-c", "trap 'exit 0' TERM; while :; do sleep 1; done"},
			Labels:     map[string]string{LabelManaged: "true", LabelKind: "exec"},
		},
		HostConfig: &container.HostConfig{
			NetworkMode: "none",
			Mounts:      []mount.Mount{{Type: mount.TypeVolume, Source: req.Volume, Target: req.MountPath}},
		},
	})
	if err != nil {
		return nil, err
	}
	defer func() {
		_, _ = r.docker.ContainerRemove(context.Background(), created.ID, client.ContainerRemoveOptions{Force: true, RemoveVolumes: true})
	}()
	if _, err := r.docker.ContainerStart(ctx, created.ID, client.ContainerStartOptions{}); err != nil {
		return nil, err
	}
	sh := func(script string, stdin io.Reader, args ...string) error {
		var stderr strings.Builder
		code, err := r.execIn(ctx, created.ID, append([]string{"sh", "-c", script, "sh"}, args...), stdin, io.Discard, &stderr)
		if err == nil && code != 0 {
			err = fmt.Errorf("%s", strings.TrimSpace(stderr.String()))
		}
		return err
	}
	restoreWAL := path.Join(req.MountPath, "restore-wal")
	if err := sh(`[ -z "$(ls -A "$1" 2>/dev/null)" ] || { echo "target data directory is not empty" >&2; exit 1; }; mkdir -p "$1" "$2"`, nil, req.PGData, restoreWAL); err != nil {
		return nil, err
	}

	// 1. Base backup (verified before it is extracted).
	logf("system", "Restoring base backup")
	basePath, cleanup, err := localOrOffsite(ctx, backupDir, req.BaseLocation, req.BaseSHA256, req.BaseOffsite)
	if err != nil {
		return nil, fmt.Errorf("base backup: %w", err)
	}
	defer cleanup()
	bf, err := os.Open(basePath)
	if err != nil {
		return nil, err
	}
	err = sh(`tar xzf - -C "$1"`, bf, req.PGData)
	bf.Close()
	if err != nil {
		return nil, fmt.Errorf("extract base backup: %w", err)
	}

	// 2. If the source is running, make sure the WAL covering the target is archived:
	// commit a transaction (recovery stops at the first commit after the target time, so
	// one must exist) and switch to a new segment, then wait for the archiver.
	if req.SourceContainer != "" {
		var stderr strings.Builder
		code, err := r.execIn(ctx, req.SourceContainer, []string{"sh", "-c",
			`PGPASSWORD="$POSTGRES_PASSWORD" psql -h 127.0.0.1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" -qAt -c "select txid_current()" -c "select pg_switch_wal()"`},
			nil, io.Discard, &stderr)
		if err == nil && code != 0 {
			err = fmt.Errorf("%s", strings.TrimSpace(stderr.String()))
		}
		if err != nil {
			return nil, fmt.Errorf("close the current WAL segment on the source: %w", err)
		}
		for i := 0; i < 15; i++ { // archive_command runs asynchronously
			var st bytes.Buffer
			_, _ = r.execIn(ctx, req.SourceContainer, []string{"sh", "-c",
				`PGPASSWORD="$POSTGRES_PASSWORD" psql -h 127.0.0.1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" -qAt -c "select last_archived_wal >= pg_walfile_name(pg_current_wal_lsn() - 1) from pg_stat_archiver"`},
				nil, &st, io.Discard)
			if strings.TrimSpace(st.String()) == "t" {
				break
			}
			time.Sleep(time.Second)
		}
	}

	// 3. WAL: off-site segments first, then the source's local archive (newest data wins).
	segments := 0
	if req.WALOffsite != nil && req.WALPrefix != "" {
		n, err := r.copyOffsiteWAL(ctx, created.ID, restoreWAL, req)
		if err != nil {
			return nil, fmt.Errorf("off-site WAL: %w", err)
		}
		segments += n
		logf("system", fmt.Sprintf("Fetched %d WAL segments from off-site storage", n))
	}
	if req.SourceContainer != "" {
		pr, pw := io.Pipe()
		go func() {
			var stderr strings.Builder
			code, err := r.execIn(ctx, req.SourceContainer, []string{"sh", "-c",
				`cd "$1" && find . -maxdepth 2 -type f | grep -E '/[0-9A-F]{24}(\.gz)?$|\.history$' | tar cf - -T -`, "sh", req.SourceArchiveDir}, nil, pw, &stderr)
			if err == nil && code != 0 {
				err = fmt.Errorf("read source WAL archive: %s", strings.TrimSpace(stderr.String()))
			}
			pw.CloseWithError(err)
		}()
		if err := sh(`tar xf - -C "$1" && find "$1/.shipped" -type f -exec mv -f {} "$1"/ \; 2>/dev/null; rmdir "$1/.shipped" 2>/dev/null; ls -1 "$1" | wc -l`, pr, restoreWAL); err != nil {
			return nil, fmt.Errorf("copy WAL from the running database: %w", err)
		}
		logf("system", "Copied WAL segments from the running database")
	}
	// Compressed segments (ADR 0047) are decompressed here, so that recovery's restore_command
	// and pg_waldump read plain segments. Where both forms came, the plain one is kept.
	if err := sh(gunzipWALScript, nil, restoreWAL); err != nil {
		return nil, fmt.Errorf("decompress WAL: %w", err)
	}

	// The WAL must run unbroken from the base backup's start segment: replay stops at the
	// first segment it cannot fetch. A segment can be missed while the archive is copied (the
	// shipper moves archived files into .shipped meanwhile) or be absent off-site, so a gap is
	// fetched again from the source by name; what is still missing decides how far recovery
	// can really go.
	listWAL := func() []string {
		var b bytes.Buffer
		_, _ = r.execIn(ctx, created.ID, []string{"sh", "-c", `ls -1 "$1"`, "sh", restoreWAL}, nil, &b, io.Discard)
		return strings.Fields(b.String())
	}
	var startBuf bytes.Buffer
	_, _ = r.execIn(ctx, created.ID, []string{"sh", "-c",
		`sed -n 's/^START WAL LOCATION: .*(file \([0-9A-F]*\)).*/\1/p' "$1/backup_label" 2>/dev/null`, "sh", req.PGData}, nil, &startBuf, io.Discard)
	start := strings.TrimSpace(startBuf.String())
	if start == "" { // no backup_label: start at the oldest segment there is
		for _, n := range listWAL() {
			if walSegmentName.MatchString(n) && (start == "" || n < start) {
				start = n
			}
		}
	}
	// Where each newer timeline begins (a promotion, ADR 0032), from its history file.
	timelineStarts := func(names []string) map[string]uint64 {
		starts := map[string]uint64{}
		for _, n := range names {
			m := walHistoryName.FindStringSubmatch(n)
			if m == nil {
				continue
			}
			var h bytes.Buffer
			if _, err := r.execIn(ctx, created.ID, []string{"cat", path.Join(restoreWAL, n)}, nil, &h, io.Discard); err == nil {
				if o, ok := historyStart(h.String()); ok {
					starts[m[1]] = o
				}
			}
		}
		return starts
	}
	names := listWAL()
	run, missing := walRun(names, start, timelineStarts(names))
	if len(missing) > 0 && req.SourceContainer != "" {
		for _, m := range missing {
			var seg bytes.Buffer
			code, err := r.execIn(ctx, req.SourceContainer, []string{"sh", "-c",
				`for f in "$1/$2" "$1/.shipped/$2"; do [ -f "$f" ] && exec cat "$f"; done
for f in "$1/$2.gz" "$1/.shipped/$2.gz"; do [ -f "$f" ] && exec gzip -dc "$f"; done
exit 1`, "sh", req.SourceArchiveDir, m}, nil, &seg, io.Discard)
			if err != nil || code != 0 || seg.Len() == 0 {
				continue
			}
			if err := sh(`cat > "$1/$2"`, &seg, restoreWAL, m); err != nil {
				return nil, fmt.Errorf("copy WAL segment %s: %w", m, err)
			}
		}
		names = listWAL()
		run, missing = walRun(names, start, timelineStarts(names))
	}
	if len(run) == 0 {
		return nil, fmt.Errorf("WAL segment %s, where the base backup starts, is not in the archive; restore from a newer base backup", start)
	}
	lastSeg := run[len(run)-1]
	if len(missing) > 0 {
		logf("system", fmt.Sprintf("WAL segment %s is missing from the archive: recovery can replay up to the end of %s, and no further", missing[0], lastSeg))
	}

	// Recovery to a time stops at the first commit after it; if the replayable WAL has no
	// commit after the target, Postgres refuses to start. Read the newest commit in the
	// unbroken run (across a takeover's new timeline) and replay to its end instead when the
	// target is at or after it.
	if !req.ToEnd {
		tail := []string{"sh", "-c",
			`cd "$1" && shift && for f in "$@"; do [ -f "$f" ] && pg_waldump "$f" 2>/dev/null; done | sed -n 's/.*desc: COMMIT \([0-9-]* [0-9:.]*\) UTC.*/\1/p' | tail -1`,
			"sh", restoreWAL}
		tail = append(tail, run[max(0, len(run)-3):]...)
		var last bytes.Buffer
		_, _ = r.execIn(ctx, created.ID, tail, nil, &last, io.Discard)
		lastCommit, perr := time.Parse("2006-01-02 15:04:05.999999", strings.TrimSpace(last.String()))
		if perr != nil || !target.Before(lastCommit) {
			req.ToEnd = true
			if perr == nil && len(missing) > 0 {
				logf("system", fmt.Sprintf("The newest replayable commit is %s UTC, before the target: restoring to it", lastCommit.Format("2006-01-02 15:04:05")))
			} else {
				logf("system", "The target is at or after the newest archived commit; replaying all archived WAL")
			}
		}
	}

	// 4. Recovery configuration.
	conf := fmt.Sprintf("\n# Added by Servera for point-in-time recovery\nrestore_command = 'cp %s/%%f \"%%p\"'\n", restoreWAL)
	if req.ToEnd {
		pgTarget = "end of the archived WAL"
	} else {
		conf += fmt.Sprintf("recovery_target_time = '%s'\nrecovery_target_action = 'promote'\n", pgTarget)
	}
	if err := sh(`cat >> "$1/postgresql.auto.conf" && touch "$1/recovery.signal" && chown -R postgres:postgres "$2" && chmod 700 "$1"`,
		strings.NewReader(conf), req.PGData, req.MountPath); err != nil {
		return nil, fmt.Errorf("write recovery configuration: %w", err)
	}
	var cnt bytes.Buffer
	_, _ = r.execIn(ctx, created.ID, []string{"sh", "-c", `ls -1 "$1" | wc -l`, "sh", restoreWAL}, nil, &cnt, io.Discard)
	segments, _ = strconv.Atoi(strings.TrimSpace(cnt.String()))
	logf("system", fmt.Sprintf("Recovery prepared with %d WAL files, target %s", segments, pgTarget))
	return &protocol.PITRResult{WALSegments: segments}, nil
}

// gunzipWALScript decompresses every <segment>.gz in a directory into <segment>, keeping a plain
// segment that is already there.
const gunzipWALScript = `cd "$1" || exit 1
for f in $(ls | grep -E '^[0-9A-F]{24}\.gz$'); do
  b=${f%.gz}
  if [ -f "$b" ]; then rm -f "$f"; else gzip -dc "$f" > "$b.tmp" && mv -f "$b.tmp" "$b" && rm -f "$f" || exit 1; fi
done`

// copyOffsiteWAL streams all off-site WAL segments, decrypted, as a tar into the helper.
func (r *Runtime) copyOffsiteWAL(ctx context.Context, helper, dir string, req protocol.PITRRequest) (int, error) {
	st, err := offsite.Open(ctx, *req.WALOffsite)
	if err != nil {
		return 0, err
	}
	defer st.Close()
	keys, err := st.List(ctx, req.WALPrefix)
	if err != nil {
		return 0, err
	}
	keys = directChildren(keys, req.WALPrefix)
	pr, pw := io.Pipe()
	n := 0
	go func() {
		tw := tar.NewWriter(pw)
		var err error
		for _, k := range keys {
			var buf bytes.Buffer
			if _, err = offsite.Download(ctx, st, req.Identity, k, &buf); err != nil {
				break
			}
			if err = tw.WriteHeader(&tar.Header{Name: path.Base(k), Mode: 0o600, Size: int64(buf.Len()), ModTime: time.Now()}); err != nil {
				break
			}
			if _, err = tw.Write(buf.Bytes()); err != nil {
				break
			}
			n++
		}
		if err == nil {
			err = tw.Close()
		}
		pw.CloseWithError(err)
	}()
	var stderr strings.Builder
	code, err := r.execIn(ctx, helper, []string{"tar", "xf", "-", "-C", dir}, pr, io.Discard, &stderr)
	if err == nil && code != 0 {
		err = fmt.Errorf("%s", strings.TrimSpace(stderr.String()))
	}
	return n, err
}

// offsitePruneBatch is how many off-site WAL files one shipping round deletes at most: a large
// backlog (an archive kept forever by agents from before the amendment) goes over a few rounds.
const offsitePruneBatch = 2000

// offsitePrunedThrough remembers, by off-site prefix, the kept start the off-site WAL was last
// fully pruned to.
var offsitePrunedThrough sync.Map

var walPrunableName = regexp.MustCompile(`^[0-9A-F]{24}((\.[0-9A-F]{8})?\.backup)?(\.gz)?$`)

// offsiteWALToPrune picks, from the keys an off-site store lists under prefix, the WAL that no
// time inside the recovery window needs: segments and backup labels directly under prefix whose
// name sorts before keep, the start of the base backup the window begins from, as the local
// archive prunes them. History files stay, and so does anything in a deeper folder: another
// cluster's WAL after a rebuild, which the server prunes by its own time.
func offsiteWALToPrune(keys []string, prefix, keep string) []string {
	var out []string
	dirPrefix := strings.TrimSuffix(prefix, "/") + "/"
	for _, k := range keys {
		name, ok := strings.CutPrefix(k, dirPrefix)
		if !ok || strings.Contains(name, "/") || !walPrunableName.MatchString(name) {
			continue
		}
		if name[:24] < keep {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// pruneOffsiteWAL deletes the off-site WAL under prefix that sorts before keep, oldest first, at
// most offsitePruneBatch files a round.
func pruneOffsiteWAL(ctx context.Context, target offsite.Target, prefix, keep string) (int, error) {
	st, err := offsite.Open(ctx, target)
	if err != nil {
		return 0, err
	}
	defer st.Close()
	keys, err := st.List(ctx, prefix)
	if err != nil {
		return 0, err
	}
	old := offsiteWALToPrune(keys, prefix, keep)
	if len(old) > offsitePruneBatch {
		old = old[:offsitePruneBatch]
	}
	n := 0
	for _, k := range old {
		if err := st.Delete(ctx, k); err != nil {
			return n, fmt.Errorf("delete %s: %w", k, err)
		}
		n++
	}
	return n, nil
}

// directChildren keeps the keys directly under prefix: a rebuilt database ships its new
// cluster's WAL to a folder below its original prefix, and that WAL must not be mixed with the
// original cluster's (segment names can repeat across clusters).
func directChildren(keys []string, prefix string) []string {
	var out []string
	dirPrefix := strings.TrimSuffix(prefix, "/") + "/"
	for _, k := range keys {
		if name, ok := strings.CutPrefix(k, dirPrefix); ok && name != "" && !strings.Contains(name, "/") {
			out = append(out, k)
		}
	}
	return out
}
