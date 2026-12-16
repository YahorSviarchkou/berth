package docker

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
)

// Containers lists all containers, running and stopped.
func (s *Service) Containers(ctx context.Context) ([]Container, error) {
	items, err := s.listContainers(ctx)
	if err != nil {
		return nil, err
	}
	return containers(items), nil
}

// containers turns list items into Containers ordered by name.
func containers(items []container.Summary) []Container {
	out := make([]Container, 0, len(items))
	for _, c := range items {
		out = append(out, Container{
			ID:      c.ID,
			Name:    containerName(c.Names),
			Image:   c.Image,
			ImageID: c.ImageID,
			State:   string(c.State),
			Status:  c.Status,
			Created: c.Created,
			Ports:   summaryPorts(c.Ports),
			Labels:  orEmptyMap(c.Labels),
		})
	}
	slices.SortFunc(out, func(a, b Container) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	return out
}

func (s *Service) listContainers(ctx context.Context) ([]container.Summary, error) {
	res, err := s.api.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err != nil {
		return nil, fmt.Errorf("list containers: %w", err)
	}
	return res.Items, nil
}

// Container inspects one container for the details screen. Env values that
// look like secrets are marked by IsSecretEnv.
func (s *Service) Container(ctx context.Context, id string) (ContainerDetail, error) {
	res, err := s.api.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	if err != nil {
		return ContainerDetail{}, fmt.Errorf("inspect %s: %w", id, err)
	}
	c := res.Container
	d := ContainerDetail{
		Container: Container{
			ID:      c.ID,
			Name:    strings.TrimPrefix(c.Name, "/"),
			ImageID: c.Image,
			Created: parseTime(c.Created),
			Ports:   []Port{},
			Labels:  map[string]string{},
		},
		RestartCount: c.RestartCount,
		Command:      strings.TrimSpace(strings.Join(append([]string{c.Path}, c.Args...), " ")),
		Env:          []EnvVar{},
		Mounts:       []Mount{},
		Tmpfs:        []TmpfsMount{},
		Networks:     []string{},
	}
	if st := c.State; st != nil {
		d.State = string(st.Status)
		d.StartedAt = st.StartedAt
		d.FinishedAt = st.FinishedAt
		d.ExitCode = st.ExitCode
	}
	if cfg := c.Config; cfg != nil {
		d.Image = cfg.Image
		d.WorkingDir = cfg.WorkingDir
		d.Labels = orEmptyMap(cfg.Labels)
		for _, kv := range cfg.Env {
			name, value, _ := strings.Cut(kv, "=")
			d.Env = append(d.Env, EnvVar{Name: name, Value: value, Secret: IsSecretEnv(name)})
		}
	}
	for _, m := range c.Mounts {
		mt := Mount{
			Type:        string(m.Type),
			Source:      m.Source,
			Destination: m.Destination,
			ReadOnly:    !m.RW,
		}
		if m.Type == mount.TypeVolume {
			mt.Name = m.Name
		}
		d.Mounts = append(d.Mounts, mt)
	}
	// Inspect builds Mounts from a map, so its order changes between calls.
	slices.SortFunc(d.Mounts, func(a, b Mount) int { return cmp.Compare(a.Destination, b.Destination) })
	if hc := c.HostConfig; hc != nil {
		for _, target := range slices.Sorted(maps.Keys(hc.Tmpfs)) {
			d.Tmpfs = append(d.Tmpfs, TmpfsMount{Target: target, Options: hc.Tmpfs[target]})
		}
	}
	if ns := c.NetworkSettings; ns != nil {
		d.Networks = slices.Sorted(maps.Keys(ns.Networks))
		d.Ports = portMapPorts(ns.Ports)
	}
	// The containerd image store does not always report MergedDir.
	if gd := c.GraphDriver; gd != nil {
		d.RootFS = gd.Data["MergedDir"]
	}
	return d, nil
}

// Start starts a stopped container.
func (s *Service) Start(ctx context.Context, id string) error {
	if _, err := s.api.ContainerStart(ctx, id, client.ContainerStartOptions{}); err != nil {
		return fmt.Errorf("start %s: %w", id, err)
	}
	return nil
}

// Stop stops a running container with its own stop timeout.
func (s *Service) Stop(ctx context.Context, id string) error {
	if _, err := s.api.ContainerStop(ctx, id, client.ContainerStopOptions{}); err != nil {
		return fmt.Errorf("stop %s: %w", id, err)
	}
	return nil
}

// Restart restarts a container.
func (s *Service) Restart(ctx context.Context, id string) error {
	if _, err := s.api.ContainerRestart(ctx, id, client.ContainerRestartOptions{}); err != nil {
		return fmt.Errorf("restart %s: %w", id, err)
	}
	return nil
}

// Remove removes a container. A running container needs force, which the UI
// asks the user for. Volumes of the container are kept.
func (s *Service) Remove(ctx context.Context, id string, force bool) error {
	if _, err := s.api.ContainerRemove(ctx, id, client.ContainerRemoveOptions{Force: force}); err != nil {
		return fmt.Errorf("remove %s: %w", id, err)
	}
	return nil
}

// containerName picks the container's own name from Names. Legacy links add
// names like "/web/db" (the alias of db inside web), so prefer one without a
// second slash.
func containerName(names []string) string {
	for _, n := range names {
		n = strings.TrimPrefix(n, "/")
		if !strings.Contains(n, "/") {
			return n
		}
	}
	if len(names) > 0 {
		return strings.TrimPrefix(names[0], "/")
	}
	return ""
}

func summaryPorts(ps []container.PortSummary) []Port {
	out := make([]Port, 0, len(ps))
	for _, p := range ps {
		out = append(out, Port{IP: addrString(p.IP), PrivatePort: p.PrivatePort, PublicPort: p.PublicPort, Type: p.Type})
	}
	return normalizePorts(out)
}

func portMapPorts(pm network.PortMap) []Port {
	out := make([]Port, 0, len(pm))
	for p, bindings := range pm {
		base := Port{PrivatePort: p.Num(), Type: string(p.Proto())}
		if len(bindings) == 0 {
			out = append(out, base)
			continue
		}
		for _, b := range bindings {
			pb := base
			pb.IP = addrString(b.HostIP)
			if n, err := strconv.ParseUint(b.HostPort, 10, 16); err == nil {
				pb.PublicPort = uint16(n)
			}
			out = append(out, pb)
		}
	}
	return normalizePorts(out)
}

// normalizePorts drops the IPv6 twin of a port Docker publishes on both
// families ("8080:80" shows up as 0.0.0.0:8080 and [::]:8080) and sorts the
// rest by container port.
func normalizePorts(ps []Port) []Port {
	// IPv4 first, so the twin that survives is the IPv4 one.
	slices.SortStableFunc(ps, func(a, b Port) int {
		return cmp.Compare(ipFamily(a.IP), ipFamily(b.IP))
	})
	type key struct {
		private, public uint16
		proto, scope    string
	}
	seen := make(map[key]bool, len(ps))
	out := make([]Port, 0, len(ps))
	for _, p := range ps {
		k := key{p.PrivatePort, p.PublicPort, p.Type, ipScope(p.IP)}
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b Port) int {
		return cmp.Or(
			cmp.Compare(a.PrivatePort, b.PrivatePort),
			cmp.Compare(a.Type, b.Type),
			cmp.Compare(a.PublicPort, b.PublicPort),
			cmp.Compare(a.IP, b.IP),
		)
	})
	return out
}

// ipScope maps the any-address and loopback of both families to one value,
// so their IPv4 and IPv6 bindings count as the same port.
func ipScope(ip string) string {
	a, err := netip.ParseAddr(ip)
	switch {
	case err != nil:
		return ip
	case a.IsUnspecified():
		return "any"
	case a.IsLoopback():
		return "loopback"
	default:
		return a.Unmap().String()
	}
}

// ipFamily is 6 for an IPv6 address and 4 otherwise.
func ipFamily(ip string) int {
	if a, err := netip.ParseAddr(ip); err == nil && a.Is6() && !a.Is4In6() {
		return 6
	}
	return 4
}

func addrString(a netip.Addr) string {
	if !a.IsValid() {
		return ""
	}
	return a.String()
}

// parseTime turns an RFC 3339 timestamp from inspect into Unix seconds, the
// unit the list uses; 0 when it does not parse.
func parseTime(s string) int64 {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return 0
	}
	return t.Unix()
}

// orEmptyMap keeps JSON from sending null for a missing label map.
func orEmptyMap(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}
