package agent

import (
	"archive/tar"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"
)

// Docker gives an image every name its archive has for it, whoever sent the archive. A copied image brings
// its own name and no other: one more could be the image the agent starts its helpers from, or another
// service's build (ADR 0120).

// maxNamesFile is more than an index of one image ever has.
const maxNamesFile = 8 << 20

// onlyNamed refuses an image archive that would give anything but image a name. It looks where Docker's two
// image stores do: manifest.json, and index.json of the OCI layout.
func onlyNamed(archive io.Reader, image string) error {
	var names []string
	whole := false
	for tr := tar.NewReader(archive); ; {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("read the image: %w", err)
		}
		// In any directory: a link could make that directory the top one. And every time it occurs: which
		// one counts is for Docker to say.
		base := path.Base(path.Clean("/" + h.Name))
		if base != "manifest.json" && base != "index.json" {
			continue
		}
		if h.Typeflag != tar.TypeReg || h.Size > maxNamesFile {
			return fmt.Errorf("the image's %s is not a plain file", base)
		}
		raw, err := io.ReadAll(tr)
		if err != nil {
			return fmt.Errorf("read the image: %w", err)
		}
		found, err := namesIn(base, raw)
		if err != nil {
			return fmt.Errorf("read the image's %s: %w", base, err)
		}
		names = append(names, found...)
		whole = whole || base == "manifest.json" // without it Docker reads an older kind of list
	}
	if i := slices.IndexFunc(names, func(n string) bool { return strings.TrimPrefix(n, "docker.io/") != image }); i >= 0 {
		return fmt.Errorf("it carries another name, %q: it was not loaded", names[i])
	}
	if !whole || len(names) == 0 {
		return errors.New("it carries no name: it was not loaded")
	}
	return nil
}

func namesIn(file string, raw []byte) ([]string, error) {
	var names []string
	if file == "manifest.json" {
		var images []struct{ RepoTags []string }
		if err := json.Unmarshal(raw, &images); err != nil {
			return nil, err
		}
		for _, i := range images {
			names = append(names, i.RepoTags...)
		}
		return names, nil
	}
	var index struct {
		Manifests []struct {
			Annotations map[string]string `json:"annotations"`
		} `json:"manifests"`
	}
	if err := json.Unmarshal(raw, &index); err != nil {
		return nil, err
	}
	for _, m := range index.Manifests {
		// Beside the full name the other is the tag alone; without it, it is the name.
		name := m.Annotations["io.containerd.image.name"]
		if name == "" {
			name = m.Annotations["org.opencontainers.image.ref.name"]
		}
		if name != "" {
			names = append(names, name)
		}
	}
	return names, nil
}
