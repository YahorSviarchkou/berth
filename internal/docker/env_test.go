package docker

import "testing"

func TestIsSecretEnv(t *testing.T) {
	tests := []struct {
		name string
		want bool
	}{
		{"DB_PASSWORD", true},
		{"db_password", true},
		{"MYSQL_ROOT_PASSWD", true},
		{"CLIENT_SECRET", true},
		{"SECRETS_DIR", true},
		{"API_TOKEN", true},
		{"GITHUB_TOKEN", true},
		{"tokenizer", true},
		{"API_KEY", true},
		{"APIKEY", true},
		{"PRIVATE_KEY", true},
		{"aws-secret-key", true},
		{"app.key", true},
		{"KEY", true},
		{"SSH_KEY_PATH", true},
		{"MONKEY_MODE", true}, // KEY suffix of a part; accepted false positive
		{"KEYCLOAK_URL", false},
		{"KEYBOARD", false},
		{"PATH", false},
		{"APP_MODE", false},
		{"HOME", false},
		{"KEYS", false},
		{"", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsSecretEnv(tt.name); got != tt.want {
				t.Errorf("IsSecretEnv(%q) = %v, want %v", tt.name, got, tt.want)
			}
		})
	}
}
