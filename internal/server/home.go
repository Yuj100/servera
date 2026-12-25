package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/home"
	"github.com/servera-build/servera/internal/protocol"
)

// The home is the server Servera itself runs on. It moves to another server of the installation
// (ADR 0115); this file is what every home does for that: it knows which one it is, stops when it is
// no longer the valid one, and keeps a door for the servers of the installation on its mesh address.

const settingHome = "home"

// homeSetting is written into the moved database before the new home starts for the first time.
type homeSetting struct {
	// Term counts the moves. Servers obey the highest they have seen, and no lower one.
	Term    int64      `json:"term"`
	MovedAt *time.Time `json:"movedAt,omitempty"`
	// From is the server that was the home before, and keeps a copy of it until someone deletes it.
	From *uuid.UUID `json:"from,omitempty"`
	// TCPNode is the server tcp.<domain> still leads to; nil: the home.
	TCPNode *uuid.UUID `json:"tcpNode,omitempty"`
	// Former are the servers that were the home once: servers that know only their address reach the
	// home of today through them.
	Former []uuid.UUID `json:"former,omitempty"`
	// Copies are the servers that still keep the copy a move left there.
	Copies []uuid.UUID `json:"copies,omitempty"`
	// Fresh: the new home has not started yet; its first start puts the rest in order (settleHome).
	Fresh bool `json:"fresh,omitempty"`
}

func (s *Server) loadHome(ctx context.Context) bool {
	var h homeSetting
	if err := s.store.GetSetting(ctx, settingHome, &h); err != nil && !errors.Is(err, ErrNotFound) {
		s.log.Warn("home: read the setting; trying again", "err", err)
		return false
	}
	s.homeNow.Store(&h)
	return true
}

func (s *Server) home() homeSetting {
	if h := s.homeNow.Load(); h != nil {
		return *h
	}
	return homeSetting{}
}

// unheardSinceMove: the server has not reached the new home yet. That says nothing about the server:
// it is reported as offline, but nothing of it is started elsewhere, where it would run twice.
func (s *Server) unheardSinceMove(n Node) bool {
	h := s.home()
	return h.MovedAt != nil && (n.LastSeenAt == nil || n.LastSeenAt.Before(*h.MovedAt))
}

// settleHome puts in order, at the first start of a new home and before anything is planned, what the
// move changes in the installation.
func (s *Server) settleHome(ctx context.Context) error {
	h := s.home()
	if !h.Fresh || h.From == nil {
		return nil
	}
	old, err := s.store.GetNode(ctx, *h.From)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	h.MovedAt, h.Fresh = &now, false
	if !slices.Contains(h.Copies, old.ID) {
		h.Copies = append(slices.Clone(h.Copies), old.ID)
	}
	if h.TCPNode == nil {
		h.TCPNode = h.From
	}
	if !slices.Contains(h.Former, old.ID) {
		h.Former = append(slices.Clone(h.Former), old.ID)
	}
	// Servera's own backups from before are on the old server.
	if err := s.changeOwnBackups(ctx, func(list []controlPlaneBackup) []controlPlaneBackup {
		for i := range list {
			if list[i].NodeID == nil {
				list[i].NodeID = &old.ID
			}
		}
		return list
	}); err != nil {
		return err
	}
	// The home's own server counts as public whatever its agent says. The old one is asked again.
	if old.MeshEndpoint == "" && old.Public {
		if err := s.store.SetNodePublic(ctx, old.ID, false); err != nil {
			return err
		}
	}
	if d := s.doorNow.Load(); d != nil && s.door() != doorAddress && d.Node == nil {
		next := *d
		next.Node = h.From
		if err := s.store.SetSetting(ctx, settingDoor, next); err != nil {
			return err
		}
		s.doorNow.Store(&next)
	}
	if err := s.store.SetSetting(ctx, settingHome, h); err != nil {
		return err
	}
	s.homeNow.Store(&h)
	s.log.Info("this server is the installation's home now", "from", old.Name, "term", h.Term)
	return nil
}

const agentConnectPath = "/api/agent/connect"

// homeDoor is where the installation's servers reach the home on the mesh; empty without one.
func (s *Server) homeDoor(ctx context.Context) string {
	n, err := s.store.NodeByName(ctx, s.cfg.BootstrapNodeName)
	if err != nil {
		return ""
	}
	return homeDoorAddr(n)
}

func meshHost(host string) bool {
	ip, err := netip.ParseAddr(host)
	return err == nil && meshRange.Contains(ip)
}

// ---- one home only --------------------------------------------------------------------------

// errNewerHome ends a control plane that learned of a home with a higher term.
var errNewerHome = errors.New("another server is this installation's home now")

// homeAnswer says which home answers at an address. The proof is the home's signature: whoever can
// make one has the installation's secret key.
type homeAnswer struct {
	Installation uuid.UUID `json:"installation"`
	Term         int64     `json:"term"`
	Proof        string    `json:"proof"`
}

func (s *Server) getHome(w http.ResponseWriter, r *http.Request) {
	id, err := s.store.InstallationID(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, homeAnswer{Installation: id, Term: s.home().Term, Proof: home.Prove(s.cfg.HomeKey, id.String(), s.home().Term)})
}

// homeProof is what agents keep and show to the next control plane.
func (s *Server) homeProof(ctx context.Context) string {
	id, err := s.store.InstallationID(ctx)
	if err != nil {
		return ""
	}
	return home.Prove(s.cfg.HomeKey, id.String(), s.home().Term)
}

// newerHome stops this control plane for good when term is a proven higher one. address is that
// home's door, when it is known.
func (s *Server) newerHome(ctx context.Context, term int64, proof, address string) bool {
	if term <= s.home().Term {
		return false
	}
	id, err := s.store.InstallationID(ctx)
	if err != nil || !home.Proven(s.cfg.HomeKey, id.String(), term, proof) {
		s.log.Warn("a server names a newer home without proof; ignored", "term", term)
		return false
	}
	s.log.Error("another server is this installation's home now: this one is an old copy and stops", "term", s.home().Term, "theirs", term, "at", address)
	if err := home.Write(s.cfg.DataDir, home.RetiredFile, home.Retired{Address: address, Term: term, At: time.Now().UTC(), Found: true}); err != nil {
		s.log.Error("mark this home as retired", "err", err)
	}
	if s.stop != nil {
		s.stop(errNewerHome)
	}
	return true
}

// runHomeWatch asks the other servers' doors whether one of them is the home. Agents say it too when
// they connect; this is for a home none of them reaches any more.
func (s *Server) runHomeWatch(ctx context.Context) {
	t := time.NewTicker(10 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.askForNewerHome(ctx)
			if err := s.settleTCPName(ctx); err != nil {
				s.log.Warn("look where the databases' name leads", "err", err)
			}
		}
	}
}

// alone is asked before any work begins: a copy brought back from a snapshot has the new home among
// its servers, and must not run a single cron job beside it. The mesh comes up with the agent, which
// starts at the same time, so a server that does not answer is asked again for a while.
func (s *Server) alone(ctx context.Context) error {
	if s.home().Fresh {
		return nil // it has just been made the home by the one before, which stands aside
	}
	defer s.answerWhileAsking(ctx)()
	for end := time.Now().Add(12 * time.Second); ; {
		found, silent := s.askForNewerHome(ctx)
		if found {
			return errNewerHome
		}
		if !silent || time.Now().After(end) || ctx.Err() != nil {
			return ctx.Err()
		}
		sleepCtx(ctx, time.Second)
	}
}

// answerWhileAsking answers at this home's own door with its term until the home itself does: a former
// home's door leads back here, and a question that went in a circle would wait for nothing.
func (s *Server) answerWhileAsking(ctx context.Context) (stop func()) {
	id, err := s.store.InstallationID(ctx)
	if err != nil {
		return func() {}
	}
	ln, err := listenDoor(s.cfg.DataDir)
	if err != nil {
		s.log.Warn("the home's door on the mesh", "err", err)
		return func() {}
	}
	srv := &http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/home" {
			w.Header().Set("Retry-After", "2")
			writeError(w, http.StatusServiceUnavailable, "Servera is starting")
			return
		}
		writeJSON(w, http.StatusOK, homeAnswer{Installation: id, Term: s.home().Term, Proof: home.Prove(s.cfg.HomeKey, id.String(), s.home().Term)})
	})}
	go func() { _ = srv.Serve(ln) }()
	return func() { _ = srv.Close() }
}

// heardLately: the server was there when the last of them was heard, so an answer is worth waiting for.
// One that is switched off, or was never set up, would hold up every start.
func heardLately(n Node, all []Node) bool {
	var newest time.Time
	for _, o := range all {
		if o.LastSeenAt != nil && o.LastSeenAt.After(newest) {
			newest = *o.LastSeenAt
		}
	}
	return n.LastSeenAt != nil && newest.Sub(*n.LastSeenAt) < 10*time.Minute
}

// askForNewerHome reports whether a newer home answered, and whether a server gave no answer at all: a
// server that is not a home refuses the connection at once.
func (s *Server) askForNewerHome(ctx context.Context) (found, silent bool) {
	nodes, err := s.store.ListNodes(ctx)
	if err != nil {
		return false, true
	}
	type reply struct {
		a      homeAnswer
		at     string
		silent bool
	}
	replies := make(chan reply, len(nodes))
	asked := 0
	for _, n := range nodes {
		if n.MeshIndex == nil || n.WGPublicKey == "" || n.Status == "removed" || s.isControlPlaneNode(ctx, n.ID) {
			continue
		}
		asked++
		go func() {
			at := homeDoorAddr(n)
			a, err := askHome(ctx, at)
			replies <- reply{a: a, at: at, silent: err != nil && !errors.Is(err, syscall.ECONNREFUSED) && heardLately(n, nodes)}
		}()
	}
	for range asked {
		r := <-replies
		silent = silent || r.silent
		if r.a.Term > 0 && !found {
			found = s.newerHome(ctx, r.a.Term, r.a.Proof, r.at)
		}
	}
	return found, silent
}

func askHome(ctx context.Context, door string) (homeAnswer, error) {
	var a homeAnswer
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+door+"/api/home", nil)
	if err != nil {
		return a, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return a, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return a, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return a, json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&a)
}

// TakeHome makes this copy the installation's home, with a term above every one it knows of: after a
// restore from before a move, or when the old home was lost in the middle of one.
func TakeHome(ctx context.Context, st *Store, dataDir string) (term int64, runs bool, err error) {
	var h homeSetting
	if err := st.GetSetting(ctx, settingHome, &h); err != nil && !errors.Is(err, ErrNotFound) {
		return 0, false, err
	}
	r, retired, err := home.Read[home.Retired](dataDir, home.RetiredFile)
	if err != nil {
		return 0, false, err
	}
	w, waiting, err := home.Read[home.Waiting](dataDir, home.WaitingFile)
	if err != nil {
		return 0, false, err
	}
	now := time.Now().UTC()
	h.Term, h.MovedAt = max(h.Term, r.Term, w.Term)+1, &now
	if err := st.SetSetting(ctx, settingHome, h); err != nil {
		return 0, false, err
	}
	// What was due since may have run on the other one.
	if err := forgetScheduledTo(ctx, st); err != nil {
		return 0, false, err
	}
	return h.Term, !retired && !waiting, errors.Join(home.Remove(dataDir, home.RetiredFile), home.Remove(dataDir, home.WaitingFile))
}

// ---- the door on the mesh -------------------------------------------------------------------

type doorKey struct{}

// throughDoor: the request came in through the home's door on the mesh, from another server of the
// installation: its edge, which passes on what still arrives there, or its agent.
func throughDoor(r *http.Request) bool {
	v, _ := r.Context().Value(doorKey{}).(bool)
	return v
}

// doorClient is the visitor's address as the edge that passed the request on wrote it.
func doorClient(r *http.Request) string {
	parts := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
	if ip, err := netip.ParseAddr(strings.TrimSpace(parts[len(parts)-1])); err == nil {
		return ip.Unmap().String()
	}
	return "mesh"
}

// serveHomeDoor answers on a unix socket in the data directory. A container on the host's network
// (servera-home-door, run by the agent) listens on the server's mesh address and passes connections
// here: only servers of the installation reach it, never a container of an environment.
func (s *Server) serveHomeDoor(ctx context.Context, api http.Handler) {
	ln, err := listenDoor(s.cfg.DataDir)
	if err != nil {
		s.log.Error("the home's door on the mesh", "err", err)
		return
	}
	storage, extensions := s.storageGateway(), s.extensionInside()
	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if s.storageEnabled() && s.isStorageHost(r.Host) {
				storage.ServeHTTP(w, r)
				return
			}
			if isExtensionsHost(r.Host) {
				extensions.ServeHTTP(w, r)
				return
			}
			api.ServeHTTP(w, r)
		}),
		ReadHeaderTimeout: 30 * time.Second,
		IdleTimeout:       120 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return context.WithValue(ctx, doorKey{}, true) },
	}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), shutdownGrace)
		defer cancel()
		if srv.Shutdown(shutdown) != nil {
			_ = srv.Close()
		}
	}()
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		s.log.Error("the home's door on the mesh", "err", err)
	}
}

// isStorageHost: the host is the buckets' address, now or before the domains moved, or their private one.
func (s *Server) isStorageHost(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.ToLower(host)
	if host == protocol.StoragePrivateHost {
		return true
	}
	names := s.names()
	for _, b := range []string{names.Base, names.PrevBase} {
		if b != "" && host == "s3."+b {
			return true
		}
	}
	return false
}

// homeDoorAddr is where a server reaches the home over the mesh.
func homeDoorAddr(n Node) string {
	if n.MeshIndex == nil {
		return ""
	}
	return fmt.Sprintf("10.127.0.%d:%d", *n.MeshIndex, protocol.HomeDoorPort)
}
