// Package model holds the domain types shared by the control plane, the agent and the API.
package model

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/robfig/cron/v3"
)

// ServiceConfig is the per-environment configuration of a service. It is stored as JSON
// in service_instances.config and frozen into every deployment.
type ServiceConfig struct {
	Source     SourceConfig     `json:"source"`
	Build      BuildConfig      `json:"build"`
	Deploy     DeployConfig     `json:"deploy"`
	Networking NetworkingConfig `json:"networking"`
	Backup     BackupConfig     `json:"backup"`
	Database   *DatabaseConfig  `json:"database,omitempty"`
	Bucket     *BucketConfig    `json:"bucket,omitempty"`
}

// BucketConfig is what a bucket service sets on its buckets (ADR 0080).
type BucketConfig struct {
	// CORS lets browsers on any site use the bucket with presigned URLs and signed requests, for
	// apps that upload from the browser. Set on every deploy of the bucket; a bucket without this
	// setting keeps whatever CORS rule it has.
	CORS bool `json:"cors"`
}

// DatabaseConfig is what a database template's service declares about itself (ADR 0027).
type DatabaseConfig struct {
	// Extensions are the PostgreSQL extensions the database must have. Those that load at start
	// are added to its start command; after each deploy Servera creates the ones that are missing.
	Extensions []string `json:"extensions,omitempty"`
	// Pooling runs PgBouncer beside a Postgres database (ADR 0062). It is read as saved: turning it
	// on or off needs no deploy and leaves the database running.
	Pooling *PoolingConfig `json:"pooling,omitempty"`
}

// PoolingConfig is a Postgres database's connection pooler (ADR 0062).
type PoolingConfig struct {
	Enabled bool `json:"enabled"`
	// PoolSize is how many server connections each user and database pair may hold. 0 = 20.
	PoolSize int `json:"poolSize,omitempty"`
}

// PoolOn reports whether the database has a connection pooler.
func (d *DatabaseConfig) PoolOn() bool { return d != nil && d.Pooling != nil && d.Pooling.Enabled }

// PoolSize is the pooler's server connections per user and database pair.
func (d *DatabaseConfig) PoolSize() int {
	if d == nil || d.Pooling == nil || d.Pooling.PoolSize == 0 {
		return 20
	}
	return d.Pooling.PoolSize
}

// Source types.
const (
	SourceRepo  = "repo"  // a Git repository
	SourceImage = "image" // a prebuilt container image
	// SourceCode is a function's files, written in the dashboard or pushed by the CLI, run on a
	// runtime image without a build (ADR 0067).
	SourceCode = "code"
	// SourceHTTP is no code at all: an HTTP request, sent on the service's cron schedule (ADR 0118).
	SourceHTTP = "http"
)

// Function runtimes (ADR 0067).
const (
	RuntimeBun    = "bun"
	RuntimeNode   = "node"
	RuntimePython = "python"
	RuntimeDeno   = "deno"
	RuntimeGo     = "go"
	RuntimePHP    = "php"
)

// Runtimes are the runtimes a function can run on.
var Runtimes = []string{RuntimeBun, RuntimeNode, RuntimePython, RuntimeDeno, RuntimeGo, RuntimePHP}

var (
	bundleRe         = regexp.MustCompile(`^[0-9a-f]{64}$`)
	runtimeVersionRe = regexp.MustCompile(`^[0-9]+(\.[0-9]+){0,2}(-[0-9]+)?$`)
)

type SourceConfig struct {
	Type string `json:"type" enum:"repo,image,code,http,"` // repo | image | code | http; empty: no source yet
	// Repo source.
	Repo       string   `json:"repo,omitempty"`       // https clone URL or owner/name for GitHub
	Branch     string   `json:"branch,omitempty"`     // default: repository default branch
	RootDir    string   `json:"rootDir,omitempty"`    // monorepo subdirectory
	WatchPaths []string `json:"watchPaths,omitempty"` // only deploy when these paths change
	AutoDeploy bool     `json:"autoDeploy"`           // deploy on push
	WaitForCI  bool     `json:"waitForCI,omitempty"`  // a push deploys once the commit's CI passes (ADR 0045)
	// Image source.
	Image string `json:"image,omitempty"`
	// AutoUpdate takes a newer image of the tag by itself, inside its window (ADR 0053). Unset:
	// updates wait for Update.
	AutoUpdate *UpdateWindow `json:"autoUpdate,omitempty"`
	// Code source (a function, ADR 0067): the runtime it runs on, the runtime's version (empty: the
	// newest this release offers), and the hash of its files.
	Runtime        string `json:"runtime,omitempty" enum:"bun,node,python,deno,go,php,"`
	RuntimeVersion string `json:"runtimeVersion,omitempty"`
	Bundle         string `json:"bundle,omitempty" description:"The sha256 of the function's files; GET /services/{serviceID}/code returns them."`
	// Mode, for a function: http (the default) answers requests, worker keeps running. A function
	// with a cron schedule runs once per tick.
	Mode string `json:"mode,omitempty" enum:"http,worker,"`
	// Request is what a source of type http sends on its schedule (ADR 0118).
	Request *RequestConfig `json:"request,omitempty"`
}

// RequestConfig is an HTTP request a cron job sends. Its URL, headers and body may hold ${{KEY}}, one
// of the service's variables.
type RequestConfig struct {
	URL            string   `json:"url" description:"An http or https address. The URL, the headers and the body may hold ${{KEY}}: one of the service's variables."`
	Method         string   `json:"method,omitempty" enum:"GET,POST,PUT,PATCH,DELETE," description:"GET when not set."`
	Headers        []string `json:"headers,omitempty" description:"Each as Name: value."`
	Body           string   `json:"body,omitempty" description:"Sent as application/json when it is JSON and as text/plain otherwise, unless a Content-Type header says what it is."`
	Retries        int      `json:"retries,omitempty" minimum:"0" maximum:"10" description:"How often a request that failed is sent again, after 1 second, then 2, 4 and so on, unless a busy server's Retry-After says when. Once 10 minutes have passed no other is planned, and a Retry-After beyond them is not waited for."`
	TimeoutSeconds int      `json:"timeoutSeconds,omitempty" minimum:"0" maximum:"3600" description:"How long each try may take. 30 when not set."`
}

// RequestMethods are the methods a cron job's request can have.
var RequestMethods = []string{"GET", "POST", "PUT", "PATCH", "DELETE"}

var requestHeaderRe = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+.^_`|~-]+:[ \\t]*[^\\s\\x00][^\\r\\n\\x00]*$")

// IsRequestHeader says whether a header is written as Name: value, in one line.
func IsRequestHeader(h string) bool { return requestHeaderRe.MatchString(h) }

// CheckRequestURL says what keeps a request from being sent to an address.
func CheckRequestURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "" || strings.ContainsFunc(raw, unicode.IsSpace) {
		return errors.New("source.request.url must be an http:// or https:// address")
	}
	return nil
}

// requestRefRe is a ${{NAME}} in a request, whatever is written in it.
var requestRefRe = regexp.MustCompile(`\$\{\{[^{}]*\}\}`)

func (r *RequestConfig) validate() (errs []error) {
	if r == nil || r.URL == "" {
		return []error{errors.New("source.request.url is required")}
	}
	if !strings.Contains(r.URL, "${{") {
		if err := CheckRequestURL(r.URL); err != nil {
			errs = append(errs, err)
		}
	} else if strings.ContainsFunc(requestRefRe.ReplaceAllString(r.URL, ""), unicode.IsSpace) {
		// The rest is known when its variables are, and would then be blamed on them.
		errs = append(errs, errors.New("source.request.url has a space or a line break in it: a URL has none"))
	}
	if r.Method != "" && !slices.Contains(RequestMethods, r.Method) {
		errs = append(errs, fmt.Errorf("source.request.method must be one of %s", strings.Join(RequestMethods, ", ")))
	}
	size := len(r.URL) + len(r.Body)
	for _, h := range r.Headers {
		size += len(h)
		if !IsRequestHeader(h) {
			errs = append(errs, fmt.Errorf("source.request.headers: %q must be written as Name: value", h))
		}
	}
	// All of it goes to the job as one argument, which Linux limits to 128 KiB. What the variables add is
	// known when it is deployed.
	if size > 64<<10 {
		errs = append(errs, errors.New("source.request: the URL, the headers and the body may be 64 KiB together"))
	}
	if strings.ContainsRune(r.URL+r.Body, 0) {
		errs = append(errs, errors.New("source.request must not contain a null character"))
	}
	if r.Retries < 0 || r.Retries > 10 {
		errs = append(errs, errors.New("source.request.retries must be between 0 and 10"))
	}
	if r.TimeoutSeconds < 0 || r.TimeoutSeconds > 3600 {
		errs = append(errs, errors.New("source.request.timeoutSeconds must be between 1 and 3600"))
	}
	return errs
}

// DropFormer clears what a source of another type left behind. Settings are often changed by a merge patch,
// which keeps what it does not name: an image beside a request, or a request's headers beside an image. RootDir
// stays, as a directory deployed over any source is built from it.
func (s *SourceConfig) DropFormer() {
	// The window belongs to the image: the next one does not update by itself because the last one did.
	if s.Type != SourceImage {
		s.AutoUpdate = nil
	}
	if s.Type != SourceHTTP {
		s.Request = nil
		return
	}
	s.Image, s.Repo, s.Branch, s.WatchPaths, s.AutoDeploy, s.WaitForCI = "", "", "", nil, false, false
}

// FromRepo reports whether the source follows a repository: a repository's own build, or a
// function whose files are a folder of one (ADR 0067).
func (s SourceConfig) FromRepo() bool {
	return s.Type == SourceRepo || s.Type == SourceCode && s.Repo != ""
}

// Function modes (ADR 0067).
const (
	FunctionModeHTTP   = "http"
	FunctionModeWorker = "worker"
)

// UpdateWindow is when an image update may be applied by itself: on the days listed (none: every
// day), from StartHour to EndHour, in UTC. A window whose end is not after its start runs past
// midnight into the next day; start equal to end is the whole day.
type UpdateWindow struct {
	Days      []int `json:"days,omitempty" description:"0 is Sunday, 6 Saturday; empty is every day."`
	StartHour int   `json:"startHour" minimum:"0" maximum:"23"`
	EndHour   int   `json:"endHour" minimum:"0" maximum:"23"`
}

// Validate says what is wrong with a window that is none.
func (w UpdateWindow) Validate() error {
	if w.StartHour < 0 || w.StartHour > 23 || w.EndHour < 0 || w.EndHour > 23 {
		return errors.New("hours are 0 to 23, in UTC")
	}
	seen := map[int]bool{}
	for _, d := range w.Days {
		if d < 0 || d > 6 || seen[d] {
			return errors.New("each day once, 0 (Sunday) to 6 (Saturday)")
		}
		seen[d] = true
	}
	return nil
}

// Contains says whether t falls inside the window. Past midnight, the day is the one it began on.
func (w UpdateWindow) Contains(t time.Time) bool {
	t = t.UTC()
	h := t.Hour()
	day := int(t.Weekday())
	switch {
	case w.StartHour == w.EndHour:
	case w.StartHour < w.EndHour:
		if h < w.StartHour || h >= w.EndHour {
			return false
		}
	default: // past midnight
		if h < w.StartHour && h >= w.EndHour {
			return false
		}
		if h < w.EndHour {
			day = (day + 6) % 7 // it began the day before
		}
	}
	return len(w.Days) == 0 || slices.Contains(w.Days, day)
}

// Builders.
const (
	BuilderRailpack   = "railpack"
	BuilderDockerfile = "dockerfile"
	// BuilderStatic serves a directory of files with Caddy, without a build step (ADR 0048).
	BuilderStatic = "static"
)

type BuildConfig struct {
	Builder        string `json:"builder,omitempty" enum:"railpack,dockerfile,static,"` // railpack (default) | dockerfile | static
	DockerfilePath string `json:"dockerfilePath,omitempty"`
	BuildCommand   string `json:"buildCommand,omitempty"`
	// StaticDir is the directory the static builder serves, relative to the root directory
	// (default: public if the source has one, otherwise the root directory). See ValidStaticDir.
	StaticDir string `json:"staticDir,omitempty"`
	// SPAFallback makes the static builder answer paths with no file with index.html.
	SPAFallback bool `json:"spaFallback,omitempty"`
	// BuildServer builds a repository or an upload on a build server instead of the server the
	// service runs on (ADR 0120).
	BuildServer bool `json:"buildServer,omitempty"`
}

// Restart policies, matching Docker's.
const (
	RestartAlways    = "always"
	RestartOnFailure = "on-failure"
	RestartNever     = "never"
)

type DeployConfig struct {
	StartCommand string `json:"startCommand,omitempty"`
	// StartArgs, instead of StartCommand, are a program and its arguments that run without a shell, as
	// Docker runs a command written as a list: an image need not have one. A start command wins, so
	// one that is typed later replaces them.
	StartArgs []string `json:"startArgs,omitempty" description:"A program and its arguments, run without a shell. Used while startCommand is empty. ${{NAME}} in one is the service's own variable. Saving settings without it leaves it as it is; an empty list removes it."`
	// User runs the container as this user instead of the image's own: name or UID, with an
	// optional :group (ADR 0081).
	User string `json:"user,omitempty"`
	// WorkingDir is the directory the container starts in instead of the image's own (ADR 0081).
	WorkingDir string `json:"workingDir,omitempty"`
	// ShmSizeMB is the size of /dev/shm, for browsers and other programs that share memory
	// between processes. Unset: Docker's 64 MB (ADR 0081).
	ShmSizeMB          int    `json:"shmSizeMB,omitempty" minimum:"0" maximum:"16384"`
	PreDeployCommand   string `json:"preDeployCommand,omitempty"`
	HealthcheckPath    string `json:"healthcheckPath,omitempty"`
	HealthcheckTimeout int    `json:"healthcheckTimeout,omitempty" minimum:"0" maximum:"86400"` // seconds, default 300
	// HealthcheckCommand, instead of a path: a one-line command run in the container, exit 0 is
	// healthy (ADR 0052).
	HealthcheckCommand string `json:"healthcheckCommand,omitempty"`
	// Liveness keeps checking after deploy and restarts a replica that stops answering, as the
	// restart policy allows (ADR 0052). It needs a health check path or command.
	Liveness      bool      `json:"liveness,omitempty"`
	RestartPolicy string    `json:"restartPolicy,omitempty" enum:"always,on-failure,never,"` // default on-failure
	MaxRestarts   int       `json:"maxRestarts,omitempty"`                                   // for on-failure, default 10
	Replicas      int       `json:"replicas,omitempty"`                                      // default 1
	CronSchedule  string    `json:"cronSchedule,omitempty"`                                  // run as a cron job instead of a long-running service
	Resources     Resources `json:"resources"`
	// DrainSeconds (draining) is how long a stopping replica has between SIGTERM and SIGKILL to
	// finish what it is doing: default 10, at least 10.
	DrainSeconds int `json:"drainSeconds,omitempty"`
	// OverlapSeconds is how long the previous deployment keeps running after the new one is live and
	// has its traffic, for requests it is still answering. Unset: the draining time, as before the
	// two were separate (ADR 0060).
	OverlapSeconds *int `json:"overlapSeconds,omitempty" minimum:"0" maximum:"3600"`
	// PageCheck opens the pages people open on a new version before it goes live, and does not switch
	// when one of them is broken (ADR 0105). Unset is on.
	PageCheck *bool `json:"pageCheck,omitempty" description:"Whether Servera opens the service's most visited pages on a new version before it goes live. On unless it is false. Saving settings without it leaves it as it is."`
	// Scale, for a function that answers requests (ADR 0067): its instances follow its requests,
	// from none while nobody calls it. Unset: it runs like any service, always on.
	Scale *ScaleConfig `json:"scale,omitempty"`
}

// ScaleConfig is how a serverless function's instances follow its requests (ADR 0067).
type ScaleConfig struct {
	MinInstances int `json:"minInstances" minimum:"0" maximum:"10" description:"Instances kept running even without requests: 0 lets it stop."`
	MaxInstances int `json:"maxInstances,omitempty" minimum:"1" maximum:"10" description:"0 = 3."`
	Concurrency  int `json:"concurrency,omitempty" minimum:"1" maximum:"1000" description:"Requests one instance takes at once before another starts. 0 = 50."`
	// PauseAfterSeconds and StopAfterSeconds: without a request this long, an instance is paused
	// (it keeps its memory and resumes at once), then stopped. 0 = 60 and 900; -1 never pauses.
	PauseAfterSeconds int `json:"pauseAfterSeconds,omitempty" minimum:"-1" maximum:"86400"`
	StopAfterSeconds  int `json:"stopAfterSeconds,omitempty" minimum:"0" maximum:"604800"`
	TimeoutSeconds    int `json:"timeoutSeconds,omitempty" minimum:"0" maximum:"900" description:"How long one request may take. 0 = 60."`
}

// Defaults fills a scale's unset values.
func (s ScaleConfig) Defaults() ScaleConfig {
	if s.MaxInstances <= 0 {
		s.MaxInstances = 3
	}
	if s.MaxInstances < s.MinInstances {
		s.MaxInstances = s.MinInstances
	}
	if s.Concurrency <= 0 {
		s.Concurrency = 50
	}
	if s.PauseAfterSeconds == 0 {
		s.PauseAfterSeconds = 60
	}
	if s.StopAfterSeconds == 0 {
		s.StopAfterSeconds = 900
	}
	if s.TimeoutSeconds <= 0 {
		s.TimeoutSeconds = 60
	}
	return s
}

// Args are the arguments a container starts with, without a shell; none when a start command or the
// image's own runs.
func (d DeployConfig) Args() []string {
	if d.StartCommand != "" {
		return nil
	}
	return d.StartArgs
}

// ChecksPages reports whether new versions are opened before they go live (ADR 0105): they are, unless
// that is turned off.
func (d DeployConfig) ChecksPages() bool { return d.PageCheck == nil || *d.PageCheck }

// Overlap is how long the previous deployment keeps running once the new one is live.
func (d DeployConfig) Overlap() int {
	if d.OverlapSeconds != nil {
		return *d.OverlapSeconds
	}
	if d.DrainSeconds == 0 {
		return 10
	}
	return d.DrainSeconds
}

type Resources struct {
	CPUs     float64 `json:"cpus,omitempty"`     // 0 = unlimited
	MemoryMB int     `json:"memoryMB,omitempty"` // 0 = unlimited
}

type NetworkingConfig struct {
	// Port the service listens on. If zero, the PORT variable is injected and used.
	Port int `json:"port,omitempty"`
	// Aliases are extra private hostnames the service answers to, besides its slug: each one
	// resolves as itself, <alias>.servera.internal and <alias>.railway.internal. The Railway
	// importer sets the service's Railway private name here when it differs from the slug, so
	// apps that call it by that name keep working.
	Aliases []string `json:"aliases,omitempty"`
}

var aliasRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// userRe is a user and an optional group, each a name or a numeric ID, as Docker's --user takes.
var userRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,31}(:[A-Za-z0-9_][A-Za-z0-9_.-]{0,31})?$`)

// MaxRetentionDays is the longest that scheduled backups are kept: ten years.
const MaxRetentionDays = 3650

type BackupConfig struct {
	Schedule      string `json:"schedule,omitempty"` // cron expression; empty = no scheduled backups
	RetentionDays int    `json:"retentionDays,omitempty" minimum:"0" maximum:"3650" description:"Days scheduled backups are kept. 0 = 14."`
	// DrillIntervalDays: how often the latest backup is restored into a throwaway database
	// to prove it works. 0 = every 7 days, -1 = never.
	DrillIntervalDays int `json:"drillIntervalDays,omitempty"`
	// Pause freezes an app while its volume is backed up, so every file is copied whole (ADR 0035).
	Pause bool `json:"pause,omitempty"`
	// PITR turns a Postgres database's point-in-time recovery on or off (ADR 0047); unset is on.
	// Preview environments start with it off.
	PITR *bool `json:"pitr,omitempty"`
	// PITRDays is how far back point-in-time recovery reaches. 0 = 7 days.
	PITRDays int `json:"pitrDays,omitempty"`
}

// PITROn reports whether point-in-time recovery is on (ADR 0047): it is unless turned off.
func (b BackupConfig) PITROn() bool { return b.PITR == nil || *b.PITR }

// Weakens reports whether going from c to next leaves less to recover from: scheduled backups off or
// on another schedule, kept for a shorter time, a shorter or no point-in-time window, or restores no
// longer tested as often. Turning things on, or keeping more, does not weaken anything.
func (c ServiceConfig) Weakens(next ServiceConfig) bool {
	a, b := c.Defaults().Backup, next.Defaults().Backup
	tested := func(days int) int { // -1 is never
		if days < 0 {
			return 1 << 30
		}
		return days
	}
	return a.Schedule != "" && b.Schedule != a.Schedule ||
		b.RetentionDays < a.RetentionDays ||
		a.PITROn() && !b.PITROn() ||
		b.PITRDays < a.PITRDays ||
		tested(b.DrillIntervalDays) > tested(a.DrillIntervalDays)
}

// Defaults returns the config with defaults filled in. It never mutates c.
//
// An empty builder is left empty on purpose: it means "automatic", and the agent picks the
// Dockerfile when the source has one at its root (as Railway does) and Railpack otherwise.
func (c ServiceConfig) Defaults() ServiceConfig {
	if c.Deploy.RestartPolicy == "" {
		c.Deploy.RestartPolicy = RestartOnFailure
	}
	if c.Deploy.MaxRestarts == 0 {
		c.Deploy.MaxRestarts = 10
	}
	if c.Deploy.Replicas == 0 {
		c.Deploy.Replicas = 1
	}
	if c.Deploy.HealthcheckTimeout == 0 {
		c.Deploy.HealthcheckTimeout = 300
	}
	if c.Deploy.DrainSeconds == 0 {
		c.Deploy.DrainSeconds = 10
	}
	if c.Backup.DrillIntervalDays == 0 {
		c.Backup.DrillIntervalDays = 7
	}
	if c.Backup.PITRDays == 0 {
		c.Backup.PITRDays = 7
	}
	if c.Backup.RetentionDays == 0 {
		c.Backup.RetentionDays = 14
	}
	return c
}

var (
	imageRe  = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._/:@-]*$`)
	branchRe = regexp.MustCompile(`^[a-zA-Z0-9._/-]+$`)
)

// staticDirRe is what a folder to serve may be made of. Railpack writes the folder into its
// Caddyfile unquoted (`root * <dir>`), so whitespace, braces, quotes, # and control characters
// could add directives or cut the line; only letters, digits and . _ - @ + ~ / are allowed.
var staticDirRe = regexp.MustCompile(`^[\p{L}\p{N}._@+~/-]*$`)

// ValidStaticDir checks the static builder's folder: empty, or a relative path inside the root
// directory made only of safe characters. The agent checks it again before a build.
func ValidStaticDir(dir string) error {
	if !staticDirRe.MatchString(dir) {
		return errors.New("use only letters, digits and . _ - @ + ~ / in the folder to serve")
	}
	if strings.HasPrefix(dir, "/") || dir == ".." || strings.HasPrefix(dir, "../") || strings.Contains(dir, "/../") || strings.HasSuffix(dir, "/..") {
		return errors.New("the folder to serve must be inside the root directory")
	}
	return nil
}

// Validate checks a config for errors a user can fix.
var extensionName = regexp.MustCompile(`^[a-z0-9_-]{1,63}$`)

func (c ServiceConfig) Validate() error {
	var errs []error
	if c.Database != nil {
		for _, e := range c.Database.Extensions {
			if !extensionName.MatchString(e) {
				errs = append(errs, fmt.Errorf("database.extensions: %q is not an extension name", e))
			}
		}
		if p := c.Database.Pooling; p != nil && (p.PoolSize < 0 || p.PoolSize > 1000) {
			errs = append(errs, errors.New("database.pooling.poolSize must be between 1 and 1000"))
		}
	}
	// Any source may build from a directory of what it brings: a repository, or an upload (ADR 0083).
	if strings.Contains(c.Source.RootDir, "..") {
		errs = append(errs, errors.New("source.rootDir must not contain .."))
	}
	switch c.Source.Type {
	case SourceRepo:
		if c.Source.Repo == "" {
			errs = append(errs, errors.New("source.repo is required"))
		} else if _, err := NormalizeRepoURL(c.Source.Repo); err != nil {
			errs = append(errs, err)
		}
		if c.Source.Branch != "" && !branchRe.MatchString(c.Source.Branch) {
			errs = append(errs, errors.New("source.branch contains invalid characters"))
		}
	case SourceImage:
		if !imageRe.MatchString(c.Source.Image) {
			errs = append(errs, errors.New("source.image is not a valid image reference"))
		} else if ImageByID(c.Source.Image) {
			errs = append(errs, ErrImageByID)
		}
	case SourceCode:
		if !slices.Contains(Runtimes, c.Source.Runtime) {
			errs = append(errs, fmt.Errorf("source.runtime must be one of %s", strings.Join(Runtimes, ", ")))
		}
		if c.Source.RuntimeVersion != "" && !runtimeVersionRe.MatchString(c.Source.RuntimeVersion) {
			errs = append(errs, errors.New("source.runtimeVersion is not a version"))
		}
		if c.Source.Bundle != "" && !bundleRe.MatchString(c.Source.Bundle) {
			errs = append(errs, errors.New("source.bundle is not a sha256"))
		}
		if c.Source.Repo != "" {
			// Its files are a folder of a repository (ADR 0067).
			if _, err := NormalizeRepoURL(c.Source.Repo); err != nil {
				errs = append(errs, err)
			}
			if c.Source.Branch != "" && !branchRe.MatchString(c.Source.Branch) {
				errs = append(errs, errors.New("source.branch contains invalid characters"))
			}
			if strings.Contains(c.Source.RootDir, "..") {
				errs = append(errs, errors.New("source.rootDir must not contain .."))
			}
		}
		if c.Source.Mode != "" && c.Source.Mode != FunctionModeHTTP && c.Source.Mode != FunctionModeWorker {
			errs = append(errs, errors.New("source.mode must be http or worker"))
		}
		if sc := c.Deploy.Scale; sc != nil {
			switch {
			case sc.MinInstances < 0 || sc.MinInstances > 10 || sc.MaxInstances < 0 || sc.MaxInstances > 10:
				errs = append(errs, errors.New("deploy.scale: instances are between 0 and 10"))
			case sc.MaxInstances > 0 && sc.MaxInstances < sc.MinInstances:
				errs = append(errs, errors.New("deploy.scale.maxInstances is below minInstances"))
			case sc.Concurrency < 0 || sc.Concurrency > 1000 || sc.TimeoutSeconds < 0 || sc.TimeoutSeconds > 900 ||
				sc.PauseAfterSeconds < -1 || sc.PauseAfterSeconds > 86400 || sc.StopAfterSeconds < 0 || sc.StopAfterSeconds > 604800:
				errs = append(errs, errors.New("deploy.scale has a value out of range"))
			}
		}
	case SourceHTTP:
		errs = append(errs, c.Source.Request.validate()...)
		if c.Deploy.CronSchedule == "" {
			errs = append(errs, errors.New("deploy.cronSchedule is required: a request is sent on a schedule"))
		}
	case "":
		// A service without a source yet (e.g. created empty) is valid but cannot deploy.
	default:
		errs = append(errs, fmt.Errorf("source.type %q is not supported", c.Source.Type))
	}
	switch c.Build.Builder {
	case "", BuilderRailpack, BuilderDockerfile, BuilderStatic:
	default:
		errs = append(errs, fmt.Errorf("build.builder %q is not supported", c.Build.Builder))
	}
	if err := ValidStaticDir(c.Build.StaticDir); err != nil {
		errs = append(errs, fmt.Errorf("build.staticDir: %w", err))
	}
	if strings.Contains(c.Build.DockerfilePath, "..") {
		errs = append(errs, errors.New("build.dockerfilePath must not contain .."))
	}
	switch c.Deploy.RestartPolicy {
	case "", RestartAlways, RestartOnFailure, RestartNever:
	default:
		errs = append(errs, fmt.Errorf("deploy.restartPolicy %q is not supported", c.Deploy.RestartPolicy))
	}
	if c.Deploy.Replicas < 0 || c.Deploy.Replicas > 50 {
		errs = append(errs, errors.New("deploy.replicas must be between 1 and 50"))
	}
	if o := c.Deploy.OverlapSeconds; o != nil && (*o < 0 || *o > 3600) {
		errs = append(errs, errors.New("deploy.overlapSeconds must be between 0 and 3600"))
	}
	if c.Deploy.DrainSeconds < 0 || c.Deploy.DrainSeconds > 3600 {
		errs = append(errs, errors.New("deploy.drainSeconds must be between 0 and 3600"))
	}
	if a := c.Deploy.StartArgs; len(a) > 0 && (a[0] == "" || strings.Contains(strings.Join(a, ""), "\x00")) {
		errs = append(errs, errors.New("deploy.startArgs must begin with a program, and no argument can hold a NUL character"))
	}
	if u := c.Deploy.User; u != "" && !userRe.MatchString(u) {
		errs = append(errs, fmt.Errorf("deploy.user %q is not a user name or UID, with an optional :group", u))
	}
	if d := c.Deploy.WorkingDir; d != "" && (!strings.HasPrefix(d, "/") || len(d) > 255 || strings.ContainsAny(d, "\x00\r\n")) {
		errs = append(errs, errors.New("deploy.workingDir must be an absolute path of at most 255 characters"))
	}
	if c.Deploy.ShmSizeMB < 0 || c.Deploy.ShmSizeMB > 16384 {
		errs = append(errs, errors.New("deploy.shmSizeMB must be between 0 and 16384"))
	}
	if len(c.Networking.Aliases) > 10 {
		errs = append(errs, errors.New("networking.aliases: at most 10"))
	}
	for _, a := range c.Networking.Aliases {
		if !aliasRe.MatchString(a) {
			errs = append(errs, fmt.Errorf("networking.aliases: %q is not a lowercase DNS label", a))
		}
	}
	if c.Deploy.HealthcheckPath != "" && !strings.HasPrefix(c.Deploy.HealthcheckPath, "/") {
		errs = append(errs, errors.New("deploy.healthcheckPath must start with /"))
	}
	if c.Deploy.HealthcheckTimeout < 0 || c.Deploy.HealthcheckTimeout > 86400 {
		errs = append(errs, errors.New("deploy.healthcheckTimeout must be between 1 and 86400"))
	}
	if c.Deploy.HealthcheckPath != "" && c.Deploy.HealthcheckCommand != "" {
		errs = append(errs, errors.New("deploy: use a health check path or a health check command, not both"))
	}
	if strings.ContainsAny(c.Deploy.HealthcheckCommand, "\r\n") || len(c.Deploy.HealthcheckCommand) > 1000 {
		errs = append(errs, errors.New("deploy.healthcheckCommand must be one line of at most 1000 characters"))
	}
	if w := c.Source.AutoUpdate; w != nil {
		if err := w.Validate(); err != nil {
			errs = append(errs, fmt.Errorf("source.autoUpdate: %w", err))
		}
	}
	if c.Deploy.Liveness && c.Deploy.HealthcheckPath == "" && c.Deploy.HealthcheckCommand == "" {
		errs = append(errs, errors.New("deploy.liveness needs a health check path or command to keep checking"))
	}
	if c.Deploy.CronSchedule != "" {
		if _, err := cron.ParseStandard(c.Deploy.CronSchedule); err != nil {
			errs = append(errs, fmt.Errorf("deploy.cronSchedule: %w", err))
		}
	}
	if c.Backup.Schedule != "" {
		if _, err := cron.ParseStandard(c.Backup.Schedule); err != nil {
			errs = append(errs, fmt.Errorf("backup.schedule: %w", err))
		}
	}
	if c.Networking.Port < 0 || c.Networking.Port > 65535 {
		errs = append(errs, errors.New("networking.port must be between 1 and 65535"))
	}
	if c.Deploy.Resources.CPUs < 0 || c.Deploy.Resources.MemoryMB < 0 {
		errs = append(errs, errors.New("deploy.resources must not be negative"))
	}
	if c.Backup.RetentionDays < 0 || c.Backup.RetentionDays > MaxRetentionDays {
		errs = append(errs, fmt.Errorf("backup.retentionDays must be between 1 and %d", MaxRetentionDays))
	}
	if c.Backup.PITRDays < 0 || c.Backup.PITRDays > 30 {
		errs = append(errs, errors.New("backup.pitrDays must be between 1 and 30"))
	}
	if c.Backup.DrillIntervalDays < -1 || c.Backup.DrillIntervalDays > 365 {
		errs = append(errs, errors.New("backup.drillIntervalDays must be -1 (off), 0 (default, 7) or 1-365"))
	}
	return errors.Join(errs...)
}

var ghShortRe = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

// NormalizeRepoURL accepts "owner/name", "github.com/owner/name" or an https URL and
// returns an https clone URL. Only https is accepted so credentials are never sent in clear.
func NormalizeRepoURL(repo string) (string, error) {
	r := strings.TrimSpace(repo)
	r = strings.TrimSuffix(r, "/")
	switch {
	case ghShortRe.MatchString(r):
		return "https://github.com/" + strings.TrimSuffix(r, ".git") + ".git", nil
	case strings.HasPrefix(r, "github.com/"):
		return "https://" + strings.TrimSuffix(r, ".git") + ".git", nil
	case strings.HasPrefix(r, "https://"), strings.HasPrefix(r, "http://"):
		u, err := url.Parse(r)
		if err != nil || u.Host == "" {
			return "", fmt.Errorf("source.repo %q is not a valid URL", repo)
		}
		if u.User != nil {
			return "", fmt.Errorf("source.repo must not contain credentials: connect its Git server in Settings → Sources instead")
		}
		if u.Scheme == "http" && !PrivateGitHost(u.Hostname()) {
			return "", fmt.Errorf("source.repo %q: plain http:// is only for a Git server on a private network; use https://", repo)
		}
		return r, nil
	}
	return "", fmt.Errorf("source.repo %q must be owner/name or an https URL", repo)
}

// PrivateGitHost reports whether a Git server's host is on a private network, the only place a
// repository may be reached over plain HTTP (ADR 0044): a private, loopback or link-local address,
// a single-label name, or a name under a suffix reserved for local use.
func PrivateGitHost(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(strings.Trim(host, "[]"), "."))
	if host == "" {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()
	}
	if host == "localhost" || !strings.Contains(host, ".") {
		return true
	}
	for _, suffix := range []string{".lan", ".local", ".home.arpa", ".internal", ".localhost"} {
		if strings.HasSuffix(host, suffix) {
			return true
		}
	}
	return false
}

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

// Slugify turns a display name into a DNS-safe label (max 48 chars).
// latinFold spells common accented Latin letters in plain ASCII, so "Kültür" becomes
// "kultur" rather than "k-lt-r".
var latinFold = strings.NewReplacer(
	"ç", "c", "ğ", "g", "ı", "i", "ö", "o", "ş", "s", "ü", "u", "â", "a", "î", "i", "û", "u",
	"á", "a", "à", "a", "ä", "a", "ã", "a", "å", "a", "é", "e", "è", "e", "ê", "e", "ë", "e",
	"í", "i", "ì", "i", "ï", "i", "ó", "o", "ò", "o", "ô", "o", "õ", "o", "ø", "o", "ú", "u",
	"ù", "u", "ñ", "n", "ß", "ss", "æ", "ae", "œ", "oe", "ý", "y", "ÿ", "y", "ł", "l", "ž", "z",
	"š", "s", "č", "c", "ř", "r", "ď", "d", "ť", "t", "ň", "n", "ę", "e", "ą", "a", "ś", "s",
	"ź", "z", "ż", "z", "ć", "c", "ń", "n",
)

// Slugify makes a name one for the private network, never one Servera itself uses (ReservedName).
func Slugify(name string) string {
	// Lower-case first: "İ" lower-cases to "i̇", whose dot then becomes a hyphen; map it directly.
	lower := strings.ToLower(strings.ReplaceAll(name, "İ", "i"))
	s := slugRe.ReplaceAllString(latinFold.Replace(lower), "-")
	s = strings.Trim(s, "-")
	if len(s) > 48 {
		s = strings.Trim(s[:48], "-")
	}
	if s == "" {
		s = "service"
	}
	if ReservedName(s) {
		s += "-app"
	}
	return s
}
