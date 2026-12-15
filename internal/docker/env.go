package docker

import "strings"

// secretWords mark a variable as secret wherever they appear in its name.
var secretWords = []string{"PASSWORD", "PASSWD", "SECRET", "TOKEN"}

// IsSecretEnv reports whether an environment variable name looks like it
// holds a secret (password, token, key), so the UI masks its value.
//
// The match is case-insensitive: the name contains PASSWORD, PASSWD, SECRET
// or TOKEN, or one of its parts split on "_", "-" or "." is or ends with KEY
// (API_KEY, APIKEY, PRIVATE_KEY). The suffix rule also masks a few harmless
// names such as MONKEY_MODE; hiding a value by mistake costs one click, while
// showing a secret cannot be undone. KEYCLOAK_URL stays visible.
func IsSecretEnv(name string) bool {
	upper := strings.ToUpper(name)
	for _, w := range secretWords {
		if strings.Contains(upper, w) {
			return true
		}
	}
	parts := strings.FieldsFunc(upper, func(r rune) bool { return r == '_' || r == '-' || r == '.' })
	for _, p := range parts {
		if strings.HasSuffix(p, "KEY") {
			return true
		}
	}
	return false
}
