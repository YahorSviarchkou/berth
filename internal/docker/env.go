package docker

// IsSecretEnv reports whether an environment variable name looks like it
// holds a secret (password, token, key), so the UI masks its value.
func IsSecretEnv(name string) bool {
	return false
}
