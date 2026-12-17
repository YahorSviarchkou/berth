package compose

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// A project whose compose file Berth writes itself, a Dockerfile app, gets
// it on stdin (`--file=-`), so nothing is written into the user's folder.
// Compose labels its containers with config_files "-" and the project
// directory as working_dir.

// specArgs are the global options of a command on a project whose compose
// spec comes on stdin.
func specArgs(p Project) []string {
	return []string{"compose", "--project-name=" + p.Name, "--project-directory=" + p.WorkingDir, "--file=-", "--ansi=never", "--progress=plain"}
}

// UpOptions say how UpSpec brings a project up.
type UpOptions struct {
	// NoBuild starts from the image that is there (`--no-build`) instead
	// of building it first (`--build`).
	NoBuild bool
	// Recreate also replaces containers whose settings did not change
	// (`--force-recreate`).
	Recreate bool
}

// UpSpec starts project p from spec, as `up --detach`, building its image
// first unless opts say not to.
func (c *CLI) UpSpec(ctx context.Context, p Project, spec []byte, opts UpOptions, onLine func(string)) error {
	args := append(specArgs(p), "up", "--detach")
	if opts.NoBuild {
		args = append(args, "--no-build")
	} else {
		args = append(args, "--build")
	}
	if opts.Recreate {
		args = append(args, "--force-recreate")
	}
	return c.runSpec(ctx, p, "up", args, spec, onLine)
}

// BuildSpec builds the images of project p from spec, as `build`, and
// creates no container.
func (c *CLI) BuildSpec(ctx context.Context, p Project, spec []byte, onLine func(string)) error {
	return c.runSpec(ctx, p, "build", append(specArgs(p), "build"), spec, onLine)
}

// CheckSpec runs `config --quiet` on spec, so what compose objects to
// (an .env file it cannot read or interpolate) is said before a build.
// Start, stop and remove go through the Docker API instead: they must work
// once the project folder is gone.
func (c *CLI) CheckSpec(ctx context.Context, p Project, spec []byte) error {
	return c.runSpec(ctx, p, "config", append(specArgs(p), "config", "--quiet"), spec, func(string) {})
}

func (c *CLI) runSpec(ctx context.Context, p Project, verb string, args []string, spec []byte, onLine func(string)) error {
	if len(spec) == 0 {
		return errors.New("empty compose spec")
	}
	if p.WorkingDir == "" || len(p.ConfigFiles) > 0 {
		return fmt.Errorf("project %s needs a folder and no compose files", p.Name)
	}
	if err := c.prepare(ctx, p, nil); err != nil {
		return err
	}
	return c.streamLast(ctx, p, verb, args, spec, onLine)
}

// Default compose file names in the order compose looks for them, and the
// override files it adds to the one it finds (compose-go cli/options.go).
var (
	defaultFiles  = []string{"compose.yaml", "compose.yml", "docker-compose.yml", "docker-compose.yaml"}
	overrideFiles = []string{"compose.override.yml", "compose.override.yaml", "docker-compose.override.yml", "docker-compose.override.yaml"}
)

// composeFiles returns file and, when it is the file compose would pick
// in its folder by itself, the override file compose would add to it: so
// Berth runs what `docker compose up` in that folder runs.
func composeFiles(file string, exists func(string) bool) []string {
	dir := filepath.Dir(file)
	pick := ""
	for _, name := range defaultFiles {
		if exists(filepath.Join(dir, name)) {
			pick = name
			break
		}
	}
	files := []string{file}
	if pick == "" || filepath.Base(file) != pick {
		return files
	}
	for _, name := range overrideFiles {
		if f := filepath.Join(dir, name); exists(f) {
			return append(files, f)
		}
	}
	return files
}

func fileExists(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && !fi.IsDir()
}

// ProjectFromFile reads the compose project of an absolute compose file
// path as `docker compose config` sees it: its name, its folder as the
// working dir, and the files (the override file compose adds included).
// A file compose does not accept gives an error with compose's reason.
func (c *CLI) ProjectFromFile(ctx context.Context, file string) (Project, error) {
	if !filepath.IsAbs(file) {
		return Project{}, fmt.Errorf("compose file %s is not an absolute path", file)
	}
	if !fileExists(file) {
		return Project{}, fmt.Errorf("compose file not found: %s", file)
	}
	if err := c.Check(ctx); err != nil {
		return Project{}, err
	}
	dir := filepath.Dir(file)
	files := composeFiles(file, fileExists)
	args := []string{"compose", "--project-directory=" + dir}
	for _, f := range files {
		args = append(args, "--file="+f)
	}
	args = append(args, "--profile=*", "--ansi=never", "config", "--format=json")
	out, err := c.output(ctx, dir, args)
	if err != nil {
		if ctx.Err() != nil {
			return Project{}, ctx.Err()
		}
		return Project{}, fmt.Errorf("not a compose file: %w", err)
	}
	var cfg struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(out, &cfg); err != nil {
		return Project{}, fmt.Errorf("read compose config: %w", err)
	}
	p := Project{Name: cfg.Name, WorkingDir: dir, ConfigFiles: files}
	if err := p.Validate(); err != nil {
		return Project{}, err
	}
	return p, nil
}

// isStdin reports a config_files entry that stands for stdin, as compose
// labels projects whose file came through `--file=-`.
func isStdin(f string) bool {
	return f == "-"
}
