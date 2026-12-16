package docker

import (
	"os"
	"path/filepath"
	"testing"
)

func TestContextHost(t *testing.T) {
	// Where the docker CLI keeps the metadata of the context "rootless": the
	// folder is the SHA-256 of the name.
	const rootless = "contexts/meta/12b961af5feb3e9d39f93b2cefb9a1a944f18d02cca0cac2f04f5a982240605f/meta.json"
	tests := []struct {
		name   string
		env    map[string]string
		files  map[string]string
		noHome bool
		want   string
	}{
		{
			name: "current context",
			files: map[string]string{
				".docker/config.json":                       `{"auths":{},"currentContext":"rootless"}`,
				".docker/" + rootless:                       `{"Name":"rootless","Endpoints":{"docker":{"Host":"unix:///run/user/1000/docker.sock","SkipTLSVerify":false}}}`,
				".docker/contexts/meta/unrelated/meta.json": `{"Endpoints":{"docker":{"Host":"tcp://wrong:2375"}}}`,
			},
			want: "unix:///run/user/1000/docker.sock",
		},
		{
			name: "DOCKER_HOST wins",
			env:  map[string]string{"DOCKER_HOST": "tcp://example:2375"},
			files: map[string]string{
				".docker/config.json": `{"currentContext":"rootless"}`,
				".docker/" + rootless: `{"Endpoints":{"docker":{"Host":"unix:///run/user/1000/docker.sock"}}}`,
			},
		},
		{
			name: "DOCKER_CONFIG moves the folder",
			env:  map[string]string{"DOCKER_CONFIG": "cfg"},
			files: map[string]string{
				"cfg/config.json":     `{"currentContext":"rootless"}`,
				"cfg/" + rootless:     `{"Endpoints":{"docker":{"Host":"unix:///run/user/1000/docker.sock"}}}`,
				".docker/config.json": `{"currentContext":"ignored"}`,
			},
			want: "unix:///run/user/1000/docker.sock",
		},
		{
			name:  "default context",
			files: map[string]string{".docker/config.json": `{"currentContext":"default"}`},
		},
		{
			name:  "no current context",
			files: map[string]string{".docker/config.json": `{"auths":{}}`},
		},
		{
			name: "no config file",
		},
		{
			name:  "broken config",
			files: map[string]string{".docker/config.json": `{"currentContext":`},
		},
		{
			name:  "context without metadata",
			files: map[string]string{".docker/config.json": `{"currentContext":"rootless"}`},
		},
		{
			name: "broken metadata",
			files: map[string]string{
				".docker/config.json": `{"currentContext":"rootless"}`,
				".docker/" + rootless: `not json`,
			},
		},
		{
			name:   "no home folder",
			noHome: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmp := t.TempDir()
			for name, content := range tt.files {
				path := filepath.Join(tmp, filepath.FromSlash(name))
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			getenv := func(key string) string {
				v := tt.env[key]
				if key == "DOCKER_CONFIG" && v != "" {
					v = filepath.Join(tmp, v)
				}
				return v
			}
			home := tmp
			if tt.noHome {
				home = ""
			}
			if got := contextHost(getenv, home); got != tt.want {
				t.Errorf("contextHost = %q, want %q", got, tt.want)
			}
		})
	}
}
