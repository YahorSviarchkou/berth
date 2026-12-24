package apps

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/YahorSviarchkou/berth/internal/docker"
)

// abs makes a host path absolute on any OS, so tests run on Windows too.
func abs(t *testing.T, parts ...string) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join(append([]string{string(filepath.Separator)}, parts...)...))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func validApp(t *testing.T) App {
	return App{
		ID:         "id1",
		Name:       "shop-api",
		Dockerfile: abs(t, "src", "shop", "Dockerfile"),
		Context:    abs(t, "src", "shop"),
	}
}

func TestNormalizeName(t *testing.T) {
	for in, want := range map[string]string{
		"My App":     "myapp",
		"shop_API-2": "shop_api-2",
		"--x":        "x",
		"Ünïcode!":   "ncode",
		"__":         "",
	} {
		if got := NormalizeName(in); got != want {
			t.Errorf("NormalizeName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNormalize(t *testing.T) {
	a := validApp(t)
	a.Name = " shop-api "
	a.Ports = []Port{{Host: " 8080 ", Container: "80"}, {}, {Container: "9000-9001", Protocol: "UDP"}}
	a.Env = []KeyValue{{Key: " MODE ", Value: " dev "}, {}}
	a.BuildArgs = []KeyValue{{Key: "VERSION", Value: "1"}}
	a.Volumes = []Volume{{Kind: "volume", Source: "data", Target: "/data/"}, {}}
	if err := a.Normalize(); err != nil {
		t.Fatal(err)
	}
	want := []Port{{Host: "8080", Container: "80", Protocol: "tcp"}, {Container: "9000-9001", Protocol: "udp"}}
	if !reflect.DeepEqual(a.Ports, want) {
		t.Errorf("ports = %+v, want %+v", a.Ports, want)
	}
	if !reflect.DeepEqual(a.Env, []KeyValue{{Key: "MODE", Value: " dev "}}) {
		t.Errorf("env = %+v", a.Env)
	}
	if a.Name != "shop-api" || a.Restart != "no" {
		t.Errorf("name %q restart %q", a.Name, a.Restart)
	}
	if !reflect.DeepEqual(a.Volumes, []Volume{{Kind: "volume", Source: "data", Target: "/data"}}) {
		t.Errorf("volumes = %+v", a.Volumes)
	}
}

func TestNormalizeRefuses(t *testing.T) {
	tests := map[string]func(a *App){
		"empty name":          func(a *App) { a.Name = "" },
		"upper case name":     func(a *App) { a.Name = "Shop" },
		"relative dockerfile": func(a *App) { a.Dockerfile = "Dockerfile" },
		"relative context":    func(a *App) { a.Context = "." },
		"bad port":            func(a *App) { a.Ports = []Port{{Container: "70000"}} },
		"host without target": func(a *App) { a.Ports = []Port{{Host: "80"}} },
		"ranges differ":       func(a *App) { a.Ports = []Port{{Host: "80-81", Container: "80"}} },
		"backwards range":     func(a *App) { a.Ports = []Port{{Container: "81-80"}} },
		"port twice":          func(a *App) { a.Ports = []Port{{Host: "80", Container: "80"}, {Host: "79-80", Container: "1-2"}} },
		"bad protocol":        func(a *App) { a.Ports = []Port{{Container: "80", Protocol: "sctp"}} },
		"bad env name":        func(a *App) { a.Env = []KeyValue{{Key: "A B", Value: "1"}} },
		"value without name":  func(a *App) { a.Env = []KeyValue{{Value: "1"}} },
		"env twice":           func(a *App) { a.Env = []KeyValue{{Key: "A"}, {Key: "A"}} },
		"relative target":     func(a *App) { a.Volumes = []Volume{{Kind: "volume", Source: "v", Target: "data"}} },
		"relative bind":       func(a *App) { a.Volumes = []Volume{{Kind: "bind", Source: "data", Target: "/data"}} },
		"bad volume name":     func(a *App) { a.Volumes = []Volume{{Kind: "volume", Source: "../x", Target: "/data"}} },
		"unknown kind":        func(a *App) { a.Volumes = []Volume{{Kind: "tmpfs", Source: "x", Target: "/data"}} },
		"mounted twice": func(a *App) {
			a.Volumes = []Volume{{Kind: "volume", Source: "a", Target: "/d"}, {Kind: "volume", Source: "b", Target: "/d/"}}
		},
		"bad target stage": func(a *App) { a.Target = "-x" },
		"bad restart":      func(a *App) { a.Restart = "sometimes" },
		"bad build arg":    func(a *App) { a.BuildArgs = []KeyValue{{Key: "1X"}} },
	}
	for name, change := range tests {
		t.Run(name, func(t *testing.T) {
			a := validApp(t)
			change(&a)
			if err := a.Normalize(); err == nil {
				t.Errorf("Normalize accepted %+v", a)
			}
		})
	}
}

func TestSpec(t *testing.T) {
	a := validApp(t)
	a.Target = "final"
	a.Restart = "unless-stopped"
	a.Ports = []Port{{Host: "8080", Container: "80", Protocol: "tcp"}, {Container: "53", Protocol: "udp"}}
	a.Env = []KeyValue{{Key: "PASS", Value: "a$b"}}
	a.EnvFile = abs(t, "src", "config", "$prod.env")
	a.BuildArgs = []KeyValue{{Key: "V", Value: "${X}"}}
	a.Volumes = []Volume{
		{Kind: "bind", Source: abs(t, "data"), Target: "/data", ReadOnly: true},
		{Kind: "volume", Source: "pgdata", Target: "/var/lib/pg"},
	}
	data, err := Spec(a)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	svc := got["services"].(map[string]any)[Service].(map[string]any)
	b := svc["build"].(map[string]any)
	if b["dockerfile"] != "Dockerfile" || b["target"] != "final" || b["context"] != a.Context {
		t.Errorf("build = %v", b)
	}
	if b["args"].(map[string]any)["V"] != "$${X}" {
		t.Errorf("build args are not escaped: %v", b["args"])
	}
	if svc["labels"].(map[string]any)[Label] != "id1" || b["labels"].(map[string]any)[Label] != "id1" {
		t.Errorf("labels = %v, %v", svc["labels"], b["labels"])
	}
	// The image names its Dockerfile: the spec on stdin leaves the Images
	// screen no compose file to read it from.
	if got := b["labels"].(map[string]any)[DockerfileLabel]; got != a.Dockerfile {
		t.Errorf("image label %s = %v, want %s", DockerfileLabel, got, a.Dockerfile)
	}
	if _, ok := svc["labels"].(map[string]any)[DockerfileLabel]; ok {
		t.Errorf("container labels = %v, want no %s", svc["labels"], DockerfileLabel)
	}
	if !reflect.DeepEqual(svc["ports"], []any{"127.0.0.1:8080:80/tcp", "127.0.0.1::53/udp"}) {
		t.Errorf("ports = %v, want them on 127.0.0.1", svc["ports"])
	}
	if svc["environment"].(map[string]any)["PASS"] != "a$$b" {
		t.Errorf("environment = %v", svc["environment"])
	}
	// The file is linked by its path, escaped like every value.
	if !reflect.DeepEqual(svc["env_file"], []any{strings.ReplaceAll(a.EnvFile, "$", "$$")}) {
		t.Errorf("env_file = %v", svc["env_file"])
	}
	if svc["restart"] != "unless-stopped" {
		t.Errorf("restart = %v", svc["restart"])
	}
	vols := svc["volumes"].([]any)
	if v := vols[0].(map[string]any); v["type"] != "bind" || v["read_only"] != true {
		t.Errorf("bind = %v", v)
	}
	if v := got["volumes"].(map[string]any)["pgdata"].(map[string]any); v["name"] != "pgdata" {
		t.Errorf("named volume = %v", v)
	}
	if got["name"] != "shop-api" {
		t.Errorf("name = %v", got["name"])
	}
}

func TestSpecDockerfileOutsideContext(t *testing.T) {
	a := validApp(t)
	a.Dockerfile = abs(t, "src", "docker", "api.Dockerfile")
	a.Restart = "no"
	data, err := Spec(a)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Services map[string]struct {
			Build   map[string]any `json:"build"`
			Restart string         `json:"restart"`
		} `json:"services"`
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	svc := got.Services[Service]
	if svc.Build["dockerfile"] != a.Dockerfile {
		t.Errorf("dockerfile = %v, want %s", svc.Build["dockerfile"], a.Dockerfile)
	}
	if svc.Restart != "" {
		t.Errorf("restart no is written as %q", svc.Restart)
	}
	// docker build takes it with -f as well, the context last.
	if got, want := BuildCommand(a), "-f "+shellQuote(a.Dockerfile)+" --label berth.app=id1 --label "+shellQuote("berth.app.dockerfile="+a.Dockerfile)+" "+shellQuote(a.Context); !strings.Contains(got, want) {
		t.Errorf("BuildCommand = %s, want %s in it", got, want)
	}
	// Inside the context the spec takes it relative, in a subfolder too.
	a.Dockerfile = abs(t, "src", "shop", "docker", "api.Dockerfile")
	if data, _ := Spec(a); !strings.Contains(string(data), `"dockerfile": "docker/api.Dockerfile"`) {
		t.Errorf("spec of a Dockerfile in a subfolder: %s", data)
	}
}

func TestCommand(t *testing.T) {
	a := App{
		ID: "id1", Name: "web", Dockerfile: "/src/web/Dockerfile", Context: "/src/web",
		Target: "prod", Restart: "always",
		Ports:     []Port{{Host: "8080", Container: "80", Protocol: "tcp"}},
		Env:       []KeyValue{{Key: "GREETING", Value: "hello world"}, {Key: "Q", Value: "it's"}, {Key: "API_TOKEN", Value: "s3cret"}},
		BuildArgs: []KeyValue{{Key: "V", Value: "1"}, {Key: "NPM_TOKEN", Value: "s3cret"}},
		Volumes:   []Volume{{Kind: "bind", Source: "/src/web/data", Target: "/data", ReadOnly: true}},
	}
	build := "docker build -t web-app -f /src/web/Dockerfile --label berth.app=id1 --label berth.app.dockerfile=/src/web/Dockerfile --target prod --build-arg V=1 --build-arg NPM_TOKEN /src/web"
	want := build + " && \\\n" +
		"  docker run -d --name web-app-1 --label berth.app=id1 -p 127.0.0.1:8080:80/tcp -e 'GREETING=hello world' " +
		`-e 'Q=it'\''s' -e API_TOKEN -v /src/web/data:/data:ro --restart always web-app`
	if got := Command(a); got != want {
		t.Errorf("Command =\n%s\nwant\n%s", got, want)
	}
	if got := BuildCommand(a); got != build {
		t.Errorf("BuildCommand =\n%s\nwant\n%s", got, build)
	}
	// The env file goes before the rows, which docker run lets win as
	// compose lets environment win over env_file.
	a.EnvFile = "/src/web/my env/.env"
	if got := Command(a); !strings.Contains(got, ` --env-file '/src/web/my env/.env' -e 'GREETING=hello world' -e`) {
		t.Errorf("Command with an env file: %s", got)
	}
	if got := BuildCommand(a); strings.Contains(got, "env") {
		t.Errorf("BuildCommand passes the env file: %s", got)
	}
	a.ID = ""
	if got := Command(a); strings.Contains(got, "berth.app=") {
		t.Errorf("Command of an app without an ID labels it: %s", got)
	}
	if got := BuildCommand(a); !strings.Contains(got, " --label berth.app.dockerfile=/src/web/Dockerfile ") {
		t.Errorf("BuildCommand of an app without an ID leaves out the Dockerfile label: %s", got)
	}
	a.PublishAll = true
	if got := Command(a); !strings.Contains(got, " -p 8080:80/tcp ") {
		t.Errorf("Command with PublishAll binds an address: %s", got)
	}
}

func TestPortSpec(t *testing.T) {
	for _, tt := range []struct {
		p    Port
		all  bool
		want string
	}{
		{Port{Host: "8080", Container: "80", Protocol: "tcp"}, false, "127.0.0.1:8080:80/tcp"},
		{Port{Container: "53", Protocol: "udp"}, false, "127.0.0.1::53/udp"},
		{Port{Host: "8080", Container: "80", Protocol: "tcp"}, true, "8080:80/tcp"},
		{Port{Container: "53", Protocol: "udp"}, true, "53/udp"},
	} {
		if got := portSpec(tt.p, tt.all); got != tt.want {
			t.Errorf("portSpec(%+v, %v) = %s, want %s", tt.p, tt.all, got, tt.want)
		}
	}
}

func TestDraft(t *testing.T) {
	info := Info{Dockerfile: ParseDockerfile([]byte("FROM a AS build\nEXPOSE 1\nFROM b\nEXPOSE 8080 53/udp\n"))}
	taken := map[string]bool{"my-shop": true, "my-shop-2": true}
	a := Draft(abs(t, "src", "My Shop", "Dockerfile"), info, func(n string) bool { return taken[n] })
	if a.Name != "myshop" {
		t.Errorf("name = %q, want myshop", a.Name)
	}
	a = Draft(abs(t, "src", "my-shop", "Dockerfile"), info, func(n string) bool { return taken[n] })
	if a.Name != "my-shop-3" {
		t.Errorf("name = %q, want my-shop-3", a.Name)
	}
	if a.Context != abs(t, "src", "my-shop") || a.Restart != "no" {
		t.Errorf("context %q restart %q", a.Context, a.Restart)
	}
	if !reflect.DeepEqual(a.Ports, []Port{tcp("8080"), udp("53")}) {
		t.Errorf("ports = %+v", a.Ports)
	}
	if a := Draft(abs(t, "src", "shop", "api.Dockerfile"), info, func(string) bool { return false }); a.Name != "shop-api" {
		t.Errorf("name of api.Dockerfile = %q, want shop-api", a.Name)
	}
	if a := Draft(abs(t, "src", "shop", "Dockerfile.Dev"), info, func(string) bool { return false }); a.Name != "shop-dev" {
		t.Errorf("name of Dockerfile.Dev = %q, want shop-dev", a.Name)
	}
	if a := Draft(abs(t, "__", "Dockerfile"), Info{}, func(string) bool { return false }); a.Name != "app" || len(a.Ports) != 0 {
		t.Errorf("draft without a usable folder name = %+v", a)
	}
}

func TestNameConflict(t *testing.T) {
	labels := []map[string]string{
		{docker.ProjectLabel: "shop", docker.OneoffLabel: "False"},
		{docker.ProjectLabel: "web", docker.OneoffLabel: "False", Label: "id1"},
		// docker run of an image compose built for a project that is gone.
		{docker.ProjectLabel: "gone"},
	}
	if err := NameConflict("shop", "id1", labels); err == nil {
		t.Error("a compose project of the same name is no conflict")
	}
	if err := NameConflict("web", "id1", labels); err != nil {
		t.Errorf("the app's own containers conflict: %v", err)
	}
	if err := NameConflict("web", "", labels); err == nil {
		t.Error("a new app may take another app's project")
	}
	for _, name := range []string{"free", "gone"} {
		if err := NameConflict(name, "", labels); err != nil {
			t.Error(err)
		}
	}
}

func TestPortWarnings(t *testing.T) {
	ports := []Port{
		{Host: "8080", Container: "80", Protocol: "tcp"},
		{Host: "5432", Container: "5432", Protocol: "tcp"},
		{Host: "53", Container: "53", Protocol: "udp"},
		{Container: "9000", Protocol: "tcp"},
		{Host: "7000-7001", Container: "7000-7001", Protocol: "tcp"},
	}
	published := map[string]string{"8080/tcp": "web-1", "53/udp": "dns"}
	var (
		mu     sync.Mutex
		dialed []int
	)
	answers := func(_ context.Context, p int) bool {
		mu.Lock()
		defer mu.Unlock()
		dialed = append(dialed, p)
		return p == 5432 || p == 7001 || p == 3000
	}
	// The same port twice gives one warning; the app's own port, which its
	// running container answers on, gives none.
	ports = append(ports, Port{Host: "5432", Container: "5433", Protocol: "tcp"}, Port{Host: "3000", Container: "3000", Protocol: "tcp"})
	got := PortWarnings(context.Background(), ports, published, map[string]bool{"3000/tcp": true}, answers)
	want := []PortWarning{
		{Port: "8080/tcp", Text: "Port 8080 is published by web-1"},
		{Port: "5432/tcp", Text: "Something answers on port 5432"},
		{Port: "53/udp", Text: "Port 53 is published by dns"},
		{Port: "7001/tcp", Text: "Something answers on port 7001"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("PortWarnings = %+v, want %+v", got, want)
	}
	slices.Sort(dialed)
	if !reflect.DeepEqual(dialed, []int{5432, 7000, 7001}) {
		t.Errorf("dialed %v; published ports, udp and the app's own ports need no dial", dialed)
	}
	wide := PortWarnings(context.Background(), []Port{{Host: "1000-2000", Container: "1000-2000", Protocol: "tcp"}}, nil, nil,
		func(context.Context, int) bool { return true })
	if len(wide) != maxChecked {
		t.Errorf("a wide range checked %d ports, want %d", len(wide), maxChecked)
	}
}

func TestStale(t *testing.T) {
	dir := t.TempDir()
	df := filepath.Join(dir, "Dockerfile")
	if err := os.WriteFile(df, []byte("FROM alpine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mod := time.Now().Add(-time.Hour)
	if err := os.Chtimes(df, mod, mod); err != nil {
		t.Fatal(err)
	}
	a := App{Dockerfile: df}
	if stale, err := Stale(a); err != nil || stale {
		t.Errorf("never built: stale %v, %v", stale, err)
	}
	a.BuiltAt = mod.Add(time.Minute).UnixMilli()
	if stale, err := Stale(a); err != nil || stale {
		t.Errorf("built after the change: stale %v, %v", stale, err)
	}
	a.BuiltAt = mod.Add(-time.Minute).UnixMilli()
	if stale, err := Stale(a); err != nil || !stale {
		t.Errorf("changed after the build: stale %v, %v", stale, err)
	}
	a.Dockerfile = filepath.Join(dir, "gone")
	if _, err := Stale(a); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("missing Dockerfile: %v", err)
	}
}

func TestBuildChanged(t *testing.T) {
	built := App{
		Dockerfile: "/src/web/Dockerfile", Context: "/src/web", Target: "prod",
		BuildArgs: []KeyValue{{Key: "V", Value: "1"}, {Key: "W", Value: "2"}},
		BuiltAt:   1,
	}
	built.BuildStamp = BuildSettingsStamp(built)
	// Stamps are stored: another way to make them turns every app stale.
	if built.BuildStamp != "7a3156158bec3da5" {
		t.Errorf("stamp = %s", built.BuildStamp)
	}
	for _, tt := range []struct {
		name   string
		change func(*App)
		want   bool
	}{
		{"nothing", func(*App) {}, false},
		{"target", func(a *App) { a.Target = "dev" }, true},
		{"build arg", func(a *App) { a.BuildArgs = []KeyValue{{Key: "V", Value: "2"}, {Key: "W", Value: "2"}} }, true},
		{"order of build args", func(a *App) { a.BuildArgs = []KeyValue{{Key: "W", Value: "2"}, {Key: "V", Value: "1"}} }, false},
		{"context", func(a *App) { a.Context = "/src" }, true},
		{"Dockerfile path", func(a *App) { a.Dockerfile = "/src/web/api.Dockerfile" }, true},
		{"run settings", func(a *App) {
			a.Ports = []Port{{Host: "1", Container: "1", Protocol: "tcp"}}
			a.PublishAll = true
			a.Env = []KeyValue{{Key: "A", Value: "1"}}
			a.EnvFile = "/src/web/.env"
			a.Volumes = []Volume{{Kind: "volume", Source: "v", Target: "/v"}}
			a.Restart = "always"
		}, false},
		{"target, never built", func(a *App) { a.Target, a.BuiltAt, a.BuildStamp = "dev", 0, "" }, false},
		{"target, built before Berth kept the stamp", func(a *App) { a.Target, a.BuildStamp = "dev", "" }, false},
	} {
		a := built
		tt.change(&a)
		if got := BuildChanged(a); got != tt.want {
			t.Errorf("%s: changed %v, want %v", tt.name, got, tt.want)
		}
		// The Dockerfile is not there, so only the settings can say so.
		if stale, _ := Stale(a); stale != tt.want {
			t.Errorf("%s: stale %v, want %v", tt.name, stale, tt.want)
		}
	}
}

func TestInspect(t *testing.T) {
	dir := t.TempDir()
	df := filepath.Join(dir, "Dockerfile")
	if err := os.WriteFile(df, []byte("FROM alpine\nARG V\nEXPOSE 80\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := Inspect(df)
	if err != nil {
		t.Fatal(err)
	}
	if info.SuggestedEnvFile != "" || len(info.Stages) != 1 || !reflect.DeepEqual(info.Args, []string{"V"}) {
		t.Errorf("Inspect = %+v", info)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("A=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if info, _ := Inspect(df); info.SuggestedEnvFile != filepath.Join(dir, ".env") || info.SuggestedEnvFileRel != ".env" {
		t.Errorf("suggested %q (%q)", info.SuggestedEnvFile, info.SuggestedEnvFileRel)
	}
	if _, err := Inspect(dir); err == nil {
		t.Error("Inspect read a folder")
	}
}

func TestReadFileRefuses(t *testing.T) {
	if _, err := ReadFile(t.TempDir()); err == nil || !strings.Contains(err.Error(), "is a folder") {
		t.Errorf("a folder: err = %v", err)
	}
	// A device is no regular file; opening a FIFO would block.
	if _, err := ReadFile(os.DevNull); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Errorf("%s: err = %v", os.DevNull, err)
	}
}

// The two loopback addresses are dialled at once, each with its own
// timeout: one that hangs neither delays nor hides the other.
func TestAnswersDialsBothAtOnce(t *testing.T) {
	const timeout = 200 * time.Millisecond
	hang := func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	}
	var mu sync.Mutex
	dial := func(answer string, addrs *[]string) func(ctx context.Context, addr string) error {
		return func(ctx context.Context, addr string) error {
			mu.Lock()
			*addrs = append(*addrs, addr)
			mu.Unlock()
			if addr == answer {
				return nil
			}
			return hang(ctx)
		}
	}

	start := time.Now()
	if !answers(context.Background(), 8080, timeout, dial("[::1]:8080", new([]string))) {
		t.Error("::1 answered, but not reported")
	}
	if d := time.Since(start); d >= timeout {
		t.Errorf("took %v: waited for 127.0.0.1 before dialling ::1", d)
	}

	var addrs []string
	start = time.Now()
	if answers(context.Background(), 8080, timeout, dial("", &addrs)) {
		t.Error("nothing answered, but reported")
	}
	if d := time.Since(start); d >= 2*timeout {
		t.Errorf("took %v: the timeouts ran one after the other", d)
	}
	mu.Lock()
	defer mu.Unlock()
	slices.Sort(addrs)
	if want := []string{"127.0.0.1:8080", "[::1]:8080"}; !reflect.DeepEqual(addrs, want) {
		t.Errorf("dialled %q, want %q", addrs, want)
	}
}

// A huge folder is read no further than the entry budget, and the result
// says it was cut short.
func TestFindDockerfilesReadsWithinBudget(t *testing.T) {
	dir := t.TempDir()
	for i := range 30 {
		if err := os.WriteFile(filepath.Join(dir, "f"+strconv.Itoa(i)), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "Dockerfile"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		budget    int
		truncated bool
	}{{10, true}, {31, false}, {40, false}} {
		asked := 0
		got, err := findDockerfiles(dir, "", tt.budget, func(d string, n int) ([]fs.DirEntry, error) {
			if n <= 0 || n > tt.budget+1 {
				t.Errorf("budget %d: read %d entries of %s", tt.budget, n, d)
			}
			asked += n
			return readDirN(d, n)
		})
		if err != nil || got.Truncated != tt.truncated || asked > tt.budget+1 {
			t.Errorf("budget %d: %+v, %v, asked for %d", tt.budget, got, err, asked)
		}
	}
}

// The container carries a stamp of the settings, which follows any change
// of them and not the stamp's own presence.
func TestSettingsStamp(t *testing.T) {
	a := App{ID: "id1", Name: "web", Dockerfile: "/src/web/Dockerfile", Context: "/src/web", Restart: "no"}
	first, err := SettingsStamp(a)
	if err != nil || len(first) != 16 {
		t.Fatalf("stamp = %q, %v", first, err)
	}
	data, err := Spec(a)
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Services map[string]struct {
			Labels map[string]string `json:"labels"`
			Build  struct {
				Labels map[string]string `json:"labels"`
			} `json:"build"`
		} `json:"services"`
	}
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	svc := f.Services[Service]
	if svc.Labels[SettingsLabel] != first || svc.Build.Labels[SettingsLabel] != "" {
		t.Errorf("labels = %v, build labels = %v, want the stamp %s on the container only", svc.Labels, svc.Build.Labels, first)
	}
	// The Dockerfile label on the image is left out of the stamp, so a
	// container created before Berth set it keeps the stamp it was given.
	if first != "2ca0671e6ccbae49" {
		t.Errorf("stamp = %s, want 2ca0671e6ccbae49 as Berth 0.2.2 stamped it", first)
	}
	if svc.Build.Labels[DockerfileLabel] != a.Dockerfile {
		t.Errorf("build labels = %v, want %s", svc.Build.Labels, DockerfileLabel)
	}
	a.Env = []KeyValue{{Key: "MODE", Value: "prod"}}
	if again, _ := SettingsStamp(a); again == first {
		t.Error("the stamp did not change with the environment")
	}
}
