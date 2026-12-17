package apps

import (
	"bufio"
	"bytes"
	"regexp"
	"slices"
	"strings"
)

// Stage is one build stage of a Dockerfile.
type Stage struct {
	// Name is the stage's name from FROM … AS <name>, lowercased as Docker
	// treats it; empty for an unnamed stage.
	Name string `json:"name"`
	// Expose are the ports the stage exposes, its own and those of the
	// stages it is built FROM; ports of base images are not known.
	Expose []Port `json:"expose"`
}

// Dockerfile is what Berth reads from a Dockerfile to prefill the run form.
type Dockerfile struct {
	Stages []Stage `json:"stages"`
	// Args are the names of every ARG, global and of any stage, in the order
	// they first appear: hints for build args.
	Args []string `json:"args"`
}

// Target returns the stage that `docker build` builds for target: the
// stage of that name, or the last stage for an empty target. It reports
// false when there is no such stage.
func (d Dockerfile) Target(target string) (Stage, bool) {
	if len(d.Stages) == 0 {
		return Stage{}, false
	}
	if target == "" {
		return d.Stages[len(d.Stages)-1], true
	}
	i := slices.IndexFunc(d.Stages, func(s Stage) bool { return s.Name == strings.ToLower(target) })
	if i < 0 {
		return Stage{}, false
	}
	return d.Stages[i], true
}

// heredoc matches a heredoc at the start of a word: <<EOF, <<-EOF,
// <<"EOF", <<'EOF'. Inside a word, as in $((a<<b)), << is a shift.
var heredoc = regexp.MustCompile(`(?:^|\s)<<(-?)["']?([^\s<'"]+)["']?`)

// doc is a heredoc whose body is still to come: the line that ends it, and
// whether leading tabs are stripped before comparing (<<-).
type doc struct {
	end  string
	tabs bool
}

// heredocs returns the heredocs instruction ins opens, in order. Only RUN,
// COPY and ADD take heredocs.
func heredocs(ins string) []doc {
	word, rest, _ := strings.Cut(ins, " ")
	switch strings.ToUpper(word) {
	case "RUN", "COPY", "ADD":
	default:
		return nil
	}
	var out []doc
	for _, m := range heredoc.FindAllStringSubmatch(rest, -1) {
		out = append(out, doc{end: m[2], tabs: m[1] == "-"})
	}
	return out
}

// ParseDockerfile reads the stages, their exposed ports and the ARG names
// of a Dockerfile. It reads what docker build would, without building:
// the escape directive, line continuations, comments and heredocs. EXPOSE
// values with variables are resolved from the ARG and ENV values in scope;
// those it cannot resolve are left out.
func ParseDockerfile(data []byte) Dockerfile {
	out := Dockerfile{Stages: []Stage{}, Args: []string{}}
	global := map[string]string{}
	var (
		stage *Stage
		vars  map[string]string
	)
	byName := map[string]int{}

	for _, ins := range instructions(data) {
		word, rest, _ := strings.Cut(ins, " ")
		rest = strings.TrimSpace(rest)
		switch strings.ToUpper(word) {
		case "FROM":
			name, base := fromArgs(rest)
			s := Stage{Name: name, Expose: []Port{}}
			vars = map[string]string{}
			if i, ok := byName[strings.ToLower(base)]; ok {
				s.Expose = slices.Clone(out.Stages[i].Expose)
			}
			out.Stages = append(out.Stages, s)
			stage = &out.Stages[len(out.Stages)-1]
			if name != "" {
				byName[name] = len(out.Stages) - 1
			}
		case "ARG":
			for _, kv := range strings.Fields(rest) {
				k, v, hasValue := strings.Cut(kv, "=")
				if k == "" {
					continue
				}
				if !slices.Contains(out.Args, k) {
					out.Args = append(out.Args, k)
				}
				v = unquote(v)
				if stage == nil {
					global[k] = v
					continue
				}
				// A stage's ARG without a value takes the global default.
				if !hasValue {
					v = global[k]
				}
				vars[k] = v
			}
		case "ENV":
			if stage != nil {
				for k, v := range envPairs(rest) {
					vars[k] = v
				}
			}
		case "EXPOSE":
			if stage == nil {
				continue
			}
			for _, tok := range strings.Fields(rest) {
				p, ok := parseExpose(expand(tok, vars))
				if ok && !slices.Contains(stage.Expose, p) {
					stage.Expose = append(stage.Expose, p)
				}
			}
		}
	}
	return out
}

// instructions splits a Dockerfile into its instructions, one per string,
// with continuations joined, comments and heredoc bodies left out.
func instructions(data []byte) []string {
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	escape := `\`
	directives := true
	var (
		out     []string
		cur     strings.Builder
		pending bool
		// docs are the heredocs whose bodies follow, closed in order.
		docs []doc
	)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if len(docs) > 0 {
			end := line
			if docs[0].tabs {
				end = strings.TrimLeft(end, "\t")
			}
			if end == docs[0].end {
				docs = docs[1:]
			}
			continue
		}
		trimmed := strings.TrimSpace(line)
		if directives {
			if d, ok := strings.CutPrefix(trimmed, "#"); ok {
				k, v, found := strings.Cut(d, "=")
				if found && strings.EqualFold(strings.TrimSpace(k), "escape") {
					if v = strings.TrimSpace(v); v == "`" || v == `\` {
						escape = v
					}
				}
				if found {
					continue
				}
			}
			directives = false
		}
		// Comments and blank lines, also inside a continuation.
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if body, ok := strings.CutSuffix(trimmed, escape); ok {
			cur.WriteString(body)
			cur.WriteString(" ")
			pending = true
			continue
		}
		cur.WriteString(trimmed)
		ins := strings.Join(strings.Fields(cur.String()), " ")
		cur.Reset()
		pending = false
		out = append(out, ins)
		docs = heredocs(ins)
	}
	if pending {
		out = append(out, strings.Join(strings.Fields(cur.String()), " "))
	}
	return out
}

// fromArgs returns the stage name and the base of FROM [--flag…] <image>
// [AS <name>].
func fromArgs(rest string) (name, base string) {
	var words []string
	for _, w := range strings.Fields(rest) {
		if strings.HasPrefix(w, "--") {
			continue
		}
		words = append(words, w)
	}
	if len(words) == 0 {
		return "", ""
	}
	base = words[0]
	if len(words) >= 3 && strings.EqualFold(words[1], "AS") {
		name = strings.ToLower(words[2])
	}
	return name, base
}

// envPairs reads ENV k=v k2="v 2", or the old form ENV k v.
func envPairs(rest string) map[string]string {
	out := map[string]string{}
	fields := splitQuoted(rest)
	if len(fields) == 0 {
		return out
	}
	if !strings.Contains(fields[0], "=") {
		k, v, _ := strings.Cut(rest, " ")
		out[k] = strings.TrimSpace(v)
		return out
	}
	for _, f := range fields {
		if k, v, ok := strings.Cut(f, "="); ok && k != "" {
			out[k] = unquote(v)
		}
	}
	return out
}

// splitQuoted splits on spaces outside double or single quotes.
func splitQuoted(s string) []string {
	var (
		out   []string
		cur   strings.Builder
		quote rune
	)
	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
			cur.WriteRune(r)
		case r == '"' || r == '\'':
			quote = r
			cur.WriteRune(r)
		case r == ' ' || r == '\t':
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

func unquote(v string) string {
	if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
		return v[1 : len(v)-1]
	}
	return v
}

var variable = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)(?::?-([^}]*))?\}|\$([A-Za-z_][A-Za-z0-9_]*)`)

// expand replaces $NAME, ${NAME} and ${NAME:-default} from vars. A
// variable that is not set and has no default stays as it is, so the value
// is dropped.
func expand(s string, vars map[string]string) string {
	return variable.ReplaceAllStringFunc(s, func(m string) string {
		sub := variable.FindStringSubmatch(m)
		name := sub[1] + sub[3]
		if v, ok := vars[name]; ok && v != "" {
			return v
		}
		if sub[1] != "" && strings.Contains(m, "-") {
			return sub[2]
		}
		return m
	})
}

// parseExpose reads one EXPOSE value: 80, 80/udp, 8000-8010/tcp.
func parseExpose(tok string) (Port, bool) {
	if strings.Contains(tok, "$") {
		return Port{}, false
	}
	ports, proto, _ := strings.Cut(tok, "/")
	proto = strings.ToLower(proto)
	if proto == "" {
		proto = "tcp"
	}
	if proto != "tcp" && proto != "udp" {
		return Port{}, false
	}
	if _, _, err := portRange(ports); err != nil {
		return Port{}, false
	}
	return Port{Host: ports, Container: ports, Protocol: proto}, true
}
