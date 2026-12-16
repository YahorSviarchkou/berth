package main

import (
	"reflect"
	"testing"
)

func TestCheckShell(t *testing.T) {
	for _, shell := range []string{"sh", "bash", "ash"} {
		if err := checkShell(shell); err != nil {
			t.Errorf("checkShell(%q) = %v", shell, err)
		}
	}
	for _, shell := range []string{"", "zsh", "sh -c reboot", "/bin/sh", "bash;rm"} {
		if err := checkShell(shell); err == nil {
			t.Errorf("checkShell(%q) allowed", shell)
		}
	}
}

func TestExecCommand(t *testing.T) {
	got := execCommand("unix:///run/user/1000/docker.sock", "0123abcd", "bash")
	want := []string{"docker", "-H", "unix:///run/user/1000/docker.sock", "exec", "-it", "0123abcd", "bash"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("execCommand = %q, want %q", got, want)
	}
}
