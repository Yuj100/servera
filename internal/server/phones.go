package server

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/hpke"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/servera-build/servera/internal/ids"
	"github.com/servera-build/servera/internal/netguard"
	"github.com/servera-build/servera/internal/words"
)

// Notifications on paired phones (ADR 0077). Each phone sets its own subscription: which events,
// and how to reach it — the relay it was built with, a grant the relay gave it for this
// installation, and an X25519 key notifications are sealed to with HPKE. The relay and Apple see
// only ciphertext; the app's notification service extension opens it.

// pushInfo is the HPKE info string both sides use; a new version of the payload changes it.
var pushInfo = []byte("servera push v1")

// platformEventCatalog describes the installation's own events, which reach only its
// administrators' phones.
var platformEventCatalog = []EventInfo{
	{EventNodeOffline, "Servers", "Does not answer", "critical", "Nothing was heard from a server for two minutes"},
	{EventNodeOnline, "Servers", "Answers again", "info", "A server that did not answer is back"},
	{EventNodeDiskLow, "Servers", "Disk almost full", "warning", "A server has less than 10% of its disk free"},
	{EventNodeDiskOK, "Servers", "Disk has room again", "info", "More than 15% of the disk is free"},
	{EventNodeMemoryHigh, "Servers", "Short of memory", "warning", "A server has used more than 95% of its memory for minutes"},
	{EventNodeMemoryOK, "Servers", "Memory back to normal", "info", "Less than 90% of the memory is used"},
	{EventNodeRAIDDegraded, "Servers", "Mirrored disk missing", "critical", "A disk that keeps a second copy of the data failed"},
	{EventNodeRAIDOK, "Servers", "Mirrored disks complete", "info", "Every copy of the data is there again"},
	{EventNodeDiskFailing, "Servers", "Disk failing", "critical", "A server's disk reports that it is failing"},
	{EventNodeDiskHealthy, "Servers", "Disk healthy", "info", "A server's disk reports healthy again"},
	{EventControlPlaneBkp, "Servers", "Servera's own backup failed", "critical", "The daily copy of its projects and settings was not made"},
	{EventAdministrators, "Servers", "Administrators changed", "warning", "Somebody became an administrator of the installation, or is one no longer"},
	{EventExtensionNotice, "Extensions", "Something needs you", "warning", "An extension put a line into What Needs You, at most 5 a day for each"},
}

func phoneCatalog() []EventInfo { return append(slices.Clone(eventCatalog), platformEventCatalog...) }

func eventInfo(typ string) (EventInfo, bool) {
	for _, e := range phoneCatalog() {
		if e.Type == typ {
			return e, true
		}
	}
	return EventInfo{}, false
}

// defaultPhoneEvents is what a phone receives until its person chooses: everything critical or a
// warning.
func defaultPhoneEvents() []string {
	var out []string
	for _, e := range phoneCatalog() {
		if e.Severity != "info" {
			out = append(out, e.Type)
		}
	}
	return out
}

func isPlatformEvent(typ string) bool { return slices.Contains(platformEvents, typ) }

// ---- store ---------------------------------------------------------------------------------------

type phoneSubscription struct {
	DeviceID  uuid.UUID
	UserID    uuid.UUID
	RelayURL  string
	grant     string
	PublicKey []byte
	Events    []string
	Projects  []uuid.UUID // nil: every project the person can see
	Answers   bool        // the app can answer a question that waits for a yes (ADR 0108)
}

func (s *Store) savePhoneSubscription(ctx context.Context, p phoneSubscription) error {
	_, err := s.db.Exec(ctx, `INSERT INTO device_notifications (device_id,user_id,relay_url,grant_enc,public_key,events,project_ids,answers)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (device_id) DO UPDATE SET relay_url=$3, grant_enc=$4, public_key=$5, events=$6, project_ids=$7, answers=$8, updated_at=now()`,
		p.DeviceID, p.UserID, p.RelayURL, s.box.Seal([]byte(p.grant), p.DeviceID[:]), p.PublicKey, p.Events, p.Projects, p.Answers)
	return err
}

const phoneCols = `device_id,user_id,relay_url,grant_enc,public_key,events,project_ids,answers`

func (s *Store) scanPhone(r pgx.Row) (phoneSubscription, error) {
	var p phoneSubscription
	var enc []byte
	if err := r.Scan(&p.DeviceID, &p.UserID, &p.RelayURL, &enc, &p.PublicKey, &p.Events, &p.Projects, &p.Answers); err != nil {
		return p, mapErr(err)
	}
	g, err := s.box.Open(enc, p.DeviceID[:])
	p.grant = string(g)
	return p, err
}

func (s *Store) phoneSubscription(ctx context.Context, deviceID uuid.UUID) (phoneSubscription, error) {
	return s.scanPhone(s.db.QueryRow(ctx, `SELECT `+phoneCols+` FROM device_notifications WHERE device_id=$1`, deviceID))
}

// activePhones are the subscriptions whose phone is still paired, unexpired, and whose person is
// not deactivated.
func (s *Store) activePhones(ctx context.Context) ([]phoneSubscription, error) {
	rows, err := s.db.Query(ctx, `SELECT `+phoneCols+` FROM device_notifications d
		WHERE EXISTS (SELECT 1 FROM api_tokens t JOIN users u ON u.id=t.user_id
			WHERE t.id=d.device_id AND t.kind='device' AND (t.expires_at IS NULL OR t.expires_at > now()) AND u.disabled_at IS NULL)`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (phoneSubscription, error) { return s.scanPhone(r) })
}

// orphanPhones are subscriptions whose phone was unpaired, expired or whose person was
// deactivated: their grants are to be dropped at the relay.
func (s *Store) orphanPhones(ctx context.Context) ([]phoneSubscription, error) {
	rows, err := s.db.Query(ctx, `SELECT `+phoneCols+` FROM device_notifications d
		WHERE NOT EXISTS (SELECT 1 FROM api_tokens t JOIN users u ON u.id=t.user_id
			WHERE t.id=d.device_id AND t.kind='device' AND (t.expires_at IS NULL OR t.expires_at > now()) AND u.disabled_at IS NULL)`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (phoneSubscription, error) { return s.scanPhone(r) })
}

func (s *Store) deletePhoneSubscription(ctx context.Context, deviceID uuid.UUID) error {
	tag, err := s.db.Exec(ctx, `DELETE FROM device_notifications WHERE device_id=$1`, deviceID)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (s *Store) recordPhoneDelivery(ctx context.Context, deviceID uuid.UUID, errMsg string) {
	status := "ok"
	if errMsg != "" {
		status = "failed"
	}
	_, _ = s.db.Exec(ctx, `UPDATE device_notifications SET last_status=$2, last_error=$3, last_delivery_at=now() WHERE device_id=$1`,
		deviceID, status, errMsg)
}

// deviceKind tells whether a token is a paired phone's.
func (s *Store) isDeviceToken(ctx context.Context, tokenID uuid.UUID) bool {
	var kind string
	_ = s.db.QueryRow(ctx, `SELECT kind FROM api_tokens WHERE id=$1`, tokenID).Scan(&kind)
	return kind == "device"
}

// tokenExpiry is when an API token stops working; nil when it does not.
func (s *Store) tokenExpiry(ctx context.Context, tokenID uuid.UUID) (at *time.Time, err error) {
	err = s.db.QueryRow(ctx, `SELECT expires_at FROM api_tokens WHERE id=$1`, tokenID).Scan(&at)
	return at, mapErr(err)
}

// ---- sealing and sending -------------------------------------------------------------------------

// phonePayload is what the phone shows, sealed. The ids let a tap open the right screen.
type phonePayload struct {
	V            int        `json:"v"`
	Type         string     `json:"type"`
	Severity     string     `json:"severity"`
	Title        string     `json:"title"`
	Body         string     `json:"body"`
	Time         time.Time  `json:"time"`
	Installation uuid.UUID  `json:"installation"`
	Project      *uuid.UUID `json:"project,omitempty"`
	Environment  *uuid.UUID `json:"environment,omitempty"`
	Service      *uuid.UUID `json:"service,omitempty"`
	Node         string     `json:"node,omitempty"`
	// Approval is the question a tap opens (ADR 0108); an app that does not know it opens the service.
	Approval *uuid.UUID `json:"approval,omitempty"`
	// Extension and Page are what a tap opens for an extension's line; an app that does not know them opens
	// the list of what needs you.
	Extension *uuid.UUID `json:"extension,omitempty"`
	Page      string     `json:"page,omitempty"`
}

func sealForPhone(publicKey []byte, plaintext []byte) ([]byte, error) {
	pub, err := ecdh.X25519().NewPublicKey(publicKey)
	if err != nil {
		return nil, err
	}
	pk, err := hpke.NewDHKEMPublicKey(pub)
	if err != nil {
		return nil, err
	}
	return hpke.Seal(pk, hpke.HKDFSHA256(), hpke.ChaCha20Poly1305(), pushInfo, plaintext)
}

func phoneTitle(ev *Event) string {
	label := ev.Type
	if info, ok := eventInfo(ev.Type); ok {
		label = info.Label
	}
	if ev.Type == EventTest {
		label = "Test"
	}
	if ev.Deployment["held"] == true {
		label = "Held back"
	}
	switch {
	case ev.Extension != nil:
		return fmt.Sprint(ev.Extension["name"])
	case ev.Service != nil:
		return label + " · " + ev.Service.Name
	case ev.Node != nil && ev.Node["name"] != nil:
		return fmt.Sprintf("%s · %v", label, ev.Node["name"])
	case ev.Project != nil:
		return label + " · " + ev.Project.Name
	}
	return label
}

func (s *Server) phonePayload(ctx context.Context, ev *Event) (phonePayload, string, error) {
	install, err := s.store.InstallationID(ctx)
	if err != nil {
		return phonePayload{}, "", err
	}
	p := phonePayload{V: 1, Type: ev.Type, Severity: ev.severity(), Title: phoneTitle(ev), Body: words.Cut(ev.Message, 600),
		Time: ev.Timestamp, Installation: install}
	thread := "platform"
	if ev.Project != nil {
		p.Project = &ev.Project.ID
		thread = "p-" + ev.Project.ID.String()
	}
	if ev.Environment != nil {
		p.Environment = &ev.Environment.ID
	}
	if ev.Service != nil {
		p.Service = &ev.Service.ID
	}
	if ev.Node != nil && ev.Node["id"] != nil {
		p.Node = fmt.Sprint(ev.Node["id"])
	}
	if id, ok := ev.Extension["id"].(uuid.UUID); ok {
		p.Extension, p.Page = &id, fmt.Sprint(ev.Extension["page"])
		p.Body = words.Cut(strings.TrimPrefix(ev.Message, p.Title+": "), 600) // its name is the title
		thread = "x-" + id.String()
	}
	return p, thread, nil
}

// phoneWants tells whether a phone receives an event: subscribed to it, the project chosen, and its
// person allowed to see it now.
func (s *Server) phoneWants(ctx context.Context, p phoneSubscription, ev *Event) bool {
	// A test goes to one phone from its own request, never to every phone.
	if ev.Type == EventTest || !slices.Contains(p.Events, ev.Type) {
		return false
	}
	if isPlatformEvent(ev.Type) {
		admin, err := s.store.IsAdmin(ctx, p.UserID)
		return err == nil && admin
	}
	if ev.projectID == uuid.Nil {
		return false
	}
	if p.Projects != nil && !ev.ofExtension && !slices.Contains(p.Projects, ev.projectID) {
		return false
	}
	_, err := s.store.ProjectRole(ctx, p.UserID, ev.projectID)
	return err == nil
}

func (s *Server) dispatchPhones(ctx context.Context, ev *Event) {
	phones, err := s.store.activePhones(ctx)
	if err != nil {
		s.log.Error("list phones for notifications", "err", err)
		return
	}
	for _, p := range phones {
		if !s.phoneWants(ctx, p, ev) {
			continue
		}
		go func(p phoneSubscription) {
			err := s.sendPhone(context.Background(), p, ev)
			msg := ""
			if err != nil {
				msg = err.Error()
				s.log.Warn("phone notification failed", "device", p.DeviceID, "err", err)
			}
			s.store.recordPhoneDelivery(context.Background(), p.DeviceID, msg)
		}(p)
	}
}

var errPhoneGone = errors.New("the relay says the phone no longer receives notifications; its subscription was removed")

func (s *Server) sendPhone(ctx context.Context, p phoneSubscription, ev *Event) error {
	payload, thread, err := s.phonePayload(ctx, ev)
	if err != nil {
		return err
	}
	info, _ := eventInfo(ev.Type)
	return s.pushPhone(ctx, p, payload, thread, info.Severity != "info")
}

// pushPhone seals a notification for a phone and hands it to the phone's relay, trying again when the
// relay does not answer. A test, and a question that waits for a yes, are tried once.
func (s *Server) pushPhone(ctx context.Context, p phoneSubscription, payload phonePayload, thread string, urgent bool) error {
	plain, _ := json.Marshal(payload)
	sealed, err := sealForPhone(p.PublicKey, plain)
	if err != nil {
		return err
	}
	body, _ := json.Marshal(map[string]any{
		"ciphertext":   base64.StdEncoding.EncodeToString(sealed),
		"installation": payload.Installation.String(),
		"thread":       thread,
		"urgent":       urgent,
	})
	var last error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			if payload.Type == EventTest || payload.Type == approvalPush { // the sweep asks again
				break
			}
			time.Sleep(webhookRetryDelays[attempt-1])
		}
		status, err := s.relayCall(ctx, http.MethodPost, p.RelayURL+"/v1/push", p.grant, body)
		switch {
		case status == http.StatusGone:
			_ = s.store.deletePhoneSubscription(context.Background(), p.DeviceID)
			return errPhoneGone
		case err == nil:
			return nil
		case status == http.StatusTooManyRequests || (status >= 400 && status < 500):
			return err // retrying will not help
		}
		last = err
	}
	return last
}

func (s *Server) relayCall(ctx context.Context, method, rawURL, grant string, body []byte) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, rawURL, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+grant)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Servera/"+s.cfg.Version)
	resp, err := s.outbound.Do(req)
	if err != nil {
		return 0, errors.New(netguard.Redact(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return resp.StatusCode, nil
	}
	var out struct {
		Error string `json:"error"`
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	if json.Unmarshal(raw, &out) != nil || out.Error == "" {
		out.Error = strings.TrimSpace(string(raw))
	}
	return resp.StatusCode, fmt.Errorf("the relay answered %s: %s", resp.Status, out.Error)
}

// forgetPhones drops at the relay the grants of phones that are no longer paired, then their
// subscriptions. Run after a phone is revoked and periodically, for every other way a token ends.
func (s *Server) forgetPhones(ctx context.Context) {
	phones, err := s.store.orphanPhones(ctx)
	if err != nil {
		return
	}
	for _, p := range phones {
		status, err := s.relayCall(ctx, http.MethodDelete, p.RelayURL+"/v1/grants", p.grant, nil)
		if err != nil && status != http.StatusGone && status < 400 {
			continue // the relay is unreachable: try again next time
		}
		_ = s.store.deletePhoneSubscription(ctx, p.DeviceID)
	}
}

func (s *Server) runPhoneSweep(ctx context.Context) {
	t := time.NewTicker(10 * time.Minute)
	defer t.Stop()
	for {
		s.forgetPhones(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// ---- API -----------------------------------------------------------------------------------------

type phoneNotificationsResponse struct {
	Enabled  bool        `json:"enabled"`
	Events   []string    `json:"events" nullable:"false" description:"What the phone receives; the defaults until it is set."`
	Projects []uuid.UUID `json:"projects" description:"Null: every project the person can see."`
	Catalog  []EventInfo `json:"catalog" nullable:"false" description:"Every event a phone can receive. Server events reach administrators only."`
	Admin    bool        `json:"admin" description:"Whether the person administers the installation, and so can receive server events."`
}

type phoneNotificationsRequest struct {
	RelayURL  string       `json:"relayUrl" description:"The relay the app was built with."`
	Grant     string       `json:"grant" description:"The relay's grant for this phone and installation."`
	PublicKey string       `json:"publicKey" description:"The phone's X25519 public key for this installation, base64."`
	Events    []string     `json:"events,omitempty" description:"Omitted: what the phone had, or the defaults."`
	Projects  *[]uuid.UUID `json:"projects,omitempty" description:"Null or omitted: every project the person can see."`
	Answers   bool         `json:"answers,omitempty" description:"The app can answer a question that waits for a yes (ADR 0108). Without it, such a notification says to answer in the dashboard."`
}

// currentDevice returns the paired phone a request comes from; other callers are refused.
func (s *Server) currentDevice(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	p := principal(r.Context())
	if p.Scope == nil || !s.store.isDeviceToken(r.Context(), p.Scope.TokenID) {
		writeError(w, http.StatusForbidden, "only a paired phone sets its notifications")
		return uuid.Nil, false
	}
	return p.Scope.TokenID, true
}

func (s *Server) getPhoneNotifications(w http.ResponseWriter, r *http.Request) {
	id, ok := s.currentDevice(w, r)
	if !ok {
		return
	}
	admin, _ := s.store.IsAdmin(r.Context(), principal(r.Context()).UserID)
	out := phoneNotificationsResponse{Events: defaultPhoneEvents(), Catalog: phoneCatalog(), Admin: admin}
	sub, err := s.store.phoneSubscription(r.Context(), id)
	switch {
	case err == nil:
		out.Enabled, out.Events, out.Projects = true, sub.Events, sub.Projects
	case !errors.Is(err, ErrNotFound):
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) checkRelayURL(ctx context.Context, raw string) (string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || (u.Scheme != "https" && !(u.Scheme == "http" && s.cfg.AllowPrivateDestinations)) {
		return "", errors.New("relayUrl must be an https URL")
	}
	if err := s.checkOutboundURL(ctx, raw); err != nil {
		return "", err
	}
	return raw, nil
}

func (s *Server) putPhoneNotifications(w http.ResponseWriter, r *http.Request) {
	id, ok := s.currentDevice(w, r)
	if !ok {
		return
	}
	var in phoneNotificationsRequest
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	relay, err := s.checkRelayURL(r.Context(), in.RelayURL)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	key, err := base64.StdEncoding.DecodeString(in.PublicKey)
	if err == nil {
		_, err = ecdh.X25519().NewPublicKey(key)
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "publicKey must be an X25519 public key in base64")
		return
	}
	if len(in.Grant) < 32 || len(in.Grant) > 128 {
		writeError(w, http.StatusBadRequest, "grant must be the relay's grant")
		return
	}
	sub := phoneSubscription{DeviceID: id, UserID: principal(r.Context()).UserID, RelayURL: relay, grant: in.Grant, PublicKey: key,
		Events: defaultPhoneEvents(), Answers: in.Answers}
	prev, err := s.store.phoneSubscription(r.Context(), id)
	if err == nil {
		sub.Events, sub.Projects = prev.Events, prev.Projects
	}
	if in.Events != nil {
		known := phoneCatalog()
		sub.Events = []string{}
		for _, e := range in.Events {
			if !slices.ContainsFunc(known, func(k EventInfo) bool { return k.Type == e }) {
				writeError(w, http.StatusBadRequest, "unknown event "+e)
				return
			}
			if !slices.Contains(sub.Events, e) {
				sub.Events = append(sub.Events, e)
			}
		}
	}
	if in.Projects != nil {
		sub.Projects = *in.Projects
	}
	if err := s.store.savePhoneSubscription(r.Context(), sub); err != nil {
		s.fail(w, err)
		return
	}
	// A grant replaced by a new one is the phone's to drop; the installation forgets it.
	s.audit(r, nil, "device.notifications", "device", &id, map[string]any{"events": len(sub.Events)})
	s.getPhoneNotifications(w, r)
}

func (s *Server) deletePhoneNotifications(w http.ResponseWriter, r *http.Request) {
	id, ok := s.currentDevice(w, r)
	if !ok {
		return
	}
	if err := s.store.deletePhoneSubscription(r.Context(), id); err != nil && !errors.Is(err, ErrNotFound) {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) testPhoneNotification(w http.ResponseWriter, r *http.Request) {
	id, ok := s.currentDevice(w, r)
	if !ok {
		return
	}
	sub, err := s.store.phoneSubscription(r.Context(), id)
	if errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusConflict, "turn notifications on first")
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	ev := &Event{ID: ids.New(), Type: EventTest, Timestamp: time.Now().UTC(), Message: "Notifications from this installation reach this device."}
	if err := s.sendPhone(r.Context(), sub, ev); err != nil {
		s.store.recordPhoneDelivery(r.Context(), id, err.Error())
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	s.store.recordPhoneDelivery(r.Context(), id, "")
	w.WriteHeader(http.StatusNoContent)
}
