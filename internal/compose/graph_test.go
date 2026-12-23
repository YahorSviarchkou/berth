package compose

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/YahorSviarchkou/berth/internal/docker"
)

func dep(service, condition string, required bool) Dependency {
	return Dependency{Service: service, Condition: condition, Required: required}
}

func svc(name string, deps ...Dependency) Service {
	s := Service{Name: name, DependsOn: []string{}, Profiles: []string{}, Dependencies: deps}
	for _, d := range deps {
		s.DependsOn = append(s.DependsOn, d.Service)
	}
	return s
}

// layout is "service:layer:row" per node, in the order the graph lists them.
func layout(g Graph) []string {
	out := make([]string, 0, len(g.Nodes))
	for _, n := range g.Nodes {
		s := n.Service + ":" + string(rune('0'+n.Layer)) + ":" + string(rune('0'+n.Row))
		if n.Undefined {
			s += ":undefined"
		}
		if n.Cycle {
			s += ":cycle"
		}
		out = append(out, s)
	}
	return out
}

func TestBuildGraphLayers(t *testing.T) {
	started := ConditionStarted
	tests := []struct {
		name     string
		services []Service
		want     []string
		warning  string
	}{
		{"empty", nil, []string{}, ""},
		{
			"independent services",
			[]Service{svc("web"), svc("cache")},
			[]string{"cache:0:0", "web:0:1"}, "",
		},
		{
			"chain",
			[]Service{svc("web", dep("api", started, true)), svc("api", dep("db", started, true)), svc("db")},
			[]string{"db:0:0", "api:1:0", "web:2:0"}, "",
		},
		{
			// web needs auth and cache, both need db: db, then auth and
			// cache side by side, then web.
			"diamond",
			[]Service{
				svc("web", dep("auth", started, true), dep("cache", started, true)),
				svc("auth", dep("db", started, true)),
				svc("cache", dep("db", started, true)),
				svc("db"),
			},
			[]string{"db:0:0", "auth:1:0", "cache:1:1", "web:2:0"}, "",
		},
		{
			// The layer is one more than the highest dependency, not the
			// lowest: web waits for both db and api.
			"longest path wins",
			[]Service{svc("web", dep("db", started, true), dep("api", started, true)), svc("api", dep("db", started, true)), svc("db")},
			[]string{"db:0:0", "api:1:0", "web:2:0"}, "",
		},
		{
			"missing dependency",
			[]Service{svc("web", dep("ghost", started, false))},
			[]string{"ghost:0:0:undefined", "web:1:0"}, "",
		},
		{
			"two-service cycle",
			[]Service{svc("a", dep("b", started, true)), svc("b", dep("a", started, true))},
			[]string{"a:0:0:cycle", "b:0:1:cycle"},
			"Dependency cycle: a → b → a. Compose refuses to start these services.",
		},
		{
			"self dependency",
			[]Service{svc("a", dep("a", started, true))},
			[]string{"a:0:0:cycle"},
			"Dependency cycle: a → a. Compose refuses to start these services.",
		},
		{
			// The cycle shares one layer above its dependency, and what
			// depends on the cycle comes after it.
			"cycle between other services",
			[]Service{
				svc("db"),
				svc("a", dep("b", started, true), dep("db", started, true)),
				svc("b", dep("c", started, true)),
				svc("c", dep("a", started, true)),
				svc("web", dep("c", started, true)),
			},
			[]string{"db:0:0", "a:1:0:cycle", "c:1:1:cycle", "b:1:2:cycle", "web:2:0"},
			"Dependency cycle: a → b → c → a. Compose refuses to start these services.",
		},
		{
			"two cycles",
			[]Service{
				svc("a", dep("b", started, true)), svc("b", dep("a", started, true)),
				svc("x", dep("y", started, true)), svc("y", dep("x", started, true)),
			},
			[]string{"a:0:0:cycle", "b:0:1:cycle", "x:0:2:cycle", "y:0:3:cycle"},
			"Dependency cycles: a → b → a; x → y → x. Compose refuses to start these services.",
		},
	}
	for _, tt := range tests {
		g := BuildGraph(tt.services)
		if got := layout(g); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: layout %v, want %v", tt.name, got, tt.want)
		}
		if g.Warning != tt.warning {
			t.Errorf("%s: warning %q, want %q", tt.name, g.Warning, tt.warning)
		}
	}
}

func TestBuildGraphRowsFollowDependencies(t *testing.T) {
	// Without reordering, "a" would sit above "b" in layer 1 although it
	// depends on "z", the lower one of layer 0; the edges would cross.
	g := BuildGraph([]Service{
		svc("a", dep("z", ConditionStarted, true)),
		svc("b", dep("m", ConditionStarted, true)),
		svc("m"),
		svc("z"),
	})
	want := []string{"m:0:0", "z:0:1", "b:1:0", "a:1:1"}
	if got := layout(g); !reflect.DeepEqual(got, want) {
		t.Errorf("layout %v, want %v", got, want)
	}
}

func TestBuildGraphEdges(t *testing.T) {
	g := BuildGraph([]Service{
		svc("web",
			dep("cache", ConditionHealthy, true),
			dep("migrate", ConditionCompleted, true),
			dep("metrics", ConditionStarted, false),
			// A service that comes twice (scaled containers in label mode)
			// gives one edge.
			dep("cache", ConditionHealthy, true),
		),
		svc("cache"), svc("migrate"),
		// Profiles are kept; DependsOn alone counts as service_started.
		{Name: "worker", DependsOn: []string{"cache"}, Profiles: []string{"tools"}},
	})
	want := []GraphEdge{
		{From: "cache", To: "web", Condition: ConditionHealthy, Required: true, Via: []int{}},
		{From: "migrate", To: "web", Condition: ConditionCompleted, Required: true, Via: []int{}},
		{From: "metrics", To: "web", Condition: ConditionStarted, Required: false, Via: []int{}},
		{From: "cache", To: "worker", Condition: ConditionStarted, Required: true, Via: []int{}},
	}
	if !reflect.DeepEqual(g.Edges, want) {
		t.Errorf("edges:\n got %+v\nwant %+v", g.Edges, want)
	}
	for _, n := range g.Nodes {
		if n.Service == "worker" && !reflect.DeepEqual(n.Profiles, []string{"tools"}) {
			t.Errorf("worker profiles = %v", n.Profiles)
		}
		if n.Profiles == nil {
			t.Errorf("%s: nil profiles", n.Service)
		}
	}
}

func TestBuildGraphWaypoints(t *testing.T) {
	// web needs db directly and through api and auth: the edge db → web
	// crosses layers 1 and 2 and gets a slot in each, below their nodes.
	started := ConditionStarted
	g := BuildGraph([]Service{
		svc("db"),
		svc("api", dep("db", started, true)),
		svc("auth", dep("api", started, true)),
		svc("web", dep("auth", started, true), dep("db", started, true)),
	})
	want := []string{"db:0:0", "api:1:0", "auth:2:0", "web:3:0"}
	if got := layout(g); !reflect.DeepEqual(got, want) {
		t.Errorf("layout %v, want %v", got, want)
	}
	via := map[string][]int{}
	for _, e := range g.Edges {
		via[e.From+">"+e.To] = e.Via
	}
	wantVia := map[string][]int{"db>api": {}, "api>auth": {}, "auth>web": {}, "db>web": {1, 1}}
	if !reflect.DeepEqual(via, wantVia) {
		t.Errorf("via %v, want %v", via, wantVia)
	}
}

func TestBuildGraphWaypointsKeepOrder(t *testing.T) {
	// A waypoint is ordered like a node: the long edge from z, the lower
	// node of layer 0, passes below b in layer 1.
	started := ConditionStarted
	g := BuildGraph([]Service{
		svc("a"), svc("z"),
		svc("b", dep("a", started, true)),
		svc("c", dep("b", started, true), dep("z", started, true)),
	})
	for _, e := range g.Edges {
		if e.From == "z" && !reflect.DeepEqual(e.Via, []int{1}) {
			t.Errorf("z → c via %v, want [1]", e.Via)
		}
	}
}

func TestParseDependsOnLabel(t *testing.T) {
	tests := []struct {
		label string
		want  []Dependency
	}{
		{"", nil},
		{"cache:service_started:false", []Dependency{dep("cache", ConditionStarted, true)}},
		{
			"db:service_healthy:true,migrate:service_completed_successfully:false",
			[]Dependency{dep("db", ConditionHealthy, true), dep("migrate", ConditionCompleted, true)},
		},
		// Older compose versions wrote only the name.
		{"cache", []Dependency{dep("cache", ConditionStarted, true)}},
		{" cache:service_started:false , ", []Dependency{dep("cache", ConditionStarted, true)}},
	}
	for _, tt := range tests {
		if got := parseDependsOnLabel(tt.label); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("parseDependsOnLabel(%q) = %+v, want %+v", tt.label, got, tt.want)
		}
	}
}

func TestLabelServices(t *testing.T) {
	c := func(project, service, dependsOn string) docker.Container {
		return docker.Container{Labels: map[string]string{
			labelProject: project, docker.OneoffLabel: "False", labelService: service, labelDependsOn: dependsOn,
		}}
	}
	cs := []docker.Container{
		c("shop", "web", "cache:service_healthy:false,api:service_started:true"),
		// A second container of web, as with scale.
		c("shop", "web", "api:service_started:true,cache:service_healthy:false"),
		c("shop", "api", ""),
		c("other", "web", "db:service_started:false"),
		// A `compose run` container of a service with no other container.
		{Labels: map[string]string{labelProject: "shop", labelService: "debug", docker.OneoffLabel: "True", labelDependsOn: "web:service_started:false"}},
		// docker run of an image compose built, as above.
		byHand("by-hand", "shop", "manual"),
		hook("shop-setup-pre-start", "shop", "setup"),
		{Labels: map[string]string{}},
	}
	got := LabelServices("shop", cs)
	want := []Service{
		{Name: "api", DependsOn: []string{}, Profiles: []string{}, Dependencies: []Dependency{}},
		{
			Name: "web", DependsOn: []string{"api", "cache"}, Profiles: []string{},
			Dependencies: []Dependency{dep("api", ConditionStarted, true), dep("cache", ConditionHealthy, true)},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("LabelServices:\n got %+v\nwant %+v", got, want)
	}

	// cache has no container: it shows as a dependency only.
	g := BuildGraph(got)
	if l := strings.Join(layout(g), " "); l != "api:0:0 cache:0:1:undefined web:1:0" {
		t.Errorf("label graph layout %s", l)
	}
}

type fakeServices struct {
	services []Service
	err      error
}

func (f fakeServices) Services(context.Context, Project) ([]Service, error) { return f.services, f.err }

type fakeContainers struct {
	cs    []docker.Container
	err   error
	calls *int
}

func (f fakeContainers) Containers(context.Context) ([]docker.Container, error) {
	if f.calls != nil {
		*f.calls++
	}
	return f.cs, f.err
}

func TestProjectGraph(t *testing.T) {
	p := Project{Name: "shop", WorkingDir: "/srv/shop"}
	ctx := context.Background()
	labelled := []docker.Container{{Labels: map[string]string{
		labelProject: "shop", docker.OneoffLabel: "False", labelService: "web", labelDependsOn: "db:service_healthy:false",
	}}}
	configErr := errors.New("compose file not found: /srv/shop/compose.yaml")

	// Compose answers: the containers are not read.
	calls := 0
	g, err := ProjectGraph(ctx, fakeServices{services: []Service{svc("db"), svc("web", dep("db", ConditionHealthy, false))}},
		fakeContainers{cs: labelled, calls: &calls}, p)
	if err != nil || g.Source != GraphFromCompose || g.Reason != "" || len(g.Nodes) != 2 || calls != 0 {
		t.Errorf("compose: %+v, %v, %d container reads", g, err, calls)
	}
	if e := g.Edges[0]; e.From != "db" || e.To != "web" || e.Condition != ConditionHealthy || e.Required {
		t.Errorf("compose edge %+v", e)
	}

	// Config fails: the labels stand in, with the reason.
	g, err = ProjectGraph(ctx, fakeServices{err: configErr}, fakeContainers{cs: labelled}, p)
	if err != nil || g.Source != GraphFromLabels || g.Reason != configErr.Error() {
		t.Fatalf("labels: %+v, %v", g, err)
	}
	if l := strings.Join(layout(g), " "); l != "db:0:0:undefined web:1:0" {
		t.Errorf("labels layout %s", l)
	}

	// Nothing to read either: the error of config.
	if _, err := ProjectGraph(ctx, fakeServices{err: configErr}, fakeContainers{}, p); err != configErr {
		t.Errorf("no containers: err %v, want %v", err, configErr)
	}
	if _, err := ProjectGraph(ctx, fakeServices{err: configErr}, fakeContainers{err: errors.New("down")}, p); err != configErr {
		t.Errorf("list fails: err %v, want %v", err, configErr)
	}

	// Cancelled: no fallback.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := ProjectGraph(cctx, fakeServices{err: context.Canceled}, fakeContainers{cs: labelled}, p); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: err %v", err)
	}
}
