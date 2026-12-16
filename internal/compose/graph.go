package compose

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/YahorSviarchkou/berth/internal/docker"
)

// labelDependsOn is what compose writes on each container it creates: the
// service's depends_on as "service:condition:restart" entries joined by
// commas, in no fixed order, and empty when there are none.
const labelDependsOn = "com.docker.compose.depends_on"

// labelOneOff is "True" on the containers of `docker compose run`.
const labelOneOff = "com.docker.compose.oneoff"

// Sources of a Graph.
const (
	// GraphFromCompose means docker compose config resolved the project:
	// every service, those behind profiles too.
	GraphFromCompose = "compose"
	// GraphFromLabels means the graph was read from the labels of the
	// project's containers: only services with a container, and the ones
	// they name, are known.
	GraphFromLabels = "labels"
)

// GraphNode is a service in the dependency graph.
type GraphNode struct {
	Service string `json:"service"`
	// Layer is the column in start order: 0 for services that depend on
	// nothing, otherwise one more than the highest layer of the services it
	// depends on. The services of a cycle share one layer.
	Layer int `json:"layer"`
	// Row is the slot of the node in its layer, from 0 at the top, chosen
	// to keep edges short. Slots are shared with the waypoints of edges
	// that cross the layer (GraphEdge.Via).
	Row      int      `json:"row"`
	Profiles []string `json:"profiles"`
	// Undefined marks a service that others depend on but that is not in
	// the list the graph was built from.
	Undefined bool `json:"undefined"`
	// Cycle marks a service on a dependency cycle.
	Cycle bool `json:"cycle"`
}

// GraphEdge is one depends_on entry, pointing in start order: From is the
// service depended on, To the service that waits for it.
type GraphEdge struct {
	From      string `json:"from"`
	To        string `json:"to"`
	Condition string `json:"condition"`
	Required  bool   `json:"required"`
	// Via are the slots the edge passes through in each layer between From
	// and To, in order, so that it never runs under a node of a middle
	// layer. Empty for edges between neighbouring layers and within one.
	Via []int `json:"via"`
}

// Graph is the dependency graph of a compose project, laid out in layers.
type Graph struct {
	// Nodes come by layer, then row.
	Nodes []GraphNode `json:"nodes"`
	Edges []GraphEdge `json:"edges"`
	// Source is GraphFromCompose or GraphFromLabels.
	Source string `json:"source"`
	// Reason is why the graph comes from labels: what docker compose config
	// said. Empty for GraphFromCompose.
	Reason string `json:"reason"`
	// Warning names the dependency cycles; empty when there are none.
	Warning string `json:"warning"`
}

// BuildGraph lays out services in layers by their dependencies and names
// any cycle in Warning; cycles never make it fail. A dependency on a
// service that is not in services adds an Undefined node. Source and
// Reason are left to the caller.
func BuildGraph(services []Service) Graph {
	deps := make(map[string][]Dependency)
	profiles := make(map[string][]string)
	for _, s := range services {
		if _, ok := deps[s.Name]; !ok {
			deps[s.Name] = nil
		}
		profiles[s.Name] = s.Profiles
		deps[s.Name] = append(deps[s.Name], serviceDeps(s)...)
	}
	defined := make(map[string]bool, len(deps))
	for name := range deps {
		defined[name] = true
	}

	var edges []GraphEdge
	seenEdge := make(map[[2]string]bool)
	adj := make(map[string][]string)
	for _, name := range sortedKeys(deps) {
		for _, d := range deps[name] {
			if _, ok := deps[d.Service]; !ok {
				deps[d.Service] = nil
			}
			key := [2]string{d.Service, name}
			if seenEdge[key] {
				continue
			}
			seenEdge[key] = true
			adj[name] = append(adj[name], d.Service)
			edges = append(edges, GraphEdge{From: d.Service, To: name, Condition: cmp.Or(d.Condition, ConditionStarted), Required: d.Required})
		}
	}
	names := sortedKeys(deps)

	comps := components(names, adj)
	compOf := make(map[string]int, len(names))
	for i, c := range comps {
		for _, n := range c {
			compOf[n] = i
		}
	}
	// components returns dependencies before the services that need them.
	compLayer := make([]int, len(comps))
	for i, c := range comps {
		for _, n := range c {
			for _, d := range adj[n] {
				if j := compOf[d]; j != i {
					compLayer[i] = max(compLayer[i], compLayer[j]+1)
				}
			}
		}
	}

	var cycles []string
	onCycle := make(map[string]bool)
	for _, c := range comps {
		if len(c) == 1 && !slices.Contains(adj[c[0]], c[0]) {
			continue
		}
		for _, n := range c {
			onCycle[n] = true
		}
		cycles = append(cycles, cyclePath(c, adj))
	}

	layer := make(map[string]int, len(names))
	for _, n := range names {
		layer[n] = compLayer[compOf[n]]
	}

	// An edge that skips layers gets a waypoint in each layer it crosses,
	// placed like a node so the rows keep it clear of the nodes there.
	slots := slices.Clone(names)
	routed := make(map[string][]string, len(adj))
	dummies := make([][]string, len(edges))
	for i, e := range edges {
		from, to := layer[e.From], layer[e.To]
		prev := e.From
		for l := from + 1; l < to; l++ {
			d := waypointName(i, l)
			layer[d] = l
			slots = append(slots, d)
			routed[d] = []string{prev}
			dummies[i] = append(dummies[i], d)
			prev = d
		}
		routed[e.To] = append(routed[e.To], prev)
	}
	slices.Sort(slots)
	rows := orderRows(slots, layer, routed)
	for i := range edges {
		edges[i].Via = make([]int, 0, len(dummies[i]))
		for _, d := range dummies[i] {
			edges[i].Via = append(edges[i].Via, rows[d])
		}
	}

	nodes := make([]GraphNode, 0, len(names))
	for _, n := range names {
		p := profiles[n]
		if p == nil {
			p = []string{}
		}
		nodes = append(nodes, GraphNode{
			Service:   n,
			Layer:     layer[n],
			Row:       rows[n],
			Profiles:  p,
			Undefined: !defined[n],
			Cycle:     onCycle[n],
		})
	}
	slices.SortFunc(nodes, func(a, b GraphNode) int {
		return cmp.Or(cmp.Compare(a.Layer, b.Layer), cmp.Compare(a.Row, b.Row))
	})
	if edges == nil {
		edges = []GraphEdge{}
	}

	g := Graph{Nodes: nodes, Edges: edges}
	if len(cycles) > 0 {
		word := "cycle"
		if len(cycles) > 1 {
			word = "cycles"
		}
		g.Warning = fmt.Sprintf("Dependency %s: %s. Compose refuses to start these services.", word, strings.Join(cycles, "; "))
	}
	return g
}

// waypointName names the waypoint of edge i in layer l; "~" sorts after
// every service name, so on a tie a node keeps the upper slot.
func waypointName(i, l int) string {
	return "~" + strconv.Itoa(i) + ":" + strconv.Itoa(l)
}

// serviceDeps are the dependencies of s with their conditions; a Service
// built by hand may name them in DependsOn only.
func serviceDeps(s Service) []Dependency {
	if len(s.Dependencies) > 0 || len(s.DependsOn) == 0 {
		return s.Dependencies
	}
	out := make([]Dependency, 0, len(s.DependsOn))
	for _, d := range s.DependsOn {
		out = append(out, Dependency{Service: d, Condition: ConditionStarted, Required: true})
	}
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// components returns the strongly connected components of the graph adj
// (service to the services it depends on), each in name order, with every
// component after the ones it depends on (Tarjan's algorithm).
func components(names []string, adj map[string][]string) [][]string {
	index := make(map[string]int, len(names))
	low := make(map[string]int, len(names))
	onStack := make(map[string]bool, len(names))
	var stack []string
	var out [][]string
	next := 0

	var visit func(n string)
	visit = func(n string) {
		index[n] = next
		low[n] = next
		next++
		stack = append(stack, n)
		onStack[n] = true
		for _, d := range adj[n] {
			if _, seen := index[d]; !seen {
				visit(d)
				low[n] = min(low[n], low[d])
			} else if onStack[d] {
				low[n] = min(low[n], index[d])
			}
		}
		if low[n] != index[n] {
			return
		}
		var comp []string
		for {
			top := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			onStack[top] = false
			comp = append(comp, top)
			if top == n {
				break
			}
		}
		slices.Sort(comp)
		out = append(out, comp)
	}
	for _, n := range names {
		if _, seen := index[n]; !seen {
			visit(n)
		}
	}
	return out
}

// cyclePath names one cycle through the component comp, from its first
// service back to it: "a → b → a", where each arrow reads "depends on".
func cyclePath(comp []string, adj map[string][]string) string {
	start := comp[0]
	in := make(map[string]bool, len(comp))
	for _, n := range comp {
		in[n] = true
	}
	// Breadth-first from start to the first service that depends on start.
	prev := map[string]string{start: ""}
	queue := []string{start}
	end := ""
	for len(queue) > 0 && end == "" {
		n := queue[0]
		queue = queue[1:]
		for _, d := range adj[n] {
			if d == start {
				end = n
				break
			}
			if _, seen := prev[d]; !seen && in[d] {
				prev[d] = n
				queue = append(queue, d)
			}
		}
	}
	path := []string{start}
	for n := end; n != start && n != ""; n = prev[n] {
		path = append(path, n)
	}
	slices.Reverse(path[1:])
	return strings.Join(append(path, start), " → ")
}

// orderRows places the services of each layer so that edges cross less: a
// pass down the layers sorts each by the mean row of what it depends on, a
// pass up by the mean row of its dependents, and a last pass down again.
// Ties keep name order, so the layout is the same on every call.
func orderRows(names []string, layer map[string]int, adj map[string][]string) map[string]int {
	dependents := make(map[string][]string)
	for _, n := range names {
		for _, d := range adj[n] {
			dependents[d] = append(dependents[d], n)
		}
	}
	top := 0
	for _, n := range names {
		top = max(top, layer[n])
	}
	layers := make([][]string, top+1)
	for _, n := range names {
		layers[layer[n]] = append(layers[layer[n]], n)
	}
	row := make(map[string]int, len(names))
	for _, l := range layers {
		for i, n := range l {
			row[n] = i
		}
	}

	sortLayer := func(l int, neighbours map[string][]string, other func(int) bool) {
		key := make(map[string]float64, len(layers[l]))
		for _, n := range layers[l] {
			sum, count := 0.0, 0
			for _, m := range neighbours[n] {
				if other(layer[m]) {
					sum += float64(row[m])
					count++
				}
			}
			if count == 0 {
				key[n] = float64(row[n])
			} else {
				key[n] = sum / float64(count)
			}
		}
		slices.SortStableFunc(layers[l], func(a, b string) int {
			return cmp.Or(cmp.Compare(key[a], key[b]), cmp.Compare(a, b))
		})
		for i, n := range layers[l] {
			row[n] = i
		}
	}
	for l := 1; l <= top; l++ {
		sortLayer(l, adj, func(m int) bool { return m < l })
	}
	for l := top - 1; l >= 0; l-- {
		sortLayer(l, dependents, func(m int) bool { return m > l })
	}
	for l := 1; l <= top; l++ {
		sortLayer(l, adj, func(m int) bool { return m < l })
	}
	return row
}

// ServiceReader reads the services of a compose project; *CLI is one.
type ServiceReader interface {
	Services(ctx context.Context, p Project) ([]Service, error)
}

// ContainerLister lists every container; *docker.Service is one.
type ContainerLister interface {
	Containers(ctx context.Context) ([]docker.Container, error)
}

var (
	_ ServiceReader   = (*CLI)(nil)
	_ ContainerLister = (*docker.Service)(nil)
)

// ProjectGraph returns the dependency graph of project p from what docker
// compose config resolves. When that fails, as when the compose files have
// moved, it reads the depends_on labels of the project's containers
// instead and puts the error in Reason; with no container to read either,
// it returns the error of config.
func ProjectGraph(ctx context.Context, sr ServiceReader, cl ContainerLister, p Project) (Graph, error) {
	services, err := sr.Services(ctx, p)
	if err == nil {
		g := BuildGraph(services)
		g.Source = GraphFromCompose
		return g, nil
	}
	if ctx.Err() != nil {
		return Graph{}, ctx.Err()
	}
	cs, lerr := cl.Containers(ctx)
	if lerr != nil {
		return Graph{}, err
	}
	services = LabelServices(p.Name, cs)
	if len(services) == 0 {
		return Graph{}, err
	}
	g := BuildGraph(services)
	g.Source = GraphFromLabels
	g.Reason = err.Error()
	return g, nil
}

// LabelServices reads the services of project from the depends_on labels
// of its containers, for when docker compose config cannot resolve the
// project. The labels carry no profiles and no required flag: every
// dependency counts as required. Services without a container are known
// only as dependencies of others. Containers of `docker compose run` are
// left out.
func LabelServices(project string, cs []docker.Container) []Service {
	byName := make(map[string]*Service)
	for _, c := range cs {
		if c.Labels[labelProject] != project || c.Labels[labelOneOff] == "True" {
			continue
		}
		name := c.Labels[labelService]
		if name == "" {
			continue
		}
		s := byName[name]
		if s == nil {
			s = &Service{Name: name, DependsOn: []string{}, Profiles: []string{}, Dependencies: []Dependency{}}
			byName[name] = s
		}
		for _, d := range parseDependsOnLabel(c.Labels[labelDependsOn]) {
			if !slices.Contains(s.DependsOn, d.Service) {
				s.DependsOn = append(s.DependsOn, d.Service)
				s.Dependencies = append(s.Dependencies, d)
			}
		}
	}
	out := make([]Service, 0, len(byName))
	for _, name := range sortedKeys(byName) {
		s := byName[name]
		slices.SortFunc(s.Dependencies, func(a, b Dependency) int { return cmp.Compare(a.Service, b.Service) })
		slices.Sort(s.DependsOn)
		out = append(out, *s)
	}
	return out
}

// parseDependsOnLabel reads "cache:service_healthy:false,db:service_started:true".
// The third field is the restart flag, which the graph does not show.
func parseDependsOnLabel(v string) []Dependency {
	var out []Dependency
	for _, entry := range strings.Split(v, ",") {
		parts := strings.Split(strings.TrimSpace(entry), ":")
		if parts[0] == "" {
			continue
		}
		cond := ConditionStarted
		if len(parts) > 1 && parts[1] != "" {
			cond = parts[1]
		}
		out = append(out, Dependency{Service: parts[0], Condition: cond, Required: true})
	}
	return out
}
