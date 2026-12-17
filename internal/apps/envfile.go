package apps

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"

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

// ParseEnv reads an env file as compose does: a port of compose-go's
// dotenv parser (dotenv/parser.go), which compose v2 and v5 use, as far
// as a preview needs. Statements, not lines: blank space and # comment
// lines between them, an optional "export ", a name of letters, digits,
// _ . - [ ] ended by =, : or a line break (a name alone is filled in from
// compose's environment), then the value:
//   - unquoted: up to the line break, cut at " #", trimmed; a backslash
//     is a plain character, so \$X still interpolates;
//   - single quotes: literal, \' is a quote, other backslashes stay;
//   - double quotes: \a \b \f \n \r \t \v \" \\ \$ and \0 octal escapes,
//     then interpolation.
//
// Both quotes may span lines, and text after a closing quote starts the
// next statement, as in compose. ${VAR} and $VAR are not expanded: the
// entry is marked Interpolated and keeps them; otherwise $$ reads as $.
// A later statement with the same key replaces the earlier one, in its
// place. On a statement it cannot read it returns the entries so far and
// an error naming the line, never the value. Unlike compose it also
// accepts Windows line ends and a BOM.
func ParseEnv(data []byte) ([]EnvEntry, error) {
	src := strings.ReplaceAll(string(data), "\r\n", "\n")
	src = strings.TrimPrefix(src, "\uFEFF")
	p := &envParser{line: 1}
	var out []EnvEntry
	index := map[string]int{}
	for {
		if src = p.statementStart(src); src == "" {
			return out, nil
		}
		line := p.line
		key, rest, inherited, err := p.keyName(src)
		if err != nil {
			return out, err
		}
		e := EnvEntry{Key: key, Line: line, Secret: docker.IsSecretEnv(key), Inherited: inherited}
		if inherited {
			p.line++
			src = rest
		} else if e.Value, e.Interpolated, src, err = p.value(rest); err != nil {
			return out, err
		}
		if i, ok := index[key]; ok {
			out[i] = e
		} else {
			index[key] = len(out)
			out = append(out, e)
		}
	}
}

type envParser struct {
	line int
}

// statementStart skips blank space and comment lines, counting lines.
func (p *envParser) statementStart(src string) string {
	for {
		i := strings.IndexFunc(src, func(r rune) bool {
			if r == '\n' {
				p.line++
			}
			return !unicode.IsSpace(r)
		})
		if i < 0 {
			return ""
		}
		src = src[i:]
		if src[0] != '#' {
			return src
		}
		j := strings.IndexByte(src, '\n')
		if j < 0 {
			return ""
		}
		src = src[j:]
	}
}

// keyName reads the name of a statement and returns the rest after its
// =, : or line break; a line break, or the end of the file, means the
// name stands alone.
func (p *envParser) keyName(src string) (key, rest string, inherited bool, err error) {
	if exportPrefix.MatchString(src) {
		src = strings.TrimLeftFunc(strings.TrimPrefix(src, "export"), envSpace)
	}
	end := len(src)
	inherited = true
loop:
	for i, r := range src {
		switch {
		case envSpace(r):
		case r == '=' || r == ':' || r == '\n':
			end, inherited = i, r == '\n'
			break loop
		case r == '_' || r == '.' || r == '-' || r == '[' || r == ']' || unicode.IsLetter(r) || unicode.IsNumber(r):
		default:
			return "", "", false, fmt.Errorf("line %d: unexpected character %q in a variable name", p.line, r)
		}
	}
	key = strings.TrimRightFunc(src[:end], unicode.IsSpace)
	switch {
	case key == "":
		return "", "", false, fmt.Errorf("line %d: a variable name is missing", p.line)
	case strings.Contains(key, " "):
		return "", "", false, fmt.Errorf("line %d: a variable name cannot contain a space", p.line)
	}
	if end < len(src) {
		end++
	}
	return key, strings.TrimLeftFunc(src[end:], envSpace), inherited, nil
}

// value reads the value at the start of src and returns the rest.
func (p *envParser) value(src string) (value string, interp bool, rest string, err error) {
	if src == "" || src[0] != '"' && src[0] != '\'' {
		value, rest, _ = strings.Cut(src, "\n")
		p.line++
		value, _, _ = strings.Cut(value, " #")
		value, interp = shown(strings.TrimRightFunc(value, unicode.IsSpace))
		return value, interp, rest, nil
	}
	q, start := src[0], p.line
	escaped := false
	var b []byte
	for i := 1; i < len(src); i++ {
		c := src[i]
		if c == '\n' {
			p.line++
		}
		switch {
		case c != q && !escaped && c == '\\':
			escaped = true
		case c != q:
			if escaped {
				escaped = false
				b = append(b, '\\')
			}
			b = append(b, c)
		case escaped:
			escaped = false
			b = append(b, c)
		case q == '\'':
			return string(b), false, src[i+1:], nil
		default:
			value, interp = shown(expandEscapes(string(b)))
			return value, interp, src[i+1:], nil
		}
	}
	// Never the value in the error: it may be a secret.
	return "", false, "", fmt.Errorf("line %d: the quoted value is not closed", start)
}

// shown is a value as the preview shows it: kept as written when compose
// interpolates it, else with $$ read as $.
func shown(v string) (string, bool) {
	if interpolates(v) {
		return v, true
	}
	return strings.ReplaceAll(v, "$$", "$"), false
}

var (
	exportPrefix = regexp.MustCompile(`^export\s+`)
	escapeSeq    = regexp.MustCompile(`\\(?:[abcfnrtv$"\\]|0\d{0,3})`)
)

// expandEscapes resolves the escapes of a double-quoted value; \$ becomes
// $$, compose's literal dollar.
func expandEscapes(s string) string {
	return escapeSeq.ReplaceAllStringFunc(s, func(m string) string {
		if m == `\$` {
			return "$$"
		}
		if strings.HasPrefix(m, `\0`) {
			m = strings.Replace(m, `\0`, `\`, 1)
		}
		v, _, _, err := strconv.UnquoteChar(m, '"')
		if err != nil {
			return m
		}
		return string(v)
	})
}

// envSpace is a blank that is not a line break.
func envSpace(r rune) bool {
	switch r {
	case '\t', '\v', '\f', '\r', ' ', 0x85, 0xA0:
		return true
	}
	return false
}

// interpolates reports a value compose fills in: a $ before a name or a
// brace, not doubled as $$.
func interpolates(v string) bool {
	for i := 0; i+1 < len(v); i++ {
		switch {
		case v[i] == '$' && v[i+1] == '$':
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
