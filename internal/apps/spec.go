package apps

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/YahorSviarchkou/berth/internal/docker"
	"path/filepath"
	"strings"
)

// composeFile is the compose file of an app. JSON is YAML, so compose reads it
// as it is; the json package quotes every value.
type composeFile struct {
	Name     string                 `json:"name"`
	Services map[string]service     `json:"services"`
	Volumes  map[string]namedVolume `json:"volumes,omitempty"`
}

type service struct {
	Build       build             `json:"build"`
	Labels      map[string]string `json:"labels"`
	Ports       []string          `json:"ports,omitempty"`
	Environment map[string]string `json:"environment,omitempty"`
	EnvFile     []string          `json:"env_file,omitempty"`
	Volumes     []mount           `json:"volumes,omitempty"`
	Restart     string            `json:"restart,omitempty"`
}

type build struct {
	Context    string            `json:"context"`
	Dockerfile string            `json:"dockerfile"`
	Target     string            `json:"target,omitempty"`
	Args       map[string]string `json:"args,omitempty"`
	Labels     map[string]string `json:"labels"`
}

type mount struct {
	Type     string `json:"type"`
	Source   string `json:"source"`
	Target   string `json:"target"`
	ReadOnly bool   `json:"read_only,omitempty"`
}

// namedVolume keeps the volume's own name, as docker run -v name:/path
// does, instead of the project-prefixed one compose would give it.
type namedVolume struct {
	Name string `json:"name"`
}

// Spec returns the compose file that builds and runs a: one service, the
// berth.app label on its container and image, the settings stamp on its
// container and the Dockerfile's path on its image, every value escaped
// so compose interpolates nothing. a must be normalized.
func Spec(a App) ([]byte, error) {
	data, err := spec(a, "")
	if err != nil {
		return nil, err
	}
	return spec(a, stamp(data))
}

// SettingsStamp is a short hash of everything Berth passes compose for a:
// a container whose SettingsLabel differs was created with other settings.
func SettingsStamp(a App) (string, error) {
	data, err := spec(a, "")
	if err != nil {
		return "", err
	}
	return stamp(data), nil
}

// BuildSettingsStamp is a short hash of the settings that decide what
// building a gives: the Dockerfile, the context, the target and the build
// args. A change of the rest, such as ports, leaves the image as it is.
func BuildSettingsStamp(a App) string {
	// Its own struct: a field added to the spec must not turn every stored
	// stamp stale. Strings and a map of them always marshal.
	data, _ := json.Marshal(struct {
		Dockerfile string
		Context    string
		Target     string
		Args       map[string]string
	}{a.Dockerfile, a.Context, a.Target, pairs(a.BuildArgs)})
	return stamp(data)
}

func stamp(spec []byte) string {
	sum := sha256.Sum256(spec)
	return hex.EncodeToString(sum[:8])
}

// spec writes the compose file. With settings set it is the whole file:
// the stamp on the container and DockerfileLabel on the image. Without,
// it is the part the stamp covers, which leaves DockerfileLabel out: the
// label follows from Dockerfile and Context, which the stamp covers, and
// a stamp without it stays the one Berth gave containers before it set the
// label, so they do not count as changed.
func spec(a App, settings string) ([]byte, error) {
	svc := service{
		Build: build{
			Context:    esc(a.Context),
			Dockerfile: esc(dockerfileRef(a.Context, a.Dockerfile)),
			Target:     esc(a.Target),
			Labels:     map[string]string{Label: esc(a.ID)},
		},
		Labels: map[string]string{Label: esc(a.ID)},
	}
	if settings != "" {
		svc.Labels[SettingsLabel] = settings
		svc.Build.Labels[DockerfileLabel] = esc(a.Dockerfile)
	}
	if a.Restart != "no" {
		svc.Restart = a.Restart
	}
	if len(a.BuildArgs) > 0 {
		svc.Build.Args = pairs(a.BuildArgs)
	}
	for _, p := range a.Ports {
		svc.Ports = append(svc.Ports, portSpec(p, a.PublishAll))
	}
	if len(a.Env) > 0 {
		svc.Environment = pairs(a.Env)
	}
	if a.EnvFile != "" {
		svc.EnvFile = []string{esc(a.EnvFile)}
	}
	var named map[string]namedVolume
	for _, v := range a.Volumes {
		m := mount{Type: v.Kind, Source: esc(v.Source), Target: esc(v.Target), ReadOnly: v.ReadOnly}
		if v.Kind == "volume" {
			if named == nil {
				named = map[string]namedVolume{}
			}
			named[v.Source] = namedVolume{Name: esc(v.Source)}
		}
		svc.Volumes = append(svc.Volumes, m)
	}
	data, err := json.MarshalIndent(composeFile{
		Name:     a.Name,
		Services: map[string]service{Service: svc},
		Volumes:  named,
	}, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("write the compose spec of %s: %w", a.Name, err)
	}
	return data, nil
}

// esc doubles every $, so compose takes the value as it is.
func esc(s string) string {
	return strings.ReplaceAll(s, "$", "$$")
}

func pairs(kvs []KeyValue) map[string]string {
	out := make(map[string]string, len(kvs))
	for _, kv := range kvs {
		out[kv.Key] = esc(kv.Value)
	}
	return out
}

// dockerfileRef is the Dockerfile relative to the context when it is
// inside it, as docker build -f expects, and its absolute path otherwise.
func dockerfileRef(context, dockerfile string) string {
	rel, err := filepath.Rel(context, dockerfile)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return dockerfile
	}
	return filepath.ToSlash(rel)
}

// portSpec is the short syntax both compose and docker run -p read:
// 127.0.0.1:8080:80/tcp, or 127.0.0.1::80/tcp to let Docker pick the host
// port; without the address when the app publishes on every interface.
func portSpec(p Port, all bool) string {
	s := p.Container + "/" + p.Protocol
	switch {
	case !all:
		s = loopback + ":" + p.Host + ":" + s
	case p.Host != "":
		s = p.Host + ":" + s
	}
	return s
}

// loopback is where an app publishes its ports unless PublishAll is set.
const loopback = "127.0.0.1"

// Command returns the docker build and docker run commands that do what
// Berth's compose spec does, for the user to copy. Compose adds its own
// labels and a network, so the two are equivalent, not identical; and
// docker run reads an env file literally, without compose's quotes and
// ${VAR}. Rows with a secret-looking name print as -e NAME, and build args
// as --build-arg NAME, the value left to the shell's environment.
func Command(a App) string {
	r := []string{"docker", "run", "-d", "--name", a.Name + "-" + Service + "-1"}
	// A new app gets its ID when it is saved.
	if a.ID != "" {
		r = append(r, "--label", Label+"="+a.ID)
	}
	for _, p := range a.Ports {
		r = append(r, "-p", portSpec(p, a.PublishAll))
	}
	if a.EnvFile != "" {
		r = append(r, "--env-file", a.EnvFile)
	}
	for _, kv := range a.Env {
		// A secret's value stays out of text meant to be copied and
		// pasted: docker run takes it from the shell's environment.
		if docker.IsSecretEnv(kv.Key) {
			r = append(r, "-e", kv.Key)
		} else {
			r = append(r, "-e", kv.Key+"="+kv.Value)
		}
	}
	for _, v := range a.Volumes {
		m := v.Source + ":" + v.Target
		if v.ReadOnly {
			m += ":ro"
		}
		r = append(r, "-v", m)
	}
	if a.Restart != "" && a.Restart != "no" {
		r = append(r, "--restart", a.Restart)
	}
	r = append(r, a.Image())
	return BuildCommand(a) + " && \\\n  " + shellJoin(r)
}

// BuildCommand returns the docker build command that builds the image as
// Build only does: the same tag, Dockerfile, target, build args and
// Dockerfile label, and the app's label when it has an ID. A build arg with
// a secret-looking name prints without its value, as in Command.
func BuildCommand(a App) string {
	b := []string{"docker", "build", "-t", a.Image(), "-f", a.Dockerfile}
	if a.ID != "" {
		b = append(b, "--label", Label+"="+a.ID)
	}
	b = append(b, "--label", DockerfileLabel+"="+a.Dockerfile)
	if a.Target != "" {
		b = append(b, "--target", a.Target)
	}
	for _, kv := range a.BuildArgs {
		// docker build takes the value from the shell's environment.
		if docker.IsSecretEnv(kv.Key) {
			b = append(b, "--build-arg", kv.Key)
		} else {
			b = append(b, "--build-arg", kv.Key+"="+kv.Value)
		}
	}
	b = append(b, a.Context)
	return shellJoin(b)
}

// shellJoin quotes the words for a POSIX shell where they need it.
func shellJoin(words []string) string {
	out := make([]string, len(words))
	for i, w := range words {
		out[i] = shellQuote(w)
	}
	return strings.Join(out, " ")
}

func shellQuote(w string) string {
	if w == "" {
		return "''"
	}
	if strings.IndexFunc(w, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./:=@%+,", r))
	}) < 0 {
		return w
	}
	return "'" + strings.ReplaceAll(w, "'", `'\''`) + "'"
}
