package compose

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// ErrUnknown means the Dockerfile of a service cannot be found from its
// compose files.
var ErrUnknown = errors.New("dockerfile path unknown")

// composeFile is the part of a compose file DockerfilePath reads.
type composeFile struct {
	Services map[string]struct {
		// Build is either a string (the context) or a map.
		Build any `yaml:"build"`
	} `yaml:"services"`
}

// files reads and parses compose files, each at most once.
type files struct {
	read   func(name string) ([]byte, error)
	parsed map[string]parsedFile
}

type parsedFile struct {
	cf  composeFile
	err error
}

func newFiles() *files {
	return &files{read: os.ReadFile, parsed: make(map[string]parsedFile)}
}

func (fs *files) get(name string) (composeFile, error) {
	if p, ok := fs.parsed[name]; ok {
		return p.cf, p.err
	}
	var p parsedFile
	data, err := fs.read(name)
	if err != nil {
		p.err = fmt.Errorf("%w: %w", ErrUnknown, err)
	} else if err := yaml.Unmarshal(data, &p.cf); err != nil {
		p.err = fmt.Errorf("%w: read %s: %w", ErrUnknown, name, err)
	}
	fs.parsed[name] = p
	return p.cf, p.err
}

// buildSpec is services.<name>.build merged over all compose files; nil
// fields were not set in any file.
type buildSpec struct {
	context, dockerfile, inline *string
}

// DockerfilePath returns the host path of the Dockerfile that builds service
// in p, from build.context and build.dockerfile in the compose files. It
// returns ErrUnknown when the compose files do not say.
//
// It reads the files without compose's interpolation or profiles: later
// files override build keys of earlier ones, and any value that needs a
// variable, a remote context or an inline Dockerfile gives ErrUnknown. The
// Dockerfile itself is not checked for existence.
func DockerfilePath(p Project, service string) (string, error) {
	return dockerfilePath(p, service, newFiles())
}

func dockerfilePath(p Project, service string, fs *files) (string, error) {
	if len(p.ConfigFiles) == 0 {
		return "", fmt.Errorf("%w: no compose files", ErrUnknown)
	}
	var spec buildSpec
	found := false
	for _, f := range p.ConfigFiles {
		ok, err := readBuild(fs, f, service, &spec)
		if err != nil {
			return "", err
		}
		found = found || ok
	}
	if !found {
		return "", fmt.Errorf("%w: service %s has no build", ErrUnknown, service)
	}
	if spec.inline != nil {
		return "", fmt.Errorf("%w: service %s uses dockerfile_inline", ErrUnknown, service)
	}
	buildCtx, dockerfile := ".", "Dockerfile"
	if spec.context != nil {
		buildCtx = *spec.context
	}
	if spec.dockerfile != nil {
		dockerfile = *spec.dockerfile
	}
	for _, v := range []string{buildCtx, dockerfile} {
		if strings.Contains(v, "${") {
			return "", fmt.Errorf("%w: %q needs variable interpolation", ErrUnknown, v)
		}
	}
	if strings.Contains(buildCtx, "://") || strings.HasPrefix(buildCtx, "git@") {
		return "", fmt.Errorf("%w: build context %s is remote", ErrUnknown, buildCtx)
	}
	if !filepath.IsAbs(buildCtx) {
		base := p.WorkingDir
		if base == "" {
			base = filepath.Dir(p.ConfigFiles[0])
		}
		buildCtx = filepath.Join(base, buildCtx)
	}
	if filepath.IsAbs(dockerfile) {
		return filepath.Clean(dockerfile), nil
	}
	return filepath.Join(buildCtx, dockerfile), nil
}

// readBuild merges services.<service>.build of one compose file into spec
// and reports whether the file sets it.
func readBuild(fs *files, file, service string, spec *buildSpec) (bool, error) {
	cf, err := fs.get(file)
	if err != nil {
		return false, err
	}
	svc, ok := cf.Services[service]
	if !ok || svc.Build == nil {
		return false, nil
	}
	switch b := svc.Build.(type) {
	case string:
		spec.context = &b
	case map[string]any:
		for key, dst := range map[string]**string{
			"context":           &spec.context,
			"dockerfile":        &spec.dockerfile,
			"dockerfile_inline": &spec.inline,
		} {
			v, ok := b[key]
			if !ok {
				continue
			}
			s, ok := v.(string)
			if !ok {
				return false, fmt.Errorf("%w: build.%s of %s in %s is not a string", ErrUnknown, key, service, file)
			}
			*dst = &s
		}
	default:
		return false, fmt.Errorf("%w: build of %s in %s is neither a string nor a map", ErrUnknown, service, file)
	}
	return true, nil
}
