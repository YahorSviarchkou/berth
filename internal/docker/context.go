package docker

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
)

// contextHost returns the Engine endpoint of the current Docker context, as
// `docker context use` sets it, or "" when Berth should use client.FromEnv
// alone: DOCKER_HOST is set, no context or the default one is current, or
// any file is missing or does not parse. getenv reads the environment and
// home is the user's home folder.
//
// client.FromEnv ignores contexts, so a rootless Engine chosen with
// `docker context use rootless` would otherwise be missed.
func contextHost(getenv func(string) string, home string) string {
	if getenv("DOCKER_HOST") != "" {
		return ""
	}
	dir := getenv("DOCKER_CONFIG")
	if dir == "" {
		if home == "" {
			return ""
		}
		dir = filepath.Join(home, ".docker")
	}
	var cfg struct {
		CurrentContext string `json:"currentContext"`
	}
	if !readJSON(filepath.Join(dir, "config.json"), &cfg) || cfg.CurrentContext == "" || cfg.CurrentContext == "default" {
		return ""
	}
	// The docker CLI stores a context's metadata under the SHA-256 of its
	// name.
	sum := sha256.Sum256([]byte(cfg.CurrentContext))
	var meta struct {
		Endpoints struct {
			Docker struct {
				Host string `json:"Host"`
			} `json:"docker"`
		} `json:"Endpoints"`
	}
	if !readJSON(filepath.Join(dir, "contexts", "meta", hex.EncodeToString(sum[:]), "meta.json"), &meta) {
		return ""
	}
	return meta.Endpoints.Docker.Host
}

func readJSON(path string, v any) bool {
	data, err := os.ReadFile(path)
	return err == nil && json.Unmarshal(data, v) == nil
}
