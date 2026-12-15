//go:build linux

package svcmgr

import (
	"strings"
	"testing"
)

func TestServiceExecStartUsesAutomaticPortWhenNoAddress(t *testing.T) {
	command := serviceExecStart("/usr/bin/mediapumpd", "/home/user/My Data", "", false)
	if strings.Contains(command, "--addr") {
		t.Errorf("automatic service command should not pin an address: %s", command)
	}
	if !strings.Contains(command, "--data-dir") || !strings.Contains(command, "--no-open") {
		t.Errorf("service command is missing required flags: %s", command)
	}
}

func TestServiceExecStartHonorsExplicitAddressAndFallback(t *testing.T) {
	command := serviceExecStart("/usr/bin/mediapumpd", "/data", "127.0.0.1:8787", true)
	for _, want := range []string{"--addr 127.0.0.1:8787", "--auto-port", "--no-open"} {
		if !strings.Contains(command, want) {
			t.Errorf("service command missing %q: %s", want, command)
		}
	}
}
