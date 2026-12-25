package agent

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/client"
	"github.com/moby/moby/client/pkg/versions"

	"github.com/servera-build/servera/internal/model"
	"github.com/servera-build/servera/internal/protocol"
)

var errOthersBuild = errors.New("this image was built by Servera for another service; deploy that service's source instead")

// serviceImage makes sure the image a service's container runs is on this server, and returns the name
// to give Docker for it. Images of every project lie side by side in Docker, so what a service may run
// is decided here, by what its name leads to: never an ID, and never another service's build (ADR 0042).
// service is the service it runs for, or "" when the control plane did not say. Servera's own
// containers use ensureImage.
func (r *Runtime) serviceImage(ctx context.Context, ref, auth, service string) (string, error) {
	if model.ImageByID(ref) {
		return "", model.ErrImageByID
	}
	ref = model.NamedImage(ref)
	had := r.hasImage(ctx, ref)
	if err := r.ensureImageAuth(ctx, ref, auth); err != nil {
		return "", err
	}
	return ref, r.refuseOthers(ctx, ref, service, had)
}

// mayUseCopy reports whether a service may run the copy of ref this server has without the registry
// handing it over. Docker keeps one copy for every workspace, also of an image that only one of them
// can pull: another workspace gets it from the registry, or not at all (ADR 0050).
func (r *Runtime) mayUseCopy(ctx context.Context, ref string, copies *protocol.ImageCopies) bool {
	if copies == nil {
		return true
	}
	img, err := r.docker.ImageInspect(ctx, ref)
	if err != nil {
		return false
	}
	// Without a registry's digest it was built or loaded here. (Docker's containerd store gives every
	// image one.)
	return len(img.RepoDigests) == 0 || slices.ContainsFunc(img.RepoDigests, func(d string) bool {
		_, digest, _ := strings.Cut(d, "@")
		return slices.Contains(copies.Known, digest)
	})
}

// notAsked says a pull failed before the registry could say whether it gives the image: it is down, out
// of reach, or limits how often it is asked. Any other failure counts as its no.
func notAsked(err error) bool {
	msg := strings.ToLower(err.Error())
	if refusedPull(msg) || missingImage(msg) {
		return false
	}
	return transientPullError(err) || lookupFailed(err) || slices.ContainsFunc([]string{"network is unreachable", "no route to host",
		"context deadline exceeded", "client.timeout exceeded", "request canceled while waiting"}, func(s string) bool { return strings.Contains(msg, s) })
}

func (r *Runtime) hasImage(ctx context.Context, ref string) bool {
	_, err := r.docker.ImageInspect(ctx, ref)
	return err == nil
}

// refuseOthers refuses an image that is another service's build. A name that was not here before (had)
// goes again, so that it does not outlive the build it was refused for.
func (r *Runtime) refuseOthers(ctx context.Context, ref, service string, had bool) error {
	others, err := r.othersBuild(ctx, ref, service)
	if err != nil || !others {
		return err
	}
	if !had {
		if _, err := r.docker.ImageRemove(ctx, ref, client.ImageRemoveOptions{}); err != nil {
			r.log.Warn("could not remove the name of a refused image", "image", ref, "err", err)
		}
	}
	return errOthersBuild
}

// othersBuild reports whether ref leads, on this server, to a build of another service.
func (r *Runtime) othersBuild(ctx context.Context, ref, service string) (bool, error) {
	own, err := uuid.Parse(service)
	known := err == nil
	if of, ok := model.BuiltFor(ref); ok {
		if known {
			return of != own, nil
		}
		// A control plane before v0.1.0-rc.46 does not say whose container it is. It has refused
		// another service's build by its plain name, and by no other.
		return strings.Contains(ref, "@"), nil
	}
	// Any other name was given by a registry, or came with an offline bundle. What a registry's name
	// leads to is the registry's word, and Docker does not fetch again what it has: the image is
	// compared with every build on this server, whichever store Docker keeps them in.
	// Docker before 28 (API 1.48) does not say what an index holds.
	manifests := versions.GreaterThanOrEqualTo(r.docker.ClientVersion(), "1.48")
	img, err := r.docker.ImageInspect(ctx, ref, client.ImageInspectWithManifests(manifests))
	if err != nil {
		return false, err
	}
	builds, err := r.docker.ImageList(ctx, client.ImageListOptions{Manifests: true, Filters: client.Filters{}.Add("reference", "servera/*")})
	if err != nil {
		return false, err
	}
	digests := imageDigests(img.ID, img.Manifests)
	for _, b := range builds.Items {
		if builtForOthers(b.RepoTags, own) && slices.ContainsFunc(imageDigests(b.ID, b.Manifests), func(d string) bool { return slices.Contains(digests, d) }) {
			return true, nil
		}
	}
	return false, nil
}

// builtForOthers reports whether an image with these tags is a build, and none of own (uuid.Nil: not
// known).
func builtForOthers(tags []string, own uuid.UUID) bool {
	others := false
	for _, tag := range tags {
		of, ok := model.BuiltFor(tag)
		if ok && of == own {
			return false
		}
		others = others || ok
	}
	return others
}

// imageDigests are the digests an image is known by: its own, and in Docker's containerd store those of
// the images it holds, one for each platform.
func imageDigests(id string, manifests []image.ManifestSummary) []string {
	digests := []string{id}
	for _, m := range manifests {
		digests = append(digests, m.ID)
	}
	return digests
}
