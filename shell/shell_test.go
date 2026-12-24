package shell

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/skiffos/skiff-core/config"
)

func TestBuildTargetCmdWrapsExecCommandsWithUserShell(t *testing.T) {
	s := NewShell(logrus.NewEntry(logrus.New()), "/home/core")
	cmd, err := s.buildTargetCmd(&config.ConfigUserShell{
		Shell: []string{"/bin/bash"},
	}, "scp -t ~/linux.iso", true)
	if err != nil {
		t.Fatal(err.Error())
	}

	expected := []string{"/bin/bash", "-c", "scp -t ~/linux.iso"}
	if !slices.Equal(cmd, expected) {
		t.Fatalf("expected %q, got %q", expected, cmd)
	}

	// Pass on a script that only a shell can parse, such as a here-document
	// with an apostrophe.
	script := "cat <<EOF\nit's\nEOF"
	cmd, err = s.buildTargetCmd(&config.ConfigUserShell{Shell: []string{"/bin/bash"}}, script, true)
	if err != nil {
		t.Fatal(err.Error())
	}
	if expected[2] = script; !slices.Equal(cmd, expected) {
		t.Fatalf("expected %q, got %q", expected, cmd)
	}
}

// TestBuildTargetCmdRunsSFTPWithUserShell runs the sftp subsystem through the
// user's shell and its arguments, and checks what reaches the sftp-server.
func TestBuildTargetCmdRunsSFTPWithUserShell(t *testing.T) {
	// Write an sftp-server that prints its arguments.
	dir := t.TempDir()
	server := filepath.Join(dir, "sftp-server")
	if err := os.WriteFile(server, []byte("#!/bin/sh\nprintf '[%s]' \"$GATE\" \"$@\"\n"), 0o700); err != nil {
		t.Fatal(err.Error())
	}

	// The configured shell is a program that sets GATE and then runs a shell.
	s := NewShell(logrus.NewEntry(logrus.New()), "/home/core")
	userShell := []string{"/usr/bin/env", "GATE=passed", "/bin/sh"}
	for input, want := range map[string]string{
		"/usr/libexec/sftp-server -e -l INFO": "[passed][-e][-l][INFO]",
		`internal-sftp -d "/home/a user's"`:   "[passed][-d][/home/a user's]",
		"sftp-server":                         "[passed]",
	} {
		cmd, err := s.buildTargetCmd(&config.ConfigUserShell{Shell: userShell}, input, true)
		if err != nil {
			t.Fatal(err.Error())
		}
		if len(cmd) != 5 || !slices.Equal(cmd[:3], userShell) || cmd[3] != "-c" {
			t.Fatalf("%s: expected the user's shell with -c, got %q", input, cmd)
		}
		if !strings.Contains(cmd[4], "/usr/lib/openssh/sftp-server") {
			t.Fatalf("%s: expected the shim to probe Debian's sftp-server path, got %q", input, cmd[4])
		}

		// Run it with the first path the shim probes replaced by the test's.
		script := strings.ReplaceAll(cmd[4], "/usr/lib/openssh/sftp-server", server)
		out, err := exec.Command(cmd[0], append(slices.Clone(cmd[1:4]), script)...).Output()
		if err != nil {
			t.Fatalf("%s: %v", input, err)
		}
		if string(out) != want {
			t.Errorf("%s: sftp-server received %q, want %q", input, out, want)
		}
	}

	// Without a configured shell, the default one runs it.
	cmd, err := s.buildTargetCmd(&config.ConfigUserShell{}, "internal-sftp", true)
	if err != nil {
		t.Fatal(err.Error())
	}
	if len(cmd) != 3 || cmd[0] != "/bin/sh" || cmd[1] != "-c" {
		t.Fatalf("expected the default shell with -c, got %q", cmd)
	}
}
