package docker

import (
	"context"
	"errors"
	"testing"

	"github.com/moby/moby/api/types/system"
	"github.com/moby/moby/client"
)

// fakeAPI embeds API so each test overrides only the calls it needs; any
// other call panics on the nil interface.
type fakeAPI struct {
	API
	version    client.ServerVersionResult
	versionErr error
	info       client.SystemInfoResult
	infoErr    error
	host       string
}

func (f *fakeAPI) ServerVersion(context.Context, client.ServerVersionOptions) (client.ServerVersionResult, error) {
	return f.version, f.versionErr
}

func (f *fakeAPI) Info(context.Context, client.InfoOptions) (client.SystemInfoResult, error) {
	return f.info, f.infoErr
}

func (f *fakeAPI) DaemonHost() string { return f.host }

func TestServiceEngine(t *testing.T) {
	errDown := errors.New("daemon down")
	tests := []struct {
		name    string
		api     *fakeAPI
		want    Engine
		wantErr error
	}{
		{
			name: "version, platform, host and storage driver",
			api: &fakeAPI{
				version: client.ServerVersionResult{Version: "29.8.2", APIVersion: "1.52", Os: "linux", Arch: "amd64"},
				info:    client.SystemInfoResult{Info: system.Info{Driver: "overlayfs"}},
				host:    "unix:///var/run/docker.sock",
			},
			want: Engine{Version: "29.8.2", APIVersion: "1.52", OS: "linux", Arch: "amd64", Host: "unix:///var/run/docker.sock", StorageDriver: "overlayfs"},
		},
		{
			name:    "version fails",
			api:     &fakeAPI{versionErr: errDown},
			wantErr: errDown,
		},
		{
			name:    "info fails",
			api:     &fakeAPI{infoErr: errDown},
			wantErr: errDown,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NewService(tt.api).Engine(context.Background())
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}
