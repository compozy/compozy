package service

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDetectSupervisor(t *testing.T) {
	t.Run("Should report a manager query error", func(t *testing.T) {
		if runtime.GOOS != darwinPlatform {
			t.Skip("requires the launchd query path")
		}
		t.Setenv("PATH", t.TempDir())
		supervisor, err := DetectSupervisor(t.Context(), os.Getpid())
		if supervisor != "" || !errors.Is(err, exec.ErrNotFound) {
			t.Fatalf("DetectSupervisor() = %q, %v, want a manager query error", supervisor, err)
		}
	})
}

func TestInSystemdUserUnit(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		cgroups string
		want    bool
	}{
		{
			name:    "Should identify the user service",
			cgroups: "0::/user.slice/user-1000.slice/user@1000.service/app.slice/compozy.service\n",
			want:    true,
		},
		{
			name:    "Should identify the user service on legacy systemd",
			cgroups: "2:cpu:/\n1:name=systemd:/user.slice/user-1000.slice/user@1000.service/compozy.service\n",
			want:    true,
		},
		{
			name:    "Should reject the system service with the same unit name",
			cgroups: "0::/system.slice/compozy.service\n",
		},
		{
			name:    "Should reject another service of the same user",
			cgroups: "0::/user.slice/user-1000.slice/user@1000.service/app.slice/terminal.service\n",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if got := inSystemdUserUnit(test.cgroups, 1000); got != test.want {
				t.Fatalf("inSystemdUserUnit(%q) = %t, want %t", test.cgroups, got, test.want)
			}
		})
	}
}

func TestWriteService(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("systemd and launchd require Unix file modes")
	}
	for _, test := range []struct {
		name string
		file string
		mode os.FileMode
	}{
		{name: "Should replace a regular systemd unit", file: unitName, mode: 0o664},
		{name: "Should replace a read-only LaunchAgent", file: launchLabel + ".plist", mode: 0o444},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), test.file)
			if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(path, test.mode); err != nil {
				t.Fatal(err)
			}
			if err := writeService(path, []byte("generated")); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			if err != nil || string(data) != "generated" {
				t.Fatalf("service contents = %q, error = %v", data, err)
			}
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm() != 0o600 {
				t.Fatalf("service mode = %o, want 0600", info.Mode().Perm())
			}
		})
	}
	t.Run("Should identify the file when replacement fails", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), unitName)
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := writeService(path, []byte("generated")); err == nil || !strings.Contains(err.Error(), path) {
			t.Fatalf("writeService() error = %v, want error naming %q", err, path)
		}
	})
}

func TestLaunchdOwnsPID(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name string
		pid  string
		want bool
	}{
		{name: "Should match the running LaunchAgent", pid: "42", want: true},
		{name: "Should reject a different job", pid: "148"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			output := "PID\tStatus\tLabel\n148\t0\tcom.example.other\n42\t0\tcom.compozy.daemon\n"
			if got := launchdOwnsPID(output, test.pid); got != test.want {
				t.Fatalf("launchdOwnsPID(%q) = %t, want %t", test.pid, got, test.want)
			}
		})
	}
}
