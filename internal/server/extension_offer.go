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
	"regexp"
	"slices"
	"strings"

	"github.com/servera-build/servera/internal/catalog"
	"github.com/servera-build/servera/internal/compose"
	"github.com/servera-build/servera/internal/extfile"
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
	Changes   []ExtensionChange  `json:"changes,omitempty" description:"For an update: what is different from the version that is installed."`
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
}

var (
	githubFile = regexp.MustCompile(`^https://(?:github\.com/([^/]+)/([^/]+)/blob|raw\.githubusercontent\.com/([^/]+)/([^/]+))/((?:refs/(?:heads|tags)/)?[^/]+)/(.+)$`)
	commitName = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

func addressOfExtension(raw string) (extensionAddress, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return extensionAddress{}, validationError{errors.New("give the https:// address of the extension's Compose file")}
	}
	// The address is kept and shown, and what stands behind a ? is often a key to the file.
	if u.RawQuery != "" || u.Fragment != "" {
		return extensionAddress{}, validationError{errors.New("the address must end with the file's name, without a ? or a #")}
	}
	if m := githubFile.FindStringSubmatch(raw); m != nil {
		repo := "github.com/" + m[1] + m[3] + "/" + m[2] + m[4]
		return extensionAddress{url: raw, from: repo, file: strings.ToLower(repo) + "/" + m[6], commit: commitName.MatchString(m[5])}, nil
	}
	if u.Host == "github.com" {
		return extensionAddress{}, validationError{errors.New("open the Compose file on GitHub and give the address of that page")}
	}
	at := u.Host + strings.TrimSuffix(u.Path, "/")
	return extensionAddress{url: raw, from: at, file: at}, nil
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
	// StartCommand is the file's command with the image's entrypoint before it.
	StartCommand string `json:"startCommand,omitempty"`
}

// offerExtension reads a file from its address and looks up its image. now is the extension that would be
// updated, nil at installing.
func (s *Server) offerExtension(ctx context.Context, source string, now *extension) (*extensionOffer, error) {
	a, err := addressOfExtension(source)
	if err != nil {
		return nil, err
	}
	content, err := s.fetchCompose(ctx, a.url)
	if err != nil {
		return nil, err
	}
	o, err := readOffer(ctx, content)
	if err != nil {
		return nil, err
	}
	o.address, o.version.Source = a, a.url
	if err := s.findImage(ctx, o); err != nil {
		return nil, err
	}
	o.version.Reviewed = s.isReviewed(a, content, o.version.Image)
	s.describeOffer(o)
	if a.commit && !o.version.Reviewed && strings.HasPrefix(a.from, "github.com/") {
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
	s.describeOffer(o)
	o.agree(nil)
	return o, nil
}

func readOffer(ctx context.Context, content string) (*extensionOffer, error) {
	f, err := extfile.Parse(ctx, []byte(content))
	if err != nil {
		return nil, validationError{err}
	}
	v := extensionVersion{Name: f.Name, About: f.About, Version: f.Version, Contract: f.Contract, Level: f.Level, Permissions: f.Permissions,
		Links: f.Links, VariableNames: f.Variables, Compose: content, Image: f.Service.Image, StartCommand: f.Service.StartCommand}
	if f.Public > 0 {
		v.PublicPort = &f.Public
	}
	return &extensionOffer{content: content, file: f, version: v}, nil
}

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
	}
	o.version.Image = pinImage(name, digest)
	cfg, err := s.registry.config(ctx, name, digest)
	if err != nil {
		return cannot(err)
	}
	if cfg == nil {
		return validationError{fmt.Errorf("the image %s is for no server of Servera's: it needs Linux on amd64 or arm64", named)}
	}
	if o.file.Service.NeedsEntrypoint {
		o.version.StartCommand = "exec " + compose.ShellJoin(append(slices.Clone(cfg.Entrypoint), o.file.Service.Command...))
	}
	// The deployer makes a volume for each directory an image keeps data in, where the file names none.
	if dirs := dataPaths(slices.Collect(maps.Keys(cfg.Volumes))); len(o.file.Service.Volumes) == 0 && len(dirs) > 1 {
		return validationError{fmt.Errorf("the image keeps data in %s, and an extension has one volume: its file must say which", strings.Join(dirs, " and "))}
	}
	return nil
}

// describeOffer writes the page for a new installation.
func (s *Server) describeOffer(o *extensionOffer) {
	f, v := o.file, o.version
	o.preview = ExtensionPreview{Name: v.Name, About: v.About, Version: v.Version, Standing: ExtensionStanding{Reviewed: v.Reviewed, From: o.address.from},
		Image: v.Image, Grants: extensionGrants(v.Permissions), Projects: holdsForProjects(v.Permissions), Settings: []ExtensionSetting{},
		Links: v.Links, Public: v.PublicPort != nil, Variables: v.VariableNames, Notes: slices.Clone(f.Notes)}
	for _, st := range f.Settings {
		o.preview.Settings = append(o.preview.Settings, ExtensionSetting{Name: st.Name, Label: st.Label, Value: st.Default, Secret: st.Secret, Required: st.Required})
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
	p.Consent, p.Changes, p.Settings = "", nil, nil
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
	have, err := s.extensionValues(ctx, now)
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
	if len(out) == 0 && now.Compose != o.content {
		change("Its file", "", "Changed in what is not shown here")
	}
	o.preview.Changes = out
	return nil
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
