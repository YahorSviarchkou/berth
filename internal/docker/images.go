package docker

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/client"
)

const none = "<none>"

var (
	errImageInUse = errors.New("image is used by a container: remove the container first")
	errImageKept  = errors.New("its tags were removed, but the image is kept because other images are built on it")
)

// Images lists all images, with the containers that use each one. It also
// returns the containers it listed for that, so callers need not list them
// again.
func (s *Service) Images(ctx context.Context) ([]Image, []Container, error) {
	// The client refuses Identity before API 1.54, without a request.
	res, err := s.api.ImageList(ctx, client.ImageListOptions{Identity: true})
	if err != nil {
		res, err = s.api.ImageList(ctx, client.ImageListOptions{})
	}
	if err != nil {
		return nil, nil, fmt.Errorf("list images: %w", err)
	}
	cs, err := s.listContainers(ctx)
	if err != nil {
		return nil, nil, err
	}
	usedBy := make(map[string][]string)
	for _, c := range cs {
		usedBy[c.ImageID] = append(usedBy[c.ImageID], containerName(c.Names))
	}
	out := make([]Image, 0, len(res.Items))
	for _, img := range res.Items {
		repo, tag := splitRepoTag(img.RepoTags)
		users := slices.Clone(usedBy[img.ID])
		slices.Sort(users)
		out = append(out, Image{
			ID:          img.ID,
			Repository:  repo,
			Tag:         tag,
			RepoTags:    orEmpty(img.RepoTags),
			RepoDigests: orEmpty(img.RepoDigests),
			Created:     img.Created,
			Size:        img.Size,
			Labels:      orEmptyMap(img.Labels),
			Dangling:    isDangling(img.RepoTags),
			UsedBy:      orEmpty(users),
			Origin:      origin(img.Manifests),
		})
	}
	slices.SortFunc(out, compareImages)
	return out, containers(cs), nil
}

// origin reads what the Engine recorded about an image from the identities
// of its manifests, one per platform. Graph drivers list no manifests.
func origin(manifests []image.ManifestSummary) Origin {
	var o Origin
	for _, m := range manifests {
		if m.Kind != image.ManifestKindImage || !m.Available || m.ImageData == nil {
			continue
		}
		// An image that was neither built by BuildKit nor pulled, such as
		// one of docker commit or the classic builder, has no identity.
		o.Known = true
		if m.ImageData.Identity == nil {
			continue
		}
		o.Built = o.Built || len(m.ImageData.Identity.Build) > 0
		for _, p := range m.ImageData.Identity.Pull {
			o.Pulled = append(o.Pulled, p.Repository)
		}
	}
	slices.Sort(o.Pulled)
	o.Pulled = slices.Compact(o.Pulled)
	return o
}

// compareImages orders tagged images by name and puts dangling ones last,
// newest first.
func compareImages(a, b Image) int {
	if a.Dangling != b.Dangling {
		if a.Dangling {
			return 1
		}
		return -1
	}
	if a.Dangling {
		return cmp.Or(cmp.Compare(b.Created, a.Created), cmp.Compare(a.ID, b.ID))
	}
	return cmp.Or(cmp.Compare(a.Repository, b.Repository), cmp.Compare(a.Tag, b.Tag), cmp.Compare(a.ID, b.ID))
}

// splitRepoTag splits the first repo tag into repository and tag. The tag
// follows the last colon after the last slash, since a registry host may
// carry a port (localhost:5000/app:dev).
func splitRepoTag(tags []string) (repo, tag string) {
	if len(tags) == 0 {
		return none, none
	}
	ref := tags[0]
	if i := strings.LastIndex(ref, ":"); i > strings.LastIndex(ref, "/") {
		return ref[:i], ref[i+1:]
	}
	return ref, none
}

// isDangling reports an untagged image; older engines list such images with
// the placeholder tag "<none>:<none>".
func isDangling(tags []string) bool {
	for _, t := range tags {
		if t != none+":"+none {
			return false
		}
	}
	return true
}

// RemoveImage removes one image by ID, unless its tags are no longer the
// ones the user confirmed, in any order; none for an untagged image.
// It neither forces the removal nor removes untagged parent images.
//
// The Engine refuses to remove an image with several tags by ID unless
// forced, so such an image is removed the way `docker rmi tag1 tag2` does:
// one tag at a time, the last untag deleting the image. Before each untag
// it checks that the tag still names image id, since a pull or build may
// have moved it to another image since the user confirmed. It stops at the
// first error. An image that dependent child images keep after its last
// tag is gone is reported as an error.
func (s *Service) RemoveImage(ctx context.Context, id string, confirmed []string) error {
	tags, listed, err := s.imageTags(ctx, id)
	if err != nil {
		return fmt.Errorf("remove image %s: %w", shortID(id), err)
	}
	if listed && !sameTags(tags, confirmed) {
		now := "it has no tags now"
		if len(tags) > 0 {
			now = "it is " + strings.Join(tags, ", ") + " now"
		}
		return fmt.Errorf("remove image %s: its tags changed, %s: check the list and try again", shortID(id), now)
	}
	refs := []string{id}
	if len(tags) > 1 {
		// Untagging succeeds even for an image in use; only the last tag
		// would fail, leaving the image with one tag. Check first.
		cs, err := s.listContainers(ctx)
		if err != nil {
			return fmt.Errorf("remove image %s: %w", shortID(id), err)
		}
		if slices.ContainsFunc(cs, func(c container.Summary) bool { return c.ImageID == id || c.ImageID == "sha256:"+id }) {
			return fmt.Errorf("remove image %s: %w", shortID(id), errImageInUse)
		}
		refs = tags
	}
	byTag := len(refs) > 1
	for _, ref := range refs {
		if byTag {
			if err := s.checkTag(ctx, ref, id); err != nil {
				return fmt.Errorf("remove image %s: %w", shortID(id), err)
			}
		}
		_, err := s.api.ImageRemove(ctx, ref, client.ImageRemoveOptions{})
		if err == nil {
			continue
		}
		if cerrdefs.IsConflict(err) {
			err = imageConflict(err)
		}
		return fmt.Errorf("remove image %s: %w", shortID(id), err)
	}
	if !byTag {
		return nil
	}
	// Removing the last tag of an image that child images are built on only
	// untags it; the Engine reports no error.
	_, err = s.api.ImageInspect(ctx, id)
	switch {
	case err == nil:
		return fmt.Errorf("remove image %s: %w", shortID(id), errImageKept)
	case cerrdefs.IsNotFound(err):
		return nil
	default:
		return fmt.Errorf("remove image %s: check that it is gone: %w", shortID(id), err)
	}
}

// RemoveImageRef removes the name ref of image id, as `docker rmi ref`
// does without force: an image with other names only loses this one, and
// goes with its last name. It first checks that ref still names id, since
// a build may have moved the name to another image since the user
// confirmed. An image a container uses keeps its last name, and the error
// says so.
func (s *Service) RemoveImageRef(ctx context.Context, ref, id string) error {
	if err := s.checkTag(ctx, ref, id); err != nil {
		return fmt.Errorf("remove image %s: %w", ref, err)
	}
	if _, err := s.api.ImageRemove(ctx, ref, client.ImageRemoveOptions{}); err != nil {
		if cerrdefs.IsConflict(err) {
			err = imageConflict(err)
		}
		return fmt.Errorf("remove image %s: %w", ref, err)
	}
	return nil
}

// IsNotFound reports whether err says a container, image, network or
// volume is gone.
func IsNotFound(err error) bool {
	return cerrdefs.IsNotFound(err)
}

// checkTag fails unless tag still names image id.
func (s *Service) checkTag(ctx context.Context, tag, id string) error {
	res, err := s.api.ImageInspect(ctx, tag)
	if err != nil {
		return fmt.Errorf("check tag %s: %w", tag, err)
	}
	if strings.TrimPrefix(res.ID, "sha256:") != strings.TrimPrefix(id, "sha256:") {
		return fmt.Errorf("tag %s now names another image: refresh the list and try again", tag)
	}
	return nil
}

func sameTags(a, b []string) bool {
	return slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
}

// imageTags returns the real repo tags of image id. listed is false when
// there is no such image in the list: removing it by ID then reports the
// Engine's own error.
func (s *Service) imageTags(ctx context.Context, id string) (tags []string, listed bool, err error) {
	res, err := s.api.ImageList(ctx, client.ImageListOptions{})
	if err != nil {
		return nil, false, fmt.Errorf("list images: %w", err)
	}
	for _, img := range res.Items {
		if img.ID != id && img.ID != "sha256:"+id {
			continue
		}
		for _, t := range img.RepoTags {
			if t != none+":"+none {
				tags = append(tags, t)
			}
		}
		return tags, true, nil
	}
	return nil, false, nil
}

// imageConflict turns the Engine's 409 on image removal into a sentence the
// user can act on. The Engine tells the cases apart only by message text.
func imageConflict(err error) error {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "referenced in multiple repositories"):
		// Only when a tag was added between listing the tags and removing.
		return errors.New("image has several tags: untag it with docker rmi first")
	case strings.Contains(msg, "dependent child images"):
		return errors.New("other images are built on this image: remove them first")
	case strings.Contains(msg, "container"):
		return errImageInUse
	default:
		return err
	}
}

// shortID trims an image ID to the 12 characters docker CLI shows.
func shortID(id string) string {
	id = strings.TrimPrefix(id, "sha256:")
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

// orEmpty keeps JSON from sending null for an empty list.
func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// LabelledImage returns the ID of image ref when it carries the label
// key=value, and "" when there is no such image or it lacks the label: an
// image of the same name built by someone else is not ref's to remove.
func (s *Service) LabelledImage(ctx context.Context, ref, key, value string) (string, error) {
	res, err := s.api.ImageInspect(ctx, ref)
	if cerrdefs.IsNotFound(err) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("inspect image %s: %w", ref, err)
	}
	if res.Config == nil || res.Config.Labels[key] != value {
		return "", nil
	}
	return res.ID, nil
}
