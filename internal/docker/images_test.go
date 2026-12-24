package docker

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/client"
)

func TestServiceImages(t *testing.T) {
	api := &listAPI{
		images: client.ImageListResult{Items: []image.Summary{
			{ID: "sha256:old", Created: 10, Size: 1},
			{ID: "sha256:pg", RepoTags: []string{"postgres:18", "postgres:latest"}, RepoDigests: []string{"postgres@sha256:d"}, Created: 5, Size: 2, Labels: map[string]string{"x": "y"}},
			{ID: "sha256:new", RepoTags: []string{"<none>:<none>"}, Created: 20},
			{ID: "sha256:app", RepoTags: []string{"localhost:5000/app:dev"}, Created: 7},
			{ID: "sha256:alpine", RepoTags: []string{"alpine:3.20"}},
		}},
		containers: client.ContainerListResult{Items: []container.Summary{
			{Names: []string{"/db2"}, ImageID: "sha256:pg"},
			{Names: []string{"/db1"}, ImageID: "sha256:pg"},
			{Names: []string{"/old"}, ImageID: "sha256:old"},
		}},
	}
	got, cs, err := NewService(api).Images(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	empty := []string{}
	want := []Image{
		{ID: "sha256:alpine", Repository: "alpine", Tag: "3.20", RepoTags: []string{"alpine:3.20"}, RepoDigests: empty, Labels: map[string]string{}, UsedBy: empty},
		{ID: "sha256:app", Repository: "localhost:5000/app", Tag: "dev", RepoTags: []string{"localhost:5000/app:dev"}, RepoDigests: empty, Created: 7, Labels: map[string]string{}, UsedBy: empty},
		{ID: "sha256:pg", Repository: "postgres", Tag: "18", RepoTags: []string{"postgres:18", "postgres:latest"}, RepoDigests: []string{"postgres@sha256:d"}, Created: 5, Size: 2, Labels: map[string]string{"x": "y"}, UsedBy: []string{"db1", "db2"}},
		{ID: "sha256:new", Repository: "<none>", Tag: "<none>", RepoTags: []string{"<none>:<none>"}, RepoDigests: empty, Created: 20, Labels: map[string]string{}, Dangling: true, UsedBy: empty},
		{ID: "sha256:old", Repository: "<none>", Tag: "<none>", RepoTags: empty, RepoDigests: empty, Created: 10, Size: 1, Labels: map[string]string{}, Dangling: true, UsedBy: []string{"old"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if len(cs) != 3 || cs[0].Name != "db1" || cs[2].Name != "old" {
		t.Errorf("containers = %+v, want the three listed, by name", cs)
	}
	if len(api.calls) != 2 {
		t.Errorf("calls = %v, want one image list and one container list", api.calls)
	}
	if opts := api.calls[0].(client.ImageListOptions); opts.All || !opts.Identity {
		t.Errorf("ImageList options = %+v, want identities and, without All, no intermediate layers", opts)
	}
	if opts := api.calls[1].(client.ContainerListOptions); !opts.All {
		t.Error("UsedBy must count stopped containers too")
	}
}

func TestServiceImagesOrigin(t *testing.T) {
	manifest := func(kind image.ManifestKind, available bool, id *image.Identity) image.ManifestSummary {
		return image.ManifestSummary{Kind: kind, Available: available, ImageData: &image.ImageProperties{Identity: id}}
	}
	pull := func(repos ...string) *image.Identity {
		id := &image.Identity{}
		for _, r := range repos {
			id.Pull = append(id.Pull, image.PullIdentity{Repository: r})
		}
		return id
	}
	build := &image.Identity{Build: []image.BuildIdentity{{Ref: "r"}}}
	attestation := image.ManifestSummary{Kind: image.ManifestKindAttestation, Available: true}
	tests := []struct {
		name      string
		manifests []image.ManifestSummary
		want      Origin
	}{
		{"no manifests: overlay2 or an older API", nil, Origin{}},
		{"built", []image.ManifestSummary{manifest(image.ManifestKindImage, true, build), attestation}, Origin{Known: true, Built: true}},
		{
			"pulled, one platform of two",
			[]image.ManifestSummary{manifest(image.ManifestKindImage, false, nil), manifest(image.ManifestKindImage, true, pull("docker.io/library/redis"))},
			Origin{Known: true, Pulled: []string{"docker.io/library/redis"}},
		},
		{
			"repositories sorted, each once",
			[]image.ManifestSummary{manifest(image.ManifestKindImage, true, pull("ghcr.io/x/y", "docker.io/x/y")), manifest(image.ManifestKindImage, true, pull("ghcr.io/x/y"))},
			Origin{Known: true, Pulled: []string{"docker.io/x/y", "ghcr.io/x/y"}},
		},
		{"neither built nor pulled", []image.ManifestSummary{manifest(image.ManifestKindImage, true, nil)}, Origin{Known: true}},
		{"nothing of it here", []image.ManifestSummary{manifest(image.ManifestKindImage, false, nil), attestation}, Origin{}},
	}
	for _, tt := range tests {
		api := &listAPI{images: client.ImageListResult{Items: []image.Summary{{ID: "sha256:i", Manifests: tt.manifests}}}}
		got, _, err := NewService(api).Images(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got[0].Origin, tt.want) {
			t.Errorf("%s: got %+v, want %+v", tt.name, got[0].Origin, tt.want)
		}
	}
}

// An engine that cannot give the identities still lists its images.
func TestServiceImagesWithoutIdentity(t *testing.T) {
	api := &listAPI{
		images:      client.ImageListResult{Items: []image.Summary{{ID: "sha256:i"}}},
		identityErr: errors.New("requires API version 1.54"),
	}
	got, _, err := NewService(api).Images(context.Background())
	if err != nil || len(got) != 1 || got[0].Origin.Known {
		t.Errorf("Images = %+v, %v; want the image without an origin", got, err)
	}
	api.imagesErr = errors.New("daemon down")
	if _, _, err := NewService(api).Images(context.Background()); !errors.Is(err, api.imagesErr) {
		t.Errorf("err = %v, want daemon down", err)
	}
}

func TestSplitRepoTag(t *testing.T) {
	tests := []struct {
		tags      []string
		repo, tag string
	}{
		{nil, "<none>", "<none>"},
		{[]string{"<none>:<none>"}, "<none>", "<none>"},
		{[]string{"redis:7-alpine"}, "redis", "7-alpine"},
		{[]string{"ghcr.io/x/y:1.0", "y:latest"}, "ghcr.io/x/y", "1.0"},
		{[]string{"localhost:5000/app"}, "localhost:5000/app", "<none>"},
	}
	for _, tt := range tests {
		repo, tag := splitRepoTag(tt.tags)
		if repo != tt.repo || tag != tt.tag {
			t.Errorf("splitRepoTag(%q) = %q, %q; want %q, %q", tt.tags, repo, tag, tt.repo, tt.tag)
		}
	}
}

func TestServiceRemoveImage(t *testing.T) {
	errDown := errors.New("daemon down")
	tests := []struct {
		name    string
		err     error
		wantMsg string
		wantIs  error
	}{
		{name: "removed"},
		{
			name:    "used by a stopped container",
			err:     cerrdefs.ErrConflict.WithMessage("conflict: unable to delete 0123456789ab (must be forced) - image is being used by stopped container 5f2c"),
			wantMsg: "remove image 0123456789ab: image is used by a container: remove the container first",
		},
		{
			name:    "used by a running container",
			err:     cerrdefs.ErrConflict.WithMessage("conflict: unable to delete 0123456789ab (cannot be forced) - image is being used by running container 5f2c"),
			wantMsg: "remove image 0123456789ab: image is used by a container: remove the container first",
		},
		{
			name:    "several tags",
			err:     cerrdefs.ErrConflict.WithMessage("conflict: unable to delete 0123456789ab (must be forced) - image is referenced in multiple repositories"),
			wantMsg: "remove image 0123456789ab: image has several tags: untag it with docker rmi first",
		},
		{
			name:    "child images",
			err:     cerrdefs.ErrConflict.WithMessage("conflict: unable to delete 0123456789ab (cannot be forced) - image has dependent child images"),
			wantMsg: "remove image 0123456789ab: other images are built on this image: remove them first",
		},
		{
			name:    "other error",
			err:     errDown,
			wantMsg: "remove image 0123456789ab: daemon down",
			wantIs:  errDown,
		},
	}
	const id = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			api := &listAPI{actionErr: tt.err}
			err := NewService(api).RemoveImage(context.Background(), id, nil)
			if want := []any{client.ImageListOptions{}, "remove image " + id, client.ImageRemoveOptions{}}; !reflect.DeepEqual(api.calls, want) {
				t.Errorf("calls = %v, want %v", api.calls, want)
			}
			if tt.wantMsg == "" {
				if err != nil {
					t.Fatalf("err = %v", err)
				}
				return
			}
			if err == nil || err.Error() != tt.wantMsg {
				t.Errorf("err = %v, want %q", err, tt.wantMsg)
			}
			if tt.wantIs != nil && !errors.Is(err, tt.wantIs) {
				t.Errorf("err = %v, want it to wrap %v", err, tt.wantIs)
			}
		})
	}
}

func TestServiceRemoveImageTags(t *testing.T) {
	const id = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	inUse := cerrdefs.ErrConflict.WithMessage("conflict: unable to delete 0123456789ab (must be forced) - image is being used by stopped container 5f2c")
	errDown := errors.New("daemon down")
	tests := []struct {
		name string
		tags []string
		// confirmed are the tags the user saw, tags when nil.
		confirmed  []string
		listErr    error
		users      []string
		removeErrs map[string]error
		// moved maps tags that now name another image.
		moved     map[string]string
		keepImage bool
		wantRefs  []string
		wantErr   string
	}{
		{
			name:     "several tags: untag each, the last one deletes",
			tags:     []string{"app:v1", "app:latest", "registry.local:5000/app:v1"},
			wantRefs: []string{"app:v1", "app:latest", "registry.local:5000/app:v1"},
		},
		{
			name:     "tag moved to another image: stop before it",
			tags:     []string{"app:v1", "app:latest", "app:v2"},
			moved:    map[string]string{"app:latest": "sha256:newer"},
			wantRefs: []string{"app:v1"},
			wantErr:  "remove image 0123456789ab: tag app:latest now names another image: refresh the list and try again",
		},
		{
			name:     "tag gone since the list",
			tags:     []string{"app:v1", "app:v2"},
			moved:    map[string]string{"app:v1": ""},
			wantRefs: nil,
			wantErr:  "remove image 0123456789ab: check tag app:v1: No such image: app:v1",
		},
		{
			name:      "kept by child images after the last untag",
			tags:      []string{"app:v1", "app:v2"},
			keepImage: true,
			wantRefs:  []string{"app:v1", "app:v2"},
			wantErr:   "remove image 0123456789ab: its tags were removed, but the image is kept because other images are built on it",
		},
		{
			name:     "one tag: by id",
			tags:     []string{"app:v1"},
			wantRefs: []string{id},
		},
		{
			name:     "dangling: by id",
			tags:     []string{"<none>:<none>"},
			wantRefs: []string{id},
		},
		{
			name:     "untagged: by id",
			wantRefs: []string{id},
		},
		{
			name:       "error on the second tag stops",
			tags:       []string{"app:v1", "app:v2", "app:v3"},
			removeErrs: map[string]error{"app:v2": inUse},
			wantRefs:   []string{"app:v1", "app:v2"},
			wantErr:    "remove image 0123456789ab: image is used by a container: remove the container first",
		},
		{
			name:    "several tags, used by a container: no tag removed",
			tags:    []string{"app:v1", "app:v2"},
			users:   []string{id},
			wantErr: "remove image 0123456789ab: image is used by a container: remove the container first",
		},
		{
			name:     "one tag, used by a container: left to the Engine",
			tags:     []string{"app:v1"},
			users:    []string{id},
			wantRefs: []string{id},
		},
		{
			name:      "dangling when confirmed, tagged since: kept",
			tags:      []string{"app:v1"},
			confirmed: []string{},
			wantErr:   "remove image 0123456789ab: its tags changed, it is app:v1 now: check the list and try again",
		},
		{
			name:      "another tag since: kept",
			tags:      []string{"app:v1", "app:v2"},
			confirmed: []string{"app:v1"},
			wantErr:   "remove image 0123456789ab: its tags changed, it is app:v1, app:v2 now: check the list and try again",
		},
		{
			name:      "untagged since: kept",
			tags:      []string{"<none>:<none>"},
			confirmed: []string{"app:v1"},
			wantErr:   "remove image 0123456789ab: its tags changed, it has no tags now: check the list and try again",
		},
		{
			name:      "the same tags in another order",
			tags:      []string{"app:v1", "app:v2"},
			confirmed: []string{"app:v2", "app:v1"},
			wantRefs:  []string{"app:v1", "app:v2"},
		},
		{
			name:    "list fails",
			listErr: errDown,
			wantErr: "remove image 0123456789ab: list images: daemon down",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			refs := map[string]string{id: id}
			for _, tag := range tt.tags {
				refs[tag] = id
			}
			for tag, to := range tt.moved {
				if to == "" {
					delete(refs, tag)
				} else {
					refs[tag] = to
				}
			}
			api := &listAPI{
				images: client.ImageListResult{Items: []image.Summary{
					{ID: "sha256:other", RepoTags: []string{"other:1", "other:2"}},
					{ID: id, RepoTags: tt.tags},
				}},
				imagesErr:  tt.listErr,
				containers: containersUsing(tt.users),
				removeErrs: tt.removeErrs,
				imageRefs:  refs,
				keepImage:  tt.keepImage,
			}
			confirmed := tt.confirmed
			if confirmed == nil {
				confirmed = slices.DeleteFunc(slices.Clone(tt.tags), func(s string) bool { return s == "<none>:<none>" })
			}
			err := NewService(api).RemoveImage(context.Background(), id, confirmed)
			var removed []string
			for i, c := range api.calls {
				if s, ok := c.(string); ok {
					removed = append(removed, strings.TrimPrefix(s, "remove image "))
					if o := api.calls[i+1]; !reflect.DeepEqual(o, client.ImageRemoveOptions{}) {
						t.Errorf("remove %s with %+v, want no force and no prune", s, o)
					}
				}
			}
			if !reflect.DeepEqual(removed, tt.wantRefs) {
				t.Errorf("removed %q, want %q", removed, tt.wantRefs)
			}
			if tt.wantErr == "" && err != nil || tt.wantErr != "" && (err == nil || err.Error() != tt.wantErr) {
				t.Errorf("err = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

// containersUsing lists one container per image ID, plus one using another
// image.
func containersUsing(imageIDs []string) client.ContainerListResult {
	res := client.ContainerListResult{Items: []container.Summary{{Names: []string{"/other"}, ImageID: "sha256:other"}}}
	for _, id := range imageIDs {
		res.Items = append(res.Items, container.Summary{Names: []string{"/user"}, ImageID: id})
	}
	return res
}

func TestServiceRemoveImageRef(t *testing.T) {
	const id = "sha256:aaa"
	t.Run("removes only the name", func(t *testing.T) {
		api := &listAPI{imageRefs: map[string]string{"web-app": id, "web-app:old": id, id: id}}
		if err := NewService(api).RemoveImageRef(context.Background(), "web-app", id); err != nil {
			t.Fatal(err)
		}
		want := []any{"remove image web-app", client.ImageRemoveOptions{}}
		if !reflect.DeepEqual(api.calls, want) {
			t.Errorf("calls = %v, want %v", api.calls, want)
		}
		if _, ok := api.imageRefs[id]; !ok {
			t.Error("the image went with a name left")
		}
	})
	t.Run("the name moved to another image", func(t *testing.T) {
		api := &listAPI{imageRefs: map[string]string{"web-app": "sha256:bbb"}}
		err := NewService(api).RemoveImageRef(context.Background(), "web-app", id)
		if err == nil || !strings.Contains(err.Error(), "now names another image") || len(api.calls) != 0 {
			t.Errorf("err = %v, calls = %v", err, api.calls)
		}
	})
	t.Run("in use", func(t *testing.T) {
		api := &listAPI{
			imageRefs:  map[string]string{"web-app": id},
			removeErrs: map[string]error{"web-app": cerrdefs.ErrConflict.WithMessage("conflict: unable to remove repository reference \"web-app\" (must force) - container 5f2c is using its referenced image")},
		}
		err := NewService(api).RemoveImageRef(context.Background(), "web-app", id)
		if !errors.Is(err, errImageInUse) {
			t.Errorf("err = %v, want the image in use", err)
		}
	})
}
