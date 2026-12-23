package agent

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/moby/moby/client"
)

// What both ends of a move of the home share (ADR 0115): how files are compared and carried, which
// settings belong to a machine, and how the database and the storage are counted.

const (
	homeStateDir     = "/var/lib/servera/home" // each end's own notes
	homeKeptDir      = homeStateDir + "/kept"  // the settings an old home had, with its secrets
	homeStorageDir   = "/var/lib/servera/storage"
	homeMount        = "/home-data" // the control plane's data volume, in the mover and the receiver
	homeShare        = "/usr/local/share/servera"
	homeDBVolume     = "servera_servera-db"
	homeDataVolume   = "servera_servera-server-data"
	homeAttemptLabel = "servera.home-move"
	moverName        = "servera-mover"
	receiverName     = "servera-receiver"
)

// Sets of files that move.
const (
	setUploads = "uploads" // the control plane's data directory
	setObjects = "objects" // the storage's data: files named by their content
	setRecords = "records" // the storage's own records: only as a whole, from a stopped storage
)

func homeSetDir(set string) (string, bool) {
	switch set {
	case setUploads:
		return homeMount, true
	case setObjects:
		return filepath.Join(homeStorageDir, "data"), true
	case setRecords:
		return filepath.Join(homeStorageDir, "meta"), true
	}
	return "", false
}

// homeOwnFile: what a home keeps in its data directory about itself, and never hands on.
func homeOwnFile(set, path string) bool {
	if set != setUploads {
		return false
	}
	switch path {
	case "retired.json", "waiting.json", "moving.json", "moving.lock", "home.sock":
		return true
	}
	return strings.HasSuffix(path, ".tmp") && !strings.Contains(path, "/")
}

type homeFile struct {
	Path string `json:"p"`
	Size int64  `json:"s,omitempty"`
	Time int64  `json:"t,omitempty"` // modified, in nanoseconds
	Mode uint32 `json:"m"`
	UID  int    `json:"u"`
	GID  int    `json:"g"`
	Link string `json:"l,omitempty"`
	Dir  bool   `json:"d,omitempty"`
}

// listHomeFiles lists a set, directories first and in order.
func listHomeFiles(set string) ([]homeFile, error) {
	root, ok := homeSetDir(set)
	if !ok {
		return nil, fmt.Errorf("unknown files %q", set)
	}
	var out []homeFile
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil // gone since it was listed: the next look sees that
			}
			return err
		}
		rel, _ := filepath.Rel(root, path)
		if rel == "." || homeOwnFile(set, rel) {
			return nil
		}
		info, err := d.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		} else if err != nil {
			return err
		}
		f := homeFile{Path: rel, Mode: uint32(info.Mode().Perm()), Dir: d.IsDir()}
		f.UID, f.GID = fileOwner(info)
		switch {
		case d.IsDir():
		case info.Mode()&fs.ModeSymlink != 0:
			if f.Link, err = os.Readlink(path); err != nil {
				return err
			}
		case info.Mode().IsRegular():
			f.Size, f.Time = info.Size(), info.ModTime().UnixNano()
		default:
			return nil // sockets and pipes belong to who made them
		}
		out = append(out, f)
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return out, err
}

// sameFile: the copy need not be sent again.
func sameFile(a, b homeFile) bool {
	return a.Dir == b.Dir && a.Size == b.Size && a.Link == b.Link && (a.Dir || a.Link != "" || a.Time/1000 == b.Time/1000) && a.Mode == b.Mode && a.UID == b.UID && a.GID == b.GID
}

// writeHomeTar writes the named files of a set. A file that went away or changed its length while it
// was read is left for the next round.
func writeHomeTar(ctx context.Context, w io.Writer, set string, files []homeFile, sent func(int64)) error {
	root, _ := homeSetDir(set)
	tw := tar.NewWriter(w)
	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		h := &tar.Header{Name: f.Path, Mode: int64(f.Mode), Uid: f.UID, Gid: f.GID, ModTime: time.Unix(0, f.Time), Format: tar.FormatPAX}
		switch {
		case f.Dir:
			h.Typeflag, h.Name, h.ModTime = tar.TypeDir, f.Path+"/", time.Now()
		case f.Link != "":
			h.Typeflag, h.Linkname = tar.TypeSymlink, f.Link
		default:
			h.Typeflag = tar.TypeReg
		}
		if h.Typeflag != tar.TypeReg {
			if err := tw.WriteHeader(h); err != nil {
				return err
			}
			continue
		}
		in, err := os.Open(filepath.Join(root, f.Path))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return err
		}
		info, err := in.Stat()
		if err != nil {
			in.Close()
			return err
		}
		h.Size, h.ModTime = info.Size(), info.ModTime()
		if err := tw.WriteHeader(h); err != nil {
			in.Close()
			return err
		}
		n, err := io.Copy(tw, io.LimitReader(in, h.Size))
		in.Close()
		if err != nil {
			return err
		}
		if n < h.Size { // it shrank: zeros fill the entry, and the next round sees another length
			if _, err := io.CopyN(tw, zeros{}, h.Size-n); err != nil {
				return err
			}
		}
		sent(h.Size)
	}
	return tw.Close()
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }

// readHomeTar writes what comes in under a set's directory, and nothing outside it.
func readHomeTar(r io.Reader, set string) error {
	dir, _ := homeSetDir(set)
	return readHomeTarTo(dir, r, set)
}

func readHomeTarTo(dir string, r io.Reader, set string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		name := filepath.Clean(h.Name)
		if !filepath.IsLocal(name) || homeOwnFile(set, name) {
			return fmt.Errorf("refused the file %q", h.Name)
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err := root.MkdirAll(name, 0o700); err != nil {
				return err
			}
			if err := errors.Join(root.Chmod(name, fs.FileMode(h.Mode)), root.Lchown(name, h.Uid, h.Gid)); err != nil {
				return err
			}
		case tar.TypeSymlink:
			_ = root.Remove(name)
			if err := errors.Join(root.Symlink(h.Linkname, name), root.Lchown(name, h.Uid, h.Gid)); err != nil {
				return err
			}
		case tar.TypeReg:
			tmp := name + ".part"
			out, err := root.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
			if err != nil {
				return err
			}
			_, err = io.Copy(out, tr)
			if err = errors.Join(err, out.Chown(h.Uid, h.Gid), out.Chmod(fs.FileMode(h.Mode)), out.Close()); err != nil {
				return err
			}
			if err := errors.Join(root.Chtimes(tmp, h.ModTime, h.ModTime), root.Rename(tmp, name)); err != nil {
				return err
			}
		default:
			return fmt.Errorf("refused %q: neither a file nor a directory", h.Name)
		}
	}
}

// ---- settings -------------------------------------------------------------------------------

// machineKeys in .env belong to the server they stand on. Every other line belongs to the
// installation and moves as it is, also those nobody here knows.
var machineKeys = []string{
	"SERVERA_NODE_NAME", "SERVERA_NODE_TOKEN", "SERVERA_AGENT_IMAGE", "SERVERA_EDGE_IMAGE", "SERVERA_MESH_ENDPOINT",
	"SERVERA_EDGE_HTTP", "SERVERA_EDGE_HTTPS", "SERVERA_BUILD_CACHE_LIMITS", "SERVERA_PUBLIC_IPS",
	"SERVERA_UPGRADE_REGISTRY", "SERVERA_NO_PUBLIC_ADDRESS", "SERVERA_WITNESS", "SERVERA_SERVER_URL", "SERVERA_NODE_ID", "SERVERA_INSTALLATION_URL",
}

func envKey(line string) string {
	line = strings.TrimSpace(line)
	if line == "" || line[0] == '#' {
		return ""
	}
	k, _, ok := strings.Cut(line, "=")
	if !ok {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(k, "export "))
}

// envValue is the last value a key has in an .env file, without quotes.
func envValue(env, key string) string {
	out := ""
	for _, l := range strings.Split(env, "\n") {
		if envKey(l) == key {
			_, v, _ := strings.Cut(l, "=")
			out = strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return out
}

func machineLines(env string) []string {
	var out []string
	for _, l := range strings.Split(env, "\n") {
		if slices.Contains(machineKeys, envKey(l)) {
			out = append(out, l)
		}
	}
	return out
}

// newHomeEnv is the new home's .env: the installation's lines from the old one, the machine's own from
// the server it is. name is the server's name in the installation: the control plane finds its own
// server by it, and a joined server's .env does not say it. The registry upgrades may come from is the
// old home's where this one names none: the installation's upgrades go on from there.
func newHomeEnv(old, own, name string) string {
	var out []string
	for _, l := range strings.Split(strings.TrimRight(old, "\n"), "\n") {
		k := envKey(l)
		if !slices.Contains(machineKeys, k) || k == "SERVERA_UPGRADE_REGISTRY" && envValue(own, k) == "" {
			out = append(out, l)
		}
	}
	for _, l := range machineLines(own) {
		switch envKey(l) {
		case "SERVERA_NODE_NAME", "SERVERA_SERVER_URL", "SERVERA_WITNESS", "SERVERA_NO_PUBLIC_ADDRESS", "SERVERA_NODE_ID", "SERVERA_INSTALLATION_URL":
		case "SERVERA_UPGRADE_REGISTRY":
			if envValue(own, "SERVERA_UPGRADE_REGISTRY") != "" {
				out = append(out, l)
			}
		default:
			out = append(out, l)
		}
	}
	return strings.Join(append(out, "SERVERA_NODE_NAME="+name), "\n") + "\n"
}

// workerEnv is what is left of an old home's .env once it is an ordinary server.
func workerEnv(old, serverURL, id, url string, public bool) string {
	out := []string{"# This server was the installation's home until it moved. Its old settings are in /var/lib/servera/home/kept until the copy is deleted."}
	for _, l := range machineLines(old) {
		if k := envKey(l); k != "SERVERA_NODE_NAME" && k != "SERVERA_NO_PUBLIC_ADDRESS" {
			out = append(out, l)
		}
	}
	if m := envValue(old, "SERVERA_ACME_EMAIL"); m != "" {
		out = append(out, "SERVERA_ACME_EMAIL="+m)
	}
	// What this server is in the installation, for Servera for Mac where this is its virtual machine.
	out = append(out, "SERVERA_SERVER_URL="+serverURL, "SERVERA_NODE_ID="+id, "SERVERA_INSTALLATION_URL="+url)
	if !public {
		out = append(out, "SERVERA_NO_PUBLIC_ADDRESS=1")
	}
	return strings.Join(out, "\n") + "\n"
}

// writeSynced replaces a file, on the disk before it has its name.
func writeSynced(path string, b []byte, mode os.FileMode) error {
	f, err := os.OpenFile(path+".new", os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err = errors.Join(err, f.Chmod(mode), f.Sync(), f.Close()); err != nil {
		return err
	}
	if err := os.Rename(path+".new", path); err != nil {
		return err
	}
	return syncDir(filepath.Dir(path))
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// ---- compose --------------------------------------------------------------------------------

// homeCompose runs compose on the installation's stack with the given files.
func homeCompose(ctx context.Context, dir, file, env string, args ...string) error {
	_, err := homeComposeOutput(ctx, dir, file, env, args...)
	return err
}

func homeComposeOutput(ctx context.Context, dir, file, env string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "docker", append([]string{"compose", "--project-directory", dir, "-p", "servera", "-f", file, "--env-file", env}, args...)...)
	var out, errOut strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("docker compose %s: %w: %s", args[0], err, lastLine(errOut.String()))
	}
	return out.String(), nil
}

// ---- counting -------------------------------------------------------------------------------

const countTables = `SELECT table_schema||'.'||table_name,
	(xpath('/row/c/text()', query_to_xml(format('SELECT count(*) AS c FROM %I.%I', table_schema, table_name), false, true, '')))[1]::text
	FROM information_schema.tables WHERE table_type='BASE TABLE' AND table_schema NOT IN ('pg_catalog','information_schema') ORDER BY 1`

// tableCounts is every table of the control plane's database with its number of rows.
func (r *Runtime) tableCounts(ctx context.Context, database string) (map[string]string, error) {
	var out, errOut strings.Builder
	code, err := r.execIn(ctx, "servera-db", []string{"psql", "-U", "servera", "-d", database, "-AtqF", " ", "-v", "ON_ERROR_STOP=1", "-c", countTables}, nil, &out, &errOut)
	if err != nil {
		return nil, err
	}
	if code != 0 {
		return nil, fmt.Errorf("count the database: %s", lastLine(errOut.String()))
	}
	counts := map[string]string{}
	for _, l := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if t, n, ok := strings.Cut(l, " "); ok {
			counts[t] = n
		}
	}
	if len(counts) == 0 {
		return nil, errors.New("count the database: it has no tables")
	}
	return counts, nil
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// different names what differs between two counts, or is empty.
func different(a, b map[string]string) string {
	keys := map[string]bool{}
	for k := range a {
		keys[k] = true
	}
	for k := range b {
		keys[k] = true
	}
	var out []string
	for k := range keys {
		if a[k] != b[k] {
			out = append(out, fmt.Sprintf("%s has %q here and %q there", k, a[k], b[k]))
		}
	}
	slices.Sort(out)
	if len(out) > 3 {
		out = append(out[:3], fmt.Sprintf("and %d more", len(out)-3))
	}
	return strings.Join(out, ", ")
}

// containerIP is a container's address on a network, which the host reaches too.
func (r *Runtime) containerIP(ctx context.Context, name, network string) (string, error) {
	insp, err := r.docker.ContainerInspect(ctx, name, client.ContainerInspectOptions{})
	if err != nil {
		return "", err
	}
	if n := insp.Container.NetworkSettings.Networks[network]; n != nil && n.IPAddress.IsValid() {
		return n.IPAddress.String(), nil
	}
	return "", fmt.Errorf("%s has no address on %s", name, network)
}

// bucketCounts is what the storage knows: every bucket with its keys, objects and bytes.
func (r *Runtime) bucketCounts(ctx context.Context, adminToken string) (map[string]string, error) {
	ip, err := r.containerIP(ctx, "servera-storage", "servera-system")
	if err != nil {
		return nil, err
	}
	return storageCounts(ctx, "http://"+ip+":3903", adminToken)
}

func storageCounts(ctx context.Context, base, adminToken string) (map[string]string, error) {
	get := func(path string, v any) error {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v2/"+path, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+adminToken)
		resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("the storage answered %s", resp.Status)
		}
		return json.NewDecoder(resp.Body).Decode(v)
	}
	// The storage gets its layout with the first bucket, and lists none before.
	var cluster struct {
		LayoutVersion int64 `json:"layoutVersion"`
	}
	if err := get("GetClusterStatus", &cluster); err != nil {
		return nil, err
	}
	if cluster.LayoutVersion == 0 {
		return map[string]string{"buckets": "0"}, nil
	}
	var list []struct {
		ID string `json:"id"`
	}
	if err := get("ListBuckets", &list); err != nil {
		return nil, err
	}
	out := map[string]string{"buckets": fmt.Sprint(len(list))}
	for _, b := range list {
		var info struct {
			GlobalAliases []string `json:"globalAliases"`
			Objects       int64    `json:"objects"`
			Bytes         int64    `json:"bytes"`
			Keys          []struct {
				ID string `json:"accessKeyId"`
			} `json:"keys"`
		}
		if err := get("GetBucketInfo?id="+b.ID, &info); err != nil {
			return nil, err
		}
		var keys []string
		for _, k := range info.Keys {
			keys = append(keys, k.ID)
		}
		slices.Sort(keys)
		slices.Sort(info.GlobalAliases)
		out[strings.Join(info.GlobalAliases, "+")+" "+b.ID] = fmt.Sprintf("%d objects, %d bytes, keys %s", info.Objects, info.Bytes, strings.Join(keys, " "))
	}
	return out, nil
}

// ---- carrying -------------------------------------------------------------------------------

// hashing passes a stream on and keeps the sum of what went through.
type hashing struct {
	h interface {
		io.Writer
		Sum([]byte) []byte
	}
	n int64
}

func newHashing() *hashing { return &hashing{h: sha256.New()} }

func (h *hashing) Write(p []byte) (int, error) { h.n += int64(len(p)); return h.h.Write(p) }
func (h *hashing) sum() string                 { return hex.EncodeToString(h.h.Sum(nil)) }
