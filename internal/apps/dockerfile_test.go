package apps

import (
	"reflect"
	"testing"
)

func tcp(p string) Port { return Port{Host: p, Container: p, Protocol: "tcp"} }
func udp(p string) Port { return Port{Host: p, Container: p, Protocol: "udp"} }

func TestParseDockerfile(t *testing.T) {
	tests := []struct {
		name   string
		src    string
		stages []Stage
		args   []string
	}{
		{
			name:   "single stage",
			src:    "FROM nginx:alpine\nEXPOSE 80\n",
			stages: []Stage{{Expose: []Port{tcp("80")}}},
			args:   []string{},
		},
		{
			name: "ranges, protocols and several values",
			src:  "FROM alpine\nexpose 8000-8002 53/udp 443/TCP\nEXPOSE 80/sctp 99999 abc\n",
			stages: []Stage{{Expose: []Port{
				tcp("8000-8002"), udp("53"), tcp("443"),
			}}},
			args: []string{},
		},
		{
			name: "named stages inherit from each other",
			src: "FROM golang:1.26 AS build\nEXPOSE 6060\n" +
				"FROM --platform=$BUILDPLATFORM alpine as Runtime\nEXPOSE 8080\n" +
				"FROM runtime AS dev\nEXPOSE 2345\n",
			stages: []Stage{
				{Name: "build", Expose: []Port{tcp("6060")}},
				{Name: "runtime", Expose: []Port{tcp("8080")}},
				{Name: "dev", Expose: []Port{tcp("8080"), tcp("2345")}},
			},
			args: []string{},
		},
		{
			name: "args and variables",
			src: "ARG BASE=alpine\nARG PORT=3000\nFROM $BASE\nARG PORT\nARG DEBUG_PORT=9229 EXTRA\n" +
				"ENV HTTP=8080 OTHER=\"a b\"\nEXPOSE $PORT ${HTTP} ${DEBUG_PORT}/tcp $UNSET ${MISSING:-7000}\n",
			stages: []Stage{{Expose: []Port{tcp("3000"), tcp("8080"), tcp("9229"), tcp("7000")}}},
			args:   []string{"BASE", "PORT", "DEBUG_PORT", "EXTRA"},
		},
		{
			name: "continuations, comments and heredocs",
			src: "# syntax=docker/dockerfile:1\nFROM alpine\n" +
				"RUN echo a \\\n  # a comment inside\n  && echo b\n" +
				"RUN <<EOF\nEXPOSE 1111\nFROM evil\nEOF\n" +
				"EXPOSE 80 \\\n 81\n",
			stages: []Stage{{Expose: []Port{tcp("80"), tcp("81")}}},
			args:   []string{},
		},
		{
			name: "several heredocs close in order",
			src: "FROM alpine\n" +
				"COPY <<a.txt <<\"b.txt\" /dst/\nEXPOSE 1111\na.txt\nEXPOSE 2222\nb.txt\n" +
				"RUN <<-'EOT' sh\n\tFROM evil\n\tEOT\n" +
				"EXPOSE 80\n",
			stages: []Stage{{Expose: []Port{tcp("80")}}},
			args:   []string{},
		},
		{
			name: "a shift is no heredoc",
			src: "FROM alpine\n" +
				"RUN echo $((a<<b))\nEXPOSE 80\n" +
				"ENV X=<<EOF\nEXPOSE 81\n",
			stages: []Stage{{Expose: []Port{tcp("80"), tcp("81")}}},
			args:   []string{},
		},
		{
			name:   "backtick escape",
			src:    "# escape=`\nFROM mcr.microsoft.com/windows\nEXPOSE 80 `\n  81\n",
			stages: []Stage{{Expose: []Port{tcp("80"), tcp("81")}}},
			args:   []string{},
		},
		{
			name:   "nothing before FROM is exposed",
			src:    "EXPOSE 80\n",
			stages: []Stage{},
			args:   []string{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ParseDockerfile([]byte(tt.src))
			if !reflect.DeepEqual(got.Stages, tt.stages) {
				t.Errorf("stages = %+v, want %+v", got.Stages, tt.stages)
			}
			if !reflect.DeepEqual(got.Args, tt.args) {
				t.Errorf("args = %v, want %v", got.Args, tt.args)
			}
		})
	}
}

func TestDockerfileTarget(t *testing.T) {
	d := ParseDockerfile([]byte("FROM a AS build\nEXPOSE 1\nFROM b AS final\nEXPOSE 2\n"))
	if st, ok := d.Target(""); !ok || st.Name != "final" {
		t.Errorf("Target(\"\") = %+v, %v; want final", st, ok)
	}
	if st, ok := d.Target("Build"); !ok || st.Name != "build" {
		t.Errorf("Target(Build) = %+v, %v; want build", st, ok)
	}
	if _, ok := d.Target("nope"); ok {
		t.Error("Target(nope) found a stage")
	}
	if _, ok := (Dockerfile{}).Target(""); ok {
		t.Error("Target of an empty Dockerfile found a stage")
	}
}

func TestDockerfileNames(t *testing.T) {
	for name, want := range map[string]bool{
		"Dockerfile":       true,
		"dockerfile":       true,
		"Dockerfile.dev":   true,
		"api.Dockerfile":   true,
		"compose.yaml":     false,
		"Dockerfiles":      false,
		"my-dockerfile.md": false,
	} {
		if got := IsDockerfileName(name); got != want {
			t.Errorf("IsDockerfileName(%q) = %v, want %v", name, got, want)
		}
	}
	for src, want := range map[string]bool{
		"# c\nFROM alpine\n":         true,
		"ARG X=1\nFROM alpine\n":     true,
		"services:\n  a: {}\n":       false,
		"":                           false,
		"RUN echo\nFROM alpine\n":    false,
		"ARG X\nARG Y\nFROM scratch": true,
	} {
		if got := LooksLikeDockerfile([]byte(src)); got != want {
			t.Errorf("LooksLikeDockerfile(%q) = %v, want %v", src, got, want)
		}
	}
}
