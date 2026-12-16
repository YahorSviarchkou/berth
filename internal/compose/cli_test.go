package compose

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func testProject(t *testing.T) Project {
	t.Helper()
	dir := t.TempDir()
	p := Project{
		Name:        "shop",
		WorkingDir:  dir,
		ConfigFiles: []string{filepath.Join(dir, "compose.yaml"), filepath.Join(dir, "compose.override.yaml")},
	}
	for _, f := range p.ConfigFiles {
		if err := os.WriteFile(f, []byte("services: {}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func TestArgs(t *testing.T) {
	p := Project{Name: "shop", WorkingDir: "/srv/shop", ConfigFiles: []string{"/srv/shop/compose.yaml", "/srv/shop/dev.yaml"}}
	base := []string{
		"compose", "--project-name=shop", "--project-directory=/srv/shop",
		"--file=/srv/shop/compose.yaml", "--file=/srv/shop/dev.yaml", "--profile=*", "--ansi=never",
	}
	tests := []struct {
		name string
		got  []string
		want []string
	}{
		{"config", configArgs(p), append(slices.Clone(base), "config", "--format=json")},
		{"up", upArgs(p, []string{"auth", "redis"}), append(slices.Clone(base), "--progress=plain", "up", "--detach", "--", "auth", "redis")},
		{"stop", stopArgs(p, []string{"web"}), append(slices.Clone(base), "--progress=plain", "stop", "--", "web")},
		{
			// A plain up -d: compose picks the services and the profiles.
			"up all", upAllArgs(p),
			[]string{
				"compose", "--project-name=shop", "--project-directory=/srv/shop",
				"--file=/srv/shop/compose.yaml", "--file=/srv/shop/dev.yaml", "--ansi=never", "--progress=plain", "up", "--detach",
			},
		},
		{
			"no folder, no files",
			upArgs(Project{Name: "x", WorkingDir: "/x"}, []string{"a"}),
			[]string{"compose", "--project-name=x", "--project-directory=/x", "--profile=*", "--ansi=never", "--progress=plain", "up", "--detach", "--", "a"},
		},
	}
	for _, tt := range tests {
		if !reflect.DeepEqual(tt.got, tt.want) {
			t.Errorf("%s:\n got %q\nwant %q", tt.name, tt.got, tt.want)
		}
	}
}

func TestProjectValidate(t *testing.T) {
	abs := t.TempDir()
	tests := []struct {
		name string
		p    Project
		ok   bool
	}{
		{"valid", Project{Name: "berth-dev", WorkingDir: abs}, true},
		{"files only", Project{Name: "a_b1", ConfigFiles: []string{filepath.Join(abs, "c.yaml")}}, true},
		{"empty name", Project{WorkingDir: abs}, false},
		{"option as name", Project{Name: "-p", WorkingDir: abs}, false},
		{"upper case", Project{Name: "Shop", WorkingDir: abs}, false},
		{"no paths", Project{Name: "shop"}, false},
		{"relative folder", Project{Name: "shop", WorkingDir: "shop"}, false},
		{"relative file", Project{Name: "shop", WorkingDir: abs, ConfigFiles: []string{"compose.yaml"}}, false},
	}
	for _, tt := range tests {
		if err := tt.p.Validate(); (err == nil) != tt.ok {
			t.Errorf("%s: Validate() = %v, want ok %v", tt.name, err, tt.ok)
		}
	}
}

func TestValidServiceName(t *testing.T) {
	for name, ok := range map[string]bool{"auth": true, "my.svc_1": true, "": false, "-d": false, "--rm": false} {
		if err := ValidServiceName(name); (err == nil) != ok {
			t.Errorf("ValidServiceName(%q) = %v, want ok %v", name, err, ok)
		}
	}
}

func TestParseServices(t *testing.T) {
	data := `{
	  "name": "shop",
	  "services": {
	    "web": {"image": "nginx", "depends_on": {"auth": {"condition": "service_started", "required": true}, "cache": {"condition": "service_healthy"}}},
	    "auth": {"image": "auth", "depends_on": {"db": {"condition": "service_started"}, "migrate": {"condition": "service_completed_successfully", "required": false}}},
	    "migrate": {"image": "auth"},
	    "db": {"image": "postgres"},
	    "cache": {"image": "redis"},
	    "debug": {"image": "busybox", "profiles": ["tools", "dev"]}
	  }
	}`
	got, err := parseServices([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	want := []Service{
		{
			Name: "auth", DependsOn: []string{"db", "migrate"}, Profiles: []string{},
			Dependencies: []Dependency{
				{Service: "db", Condition: ConditionStarted, Required: true},
				{Service: "migrate", Condition: ConditionCompleted, Required: false},
			},
		},
		{Name: "cache", DependsOn: []string{}, Profiles: []string{}, Dependencies: []Dependency{}},
		{Name: "db", DependsOn: []string{}, Profiles: []string{}, Dependencies: []Dependency{}},
		{Name: "debug", DependsOn: []string{}, Profiles: []string{"tools", "dev"}, Dependencies: []Dependency{}},
		{Name: "migrate", DependsOn: []string{}, Profiles: []string{}, Dependencies: []Dependency{}},
		{
			// A missing required counts as true.
			Name: "web", DependsOn: []string{"auth", "cache"}, Profiles: []string{},
			Dependencies: []Dependency{
				{Service: "auth", Condition: ConditionStarted, Required: true},
				{Service: "cache", Condition: ConditionHealthy, Required: true},
			},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseServices:\n got %+v\nwant %+v", got, want)
	}

	if _, err := parseServices([]byte("WARN something\n{")); err == nil {
		t.Error("parseServices of broken JSON: no error")
	}
}

func TestDependencyClosure(t *testing.T) {
	services := []Service{
		{Name: "web", DependsOn: []string{"auth", "cache"}},
		{Name: "auth", DependsOn: []string{"db"}},
		{Name: "db"},
		{Name: "cache"},
		{Name: "worker", DependsOn: []string{"db", "queue"}},
		{Name: "queue"},
		// A cycle compose would refuse; the closure must still end.
		{Name: "a", DependsOn: []string{"b"}},
		{Name: "b", DependsOn: []string{"a"}},
	}
	tests := []struct {
		roots []string
		want  []string
	}{
		{[]string{"auth"}, []string{"auth", "db"}},
		{[]string{"web"}, []string{"auth", "cache", "db", "web"}},
		{[]string{"auth", "worker"}, []string{"auth", "db", "queue", "worker"}},
		{[]string{"db"}, []string{"db"}},
		{[]string{"a"}, []string{"a", "b"}},
		{nil, []string{}},
	}
	for _, tt := range tests {
		if got := DependencyClosure(services, tt.roots); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("DependencyClosure(%v) = %v, want %v", tt.roots, got, tt.want)
		}
	}
}

func TestChildEnv(t *testing.T) {
	env := []string{"PATH=/usr/bin", "DOCKER_HOST=tcp://other:2375", "HOME=/home/u", "docker_host=x", "DOCKER_CONFIG=/c"}
	got := childEnv(env, "unix:///run/user/1000/docker.sock")
	want := []string{"PATH=/usr/bin", "HOME=/home/u", "DOCKER_CONFIG=/c", "DOCKER_HOST=unix:///run/user/1000/docker.sock"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("childEnv:\n got %q\nwant %q", got, want)
	}
	if got := childEnv(env, ""); !reflect.DeepEqual(got, env) {
		t.Errorf("childEnv without host changed the environment: %q", got)
	}
}

func TestScanLines(t *testing.T) {
	long := strings.Repeat("x", maxOutputLine+10)
	// The buffer fills up exactly at the \r: the line must still end there
	// rather than fail the scan.
	full := strings.Repeat("y", maxOutputLine-1)
	tests := []struct {
		name string
		in   string
		want []string
	}{
		{"endings", "one\r\ntwo\nthree\rfour\n\nlast", []string{"one", "two", "three", "four", "", "last"}},
		{"long line", long + "\nend", []string{long[:maxOutputLine], long[maxOutputLine:], "end"}},
		{"\\r at a full buffer", full + "\rnext\n", []string{full, "next"}},
	}
	for _, tt := range tests {
		var got []string
		scanLines(strings.NewReader(tt.in), func(l string) { got = append(got, l) })
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: got %d lines %q, want %d %q", tt.name, len(got), shorten(got), len(tt.want), shorten(tt.want))
		}
	}
}

func shorten(lines []string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		if len(l) > 20 {
			l = l[:20] + "…"
		}
		out[i] = l
	}
	return out
}

// fakeCLI is a CLI whose docker runs nowhere: it records the commands and
// answers config with cfg.
type fakeCLI struct {
	*CLI
	calls  [][]string
	dirs   []string
	cfg    string
	lines  []string
	failOn string
}

func newFakeCLI() *fakeCLI {
	f := &fakeCLI{CLI: NewCLI("unix:///var/run/docker.sock")}
	f.lookPath = func(string) (string, error) { return "/usr/bin/docker", nil }
	f.output = func(_ context.Context, dir string, args []string) ([]byte, error) {
		f.calls = append(f.calls, args)
		f.dirs = append(f.dirs, dir)
		if f.failOn != "" && slices.Contains(args, f.failOn) {
			return nil, errors.New("docker: 'compose' is not a docker command")
		}
		return []byte(f.cfg), nil
	}
	f.stream = func(_ context.Context, dir string, args []string, onLine func(string)) error {
		f.calls = append(f.calls, args)
		f.dirs = append(f.dirs, dir)
		for _, l := range f.lines {
			onLine(l)
		}
		if f.failOn != "" && slices.Contains(args, f.failOn) {
			return errors.New("exit status 1")
		}
		return nil
	}
	return f
}

func TestCLIServicesAndUp(t *testing.T) {
	f := newFakeCLI()
	f.cfg = `{"services": {"auth": {"depends_on": {"db": {}}}, "db": {}}}`
	p := testProject(t)

	svcs, err := f.Services(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	if len(svcs) != 2 || svcs[0].Name != "auth" || !reflect.DeepEqual(svcs[0].DependsOn, []string{"db"}) {
		t.Errorf("Services = %+v", svcs)
	}

	f.lines = []string{" Container shop-db-1 Started ", " Container shop-auth-1 Started"}
	var got []string
	if err := f.Up(context.Background(), p, []string{"auth"}, func(l string) { got = append(got, l) }); err != nil {
		t.Fatal(err)
	}
	// Compose's leading space and trailing blanks go.
	if want := []string{"Container shop-db-1 Started", "Container shop-auth-1 Started"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Up lines = %q, want %q", got, want)
	}
	// version check once, config, up; the check is remembered.
	if len(f.calls) != 3 || !slices.Contains(f.calls[0], "version") || !slices.Contains(f.calls[2], "up") {
		t.Errorf("calls = %q", f.calls)
	}
	for _, d := range f.dirs[1:] {
		if d != p.WorkingDir {
			t.Errorf("command ran in %q, want %q", d, p.WorkingDir)
		}
	}
}

func TestCLIUpFailureNamesLastLine(t *testing.T) {
	f := newFakeCLI()
	f.failOn = "up"
	f.lines = []string{" Container shop-auth-1 Creating", "Error response from daemon: pull access denied", ""}
	err := f.Up(context.Background(), testProject(t), []string{"auth"}, func(string) {})
	if err == nil || !strings.Contains(err.Error(), "pull access denied") {
		t.Errorf("Up error = %v, want the last line", err)
	}
}

func TestCLIUpAll(t *testing.T) {
	f := newFakeCLI()
	p := testProject(t)
	f.lines = []string{" Container shop-db-1 Running"}
	var got []string
	if err := f.UpAll(context.Background(), p, func(l string) { got = append(got, l) }); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []string{"Container shop-db-1 Running"}) {
		t.Errorf("UpAll lines = %q", got)
	}
	if last := f.calls[len(f.calls)-1]; slices.Contains(last, "--profile=*") || last[len(last)-1] != "--detach" {
		t.Errorf("UpAll ran %q", last)
	}

	// Every service behind a profile that is not enabled.
	f.failOn = "up"
	f.lines = []string{"no service selected"}
	err := f.UpAll(context.Background(), p, func(string) {})
	if err == nil || !strings.Contains(err.Error(), "behind a profile") || !strings.Contains(err.Error(), "COMPOSE_PROFILES") {
		t.Errorf("UpAll error = %v", err)
	}
}

func TestCLIRefusesBadInput(t *testing.T) {
	f := newFakeCLI()
	p := testProject(t)
	if err := f.Up(context.Background(), p, []string{"--build"}, func(string) {}); err == nil {
		t.Error("Up of an option as a service: no error")
	}
	missing := p
	missing.WorkingDir = filepath.Join(p.WorkingDir, "gone")
	if err := f.Stop(context.Background(), missing, []string{"auth"}, func(string) {}); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("Stop in a missing folder = %v", err)
	}
	if len(f.calls) != 0 {
		t.Errorf("docker ran for bad input: %q", f.calls)
	}
}

func TestCLICheck(t *testing.T) {
	f := newFakeCLI()
	f.lookPath = func(string) (string, error) { return "", errors.New("not found") }
	if err := f.Check(context.Background()); !errors.Is(err, ErrNoCLI) {
		t.Errorf("Check without docker = %v, want ErrNoCLI", err)
	}

	f = newFakeCLI()
	f.failOn = "version"
	if err := f.Check(context.Background()); !errors.Is(err, ErrNoCLI) {
		t.Errorf("Check without the plugin = %v, want ErrNoCLI", err)
	}
	// Installed meanwhile: checked again, then remembered.
	f.failOn = ""
	if err := f.Check(context.Background()); err != nil {
		t.Errorf("Check after install = %v", err)
	}
	n := len(f.calls)
	if err := f.Check(context.Background()); err != nil || len(f.calls) != n {
		t.Errorf("second Check = %v after %d new calls", err, len(f.calls)-n)
	}

	// Any other failure is not "missing": it says what docker printed.
	f = newFakeCLI()
	f.output = func(context.Context, string, []string) ([]byte, error) {
		return nil, &outputError{msg: "permission denied", stderr: "permission denied"}
	}
	if err := f.Check(context.Background()); errors.Is(err, ErrNoCLI) || err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Errorf("Check on another failure = %v", err)
	}
	f.output = func(context.Context, string, []string) ([]byte, error) {
		return nil, &outputError{msg: "See 'docker --help'", stderr: "docker: 'compose' is not a docker command.\nSee 'docker --help'"}
	}
	if err := f.Check(context.Background()); !errors.Is(err, ErrNoCLI) {
		t.Errorf("Check when docker has no compose = %v, want ErrNoCLI", err)
	}
}

func TestCLIMissingComposeFile(t *testing.T) {
	f := newFakeCLI()
	p := testProject(t)
	if err := os.Remove(p.ConfigFiles[1]); err != nil {
		t.Fatal(err)
	}
	_, err := f.Services(context.Background(), p)
	if err == nil || err.Error() != "compose file not found: "+p.ConfigFiles[1] {
		t.Errorf("Services with a missing file = %v", err)
	}
}
