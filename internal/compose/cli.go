package compose

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// ErrNoCLI means the docker CLI or its compose plugin is missing, so
// scenarios cannot run.
var ErrNoCLI = errors.New("docker compose not found: install docker-compose-plugin")

// CancelGrace is how long a cancelled command gets to stop after the
// interrupt before it is killed.
const CancelGrace = 10 * time.Second

// maxOutputLine is the longest line of output passed on whole; longer ones
// are split.
const maxOutputLine = 64 << 10

// projectName is the form compose accepts for a project name.
var projectName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// Service is a service of a compose project as `docker compose config`
// resolves it.
type Service struct {
	Name string `json:"name"`
	// DependsOn are the services it needs, including the implicit ones of
	// links, network_mode and volumes_from.
	DependsOn []string `json:"dependsOn"`
	// Profiles are the profiles that enable the service; none means it is
	// always on.
	Profiles []string `json:"profiles"`
	// Dependencies are DependsOn with the condition of each, in the same
	// order.
	Dependencies []Dependency `json:"dependencies"`
}

// Conditions of a depends_on entry: what the dependency must reach before
// compose starts the service.
const (
	ConditionStarted   = "service_started"
	ConditionHealthy   = "service_healthy"
	ConditionCompleted = "service_completed_successfully"
)

// Dependency is one depends_on entry of a service.
type Dependency struct {
	Service string `json:"service"`
	// Condition is one of the Condition constants.
	Condition string `json:"condition"`
	// Required false lets the service start when the dependency is missing
	// or fails; compose then only warns.
	Required bool `json:"required"`
}

// Validate checks that p names a project the compose CLI can be pointed at:
// a valid project name and an absolute working dir or compose files.
func (p Project) Validate() error {
	if !projectName.MatchString(p.Name) {
		return fmt.Errorf("invalid compose project name: %s", p.Name)
	}
	if p.WorkingDir == "" && len(p.ConfigFiles) == 0 {
		return fmt.Errorf("project %s has no folder or compose files", p.Name)
	}
	if p.WorkingDir != "" && !filepath.IsAbs(p.WorkingDir) {
		return fmt.Errorf("project folder %s is not an absolute path", p.WorkingDir)
	}
	for _, f := range p.ConfigFiles {
		if !filepath.IsAbs(f) {
			return fmt.Errorf("compose file %s is not an absolute path", f)
		}
	}
	return nil
}

// ValidServiceName checks a service name passed to the compose CLI. The
// commands put it after "--" anyway; a leading "-" is refused so it can
// never read as an option.
func ValidServiceName(name string) error {
	if name == "" {
		return errors.New("empty service name")
	}
	if strings.HasPrefix(name, "-") {
		return fmt.Errorf("invalid service name: %s", name)
	}
	return nil
}

// CLI runs the docker compose command line. It is the only part of Berth
// that runs compose: creating containers from nothing (build, pull,
// networks, depends_on) would otherwise mean re-implementing compose.
type CLI struct {
	host string

	// Fields so tests can run without a docker binary.
	// exe is the command line that stands for docker.
	exe      []string
	grace    time.Duration
	lookPath func(file string) (string, error)
	// stream runs docker with args in dir and passes every line of its
	// combined stdout and stderr to onLine.
	stream func(ctx context.Context, dir string, args []string, onLine func(string)) error
	// streamIn is stream with in on the command's stdin.
	streamIn func(ctx context.Context, dir string, args []string, in []byte, onLine func(string)) error
	// output runs docker with args in dir and returns its stdout.
	output func(ctx context.Context, dir string, args []string) ([]byte, error)

	mu    sync.Mutex
	found bool
}

// NewCLI returns a CLI that points docker compose at the Engine at host,
// the endpoint the Berth Docker client uses, so both see the same Engine.
func NewCLI(host string) *CLI {
	c := &CLI{host: host, exe: []string{"docker"}, grace: CancelGrace, lookPath: exec.LookPath}
	c.stream = c.runStream
	c.streamIn = c.runStreamIn
	c.output = c.runOutput
	return c
}

// Check reports ErrNoCLI when docker is not on the PATH or says compose is
// not one of its commands; any other failure names what docker printed. A
// success is remembered; a failure is checked again next time, so
// installing the plugin needs no restart.
func (c *CLI) Check(ctx context.Context) error {
	c.mu.Lock()
	found := c.found
	c.mu.Unlock()
	if found {
		return nil
	}
	if _, err := c.lookPath("docker"); err != nil {
		return ErrNoCLI
	}
	if _, err := c.output(ctx, "", []string{"compose", "version", "--short"}); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// docker: 'compose' is not a docker command.
		var oe *outputError
		if strings.Contains(err.Error(), "is not a docker command") ||
			errors.As(err, &oe) && strings.Contains(oe.stderr, "is not a docker command") {
			return ErrNoCLI
		}
		return fmt.Errorf("docker compose version: %w", err)
	}
	c.mu.Lock()
	c.found = true
	c.mu.Unlock()
	return nil
}

// Services returns every service of project p, those behind profiles too,
// in name order.
func (c *CLI) Services(ctx context.Context, p Project) ([]Service, error) {
	if err := c.prepare(ctx, p, nil); err != nil {
		return nil, err
	}
	out, err := c.output(ctx, p.WorkingDir, configArgs(p))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("read the services of %s: %w", p.Name, err)
	}
	return parseServices(out)
}

// Up creates and starts services of project p and the services they depend
// on, building and pulling images as needed, and passes each line of output
// to onLine. It returns when compose has finished.
func (c *CLI) Up(ctx context.Context, p Project, services []string, onLine func(string)) error {
	if err := c.prepare(ctx, p, services); err != nil {
		return err
	}
	return c.streamLast(ctx, p, "up", upArgs(p, services), nil, onLine)
}

// UpAll runs a plain `docker compose up --detach` for project p: the
// services compose picks itself, those without a profile plus the profiles
// that COMPOSE_PROFILES enables in the environment or the project's .env.
// It passes each line of output to onLine.
func (c *CLI) UpAll(ctx context.Context, p Project, onLine func(string)) error {
	if err := c.prepare(ctx, p, nil); err != nil {
		return err
	}
	err := c.streamLast(ctx, p, "up", upAllArgs(p), nil, onLine)
	// Compose's own words for it, "no service selected", do not say why.
	if err != nil && ctx.Err() == nil && strings.HasSuffix(err.Error(), "no service selected") {
		return fmt.Errorf("every service of %s is behind a profile that is not enabled: bring them up with a scenario, or set COMPOSE_PROFILES", p.Name)
	}
	return err
}

// Stop stops services of project p and passes each line of output to
// onLine. The services that depend on them keep running.
func (c *CLI) Stop(ctx context.Context, p Project, services []string, onLine func(string)) error {
	if err := c.prepare(ctx, p, services); err != nil {
		return err
	}
	return c.streamLast(ctx, p, "stop", stopArgs(p, services), nil, onLine)
}

func (c *CLI) prepare(ctx context.Context, p Project, services []string) error {
	if err := p.Validate(); err != nil {
		return err
	}
	for _, s := range services {
		if err := ValidServiceName(s); err != nil {
			return err
		}
	}
	if err := p.CheckFiles(); err != nil {
		return err
	}
	return c.Check(ctx)
}

// CheckFiles reports a project folder or compose file that is not there, in
// words for the user: what is missing, a colon, its path.
func (p Project) CheckFiles() error {
	if p.WorkingDir != "" {
		if fi, err := os.Stat(p.WorkingDir); err != nil || !fi.IsDir() {
			return fmt.Errorf("project folder not found: %s", p.WorkingDir)
		}
	}
	for _, f := range p.ConfigFiles {
		if fi, err := os.Stat(f); err != nil || fi.IsDir() {
			return fmt.Errorf("compose file not found: %s", f)
		}
	}
	return nil
}

// streamLast runs a streaming command and, when it fails, names the last
// line it printed, which is where compose says what went wrong. Lines lose
// the one space compose puts in front of its progress lines and trailing
// blanks. A non-nil in goes to the command's stdin.
func (c *CLI) streamLast(ctx context.Context, p Project, verb string, args []string, in []byte, onLine func(string)) error {
	var last string
	each := func(line string) {
		line = strings.TrimPrefix(strings.TrimRight(line, " \t"), " ")
		if strings.TrimSpace(line) != "" {
			last = line
		}
		onLine(line)
	}
	var err error
	if in != nil {
		err = c.streamIn(ctx, p.WorkingDir, args, in, each)
	} else {
		err = c.stream(ctx, p.WorkingDir, args, each)
	}
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if last != "" {
		return fmt.Errorf("docker compose %s: %s", verb, strings.TrimSpace(last))
	}
	return fmt.Errorf("docker compose %s: %w", verb, err)
}

// projectArgs name project p. The options use the --name=value form, so
// no value can read as an option.
func projectArgs(p Project) []string {
	args := []string{"compose", "--project-name=" + p.Name}
	if p.WorkingDir != "" {
		args = append(args, "--project-directory="+p.WorkingDir)
	}
	for _, f := range p.ConfigFiles {
		args = append(args, "--file="+f)
	}
	return args
}

// baseArgs are the global options of the commands that name services:
// --profile=* enables every profile, so services behind profiles are
// listed and a service may depend on one.
func baseArgs(p Project) []string {
	return append(projectArgs(p), "--profile=*", "--ansi=never")
}

func configArgs(p Project) []string {
	return append(baseArgs(p), "config", "--format=json")
}

func upArgs(p Project, services []string) []string {
	args := append(baseArgs(p), "--progress=plain", "up", "--detach", "--")
	return append(args, services...)
}

// upAllArgs leave the profiles to compose, as a plain `up -d` does.
func upAllArgs(p Project) []string {
	return append(projectArgs(p), "--ansi=never", "--progress=plain", "up", "--detach")
}

func stopArgs(p Project, services []string) []string {
	args := append(baseArgs(p), "--progress=plain", "stop", "--")
	return append(args, services...)
}

// parseServices reads the services and their dependencies from the JSON
// of `docker compose config --format=json`.
func parseServices(data []byte) ([]Service, error) {
	var cfg struct {
		Services map[string]struct {
			DependsOn map[string]struct {
				Condition string `json:"condition"`
				Required  *bool  `json:"required"`
			} `json:"depends_on"`
			Profiles []string `json:"profiles"`
		} `json:"services"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("read compose config: %w", err)
	}
	out := make([]Service, 0, len(cfg.Services))
	for name, s := range cfg.Services {
		deps := make([]string, 0, len(s.DependsOn))
		for d := range s.DependsOn {
			deps = append(deps, d)
		}
		slices.Sort(deps)
		full := make([]Dependency, 0, len(deps))
		for _, d := range deps {
			dep := s.DependsOn[d]
			full = append(full, Dependency{
				Service:   d,
				Condition: cmp.Or(dep.Condition, ConditionStarted),
				// Compose writes both; an older one may leave them out.
				Required: dep.Required == nil || *dep.Required,
			})
		}
		profiles := s.Profiles
		if profiles == nil {
			profiles = []string{}
		}
		out = append(out, Service{Name: name, DependsOn: deps, Profiles: profiles, Dependencies: full})
	}
	slices.SortFunc(out, func(a, b Service) int { return cmp.Compare(a.Name, b.Name) })
	return out, nil
}

// DependencyClosure returns the services of roots together with every
// service they depend on, directly or not, in name order: what `docker
// compose up` of roots starts.
func DependencyClosure(services []Service, roots []string) []string {
	deps := make(map[string][]string, len(services))
	for _, s := range services {
		deps[s.Name] = s.DependsOn
	}
	seen := make(map[string]bool)
	stack := slices.Clone(roots)
	for len(stack) > 0 {
		name := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if seen[name] {
			continue
		}
		seen[name] = true
		stack = append(stack, deps[name]...)
	}
	out := make([]string, 0, len(seen))
	for name := range seen {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

// childEnv is environ with DOCKER_HOST set to host, so the CLI talks to the
// Engine Berth shows even when its context or environment differs. The
// rest of the environment (PATH, HOME, DOCKER_CONFIG, TLS settings) stays.
func childEnv(environ []string, host string) []string {
	if host == "" {
		return environ
	}
	out := make([]string, 0, len(environ)+1)
	for _, kv := range environ {
		name, _, _ := strings.Cut(kv, "=")
		// Windows names are case-insensitive; on Linux no one sets
		// docker_host.
		if strings.EqualFold(name, "DOCKER_HOST") {
			continue
		}
		out = append(out, kv)
	}
	return append(out, "DOCKER_HOST="+host)
}

func (c *CLI) command(ctx context.Context, dir string, args []string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, c.exe[0], append(slices.Clone(c.exe[1:]), args...)...)
	cmd.Dir = dir
	cmd.Env = childEnv(os.Environ(), c.host)
	cmd.Cancel = func() error {
		// An interrupt lets compose stop what it started cleanly. Where a
		// process cannot be interrupted, as on Windows, it is killed; the
		// compose plugin it started then runs on to the end.
		if err := cmd.Process.Signal(os.Interrupt); err != nil {
			return cmd.Process.Kill()
		}
		return nil
	}
	// Kills the command if it ignores the interrupt, and stops waiting for
	// its output when a child it started keeps the pipe open.
	cmd.WaitDelay = c.grace
	return cmd
}

// waitErr is the error of a command that has ended. ErrWaitDelay after a
// zero exit means a child the command started still held the output open:
// the command itself succeeded.
func waitErr(cmd *exec.Cmd, err error) error {
	if errors.Is(err, exec.ErrWaitDelay) && cmd.ProcessState != nil && cmd.ProcessState.Success() {
		return nil
	}
	return err
}

// outputError is a failed command named by the last line it wrote to
// stderr; stderr keeps all of it.
type outputError struct {
	msg    string
	stderr string
}

func (e *outputError) Error() string { return e.msg }

func (c *CLI) runOutput(ctx context.Context, dir string, args []string) ([]byte, error) {
	cmd := c.command(ctx, dir, args)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err = waitErr(cmd, err); err != nil {
		if msg := lastLine(stderr.String()); msg != "" {
			return nil, &outputError{msg: msg, stderr: stderr.String()}
		}
		return nil, err
	}
	return out, nil
}

func (c *CLI) runStream(ctx context.Context, dir string, args []string, onLine func(string)) error {
	return c.runStreamIn(ctx, dir, args, nil, onLine)
}

func (c *CLI) runStreamIn(ctx context.Context, dir string, args []string, in []byte, onLine func(string)) error {
	cmd := c.command(ctx, dir, args)
	if in != nil {
		cmd.Stdin = bytes.NewReader(in)
	}
	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw
	done := make(chan struct{})
	go func() {
		defer close(done)
		scanLines(pr, onLine)
	}()
	err := cmd.Run()
	pw.Close()
	<-done
	return waitErr(cmd, err)
}

// scanLines passes each line of r to onLine, without its line ending. A
// carriage return also ends a line, since progress output rewrites lines
// with it; lines longer than maxOutputLine are split. It reads r to the end.
func scanLines(r io.Reader, onLine func(string)) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 4096), maxOutputLine)
	sc.Split(splitLines)
	for sc.Scan() {
		onLine(sc.Text())
	}
	// Only a read error stops the scan early; drain the rest so the
	// command never blocks on a full pipe.
	_, _ = io.Copy(io.Discard, r)
}

func splitLines(data []byte, atEOF bool) (int, []byte, error) {
	if i := bytes.IndexAny(data, "\r\n"); i >= 0 {
		// \r\n is one line ending.
		if data[i] == '\r' && i+1 < len(data) && data[i+1] == '\n' {
			return i + 2, data[:i], nil
		}
		// A \r at the end may be the first half of \r\n; wait for the next
		// byte, unless the buffer is full and cannot take it.
		if data[i] == '\r' && i+1 == len(data) && !atEOF && len(data) < maxOutputLine {
			return 0, nil, nil
		}
		return i + 1, data[:i], nil
	}
	if len(data) >= maxOutputLine {
		return maxOutputLine, data[:maxOutputLine], nil
	}
	if atEOF && len(data) > 0 {
		return len(data), data, nil
	}
	return 0, nil, nil
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}
