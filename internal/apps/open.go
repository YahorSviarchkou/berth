package apps

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// maxDockerfile is the largest file Berth reads as a Dockerfile.
const maxDockerfile = 1 << 20

// Info is what the run form shows about a Dockerfile.
type Info struct {
	Dockerfile
	// EnvFile is the .env next to the Dockerfile, empty when there is none.
	EnvFile string `json:"envFile"`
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

// ReadFile reads a file that may be a Dockerfile, refusing folders and
// files too big to be one.
func ReadFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	if fi.IsDir() {
		return nil, fmt.Errorf("%s is a folder: choose a compose file or a Dockerfile", path)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxDockerfile+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if len(data) > maxDockerfile {
		return nil, fmt.Errorf("%s is too big for a compose file or a Dockerfile", path)
	}
	return data, nil
}

// Inspect reads the Dockerfile at path for the run form.
func Inspect(path string) (Info, error) {
	data, err := ReadFile(path)
	if err != nil {
		return Info{}, err
	}
	info := Info{Dockerfile: ParseDockerfile(data)}
	env := filepath.Join(filepath.Dir(path), ".env")
	if fi, err := os.Stat(env); err == nil && !fi.IsDir() {
		info.EnvFile = env
	}
	return info, nil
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
		if l["com.docker.compose.project"] == name && (id == "" || l[Label] != id) {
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
// make the form wait.
const maxChecked = 64

// PortWarnings checks the host ports of ports: published lists the host
// ports running containers publish ("8080/tcp") with the container's name;
// answers says whether something accepts a TCP connection on a port.
func PortWarnings(ports []Port, published map[string]string, answers func(port int) bool) []PortWarning {
	out := []PortWarning{}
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
			checked++
			key := strconv.Itoa(n) + "/" + p.Protocol
			if c, ok := published[key]; ok {
				out = append(out, PortWarning{Port: key, Text: fmt.Sprintf("Port %d is published by %s", n, c)})
				continue
			}
			if p.Protocol == "tcp" && answers(n) {
				out = append(out, PortWarning{Port: key, Text: fmt.Sprintf("Something answers on port %d", n)})
			}
		}
	}
	return out
}

// Answers reports whether something on this machine accepts a TCP
// connection on port. It only dials 127.0.0.1, briefly, and never listens.
func Answers(port int) bool {
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 300*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// ErrNotFound means no app has the given ID.
var ErrNotFound = errors.New("app not found")

// Stale reports whether the Dockerfile changed after the last successful
// build started; never before the first build.
func Stale(a App) (bool, error) {
	if a.BuiltAt == 0 {
		return false, nil
	}
	fi, err := os.Stat(a.Dockerfile)
	if err != nil {
		return false, fmt.Errorf("dockerfile not found: %s", a.Dockerfile)
	}
	return fi.ModTime().UnixMilli() > a.BuiltAt, nil
}
