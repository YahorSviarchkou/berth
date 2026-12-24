package compose

import (
	"reflect"
	"testing"

	"github.com/YahorSviarchkou/berth/internal/docker"
)

func TestProjectFromLabels(t *testing.T) {
	tests := []struct {
		name   string
		labels map[string]string
		want   Project
		wantOK bool
	}{
		{name: "no labels", labels: nil},
		{name: "no project label", labels: map[string]string{labelWorkingDir: "/srv/app"}},
		{name: "empty project label", labels: map[string]string{labelProject: "", docker.OneoffLabel: "False"}},
		{name: "docker run of a compose-built image", labels: map[string]string{labelProject: "shop", labelService: "web"}},
		{
			name:   "project only",
			labels: map[string]string{labelProject: "shop", docker.OneoffLabel: "False"},
			want:   Project{Name: "shop", ConfigFiles: []string{}},
			wantOK: true,
		},
		{
			name: "full labels",
			labels: map[string]string{
				labelProject:       "shop",
				docker.OneoffLabel: "False",
				labelWorkingDir:    "/srv/shop",
				labelConfigFiles:   "/srv/shop/compose.yaml, /srv/shop/compose.override.yaml,,",
			},
			want:   Project{Name: "shop", WorkingDir: "/srv/shop", ConfigFiles: []string{"/srv/shop/compose.yaml", "/srv/shop/compose.override.yaml"}},
			wantOK: true,
		},
		{
			name:   "spec on stdin",
			labels: map[string]string{labelProject: "web", docker.OneoffLabel: "False", labelWorkingDir: "/srv/web", labelConfigFiles: "-"},
			want:   Project{Name: "web", WorkingDir: "/srv/web", ConfigFiles: []string{}},
			wantOK: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := ProjectFromLabels(tt.labels)
			if ok != tt.wantOK || !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %+v, %v; want %+v, %v", got, ok, tt.want, tt.wantOK)
			}
		})
	}
}

// ctr is a container compose created when project is set; extra adds labels
// as key, value pairs.
func ctr(name, project, service string, extra ...string) docker.Container {
	labels := map[string]string{}
	if project != "" {
		labels[labelProject] = project
		labels[docker.OneoffLabel] = "False"
	}
	if service != "" {
		labels[labelService] = service
	}
	for i := 0; i+1 < len(extra); i += 2 {
		labels[extra[i]] = extra[i+1]
	}
	return docker.Container{Name: name, Labels: labels}
}

// byHand is a container someone started with docker run from the image
// compose built for service: it has the image's labels only.
func byHand(name, project, service string) docker.Container {
	return docker.Container{Name: name, Labels: map[string]string{labelProject: project, labelService: service}}
}

// hook is the container of a pre_start hook of service.
func hook(name, project, service string) docker.Container {
	c := byHand(name, project, service)
	c.Labels[docker.HookLabel] = "pre_start"
	return c
}

func names(g Group) []string {
	out := []string{}
	for _, c := range g.Containers {
		out = append(out, c.Name)
	}
	return out
}

func TestGroupContainers(t *testing.T) {
	type group struct {
		project    Project
		standalone bool
		app        string
		names      []string
	}
	tests := []struct {
		name string
		in   []docker.Container
		want []group
	}{
		{
			name: "a Dockerfile app",
			in: []docker.Container{
				ctr("web-app-1", "web", "app", labelWorkingDir, "/srv/web", labelConfigFiles, "-", labelApp, "id1"),
			},
			want: []group{{project: Project{Name: "web", WorkingDir: "/srv/web", ConfigFiles: []string{}}, app: "id1", names: []string{"web-app-1"}}},
		},
		{
			name: "a compose project that runs an app's image is not the app",
			in: []docker.Container{
				ctr("beta-app-1", "beta", "app", labelWorkingDir, "/srv/beta", labelConfigFiles, "/srv/beta/compose.yaml", labelApp, "id1"),
				ctr("gamma-worker-1", "gamma", "worker", labelWorkingDir, "/srv/gamma", labelConfigFiles, "-", labelApp, "id1"),
				ctr("web-app-1", "web", "app", labelWorkingDir, "/srv/web", labelConfigFiles, "-", labelApp, "id1"),
			},
			want: []group{
				{project: Project{Name: "beta", WorkingDir: "/srv/beta", ConfigFiles: []string{"/srv/beta/compose.yaml"}}, names: []string{"beta-app-1"}},
				{project: Project{Name: "gamma", WorkingDir: "/srv/gamma", ConfigFiles: []string{}}, names: []string{"gamma-worker-1"}},
				{project: Project{Name: "web", WorkingDir: "/srv/web", ConfigFiles: []string{}}, app: "id1", names: []string{"web-app-1"}},
			},
		},
		{name: "nothing", in: nil, want: []group{}},
		{
			name: "standalone only",
			in:   []docker.Container{ctr("b", "", ""), ctr("a", "", "")},
			want: []group{{standalone: true, names: []string{"b", "a"}}},
		},
		{
			name: "projects by name, services inside, standalone last",
			in: []docker.Container{
				ctr("solo", "", ""),
				ctr("shop-web-2", "shop", "web", labelWorkingDir, "/srv/shop", labelConfigFiles, "/srv/shop/compose.yaml"),
				ctr("shop-db-1", "shop", "db"),
				ctr("shop-web-1", "shop", "web"),
				ctr("blog-app-1", "blog", "app", labelWorkingDir, "/srv/blog"),
			},
			want: []group{
				{project: Project{Name: "blog", WorkingDir: "/srv/blog", ConfigFiles: []string{}}, names: []string{"blog-app-1"}},
				{project: Project{Name: "shop", WorkingDir: "/srv/shop", ConfigFiles: []string{"/srv/shop/compose.yaml"}}, names: []string{"shop-db-1", "shop-web-1", "shop-web-2"}},
				{standalone: true, names: []string{"solo"}},
			},
		},
		{
			name: "docker run of a compose-built image is standalone, compose run and hooks are not",
			in: []docker.Container{
				byHand("a-by-hand", "shop", "web"),
				ctr("shop-web-1", "shop", "web", labelWorkingDir, "/srv/shop"),
				ctr("shop-web-run-1", "shop", "web", docker.OneoffLabel, "True"),
				byHand("b-by-hand", "gone", "app"),
				hook("a-hook", "shop", "web"),
			},
			want: []group{
				{project: Project{Name: "shop", WorkingDir: "/srv/shop", ConfigFiles: []string{}}, names: []string{"a-hook", "shop-web-1", "shop-web-run-1"}},
				{standalone: true, names: []string{"a-by-hand", "b-by-hand"}},
			},
		},
		{
			name: "paths from a later container when the first lacks them",
			in: []docker.Container{
				ctr("x-a-1", "x", "a"),
				ctr("x-b-1", "x", "b", labelWorkingDir, "/srv/x"),
				ctr("x-c-1", "x", "c", labelWorkingDir, "/srv/other"),
			},
			want: []group{
				{project: Project{Name: "x", WorkingDir: "/srv/x", ConfigFiles: []string{}}, names: []string{"x-a-1", "x-b-1", "x-c-1"}},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gs := GroupContainers(tt.in)
			got := []group{}
			for _, g := range gs {
				got = append(got, group{project: g.Project, standalone: g.Standalone, app: g.App, names: names(g)})
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got  %+v\nwant %+v", got, tt.want)
			}
		})
	}
}
