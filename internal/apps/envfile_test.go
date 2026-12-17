package apps

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestParseEnv(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []EnvEntry
		err  string
	}{
		{"plain", "A=1\nB = two words \n", []EnvEntry{{Key: "A", Value: "1", Line: 1}, {Key: "B", Value: "two words", Line: 2}}, ""},
		{"blank and comment lines", "\n# a comment\n  \n\tA=1\n", []EnvEntry{{Key: "A", Value: "1", Line: 4}}, ""},
		{"export", "export A=1\nexport\tB=2\nexported=3\n", []EnvEntry{{Key: "A", Value: "1", Line: 1}, {Key: "B", Value: "2", Line: 2}, {Key: "exported", Value: "3", Line: 3}}, ""},
		{"colon", "A: 1\n", []EnvEntry{{Key: "A", Value: "1", Line: 1}}, ""},
		{"inline comment", "A=1 # one\nB=a#b\nC=1\t# tab\n", []EnvEntry{{Key: "A", Value: "1", Line: 1}, {Key: "B", Value: "a#b", Line: 2}, {Key: "C", Value: "1\t# tab", Line: 3}}, ""},
		{"empty value", "A=\nB=''\n", []EnvEntry{{Key: "A", Line: 1}, {Key: "B", Line: 2}}, ""},
		{"single quotes are literal", `A='x\n $B # y $$'` + "\n" + `B='it\'s \\'` + "\n", []EnvEntry{{Key: "A", Value: `x\n $B # y $$`, Line: 1}, {Key: "B", Value: `it's \\`, Line: 2}}, ""},
		{"double quotes unescape", `A="x\ny\t\r \"q\" \\ \$B \x \0101" # c` + "\n", []EnvEntry{{Key: "A", Value: "x\ny\t\r \"q\" \\ $B \\x A", Line: 1}}, ""},
		{"multiline", "A=\"one\ntwo\"\nB='three\nfour'\nC=5\n", []EnvEntry{
			{Key: "A", Value: "one\ntwo", Line: 1}, {Key: "B", Value: "three\nfour", Line: 3}, {Key: "C", Value: "5", Line: 5},
		}, ""},
		{"interpolation", "A=${HOME}/x\nB=\"$USER\"\nC='${X}'\nD=$$5\nE=\\$FIVE\nF=5$\n", []EnvEntry{
			{Key: "A", Value: "${HOME}/x", Line: 1, Interpolated: true},
			{Key: "B", Value: "$USER", Line: 2, Interpolated: true},
			{Key: "C", Value: "${X}", Line: 3},
			{Key: "D", Value: "$5", Line: 4},
			// Unquoted, a backslash escapes nothing: compose fills in $FIVE.
			{Key: "E", Value: `\$FIVE`, Line: 5, Interpolated: true},
			{Key: "F", Value: "5$", Line: 6},
		}, ""},
		{"name alone", "A\nB\n# x\nC", []EnvEntry{{Key: "A", Line: 1, Inherited: true}, {Key: "B", Line: 2, Inherited: true}, {Key: "C", Line: 4, Inherited: true}}, ""},
		{"names as compose takes them", "1X=2\na[0].b-c=3\n", []EnvEntry{{Key: "1X", Value: "2", Line: 1}, {Key: "a[0].b-c", Value: "3", Line: 2}}, ""},
		{"later wins in place", "A=1\nB=2\nA=3\n", []EnvEntry{{Key: "A", Value: "3", Line: 3}, {Key: "B", Value: "2", Line: 2}}, ""},
		{"windows line ends and BOM", "\uFEFFA=1\r\nB=2\r\n", []EnvEntry{{Key: "A", Value: "1", Line: 1}, {Key: "B", Value: "2", Line: 2}}, ""},
		{"secret", "DB_PASSWORD=x\nAPI_KEY=y\nMODE=z\n", []EnvEntry{
			{Key: "DB_PASSWORD", Value: "x", Line: 1, Secret: true}, {Key: "API_KEY", Value: "y", Line: 2, Secret: true}, {Key: "MODE", Value: "z", Line: 3},
		}, ""},
		{"unclosed quote", "A=1\nB=\"x\ny\n", []EnvEntry{{Key: "A", Value: "1", Line: 1}}, `line 2: the quoted value is not closed`},
		// After a closing quote compose reads the next statement.
		{"text after a quote", "A='x' B=2\nC=\"y\"z\n", []EnvEntry{{Key: "A", Value: "x", Line: 1}, {Key: "B", Value: "2", Line: 1}, {Key: "C", Value: "y", Line: 2}, {Key: "z", Line: 2, Inherited: true}}, ""},
		{"bad name", "A=1\nB C=2\nD@x=3\n", []EnvEntry{{Key: "A", Value: "1", Line: 1}}, `line 2: a variable name cannot contain a space`},
		{"unexpected character", "D@x=3\n", nil, `line 1: unexpected character '@' in a variable name`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseEnv([]byte(tt.in))
			if tt.err == "" && err != nil || tt.err != "" && (err == nil || err.Error() != tt.err) {
				t.Errorf("err = %v, want %q", err, tt.err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ParseEnv =\n%+v\nwant\n%+v", got, tt.want)
			}
		})
	}
}

func TestReadEnvFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	if _, err := ReadEnvFile(path); !errors.Is(err, ErrEnvFileMissing) || !strings.Contains(err.Error(), path) {
		t.Errorf("missing file: err = %v, want the path named", err)
	}
	if err := os.WriteFile(path, []byte("A=1\nB='x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := ReadEnvFile(path)
	if err != nil || len(got.Entries) != 1 || got.Error == "" || got.Path != path {
		t.Errorf("ReadEnvFile = %+v, %v; want A and the error of line 2", got, err)
	}
	if _, err := ReadEnvFile(dir); err == nil || !strings.Contains(err.Error(), "is a folder: choose an env file") {
		t.Errorf("a folder: err = %v", err)
	}
	if _, err := ReadEnvFile(".env"); err == nil {
		t.Error("a relative path was read")
	}
	if err := os.WriteFile(path, []byte(strings.Repeat("A=1\n", maxEnvFile/4+1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadEnvFile(path); err == nil || !strings.Contains(err.Error(), "too big") {
		t.Errorf("a big file: err = %v", err)
	}
}

// mkfile writes an empty file, making its folders.
func mkfile(t *testing.T, parts ...string) string {
	t.Helper()
	p := filepath.Join(parts...)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSuggestEnvFile(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	repo := filepath.Join(home, "repo")
	df := filepath.Join(repo, "services", "api", "Dockerfile")
	mkfile(t, df)
	mkfile(t, home, ".env")
	mkfile(t, root, ".env")

	// Up to home, which is never looked in.
	if got := SuggestEnvFile(df, home); got != "" {
		t.Errorf("without a project .env: %q", got)
	}
	// Without a home folder, home is a folder like any other.
	if got := SuggestEnvFile(df, ""); got != filepath.Join(home, ".env") {
		t.Errorf("without home: %q", got)
	}
	// The project root stops it.
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	if got := SuggestEnvFile(df, ""); got != "" {
		t.Errorf("past .git: %q", got)
	}
	want := mkfile(t, repo, ".env")
	if got := SuggestEnvFile(df, home); got != want {
		t.Errorf("at the project root: %q, want %q", got, want)
	}
	// The nearest wins.
	want = mkfile(t, repo, "services", ".env")
	if got := SuggestEnvFile(df, home); got != want {
		t.Errorf("nearest: %q, want %q", got, want)
	}
	want = mkfile(t, repo, "services", "api", ".env")
	if got := SuggestEnvFile(df, home); got != want {
		t.Errorf("beside the Dockerfile: %q, want %q", got, want)
	}
	// A folder named .env is no env file.
	other := filepath.Join(home, "other", "Dockerfile")
	mkfile(t, other)
	if err := os.Mkdir(filepath.Join(home, "other", ".env"), 0o700); err != nil {
		t.Fatal(err)
	}
	if got := SuggestEnvFile(other, home); got != "" {
		t.Errorf("a .env folder: %q", got)
	}
	// A Dockerfile in home itself: its own folder is looked in.
	if got := SuggestEnvFile(filepath.Join(home, "Dockerfile"), home); got != filepath.Join(home, ".env") {
		t.Errorf("in home: %q", got)
	}
}

func TestFindDockerfiles(t *testing.T) {
	ctx := t.TempDir()
	for _, f := range []string{
		"Dockerfile", "Dockerfile.dev", "prod.Dockerfile", "web.dockerfile", "README.md",
		"api/Dockerfile", "docker/worker/Dockerfile", "a/b/c/Dockerfile",
		"node_modules/x/Dockerfile", ".git/Dockerfile", "vendor/Dockerfile",
	} {
		mkfile(t, ctx, filepath.FromSlash(f))
	}
	if err := os.Mkdir(filepath.Join(ctx, "Dockerfile.d"), 0o700); err != nil {
		t.Fatal(err)
	}
	got, err := FindDockerfiles(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	var rels []string
	for _, f := range got.Files {
		rels = append(rels, f.Rel)
		if f.Outside || f.Path != filepath.Join(ctx, filepath.FromSlash(f.Rel)) {
			t.Errorf("choice %+v", f)
		}
	}
	want := []string{"Dockerfile", "Dockerfile.dev", "prod.Dockerfile", "web.dockerfile", "api/Dockerfile", "docker/worker/Dockerfile"}
	if !reflect.DeepEqual(rels, want) || got.Truncated {
		t.Errorf("FindDockerfiles = %q (truncated %v), want %q", rels, got.Truncated, want)
	}

	// The app's own Dockerfile is offered wherever it is.
	outside := mkfile(t, t.TempDir(), "api.Dockerfile")
	got, err = FindDockerfiles(ctx, outside)
	if err != nil {
		t.Fatal(err)
	}
	last := got.Files[len(got.Files)-1]
	if len(got.Files) != len(want)+1 || last.Path != outside || !last.Outside || last.Rel != outside {
		t.Errorf("outside the context: %+v", got.Files)
	}
	if got, _ := FindDockerfiles(ctx, filepath.Join(ctx, "Dockerfile")); len(got.Files) != len(want) {
		t.Errorf("the current one twice: %+v", got.Files)
	}

	if _, err := FindDockerfiles(filepath.Join(ctx, "gone"), ""); err == nil {
		t.Error("a missing context was scanned")
	}
	if _, err := FindDockerfiles("rel", ""); err == nil {
		t.Error("a relative context was scanned")
	}
}

func TestFindDockerfilesIsBounded(t *testing.T) {
	ctx := t.TempDir()
	for i := range scanResults + 5 {
		mkfile(t, ctx, "Dockerfile."+strconv.Itoa(i))
	}
	got, err := FindDockerfiles(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Files) != scanResults || !got.Truncated {
		t.Errorf("found %d, truncated %v; want %d and truncated", len(got.Files), got.Truncated, scanResults)
	}
}

// Errors name the line, never the value: an unclosed quote may hold a
// secret.
func TestParseEnvErrorHidesValue(t *testing.T) {
	for _, in := range []string{
		"API_TOKEN=\"s3cret-token\nB=1\n",
		"API_TOKEN='s3cret-token\n",
		// A value on a line of its own, as a pasted secret would be.
		"s3cret token\n",
		"s3cret!token\n",
	} {
		_, err := ParseEnv([]byte(in))
		if err == nil || strings.Contains(err.Error(), "s3cret") || !strings.Contains(err.Error(), "line 1") {
			t.Errorf("%q: err = %v", in, err)
		}
	}
}
