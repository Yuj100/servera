package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/catalog"
	"github.com/servera-build/servera/internal/compose"
	"github.com/servera-build/servera/internal/extfile"
	"github.com/servera-build/servera/internal/words"
)

// What a person is asked before an extension is installed or updated (ADR 0129): the file and the image as
// they are now, and a hash over all of it, which installing sends back. The server makes the page again
// then, so what was agreed to is what runs.

// ExtensionPreview is the page a person agrees to.
type ExtensionPreview struct {
	Consent   string             `json:"consent" description:"Stands for all that is on this page. Installing and updating send it back."`
	Name      string             `json:"name"`
	About     string             `json:"about"`
	Version   string             `json:"version"`
	Standing  ExtensionStanding  `json:"standing"`
	Image     string             `json:"image" description:"With its digest."`
	Grants    []ExtensionGrant   `json:"grants" nullable:"false"`
	Projects  bool               `json:"projects" description:"Its permissions hold for projects, which are chosen at installing."`
	Settings  []ExtensionSetting `json:"settings" nullable:"false"`
	Links     []string           `json:"links" nullable:"false" description:"Hosts its pages may lead to."`
	Public    bool               `json:"public" description:"It gets an address that everybody reaches."`
	Variables []string           `json:"variables" nullable:"false" description:"The names of the variables it may add to services."`
	Notes     []string           `json:"notes" nullable:"false" description:"What else is good to know, one sentence each."`
	// BuildServers is what a new installation begins with, or what an installed one has.
	BuildServers *ExtensionBuildServers `json:"buildServers,omitempty" description:"Only where it adds build servers: how many, which a person may change at installing and later."`
	Changes      []ExtensionChange      `json:"changes,omitempty" description:"For an update: what is different from the version that is installed."`
}

// ExtensionChange is one difference; an empty side is nothing.
type ExtensionChange struct {
	What string `json:"what"`
	From string `json:"from"`
	To   string `json:"to"`
}

// ---- where a file is ---------------------------------------------------------------------------

// extensionAddress is what the address of a file says.
type extensionAddress struct {
	url    string
	from   string // whose it is: github.com/owner/repository, or the host and path
	file   string // the same file in whatever version
	commit bool   // it names a commit, whose file never changes
	forks  bool   // it may name a commit, and GitHub shows those of forks under the repository's name
}

var (
	githubFile = regexp.MustCompile(`^(?:github\.com/([\w.-]+)/([\w.-]+)/blob|raw\.githubusercontent\.com/([\w.-]+)/([\w.-]+))/((?:refs/(?:heads|tags)/)?[^/]+)/(.+)$`)
	commitName = regexp.MustCompile(`^[0-9a-f]{40}$`)
	likeCommit = regexp.MustCompile(`^[0-9a-fA-F]{4,40}$`) // GitHub takes the first letters of one too
	plainHost  = regexp.MustCompile(`^[a-z0-9.-]+(:[0-9]+)?$`)
)

// addressOfExtension reads an address and writes it in one way, so that whose file it is can be said.
func addressOfExtension(raw string) (extensionAddress, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return extensionAddress{}, validationError{errors.New("give the https:// address of the extension's Compose file")}
	}
	// The address is kept and shown, and what stands behind a ? is often a key to the file.
	if u.RawQuery != "" || u.Fragment != "" {
		return extensionAddress{}, validationError{errors.New("the address must end with the file's name, without a ? or a #")}
	}
	host, path := strings.TrimSuffix(strings.ToLower(u.Host), ":443"), strings.Trim(u.Path, "/")
	odd := func(part string) bool { return part == "" || part == "." || part == ".." }
	if !plainHost.MatchString(host) || !extfile.Plain(path) || strings.Contains(path, `\`) || strings.Count(path, "/") != strings.Count(strings.Trim(u.EscapedPath(), "/"), "/") ||
		path != "" && slices.ContainsFunc(strings.Split(path, "/"), odd) {
		return extensionAddress{}, validationError{errors.New("the address is written in a way that hides where it leads: open the file, and copy its address")}
	}
	at := host + "/" + path
	clean := "https://" + host + (&url.URL{Path: "/" + path}).EscapedPath()
	if host != "github.com" && host != "raw.githubusercontent.com" {
		return extensionAddress{url: clean, from: strings.TrimSuffix(at, "/"), file: strings.TrimSuffix(at, "/")}, nil
	}
	m := githubFile.FindStringSubmatch(at)
	// refs/pull/ is what anybody proposes to a repository, and not its owner's.
	if m == nil || m[5] == "refs" || m[5] == "pull" {
		return extensionAddress{}, validationError{errors.New("open the Compose file on GitHub, in a branch, a tag or a commit, and give the address of that page")}
	}
	repo := "github.com/" + m[1] + m[3] + "/" + m[2] + m[4]
	return extensionAddress{url: clean, from: repo, file: strings.ToLower(repo) + "/" + m[6], commit: commitName.MatchString(m[5]), forks: likeCommit.MatchString(m[5])}, nil
}

// extensionOrigin is whose an installed extension is, as the address says it where that is all there is.
func extensionOrigin(source string) string {
	a, err := addressOfExtension(source)
	if err != nil {
		return strings.TrimPrefix(source, "https://")
	}
	return a.from
}

// ---- the reviewed ones -------------------------------------------------------------------------

// reviewedExtension is the catalog's entry for a file, whatever version of it an address names.
func (s *Server) reviewedExtension(source string) *catalog.Extension {
	a, err := addressOfExtension(source)
	if err != nil {
		return nil
	}
	for i, c := range s.reviewed {
		if at, err := addressOfExtension(c.Source); err == nil && at.file == a.file {
			return &s.reviewed[i]
		}
	}
	return nil
}

// isReviewed says whether somebody read exactly this: the file at this commit, these bytes and this image.
func (s *Server) isReviewed(a extensionAddress, content, image string) bool {
	c := s.reviewedExtension(a.url)
	return c != nil && a.commit && a.url == c.Source && c.SHA256 == fileHash(content) && c.Image == image
}

func fileHash(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

// ---- the offer ---------------------------------------------------------------------------------

// extensionOffer is a file with everything looked up that running it needs.
type extensionOffer struct {
	address extensionAddress
	content string
	file    *extfile.File
	version extensionVersion
	preview ExtensionPreview
}

// extensionVersion is one version of an extension as it was agreed to: what Go Back needs of the one
// before. No setting's value is in it.
type extensionVersion struct {
	Name          string   `json:"name"`
	About         string   `json:"about"`
	Version       string   `json:"version"`
	Contract      int      `json:"contract"`
	Level         int      `json:"level"`
	Permissions   []string `json:"permissions"`
	Links         []string `json:"links"`
	VariableNames []string `json:"variableNames"`
	PublicPort    *int     `json:"publicPort"`
	Source        string   `json:"source"`
	Reviewed      bool     `json:"reviewed"`
	Compose       string   `json:"compose"`
	Image         string   `json:"image"`
	Consent       string   `json:"consent"`
	// StartCommand is the file's command with the image's entrypoint before it, and StartArgs the same where the
	// file writes it as a list (ADR 0132).
	StartCommand string   `json:"startCommand,omitempty"`
	StartArgs    []string `json:"startArgs,omitempty"`
}

// offerExtension reads a file from its address and looks up its image. now is the extension that would be
// updated, nil at installing.
func (s *Server) offerExtension(ctx context.Context, source string, now *extension) (*extensionOffer, error) {
	a, err := addressOfExtension(source)
	if err != nil {
		return nil, err
	}
	// Each server that is asked can take its time, and one can lead to the next.
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	content, led, err := s.fetchComposeFrom(ctx, a.url)
	if err != nil {
		return nil, err
	}
	if led != "" {
		return nil, validationError{fmt.Errorf("the address leads on to %s, which is somebody else's perhaps: give the address of the file itself", led)}
	}
	o, err := readOffer(ctx, content)
	if err != nil {
		return nil, err
	}
	if err := s.takesBuildServers(o.version.Permissions); err != nil {
		return nil, err
	}
	o.address, o.version.Source = a, a.url
	if err := s.findImage(ctx, o); err != nil {
		return nil, err
	}
	o.version.Reviewed = s.isReviewed(a, content, o.version.Image)
	if _, err := s.extensionService(uuid.Nil, o.file, o.version); err != nil {
		return nil, err // said now, and not when somebody has agreed
	}
	s.describeOffer(o, now)
	if a.forks && !o.version.Reviewed {
		// Whoever forks a repository can show a commit of theirs under its name.
		o.preview.Notes = append(o.preview.Notes, "The address names a single commit. GitHub also shows commits of forks there, so it may be by somebody else than "+a.from+".")
	}
	if now != nil {
		if err := s.compareOffer(ctx, o, now); err != nil {
			return nil, err
		}
	}
	o.agree(now)
	return o, nil
}

// offerFile is offerExtension for a file at hand, which can only be looked at: nothing is fetched for it.
func (s *Server) offerFile(ctx context.Context, content string) (*extensionOffer, error) {
	o, err := readOffer(ctx, content)
	if err != nil {
		return nil, err
	}
	if _, err := s.extensionService(uuid.Nil, o.file, o.version); err != nil {
		return nil, err
	}
	s.describeOffer(o, nil)
	o.agree(nil)
	return o, nil
}

func readOffer(ctx context.Context, content string) (*extensionOffer, error) {
	f, err := extfile.Parse(ctx, []byte(content))
	if err != nil {
		return nil, validationError{err}
	}
	v := extensionVersion{Name: f.Name, About: f.About, Version: f.Version, Contract: f.Contract, Level: f.Level, Permissions: f.Permissions,
		Links: f.Links, VariableNames: f.Variables, Compose: content, Image: f.Service.Image, StartCommand: f.Service.StartCommand, StartArgs: f.Service.StartArgs}
	if f.Public > 0 {
		v.PublicPort = &f.Public
	}
	return &extensionOffer{content: content, file: f, version: v}, nil
}

var imageDigest = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// maxExtensionCommand is for a file's command with the entrypoint a registry says before it.
const maxExtensionCommand = 4000

// findImage finds the image's digest, and what of the image its command needs.
func (s *Server) findImage(ctx context.Context, o *extensionOffer) error {
	named := o.file.Service.Image
	name, digest := splitImage(named)
	cannot := func(err error) error {
		if imageMissing(err) {
			return validationError{fmt.Errorf("the image %s cannot be found: its registry does not have it, or it is private", named)}
		}
		return validationError{fmt.Errorf("the registry of the image %s did not answer, so nobody can say which image it is now: try again", named)}
	}
	var err error
	if digest == "" {
		if digest, err = s.registry.Digest(ctx, name); err != nil {
			return cannot(err)
		}
		if !imageDigest.MatchString(digest) {
			return cannot(errNotThatDigest)
		}
	}
	o.version.Image = pinImage(name, digest)
	cfg, err := s.registry.exactConfig(ctx, name, digest)
	if errors.Is(err, errNotThatDigest) {
		return validationError{fmt.Errorf("the registry of the image %s answers with something else than the image it names: do not install this", named)}
	}
	if err != nil {
		return cannot(err)
	}
	if cfg == nil {
		return validationError{fmt.Errorf("the image %s is for no server of Servera's: it needs Linux on amd64 or arm64", named)}
	}
	if o.file.Service.NeedsEntrypoint {
		sv := o.file.Service
		sv.Start(append(slices.Clone(cfg.Entrypoint), sv.Command...))
		o.version.StartCommand, o.version.StartArgs = sv.StartCommand, sv.StartArgs
		if len(o.version.StartCommand) > maxExtensionCommand {
			return validationError{fmt.Errorf("the image %s starts with a command of more than %d letters", named, maxExtensionCommand)}
		}
	}
	// The deployer makes a volume for each directory an image keeps data in, where the file names none.
	if dirs := dataPaths(slices.Collect(maps.Keys(cfg.Volumes))); len(o.file.Service.Volumes) == 0 && len(dirs) > 1 {
		return validationError{fmt.Errorf("the image keeps data in %s, and an extension has one volume: its file must say which", strings.Join(dirs, " and "))}
	}
	return nil
}

// describeOffer writes the page for a new installation. For an update of now it leaves out what
// compareOffer says where it is different.
func (s *Server) describeOffer(o *extensionOffer, now *extension) {
	f, v := o.file, o.version
	o.preview = ExtensionPreview{Name: v.Name, About: v.About, Version: v.Version, Standing: ExtensionStanding{Reviewed: v.Reviewed, From: o.address.from},
		Image: v.Image, Grants: extensionGrants(v.Permissions), Projects: holdsForProjects(v.Permissions), Settings: []ExtensionSetting{},
		Links: v.Links, Public: v.PublicPort != nil, Variables: v.VariableNames, Notes: slices.Clone(f.Notes)}
	limits := ExtensionBuildServers{Most: 2, Hourly: 2} // as the columns begin
	if now != nil {
		limits = now.BuildServers
	}
	o.preview.BuildServers = buildServersOf(v.Permissions, limits)
	for _, st := range f.Settings {
		o.preview.Settings = append(o.preview.Settings, ExtensionSetting{Name: st.Name, Label: st.Label, Value: st.Default, Secret: st.Secret, Required: st.Required, Group: st.Group})
	}
	if now == nil {
		// With these a known image can do anything, so its name says little.
		if c := ownCommand(f); c != "" {
			o.preview.Notes = append(o.preview.Notes, "It starts its image with a command of its own: "+c)
		}
		if set := setsVariables(f); len(set) > 0 {
			var said []string
			for _, name := range slices.Sorted(maps.Keys(set)) {
				said = append(said, name+"="+words.Cut(set[name], variableNoted))
			}
			o.preview.Notes = append(o.preview.Notes, "It sets "+strings.Join(said, ", "))
		}
		if f.Service.User != "" {
			o.preview.Notes = append(o.preview.Notes, "It runs as the user "+f.Service.User+" in its container.")
		}
	}
	if o.preview.Public && s.private() {
		o.preview.Notes = append(o.preview.Notes, "It wants a public address, and this installation has none: what others would send to it does not arrive until Servera has one.")
	}
}

func holdsForProjects(permissions []string) bool {
	return slices.ContainsFunc(permissions, func(p string) bool { return extensionPermissions[p].Projects })
}

// agree makes the hash of the page. What a person filled in is not in it, nor what is only said about the
// rest; for an update, what it starts from is.
func (o *extensionOffer) agree(now *extension) {
	p := o.preview
	p.Consent, p.Changes, p.Settings, p.BuildServers = "", nil, nil, nil
	page := struct {
		Page     ExtensionPreview
		Settings []extfile.Setting
		Source   string
		File     string
		Command  string
		After    string
	}{Page: p, Settings: o.file.Settings, Source: o.address.url, File: fileHash(o.content), Command: o.version.StartCommand}
	if now != nil {
		page.After = now.Consent
	}
	raw, _ := json.Marshal(page)
	o.preview.Consent = fileHash(string(raw))
}

// ---- an update ---------------------------------------------------------------------------------

// compareOffer adds what an update changes, and the settings that are filled in already.
func (s *Server) compareOffer(ctx context.Context, o *extensionOffer, now *extension) error {
	have, err := s.filledIn(ctx, now, o.file)
	if err != nil {
		return err
	}
	for i := range o.preview.Settings {
		o.preview.Settings[i].fill(have)
	}
	was, to := s.agreedFile(ctx, now), o.version
	var out []ExtensionChange
	change := func(what, from, to string) {
		if from != to {
			out = append(out, ExtensionChange{What: what, From: from, To: to})
		}
	}
	// New permissions come first: they are what a yes is asked for.
	titles := func(permissions []string) string {
		var t []string
		for _, g := range extensionGrants(permissions) {
			t = append(t, g.Title)
		}
		return strings.Join(t, ", ")
	}
	added := func(a, b []string) []string {
		return slices.DeleteFunc(slices.Clone(b), func(x string) bool { return slices.Contains(a, x) })
	}
	change("What it may do", titles(added(to.Permissions, now.Permissions)), titles(added(now.Permissions, to.Permissions)))
	if l := o.preview.BuildServers; l != nil && !slices.Contains(now.Permissions, mayBuildServers) {
		change("Build servers it may add", "", fmt.Sprintf("%d at a time, %d an hour", l.Most, l.Hourly))
	}
	change("Variables it may add", strings.Join(now.VariableNames, ", "), strings.Join(to.VariableNames, ", "))
	change("Standing", standingWords(now.Reviewed), standingWords(to.Reviewed))
	change("From", extensionOrigin(now.Source), o.address.from)
	change("Name", now.Name, to.Name)
	change("Version", now.Version, to.Version)
	image := func(ref string) string {
		name, digest := splitImage(ref)
		if imageRepo(now.Image) == imageRepo(to.Image) { // its tag is the version's business
			return shortDigest(digest)
		}
		return name + " " + shortDigest(digest)
	}
	change("Image", image(now.Image), image(to.Image))
	change("Its pages lead to", strings.Join(now.Links, ", "), strings.Join(to.Links, ", "))
	port := func(p *int) string {
		if p == nil {
			return ""
		}
		return fmt.Sprintf("Port %d", *p)
	}
	change("Public address", port(now.PublicPort), port(to.PublicPort))
	labels := func(f *extfile.File) []string {
		var l []string
		for _, st := range f.Settings {
			l = append(l, st.Label)
		}
		return l
	}
	change("Settings", strings.Join(added(labels(o.file), labels(was)), ", "), strings.Join(added(labels(was), labels(o.file)), ", "))
	change("Keeps its data in", dataDirectory(was), dataDirectory(o.file))
	change("Starts with", ownCommand(was), ownCommand(o.file))
	change("Runs as the user", was.Service.User, o.file.Service.User)
	before, after := setsVariables(was), setsVariables(o.file)
	both := maps.Clone(before)
	maps.Copy(both, after)
	for _, name := range slices.Sorted(maps.Keys(both)) {
		from, to := whereTheyDiffer(before[name], after[name])
		change("Variable "+name, from, to)
	}
	if len(out) == 0 && now.Compose != o.content || !sameUnseen(was, o.file) {
		change("Its file", "", "Changed in what is not shown here")
	}
	o.preview.Changes = out
	return nil
}

// ownCommand is the command a file gives its image, "" where it starts as it was built to.
func ownCommand(f *extfile.File) string {
	if f.Service.NeedsEntrypoint {
		return compose.ShellJoin(f.Service.Command)
	}
	return strings.TrimPrefix(f.Service.StartCommand, "exec ")
}

// settingInside is a setting in a variable's value (extfile.File.Service).
var settingInside = regexp.MustCompile(`\$\{\{([A-Za-z0-9_]+)\}\}`)

// variableNoted is how much of a value the page says.
const variableNoted = 60

// setsVariables are the variables a file gives a value of its own, as they are shown. One that only takes a
// setting is not among them.
func setsVariables(f *extfile.File) map[string]string {
	out := map[string]string{}
	for name, v := range f.Service.Variables {
		if v != "" && settingInside.FindString(v) == v {
			continue
		}
		v = settingInside.ReplaceAllString(v, "$${$1}")
		if extfile.Plain(v) {
			out[name] = compose.ShellJoin([]string{v})
		} else {
			out[name] = strconv.QuoteToASCII(v) // lines, and what nobody would see
		}
	}
	return out
}

// whereTheyDiffer cuts two long values so that what is different between them can be seen.
func whereTheyDiffer(a, b string) (string, string) {
	const most = 3 * variableNoted
	if a == b || words.Cut(a, most) != words.Cut(b, most) {
		return words.Cut(a, most), words.Cut(b, most)
	}
	ra, rb := []rune(a), []rune(b)
	i := 0
	for i < min(len(ra), len(rb)) && ra[i] == rb[i] {
		i++
	}
	from := max(i-variableNoted/2, 0)
	return words.Cut("…"+string(ra[from:]), most), words.Cut("…"+string(rb[from:]), most)
}

// sameUnseen says whether two versions of a file are the same in what compareOffer has no line for: which
// variable takes which setting and how that is read, limits, how it stops, and of its command whether the image's
// own entrypoint runs it and whether a shell does.
func sameUnseen(a, b *extfile.File) bool {
	unseen := func(f, other *extfile.File) []any {
		takes, settings := map[string]string{}, []extfile.Setting{}
		for k, v := range f.Service.Variables {
			m := settingInside.FindStringSubmatch(v)
			if m != nil && m[0] == v && m[1] != k && slices.ContainsFunc(other.Settings, func(o extfile.Setting) bool { return o.Name == m[1] }) {
				takes[k] = m[1]
			}
		}
		for _, st := range f.Settings { // one that comes or goes has its line
			if slices.ContainsFunc(other.Settings, func(o extfile.Setting) bool { return o.Label == st.Label }) {
				settings = append(settings, st)
			}
		}
		sv := f.Service
		ownEntrypoint := sv.NeedsEntrypoint || sv.StartCommand == ""
		return []any{f.About, takes, settings, ownEntrypoint, sv.Listed(), sv.WorkingDir, sv.HealthcheckPath, sv.Restart, sv.DrainSeconds, sv.ShmSizeMB, sv.CPUs, sv.MemoryMB}
	}
	return reflect.DeepEqual(unseen(a, b), unseen(b, a))
}

func standingWords(reviewed bool) string {
	if reviewed {
		return "Reviewed by Servera"
	}
	return "Not reviewed"
}

func dataDirectory(f *extfile.File) string {
	if len(f.Service.Volumes) == 0 {
		return ""
	}
	return f.Service.Volumes[0].Path
}
