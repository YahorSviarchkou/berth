// Package apps describes Dockerfile apps: a Dockerfile Berth builds and
// runs as a one-service compose project, with the settings of the run form.
// It reads Dockerfiles, checks the settings, and writes the compose spec
// and the equivalent docker commands.
package apps

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/YahorSviarchkou/berth/internal/compose"
)

// Label marks the containers and images of a Dockerfile app with the app's
// ID, so Berth tells its apps from compose projects.
const Label = "berth.app"

// SettingsLabel carries, on an app's container, the stamp of the settings
// it was created with (SettingsStamp), so Berth can tell a container that
// a restart would change.
const SettingsLabel = "berth.app.settings"

// DockerfileLabel carries, on an app's image, the absolute host path of
// the Dockerfile it was built from. The spec reaches compose on stdin, so
// the image has no compose file to tell the Images screen the path.
const DockerfileLabel = compose.LabelAppDockerfile

// Service is the name of the app's one service in its compose spec; its
// container is <name>-app-1 and its image <name>-app.
const Service = "app"

// Restart policies the run form offers; empty means no.
var restarts = []string{"", "no", "unless-stopped", "always", "on-failure"}

// App is a Dockerfile app: what to build and how to run it.
type App struct {
	ID string `json:"id"`
	// Name is the compose project name: lowercase letters, digits, "_"
	// and "-".
	Name string `json:"name"`
	// Dockerfile and Context are absolute host paths.
	Dockerfile string `json:"dockerfile"`
	Context    string `json:"context"`
	Ports      []Port `json:"ports"`
	// PublishAll publishes the ports on every interface. Off, they are
	// published on 127.0.0.1 only: on Ubuntu Docker's own iptables rules
	// bypass ufw, so a port on 0.0.0.0 is open to the network.
	PublishAll bool `json:"publishAll"`
	// Env are the variables set in the form; they win over EnvFile.
	Env []KeyValue `json:"env"`
	// EnvFile is an absolute host path of an env file compose reads at
	// every run (env_file), or empty. Berth keeps only the path: the values
	// stay in the file. Its key is not envFile, which Berth 0.2.1 decodes
	// as a flag: a string there would make it call the whole file damaged.
	EnvFile   string     `json:"envFilePath"`
	Volumes   []Volume   `json:"volumes"`
	BuildArgs []KeyValue `json:"buildArgs"`
	// Target is the stage to build; empty builds the last one.
	Target string `json:"target"`
	// Restart is the restart policy: no, unless-stopped, always or
	// on-failure.
	Restart string `json:"restart"`
	// BuiltAt is when the last successful build started, in Unix
	// milliseconds; 0 before the first.
	BuiltAt int64 `json:"builtAt"`
	// BuildStamp is the stamp of the build settings that build used
	// (BuildSettingsStamp); empty before the first, and for one from before
	// Berth kept it.
	BuildStamp string `json:"buildStamp"`
}

// Port publishes container ports on the host. Host and Container are a
// port or a range such as 8000-8010; an empty Host lets Docker pick.
type Port struct {
	Host      string `json:"host"`
	Container string `json:"container"`
	// Protocol is tcp or udp.
	Protocol string `json:"protocol"`
}

// KeyValue is one environment variable or build arg.
type KeyValue struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// Volume mounts a host folder (Kind "bind") or a named volume (Kind
// "volume") into the container.
type Volume struct {
	Kind string `json:"kind"`
	// Source is an absolute host path for a bind mount, a volume name for
	// a volume.
	Source   string `json:"source"`
	Target   string `json:"target"`
	ReadOnly bool   `json:"readOnly"`
}

var (
	keyName    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)
	volumeName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)
	stageName  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)
)

// Project is the compose project the app runs as: its name and its build
// context as the project folder. It has no compose files: the spec goes
// to compose on stdin.
func (a App) Project() compose.Project {
	return compose.Project{Name: a.Name, WorkingDir: a.Context, ConfigFiles: []string{}}
}

// Image is the name compose gives the image it builds.
func (a App) Image() string {
	return a.Name + "-" + Service
}

// Normalize trims the settings, drops empty rows and checks what is left.
func (a *App) Normalize() error {
	a.Name = strings.TrimSpace(a.Name)
	if a.Name == "" {
		return errors.New("give the app a name")
	}
	if NormalizeName(a.Name) != a.Name {
		return fmt.Errorf("the name %s is not valid: use lowercase letters, digits, _ and -", a.Name)
	}
	if !filepath.IsAbs(a.Dockerfile) {
		return fmt.Errorf("the Dockerfile %s is not an absolute path", a.Dockerfile)
	}
	a.Dockerfile = filepath.Clean(a.Dockerfile)
	if !filepath.IsAbs(a.Context) {
		return fmt.Errorf("the build context %s is not an absolute path", a.Context)
	}
	a.Context = filepath.Clean(a.Context)
	if a.EnvFile = strings.TrimSpace(a.EnvFile); a.EnvFile != "" {
		if !filepath.IsAbs(a.EnvFile) {
			return fmt.Errorf("the env file %s is not an absolute path", a.EnvFile)
		}
		a.EnvFile = filepath.Clean(a.EnvFile)
	}
	if err := a.Project().Validate(); err != nil {
		return err
	}

	var err error
	if a.Ports, err = normalizePorts(a.Ports); err != nil {
		return err
	}
	if a.Env, err = normalizePairs(a.Env, "environment variable"); err != nil {
		return err
	}
	if a.BuildArgs, err = normalizePairs(a.BuildArgs, "build arg"); err != nil {
		return err
	}
	if a.Volumes, err = normalizeVolumes(a.Volumes); err != nil {
		return err
	}
	a.Target = strings.TrimSpace(a.Target)
	if a.Target != "" && !stageName.MatchString(a.Target) {
		return fmt.Errorf("the target stage %s is not valid", a.Target)
	}
	if !slices.Contains(restarts, a.Restart) {
		return fmt.Errorf("unknown restart policy: %s", a.Restart)
	}
	if a.Restart == "" {
		a.Restart = "no"
	}
	return nil
}

// ErrEnvFileMissing means the app's env file is not there, or is no regular
// file.
var ErrEnvFileMissing = errors.New("env file not found")

// CheckBuildFiles reports a Dockerfile or build context that is not there,
// in words for the user: what is missing, a colon, its path.
func (a App) CheckBuildFiles() error {
	if fi, err := os.Stat(a.Dockerfile); err != nil || fi.IsDir() {
		return fmt.Errorf("dockerfile not found: %s", a.Dockerfile)
	}
	if fi, err := os.Stat(a.Context); err != nil || !fi.IsDir() {
		return fmt.Errorf("build context folder not found: %s", a.Context)
	}
	return nil
}

// CheckFiles reports a missing file of the app, the env file included, in
// words for the user, before compose is asked to build.
func (a App) CheckFiles() error {
	if err := a.CheckBuildFiles(); err != nil {
		return err
	}
	if a.EnvFile != "" {
		if fi, err := os.Stat(a.EnvFile); err != nil || !fi.Mode().IsRegular() {
			return fmt.Errorf("%w: %s: change or remove it in the run settings", ErrEnvFileMissing, a.EnvFile)
		}
	}
	return nil
}

// NormalizeName turns s into a valid compose project name as compose does:
// lowercase, without characters other than a-z, 0-9, "_" and "-", not
// starting with "_" or "-".
func NormalizeName(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-' {
			b.WriteRune(r)
		}
	}
	return strings.TrimLeft(b.String(), "_-")
}

func normalizePorts(ports []Port) ([]Port, error) {
	out := []Port{}
	seen := map[string]bool{}
	for _, p := range ports {
		p.Host = strings.TrimSpace(p.Host)
		p.Container = strings.TrimSpace(p.Container)
		p.Protocol = strings.ToLower(strings.TrimSpace(p.Protocol))
		if p.Host == "" && p.Container == "" {
			continue
		}
		if p.Protocol == "" {
			p.Protocol = "tcp"
		}
		if p.Protocol != "tcp" && p.Protocol != "udp" {
			return nil, fmt.Errorf("unknown protocol %s: use tcp or udp", p.Protocol)
		}
		if p.Container == "" {
			return nil, fmt.Errorf("host port %s needs a container port", p.Host)
		}
		cFrom, cTo, err := portRange(p.Container)
		if err != nil {
			return nil, fmt.Errorf("container port %s: %w", p.Container, err)
		}
		if p.Host != "" {
			hFrom, hTo, err := portRange(p.Host)
			if err != nil {
				return nil, fmt.Errorf("host port %s: %w", p.Host, err)
			}
			if hTo-hFrom != cTo-cFrom {
				return nil, fmt.Errorf("host ports %s and container ports %s differ in length", p.Host, p.Container)
			}
			for n := hFrom; n <= hTo; n++ {
				key := strconv.Itoa(n) + "/" + p.Protocol
				if seen[key] {
					return nil, fmt.Errorf("host port %s is published twice", key)
				}
				seen[key] = true
			}
		}
		out = append(out, p)
	}
	return out, nil
}

// portRange reads 80 or 8000-8010.
func portRange(s string) (from, to int, err error) {
	a, b, isRange := strings.Cut(s, "-")
	if from, err = portNumber(a); err != nil {
		return 0, 0, err
	}
	if !isRange {
		return from, from, nil
	}
	if to, err = portNumber(b); err != nil {
		return 0, 0, err
	}
	if to < from {
		return 0, 0, errors.New("the range ends before it starts")
	}
	return from, to, nil
}

func portNumber(s string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > 65535 {
		return 0, errors.New("not a port number from 1 to 65535")
	}
	return n, nil
}

func normalizePairs(pairs []KeyValue, what string) ([]KeyValue, error) {
	out := []KeyValue{}
	seen := map[string]bool{}
	for _, kv := range pairs {
		kv.Key = strings.TrimSpace(kv.Key)
		if kv.Key == "" && kv.Value == "" {
			continue
		}
		if !keyName.MatchString(kv.Key) {
			return nil, fmt.Errorf("%s name %q is not valid", what, kv.Key)
		}
		if seen[kv.Key] {
			return nil, fmt.Errorf("%s %s is set twice", what, kv.Key)
		}
		seen[kv.Key] = true
		out = append(out, kv)
	}
	return out, nil
}

func normalizeVolumes(vols []Volume) ([]Volume, error) {
	out := []Volume{}
	seen := map[string]bool{}
	for _, v := range vols {
		v.Source = strings.TrimSpace(v.Source)
		v.Target = strings.TrimSpace(v.Target)
		if v.Source == "" && v.Target == "" {
			continue
		}
		// Paths inside the container are POSIX whatever the host is.
		if !path.IsAbs(v.Target) {
			return nil, fmt.Errorf("container path %q must start with /", v.Target)
		}
		v.Target = path.Clean(v.Target)
		switch v.Kind {
		case "bind":
			if !filepath.IsAbs(v.Source) {
				return nil, fmt.Errorf("host folder %q is not an absolute path", v.Source)
			}
			v.Source = filepath.Clean(v.Source)
		case "volume":
			if !volumeName.MatchString(v.Source) {
				return nil, fmt.Errorf("volume name %q is not valid", v.Source)
			}
		default:
			return nil, fmt.Errorf("unknown mount kind %q", v.Kind)
		}
		if seen[v.Target] {
			return nil, fmt.Errorf("%s is mounted twice", v.Target)
		}
		seen[v.Target] = true
		out = append(out, v)
	}
	return out, nil
}
