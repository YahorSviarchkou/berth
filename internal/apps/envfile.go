package apps

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/YahorSviarchkou/berth/internal/docker"
)

// maxEnvFile is the largest file Berth reads as an env file.
const maxEnvFile = 1 << 20

// EnvEntry is one variable of an env file, as the run form previews it.
type EnvEntry struct {
	Key   string `json:"key"`
	Value string `json:"value"`
	// Line is where the variable starts, from 1.
	Line int `json:"line"`
	// Secret marks a value the form hides until revealed, by the rules of
	// the container's Environment tab.
	Secret bool `json:"secret"`
	// Interpolated says compose fills in ${VAR} or $VAR in the value at run
	// time, so the container may get another value than the one shown.
	Interpolated bool `json:"interpolated"`
	// Inherited is a line with a name only: compose takes the value from
	// its own environment, or leaves the variable out.
	Inherited bool `json:"inherited"`
}

// EnvFilePreview is what the run form shows of an app's env file.
type EnvFilePreview struct {
	Path    string     `json:"path"`
	Entries []EnvEntry `json:"entries"`
	// Error is the first line Berth could not read, with the entries before
	// it kept. Compose's own check before a run has the last word.
	Error string `json:"error"`
}

// ReadEnvFile reads the env file at path for the run form's preview. A
// missing file is ErrEnvFileMissing; one that does not parse gives the
// entries before the bad line and its reason in Error.
func ReadEnvFile(path string) (EnvFilePreview, error) {
	if !filepath.IsAbs(path) {
		return EnvFilePreview{}, fmt.Errorf("the env file %s is not an absolute path", path)
	}
	path = filepath.Clean(path)
	data, err := readRegular(path, maxEnvFile, "an env file")
	if errors.Is(err, fs.ErrNotExist) {
		return EnvFilePreview{}, fmt.Errorf("%w: %s", ErrEnvFileMissing, path)
	}
	if err != nil {
		return EnvFilePreview{}, err
	}
	out := EnvFilePreview{Path: path, Entries: []EnvEntry{}}
	entries, err := ParseEnv(data)
	if entries != nil {
		out.Entries = entries
	}
	if err != nil {
		out.Error = err.Error()
	}
	return out, nil
}

// ParseEnv reads an env file as compose does (compose-go's dotenv), as far
// as a preview needs: blank lines and # comments, an optional "export ",
// KEY=value or KEY: value, unquoted values ending at " #", single quotes
// taken literally, double quotes with \n, \t, \", \\ and \$ escapes, both
// quotes spanning lines, and a name alone that compose fills in from its
// own environment. ${VAR} and $VAR are not expanded: the entry is marked
// Interpolated. A later line with the same key replaces the earlier one,
// in its place. On a line it cannot read it returns the entries so far and
// an error naming the line.
func ParseEnv(data []byte) ([]EnvEntry, error) {
	src := strings.ReplaceAll(string(data), "\r\n", "\n")
	src = strings.TrimPrefix(src, "\uFEFF")
	var out []EnvEntry
	index := map[string]int{}
	line := 1
	for len(src) > 0 {
		// Leading blanks, blank lines and comment lines.
		trimmed := strings.TrimLeft(src, " \t")
		line += strings.Count(src[:len(src)-len(trimmed)], "\n")
		src = trimmed
		if src == "" {
			break
		}
		if src[0] == '\n' {
			src = src[1:]
			line++
			continue
		}
		if src[0] == '#' {
			src = skipLine(src)
			line++
			continue
		}

		e, rest, err := parseEntry(src)
		if err != nil {
			return out, fmt.Errorf("line %d: %w", line, err)
		}
		e.Line = line
		e.Secret = docker.IsSecretEnv(e.Key)
		line += strings.Count(src[:len(src)-len(rest)], "\n")
		src = rest
		if i, ok := index[e.Key]; ok {
			out[i] = e
		} else {
			index[e.Key] = len(out)
			out = append(out, e)
		}
	}
	return out, nil
}

// skipLine drops src up to and including the next newline.
func skipLine(src string) string {
	if i := strings.IndexByte(src, '\n'); i >= 0 {
		return src[i+1:]
	}
	return ""
}

// parseEntry reads one variable from the start of src and returns the rest
// after its line.
func parseEntry(src string) (EnvEntry, string, error) {
	if rest, ok := strings.CutPrefix(src, "export"); ok && len(rest) > 0 && (rest[0] == ' ' || rest[0] == '\t') {
		src = strings.TrimLeft(rest, " \t")
	}
	end := strings.IndexAny(src, "=:\n")
	if end < 0 || src[end] == '\n' {
		// A name alone, possibly followed by a comment.
		name, _, _ := strings.Cut(src, "\n")
		name = strings.TrimSpace(name)
		if i := strings.Index(name, " #"); i >= 0 {
			name = strings.TrimSpace(name[:i])
		}
		if !keyName.MatchString(name) {
			return EnvEntry{}, "", fmt.Errorf("%q is not a variable name", name)
		}
		return EnvEntry{Key: name, Inherited: true}, skipLine(src), nil
	}
	key := strings.TrimRight(src[:end], " \t")
	if !keyName.MatchString(key) {
		return EnvEntry{}, "", fmt.Errorf("%q is not a variable name", key)
	}
	src = strings.TrimLeft(src[end+1:], " \t")
	e := EnvEntry{Key: key}
	var err error
	switch {
	case strings.HasPrefix(src, "'"):
		e.Value, src, _, err = quoted(src[1:], '\'')
	case strings.HasPrefix(src, `"`):
		e.Value, src, e.Interpolated, err = quoted(src[1:], '"')
	default:
		var raw string
		raw, src, _ = strings.Cut(src, "\n")
		if i := strings.Index(raw, " #"); i >= 0 {
			raw = raw[:i]
		}
		if i := strings.Index(raw, "\t#"); i >= 0 {
			raw = raw[:i]
		}
		e.Value = strings.TrimSpace(raw)
		e.Interpolated = interpolates(e.Value)
		return e, src, nil
	}
	if err != nil {
		return EnvEntry{}, "", err
	}
	// After the closing quote only blanks and a comment may follow.
	tail, rest, _ := strings.Cut(src, "\n")
	if tail = strings.TrimSpace(tail); tail != "" && !strings.HasPrefix(tail, "#") {
		return EnvEntry{}, "", fmt.Errorf("unexpected %q after the closing quote of %s", tail, key)
	}
	return e, rest, nil
}

// quoted reads a value up to its closing quote q, which may be lines away,
// and reports whether compose interpolates it. Single quotes are literal;
// double quotes unescape, and a \$ in them is a dollar compose leaves as
// it is.
func quoted(src string, q byte) (value, rest string, interp bool, err error) {
	var b strings.Builder
	for i := 0; i < len(src); i++ {
		c := src[i]
		switch {
		case c == q:
			return b.String(), src[i+1:], interp, nil
		case c == '\\' && q == '"' && i+1 < len(src):
			i++
			switch src[i] {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case 'r':
				b.WriteByte('\r')
			default:
				b.WriteByte(src[i])
			}
		default:
			if q == '"' && c == '$' && i+1 < len(src) && startsVar(src[i+1]) {
				interp = true
			}
			b.WriteByte(c)
		}
	}
	return "", "", false, fmt.Errorf("the quote %c is not closed", q)
}

// interpolates reports an unquoted value compose fills in: a $ before a
// name or a brace, not escaped as \$ or $$.
func interpolates(v string) bool {
	for i := 0; i+1 < len(v); i++ {
		switch {
		case v[i] == '\\' || v[i] == '$' && v[i+1] == '$':
			i++
		case v[i] == '$' && startsVar(v[i+1]):
			return true
		}
	}
	return false
}

func startsVar(c byte) bool {
	return c == '{' || c == '_' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z'
}
