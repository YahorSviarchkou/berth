package apps

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/YahorSviarchkou/berth/internal/docker"
)

// maxDockerfile is the largest file Berth reads as a Dockerfile.
const maxDockerfile = 1 << 20

// Info is what the run form shows about a Dockerfile.
type Info struct {
	Dockerfile
	// SuggestedEnvFile is the nearest .env, from the Dockerfile's folder up
	// to the project root (SuggestEnvFile); empty when there is none.
	// SuggestedEnvFileRel is the same path relative to the Dockerfile's
	// folder, for "Use ../.env".
	SuggestedEnvFile    string `json:"suggestedEnvFile"`
	SuggestedEnvFileRel string `json:"suggestedEnvFileRel"`
}

// IsDockerfileName reports names that are Dockerfiles by convention:
// Dockerfile, Dockerfile.<x> and <x>.Dockerfile, in any case.
func IsDockerfileName(name string) bool {
	n := strings.ToLower(name)
	return n == "dockerfile" || strings.HasPrefix(n, "dockerfile.") || strings.HasSuffix(n, ".dockerfile")
}

// LooksLikeDockerfile reports content whose first instruction is FROM, or
// ARG before a FROM: a Dockerfile under another name.
func LooksLikeDockerfile(data []byte) bool {
	for _, ins := range instructions(data) {
		word, _, _ := strings.Cut(ins, " ")
		switch strings.ToUpper(word) {
		case "FROM":
			return true
		case "ARG":
			continue
		default:
			return false
		}
	}
	return false
}

// ReadFile reads a file that may be a Dockerfile, refusing folders, other
// files that are not regular (a FIFO would block the open) and files too
// big to be one.
func ReadFile(path string) ([]byte, error) {
	return readRegular(path, maxDockerfile, "a compose file or a Dockerfile")
}

// readRegular reads a regular file of at most max bytes; what names the
// kind of file the user should choose instead. A missing file wraps
// fs.ErrNotExist.
func readRegular(path string, max int, what string) ([]byte, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	if fi.IsDir() {
		return nil, fmt.Errorf("%s is a folder: choose %s", path, what)
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file: choose %s", path, what)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, int64(max)+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if len(data) > max {
		return nil, fmt.Errorf("%s is too big for %s", path, what)
	}
	return data, nil
}

// Inspect reads the Dockerfile at path for the run form, with the nearest
// .env to suggest.
func Inspect(path string) (Info, error) {
	data, err := ReadFile(path)
	if err != nil {
		return Info{}, err
	}
	info := Info{Dockerfile: ParseDockerfile(data)}
	// Without a home folder the search stops at the project root or the
	// filesystem root.
	home, _ := os.UserHomeDir()
	if env := SuggestEnvFile(path, home); env != "" {
		info.SuggestedEnvFile = env
		info.SuggestedEnvFileRel = env
		if rel, err := filepath.Rel(filepath.Dir(path), env); err == nil {
			info.SuggestedEnvFileRel = filepath.ToSlash(rel)
		}
	}
	return info, nil
}

// SuggestEnvFile finds the .env nearest to the Dockerfile at path: in its
// folder, then in each parent up to the project root, the first folder
// that has .git. It never looks in home (the user's home folder) or the
// filesystem root, which hold someone's personal .env, not the project's.
// It returns "" when there is none.
func SuggestEnvFile(path, home string) string {
	if home != "" {
		home = filepath.Clean(home)
	}
	for dir := filepath.Dir(filepath.Clean(path)); ; {
		// Home is never looked in, not even for a Dockerfile kept there:
		// a .env in home holds the user's own secrets, not a project's.
		if dir == home {
			return ""
		}
		env := filepath.Join(dir, ".env")
		if fi, err := os.Stat(env); err == nil && fi.Mode().IsRegular() {
			return env
		}
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return ""
		}
		parent := filepath.Dir(dir)
		if parent == dir || parent == home || filepath.Dir(parent) == parent {
			return ""
		}
		dir = parent
	}
}

// Draft returns a new app for the Dockerfile at path with the run form's
// defaults: the folder as context, a name from the folder (and the
// Dockerfile's suffix, as in api.Dockerfile) that taken does not report,
// and the exposed ports of the last stage published on the same host ports.
func Draft(path string, info Info, taken func(name string) bool) App {
	dir := filepath.Dir(path)
	base := NormalizeName(filepath.Base(dir))
	lower := strings.ToLower(filepath.Base(path))
	suffix := ""
	if s, ok := strings.CutPrefix(lower, "dockerfile."); ok {
		suffix = s
	} else if s, ok := strings.CutSuffix(lower, ".dockerfile"); ok {
		suffix = s
	}
	if suffix = NormalizeName(suffix); suffix != "" {
		if base == "" {
			base = suffix
		} else {
			base += "-" + suffix
		}
	}
	if base == "" {
		base = "app"
	}
	name := base
	for i := 2; taken(name); i++ {
		name = base + "-" + strconv.Itoa(i)
	}
	ports := []Port{}
	if st, ok := info.Target(""); ok {
		ports = append(ports, st.Expose...)
	}
	return App{
		Name:       name,
		Dockerfile: path,
		Context:    dir,
		Ports:      ports,
		Env:        []KeyValue{},
		Volumes:    []Volume{},
		BuildArgs:  []KeyValue{},
		Restart:    "no",
	}
}

// NameConflict reports a compose project of that name on Docker that is
// not app id: running the app under its name would take the project's
// containers and networks over. labels are the containers' labels.
func NameConflict(name, id string, labels []map[string]string) error {
	for _, l := range labels {
		if docker.ContainerProject(l) == name && (id == "" || l[Label] != id) {
			return fmt.Errorf("a compose project named %s already exists: choose another name", name)
		}
	}
	return nil
}

// PortWarning says a host port of the run form is taken.
type PortWarning struct {
	// Port is the host port and protocol, such as 8080/tcp.
	Port string `json:"port"`
	Text string `json:"text"`
}

// maxChecked bounds the ports checked per call, so a wide range does not
// make the form wait; maxDials bounds the dials in flight.
const (
	maxChecked = 64
	maxDials   = 8
)

// PortWarnings checks the host ports of ports, each port and protocol once:
// published maps the host ports running containers publish ("8080/tcp") to
// the container's name; own holds the ports the app's own containers
// publish, which are neither reported nor dialled; answers says whether
// something accepts a TCP connection on a port, and is called in parallel.
func PortWarnings(ctx context.Context, ports []Port, published map[string]string, own map[string]bool, answers func(ctx context.Context, port int) bool) []PortWarning {
	out := []PortWarning{}
	seen := map[string]bool{}
	var dial []int // indexes into out of the warnings answers decides
	checked := 0
	for _, p := range ports {
		if p.Host == "" {
			continue
		}
		from, to, err := portRange(p.Host)
		if err != nil {
			continue
		}
		for n := from; n <= to && checked < maxChecked; n++ {
			key := strconv.Itoa(n) + "/" + p.Protocol
			if seen[key] || own[key] {
				continue
			}
			seen[key] = true
			checked++
			if c, ok := published[key]; ok {
				out = append(out, PortWarning{Port: key, Text: fmt.Sprintf("Port %d is published by %s", n, c)})
				continue
			}
			if p.Protocol == "tcp" {
				dial = append(dial, len(out))
				out = append(out, PortWarning{Port: key})
			}
		}
	}

	var wg sync.WaitGroup
	sem := make(chan struct{}, maxDials)
	for _, i := range dial {
		n, _ := strconv.Atoi(strings.TrimSuffix(out[i].Port, "/tcp"))
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			if answers(ctx, n) {
				out[i].Text = fmt.Sprintf("Something answers on port %d", n)
			}
		}()
	}
	wg.Wait()
	return slices.DeleteFunc(out, func(w PortWarning) bool { return w.Text == "" })
}

// Answers reports whether something on this machine accepts a TCP
// connection on port, on 127.0.0.1 or [::1]. It dials both at once, each
// for at most 300 ms, and never listens.
func Answers(ctx context.Context, port int) bool {
	return answers(ctx, port, 300*time.Millisecond, func(ctx context.Context, addr string) error {
		var d net.Dialer
		conn, err := d.DialContext(ctx, "tcp", addr)
		if err == nil {
			_ = conn.Close()
		}
		return err
	})
}

func answers(ctx context.Context, port int, timeout time.Duration, dial func(ctx context.Context, addr string) error) bool {
	hosts := []string{"127.0.0.1", "::1"}
	ok := make(chan bool, len(hosts))
	for _, host := range hosts {
		go func() {
			ctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			ok <- dial(ctx, net.JoinHostPort(host, strconv.Itoa(port))) == nil
		}()
	}
	for range hosts {
		if <-ok {
			return true
		}
	}
	return false
}

// ErrNotFound means no app has the given ID.
var ErrNotFound = errors.New("app not found")

// BuildChanged reports whether the build settings of a are not those of its
// last successful build, so that its image is not the one they describe. A
// build without a stamp counts as current.
func BuildChanged(a App) bool {
	return a.BuiltAt != 0 && a.BuildStamp != "" && a.BuildStamp != BuildSettingsStamp(a)
}

// Stale reports whether the last successful build is out of date: the build
// settings changed (BuildChanged), or the Dockerfile did after the build
// started. Never before the first build.
func Stale(a App) (bool, error) {
	if a.BuiltAt == 0 {
		return false, nil
	}
	if BuildChanged(a) {
		return true, nil
	}
	fi, err := os.Stat(a.Dockerfile)
	if err != nil {
		return false, fmt.Errorf("dockerfile not found: %s", a.Dockerfile)
	}
	return fi.ModTime().UnixMilli() > a.BuiltAt, nil
}
