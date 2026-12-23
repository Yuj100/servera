package names

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DNS is what the service needs of a DNS provider: records in one zone, created, changed and
// removed by id.
type DNS interface {
	Create(ctx context.Context, rec Record) (id string, err error)
	Update(ctx context.Context, id string, rec Record) error
	Delete(ctx context.Context, id string) error
	// Find is the id of a record this service made, by what it is; "" when there is none.
	Find(ctx context.Context, typ, name string) (id string, err error)
	// Batch does all of a change or nothing of it, and gives the ids of what it posted, in order.
	Batch(ctx context.Context, c Change) (ids []string, err error)
}

// Change is records removed, overwritten and made in one step, in this order.
type Change struct {
	Delete []string // ids
	Put    []Kept
	Post   []Record
}

// Kept is a record that is there already, and what it is to be.
type Kept struct {
	ID string
	Record
}

// Record is one DNS record: A, AAAA or CNAME for a name and its wildcard, TXT for a certificate challenge.
type Record struct {
	Type    string // A, AAAA, CNAME or TXT
	Name    string // fully qualified, without the trailing dot
	Content string
}

// Cloudflare keeps records in one zone through Cloudflare's API, with a token that may edit only
// that zone's DNS. Records are never proxied: traffic goes to the installation, not through
// Cloudflare (ADR 0094).
type Cloudflare struct {
	Token  string
	ZoneID string
	API    string // https://api.cloudflare.com/client/v4 unless a test says otherwise
	HTTP   *http.Client
}

// NewCloudflare finds the zone's id with the token (which needs Zone Read for it).
func NewCloudflare(ctx context.Context, token, zone string) (*Cloudflare, error) {
	cf := &Cloudflare{Token: token, API: "https://api.cloudflare.com/client/v4", HTTP: &http.Client{Timeout: 30 * time.Second}}
	if err := cf.findZone(ctx, zone); err != nil {
		return nil, err
	}
	return cf, nil
}

func (cf *Cloudflare) findZone(ctx context.Context, zone string) error {
	var out []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := cf.do(ctx, http.MethodGet, "/zones?name="+url.QueryEscape(zone), nil, &out); err != nil {
		return fmt.Errorf("find the zone %s: %w", zone, err)
	}
	for _, z := range out {
		if strings.EqualFold(z.Name, zone) {
			cf.ZoneID = z.ID
			return nil
		}
	}
	return fmt.Errorf("the token cannot see the zone %s", zone)
}

type cfRecord struct {
	Type    string `json:"type"`
	Name    string `json:"name"`
	Content string `json:"content"`
	TTL     int    `json:"ttl"`
	Proxied *bool  `json:"proxied,omitempty"`
	Comment string `json:"comment,omitempty"`
}

// recordComment marks the records this service made.
const recordComment = "servera-names"

func toCF(rec Record) cfRecord {
	r := cfRecord{Type: rec.Type, Name: rec.Name, Content: rec.Content, TTL: 60, Comment: recordComment}
	if rec.Type != "TXT" {
		no := false
		r.Proxied = &no
	}
	return r
}

func (cf *Cloudflare) Create(ctx context.Context, rec Record) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	err := cf.do(ctx, http.MethodPost, "/zones/"+cf.ZoneID+"/dns_records", toCF(rec), &out)
	return out.ID, err
}

// Find looks among the records this service made only: they carry its comment.
func (cf *Cloudflare) Find(ctx context.Context, typ, name string) (string, error) {
	var out []struct {
		ID string `json:"id"`
		cfRecord
	}
	q := url.Values{"type": {typ}, "name": {name}}
	if err := cf.do(ctx, http.MethodGet, "/zones/"+cf.ZoneID+"/dns_records?"+q.Encode(), nil, &out); err != nil {
		return "", err
	}
	for _, r := range out {
		if r.Type == typ && strings.EqualFold(r.Name, name) && r.Comment == recordComment {
			return r.ID, nil
		}
	}
	return "", nil
}

func (cf *Cloudflare) Update(ctx context.Context, id string, rec Record) error {
	return cf.do(ctx, http.MethodPut, "/zones/"+cf.ZoneID+"/dns_records/"+url.PathEscape(id), toCF(rec), nil)
}

// Delete removes a record; one already gone is not an error.
func (cf *Cloudflare) Delete(ctx context.Context, id string) error {
	err := cf.do(ctx, http.MethodDelete, "/zones/"+cf.ZoneID+"/dns_records/"+url.PathEscape(id), nil, nil)
	if errors.Is(err, errNotFound) {
		return nil
	}
	return err
}

// Batch is one transaction at Cloudflare: deletes, then puts, then posts, and nothing at all when one of
// them fails. It is the only way to put an address where a CNAME was: the two cannot be side by side, and
// a record's type cannot be changed. Cloudflare hands the changes to its own servers record by record, so
// one of them may be a moment behind with half of it; no order of our own could be better than that.
func (cf *Cloudflare) Batch(ctx context.Context, c Change) ([]string, error) {
	type del struct {
		ID string `json:"id"`
	}
	type put struct {
		ID string `json:"id"`
		cfRecord
	}
	var in struct {
		Deletes []del      `json:"deletes,omitempty"`
		Puts    []put      `json:"puts,omitempty"`
		Posts   []cfRecord `json:"posts,omitempty"`
	}
	for _, id := range c.Delete {
		in.Deletes = append(in.Deletes, del{id})
	}
	for _, k := range c.Put {
		in.Puts = append(in.Puts, put{k.ID, toCF(k.Record)})
	}
	for _, r := range c.Post {
		in.Posts = append(in.Posts, toCF(r))
	}
	var out struct {
		Posts []struct {
			ID   string `json:"id"`
			Type string `json:"type"`
			Name string `json:"name"`
		} `json:"posts"`
	}
	if err := cf.do(ctx, http.MethodPost, "/zones/"+cf.ZoneID+"/dns_records/batch", in, &out); err != nil {
		return nil, fmt.Errorf("change records together: %w", err)
	}
	// Told apart by what they are: the order of the answer is not promised.
	ids := make([]string, len(c.Post))
	for i, r := range c.Post {
		for _, p := range out.Posts {
			if p.Type == r.Type && strings.EqualFold(p.Name, r.Name) {
				ids[i] = p.ID
			}
		}
		if ids[i] == "" {
			return nil, fmt.Errorf("cloudflare did not say which record it made for %s %s", r.Type, r.Name)
		}
	}
	return ids, nil
}

var errNotFound = errors.New("not found")

func (cf *Cloudflare) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, cf.API+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+cf.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := cf.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("cloudflare: %w", err)
	}
	defer resp.Body.Close()
	var env struct {
		Success bool `json:"success"`
		Errors  []struct {
			Code    int
			Message string
		} `json:"errors"`
		Result json.RawMessage `json:"result"`
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	_ = json.Unmarshal(raw, &env)
	if resp.StatusCode == http.StatusNotFound {
		return errNotFound
	}
	if resp.StatusCode >= 300 || !env.Success {
		msgs := make([]string, 0, len(env.Errors))
		for _, e := range env.Errors {
			msgs = append(msgs, fmt.Sprintf("%d %s", e.Code, e.Message))
		}
		return fmt.Errorf("cloudflare: %s %s: %s %s", method, strings.SplitN(path, "?", 2)[0], resp.Status, strings.Join(msgs, "; "))
	}
	if out != nil && len(env.Result) > 0 {
		return json.Unmarshal(env.Result, out)
	}
	return nil
}
