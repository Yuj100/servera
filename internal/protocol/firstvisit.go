package protocol

import "time"

// FeaturePageCheck: the agent counts which pages people open and compares them on two versions of a
// service (ADR 0105).
const FeaturePageCheck = "page-check"

const (
	// RequestPages asks which pages people opened in the last day.
	RequestPages = "pages"
	// RequestCheckPages opens pages on the version that serves and on the one that is about to.
	RequestCheckPages = "check_pages"
)

// PagesRequest asks for one service's pages, or for every service's when it is empty.
type PagesRequest struct {
	ServiceID     string `json:"serviceId,omitempty"`
	EnvironmentID string `json:"environmentId,omitempty"`
}

// PageCount is how many people opened a page in the last day, each counted once an hour: only what
// answered with HTML, and only once three different addresses had opened it. No address leaves the agent.
type PageCount struct {
	ServiceID     string    `json:"serviceId"`
	EnvironmentID string    `json:"environmentId"`
	Host          string    `json:"host"`
	Path          string    `json:"path"`
	Opened        int       `json:"opened"`
	SeenAt        time.Time `json:"seenAt"`
}

// CheckPagesRequest names the two versions and what to open on both.
type CheckPagesRequest struct {
	Old   *CheckVersion `json:"old,omitempty"` // nil on the first deploy: only secrets are looked for
	New   CheckVersion  `json:"new"`
	Pages []CheckPage   `json:"pages"`
	// Whose they are: what the pages ask their own public address for is found in its access log.
	ServiceID     string `json:"serviceId,omitempty"`
	EnvironmentID string `json:"environmentId,omitempty"`
	// SecretNames are the variables whose values the control plane says are secret: sealed ones, and those
	// that hold a database's password. PublicNames are the ones a person said are meant to be public.
	SecretNames []string `json:"secretNames,omitempty"`
	PublicNames []string `json:"publicNames,omitempty"`
}

// CheckVersion is one container of a version: by its name and network on the agent's own server, by its
// address on another.
type CheckVersion struct {
	Container string `json:"container,omitempty"`
	Network   string `json:"network,omitempty"`
	Address   string `json:"address,omitempty"`
}

// CheckPage is a page as people open it. The port may differ between the versions.
type CheckPage struct {
	Scheme  string `json:"scheme"` // what the edge serves the host with
	Host    string `json:"host"`
	Path    string `json:"path"`
	OldPort int    `json:"oldPort"`
	NewPort int    `json:"newPort"`
}

// CheckPagesResult is what the visit saw.
type CheckPagesResult struct {
	Pages []CheckedPage `json:"pages"`
	Leaks []Leak        `json:"leaks,omitempty"`
}

// CheckedPage is one page's answers: HTTP statuses, 0 for none.
type CheckedPage struct {
	Path   string `json:"path"`
	Before int    `json:"before"`
	After  int    `json:"after"`
	MS     int64  `json:"ms"` // how long the new version took
	// Note says in a few words what differs, or why the two could not be compared.
	Note string `json:"note,omitempty"`
	// Broken: it worked before and does not now, however often it was opened.
	Broken bool `json:"broken,omitempty"`
	// Lines are what the new version printed while a broken page was opened, without its secrets.
	Lines []string `json:"lines,omitempty"`
}

// Leak is a secret everybody can read, by the variable that holds it: its value never leaves the agent.
type Leak struct {
	Name string `json:"name"`
	Path string `json:"path"`
	// Before: the same value can be read on the version before too.
	Before bool `json:"before,omitempty"`
}
