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
	"github.com/moby/moby/client"
)

const none = "<none>"

var errImageInUse = errors.New("image is used by a container: remove the container first")

// Images lists all images, with the containers that use each one.
func (s *Service) Images(ctx context.Context) ([]Image, error) {
	res, err := s.api.ImageList(ctx, client.ImageListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list images: %w", err)
	}
	cs, err := s.listContainers(ctx)
	if err != nil {
		return nil, err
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
		})
	}
	slices.SortFunc(out, compareImages)
	return out, nil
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

// RemoveImage removes one image by ID. It neither forces the removal nor
// removes untagged parent images.
//
// The Engine refuses to remove an image with several tags by ID unless
// forced, so such an image is removed the way `docker rmi tag1 tag2` does:
// one tag at a time, the last untag deleting the image. It stops at the
// first error.
func (s *Service) RemoveImage(ctx context.Context, id string) error {
	tags, err := s.imageTags(ctx, id)
	if err != nil {
		return fmt.Errorf("remove image %s: %w", shortID(id), err)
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
	for _, ref := range refs {
		_, err := s.api.ImageRemove(ctx, ref, client.ImageRemoveOptions{})
		if err == nil {
			continue
		}
		if cerrdefs.IsConflict(err) {
			err = imageConflict(err)
		}
		return fmt.Errorf("remove image %s: %w", shortID(id), err)
	}
	return nil
}

// imageTags returns the real repo tags of image id; none when the image is
// not listed, so that removing it by ID reports the Engine's own error.
func (s *Service) imageTags(ctx context.Context, id string) ([]string, error) {
	res, err := s.api.ImageList(ctx, client.ImageListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list images: %w", err)
	}
	for _, img := range res.Items {
		if img.ID != id && img.ID != "sha256:"+id {
			continue
		}
		var tags []string
		for _, t := range img.RepoTags {
			if t != none+":"+none {
				tags = append(tags, t)
			}
		}
		return tags, nil
	}
	return nil, nil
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
