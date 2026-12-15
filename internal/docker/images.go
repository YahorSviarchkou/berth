package docker

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/client"
)

const none = "<none>"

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
func (s *Service) RemoveImage(ctx context.Context, id string) error {
	_, err := s.api.ImageRemove(ctx, id, client.ImageRemoveOptions{})
	if err == nil {
		return nil
	}
	if cerrdefs.IsConflict(err) {
		return fmt.Errorf("remove image %s: %w", shortID(id), imageConflict(err))
	}
	return fmt.Errorf("remove image %s: %w", shortID(id), err)
}

// imageConflict turns the Engine's 409 on image removal into a sentence the
// user can act on. The Engine tells the cases apart only by message text.
func imageConflict(err error) error {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "referenced in multiple repositories"):
		// TODO(discuss): removing by ID fails for an image with several tags
		// unless forced. Should Berth untag each repo tag in turn (what
		// `docker rmi repo:tag` does) or offer a forced removal?
		return errors.New("image has several tags: untag it with docker rmi first")
	case strings.Contains(msg, "dependent child images"):
		return errors.New("other images are built on this image: remove them first")
	case strings.Contains(msg, "container"):
		return errors.New("image is used by a container: remove the container first")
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
