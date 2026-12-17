package main

import (
	"errors"
	"fmt"
	"testing"

	"github.com/YahorSviarchkou/berth/internal/apps"
	"github.com/YahorSviarchkou/berth/internal/scenarios"
)

func TestMarshalError(t *testing.T) {
	tests := []struct {
		err  error
		want string
	}{
		{fmt.Errorf("%w: /src/.env: change or remove it", apps.ErrEnvFileMissing), `{"code":"env-file-missing"}`},
		{fmt.Errorf("%w: web-app is not there", scenarios.ErrNotBuilt), `{"code":"not-built"}`},
		{errors.New("env file not found"), ""},
	}
	for _, tt := range tests {
		if got := string(marshalError(tt.err)); got != tt.want {
			t.Errorf("marshalError(%v) = %s, want %s", tt.err, got, tt.want)
		}
	}
}
