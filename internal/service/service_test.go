package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestUserServiceStatus(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name     string
		platform string
		output   string
		wantPID  int
	}{
		{name: "Should report the active systemd main PID", platform: linuxPlatform,
			output: "MainPID=42\nActiveState=active\n", wantPID: 42},
		{name: "Should refuse a systemd unit between restarts", platform: linuxPlatform,
			output: "MainPID=42\nActiveState=activating\n"},
		{name: "Should report the running LaunchAgent PID", platform: darwinPlatform,
			output: "gui/501/com.compozy.daemon = {\n\tpid = 42\n}\n", wantPID: 42},
		{name: "Should refuse a loaded LaunchAgent without a process", platform: darwinPlatform,
			output: "gui/501/com.compozy.daemon = {\n\tstate = waiting\n}\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			manager := Manager{operatorHome: t.TempDir(), platform: test.platform}
			manager.command = func(_ context.Context, program string, args ...string) (string, error) {
				if program == "loginctl" {
					return "Linger=yes", nil
				}
				if !slices.Contains(args, "show") && !slices.Contains(args, "print") {
					t.Fatalf("unexpected service query %s %v", program, args)
				}
				return test.output, nil
			}
			path := manager.unitPath()
			if test.platform == darwinPlatform {
				path = manager.plistPath()
			}
			if err := writeService(path, []byte("test service")); err != nil {
				t.Fatal(err)
			}
			status, err := manager.Status(t.Context())
			if err != nil || !status.Installed || status.MainPID != test.wantPID ||
				status.Running != (test.wantPID > 0) {
				t.Fatalf("service status = %+v, %v, want main PID %d", status, err, test.wantPID)
			}
		})
	}
}

func TestUserServiceIsolation(t *testing.T) {
	t.Parallel()
	for _, platform := range []string{linuxPlatform, darwinPlatform} {
		for _, problem := range []string{"malformed", "unreadable"} {
			t.Run("Should preserve a registration that is "+problem+" on "+platform, func(t *testing.T) {
				t.Parallel()
				manager := Manager{
					operatorHome: t.TempDir(), home: "/test/home", binary: "/bin/compozy", platform: platform,
					command: func(context.Context, string, ...string) (string, error) {
						t.Fatal("cannot manage a service without proof of its home")
						return "", nil
					},
				}
				path := manager.unitPath()
				if platform == darwinPlatform {
					path = manager.plistPath()
				}
				data := []byte("incomplete registration")
				if problem == "unreadable" {
					// A directory fails ReadFile even under a privileged test runner.
					if err := os.MkdirAll(path, 0o700); err != nil {
						t.Fatal(err)
					}
				} else if err := writeService(path, data); err != nil {
					t.Fatal(err)
				}
				for _, action := range []func(context.Context) (Result, error){manager.Install, manager.Uninstall} {
					if _, err := action(t.Context()); err == nil {
						t.Fatal("managed an unverified service registration")
					}
					if problem == "unreadable" {
						if info, err := os.Stat(path); err != nil || !info.IsDir() {
							t.Fatalf("the unreadable registration changed: %v", err)
						}
					} else if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, data) {
						t.Fatalf("the incomplete registration changed: %q, %v", got, err)
					}
				}
			})
		}

		t.Run("Should keep the registered home for "+platform, func(t *testing.T) {
			t.Parallel()
			manager := Manager{
				operatorHome: t.TempDir(),
				home:         "/test/first",
				binary:       "/bin/compozy",
				platform:     platform,
				command: func(context.Context, string, ...string) (string, error) {
					t.Fatal("unexpected service command")
					return "", nil
				},
			}
			path, data := manager.unitPath(), []byte(manager.unit())
			if platform == darwinPlatform {
				var err error
				path = manager.plistPath()
				data, err = manager.plist()
				if err != nil {
					t.Fatal(err)
				}
			}
			if err := writeService(path, data); err != nil {
				t.Fatal(err)
			}
			manager.home = "/test/second"
			for _, action := range []func(context.Context) (Result, error){manager.Install, manager.Uninstall} {
				if _, err := action(t.Context()); err == nil || !strings.Contains(err.Error(), "COMPOZY_HOME") {
					t.Fatalf("foreign home error = %v", err)
				}
				got, err := os.ReadFile(path)
				if err != nil || !bytes.Equal(got, data) {
					t.Fatalf("registration changed, got %q, %v", got, err)
				}
			}
		})
	}
}

func TestUserServiceInstall(t *testing.T) {
	t.Parallel()
	t.Run("Should replace an installed systemd unit with conflict handling", func(t *testing.T) {
		t.Parallel()
		manager := Manager{
			operatorHome: t.TempDir(),
			home:         "/test home",
			binary:       "/bin/compozy",
			platform:     linuxPlatform,
		}
		if err := writeService(
			manager.unitPath(),
			[]byte("ExecStart=/bin/old\nEnvironment="+systemdQuote("COMPOZY_HOME="+manager.home)+"\n"),
		); err != nil {
			t.Fatal(err)
		}
		var commands []string
		manager.command = func(_ context.Context, program string, args ...string) (string, error) {
			if program == "systemctl" {
				commands = append(commands, args[1])
			}
			switch {
			case slices.Contains(args, "--property=UnitFileState"):
				return "enabled\n", nil
			case slices.Contains(args, "--property=MainPID,ActiveState"):
				return "MainPID=0\nActiveState=inactive\n", nil
			}
			return "", nil
		}
		status, err := manager.Install(t.Context())
		if err != nil || !status.Installed || status.Running {
			t.Fatalf("service install status = %+v, %v, want installed and stopped", status, err)
		}
		want := []string{"show", "show-environment", "daemon-reload", "enable", "restart", "show"}
		if !slices.Equal(commands, want) {
			t.Fatalf("systemd install commands = %v, want %v", commands, want)
		}
		unit, err := os.ReadFile(manager.unitPath())
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(unit), "daemon start --foreground --internal-service\n") ||
			!strings.Contains(string(unit), "Restart=on-failure\n") {
			t.Fatalf("systemd unit does not stop restarting on a clean exit: %s", unit)
		}
		registration, err := manager.Registration(t.Context())
		if err != nil || !registration.OwnsHome || !registration.Enabled || !registration.UsesBinary {
			t.Fatalf("service registration for its home = %+v, %v", registration, err)
		}
		manager.home = "/another home"
		registration, err = manager.Registration(t.Context())
		if err != nil || registration.OwnsHome || registration.Enabled {
			t.Fatalf("service registration for another home = %+v, %v", registration, err)
		}
	})

	t.Run("Should configure launchd to stop restarting after a clean exit", func(t *testing.T) {
		t.Parallel()
		manager := Manager{
			operatorHome: t.TempDir(),
			home:         "/test & home",
			binary:       "/bin/compozy",
			platform:     darwinPlatform,
		}
		data, err := manager.plist()
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			"<key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict>",
			"<string>--internal-service</string>",
			"<key>ExitTimeOut</key><integer>90</integer>",
		} {
			if !strings.Contains(string(data), want) {
				t.Fatalf("LaunchAgent missing %q: %s", want, data)
			}
		}
		if err := writeService(manager.plistPath(), data); err != nil {
			t.Fatal(err)
		}
		manager.command = func(_ context.Context, program string, args ...string) (string, error) {
			if program != "launchctl" || args[0] != "print-disabled" {
				t.Fatalf("unexpected service query %s %v", program, args)
			}
			return "\"com.compozy.daemon\" => enabled\n", nil
		}
		registration, err := manager.Registration(t.Context())
		if err != nil || !registration.Enabled || !registration.UsesBinary {
			t.Fatalf("LaunchAgent registration = %+v, %v", registration, err)
		}
		if err := writeService(manager.plistPath(), []byte("bplist00")); err != nil {
			t.Fatal(err)
		}
		manager.command = func(_ context.Context, program string, _ ...string) (string, error) {
			if program == "/usr/bin/plutil" {
				return string(data), nil
			}
			return "", nil
		}
		registration, err = manager.Registration(t.Context())
		if err != nil || !registration.Enabled || !registration.UsesBinary {
			t.Fatalf("binary LaunchAgent registration = %+v, %v", registration, err)
		}
	})

	t.Run("Should wait for the previous LaunchAgent process before starting another", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		manager := Manager{platform: darwinPlatform, operatorHome: t.TempDir()}
		manager.command = func(_ context.Context, program string, args ...string) (string, error) {
			switch args[0] {
			case "print":
				return fmt.Sprintf("\tpid = %d\n", os.Getpid()), nil
			case "bootout":
				cancel()
			case "enable":
			default:
				t.Fatalf("unexpected command before the previous process exits: %s %v", program, args)
			}
			return "", nil
		}
		_, err := manager.Install(ctx)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("LaunchAgent restart = %v, want canceled exit wait", err)
		}
	})

	t.Run("Should identify the desktop runtime through a registered symlink", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("systemd and launchd run on Unix")
		}
		for _, platform := range []string{linuxPlatform, darwinPlatform} {
			t.Run(platform, func(t *testing.T) {
				t.Parallel()
				dir := t.TempDir()
				target := filepath.Join(dir, "desktop-compozy")
				link := filepath.Join(dir, "CLI %$ link")
				if err := os.WriteFile(target, nil, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(filepath.Base(target), link); err != nil {
					t.Fatal(err)
				}
				manager := Manager{
					operatorHome: dir, home: filepath.Join(dir, "home"), binary: link, platform: platform,
					command: func(_ context.Context, program string, _ ...string) (string, error) {
						if program == "systemctl" {
							return "enabled\n", nil
						}
						return "", nil
					},
				}
				if platform == linuxPlatform {
					if err := writeService(manager.unitPath(), []byte(manager.unit())); err != nil {
						t.Fatal(err)
					}
				} else {
					data, err := manager.plist()
					if err != nil {
						t.Fatal(err)
					}
					if err := writeService(manager.plistPath(), data); err != nil {
						t.Fatal(err)
					}
				}
				manager.binary = target
				registration, err := manager.Registration(t.Context())
				if err != nil || !registration.Enabled || !registration.UsesBinary {
					t.Fatalf("registration via symlink = %+v, %v, want desktop runtime", registration, err)
				}
			})
		}
	})
}

func TestUserServiceStop(t *testing.T) {
	t.Parallel()

	t.Run("Should queue the systemd stop without waiting for the daemon to drain", func(t *testing.T) {
		t.Parallel()
		var got []string
		manager := Manager{platform: linuxPlatform, operatorHome: t.TempDir()}
		manager.command = func(_ context.Context, program string, args ...string) (string, error) {
			got = append([]string{program}, args...)
			return "", nil
		}
		if err := manager.Stop(t.Context()); err != nil {
			t.Fatal(err)
		}
		if want := []string{"systemctl", "--user", "--no-block", "stop", unitName}; !slices.Equal(got, want) {
			t.Fatalf("systemd stop = %v, want %v", got, want)
		}
	})

	// Invariant: launchd starts a loaded job again on each exit, so a stop must unload the job.
	t.Run("Should unload the LaunchAgent and accept a removal in progress", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("launchd runs on Unix")
		}
		inProgress := exec.CommandContext(t.Context(), "/bin/sh", "-c", "exit 36").Run()
		if _, ok := errors.AsType[*exec.ExitError](inProgress); !ok {
			t.Fatalf("exit fixture = %v, want an exit code", inProgress)
		}
		for name, result := range map[string]error{"Should unload": nil, "Should accept progress": inProgress} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				unloaded := false
				manager := Manager{platform: darwinPlatform, operatorHome: t.TempDir()}
				manager.command = func(_ context.Context, program string, args ...string) (string, error) {
					switch args[0] {
					case "print":
						return fmt.Sprintf("\tpid = %d\n", os.Getpid()), nil
					case "print-disabled":
						return "", nil
					case "bootout":
						unloaded = true
						return "", result
					default:
						t.Errorf("unexpected command during a stop: %s %v", program, args)
						return "", nil
					}
				}
				if err := manager.Stop(t.Context()); err != nil || !unloaded {
					t.Fatalf("Stop() = %v, unloaded = %t; want an unloaded job", err, unloaded)
				}
				if err := writeService(manager.plistPath(), []byte("<plist/>")); err != nil {
					t.Fatal(err)
				}
				if _, err := manager.Uninstall(t.Context()); err != nil {
					t.Fatalf("Uninstall() = %v, want the LaunchAgent removed", err)
				}
				if _, err := os.Stat(manager.plistPath()); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("LaunchAgent file after Uninstall() = %v, want no file", err)
				}
			})
		}
	})

	t.Run("Should report a LaunchAgent that launchd keeps", func(t *testing.T) {
		t.Parallel()
		refused := errors.New("launchd refused the removal")
		manager := Manager{platform: darwinPlatform, operatorHome: t.TempDir()}
		manager.command = func(_ context.Context, _ string, args ...string) (string, error) {
			if args[0] == "bootout" {
				return "", refused
			}
			return "\tpid = 42\n", nil
		}
		if err := manager.Stop(t.Context()); !errors.Is(err, refused) {
			t.Fatalf("Stop() = %v, want the launchd refusal", err)
		}
	})
}

func TestSystemdSystemRestart(t *testing.T) {
	t.Parallel()
	t.Run("Should let the owner restart a system daemon without a privileged command", func(t *testing.T) {
		t.Parallel()
		if !inSystemdSystemUnit("0::/system.slice/compozy.service\n") ||
			inSystemdSystemUnit("0::/user.slice/app.slice/compozy.service\n") {
			t.Fatal("wrong system unit match")
		}
		const output = "Restart=on-failure\nMainPID=123\n"
		owner, err := systemdSystemSupervisor(output, "123")
		if err != nil || owner != systemManager ||
			!errors.Is(owner.RestartAfterShutdown(t.Context()), ErrRestartSystemUnit) {
			t.Fatalf("restart owner = %q, %v", owner, err)
		}
		if got, err := systemdSystemSupervisor(output, "124"); got != "" || err != nil {
			t.Fatalf("child supervisor = %q, %v", got, err)
		}
		if _, err := systemdSystemSupervisor("MainPID=123\nRestart=no\n", "123"); err == nil {
			t.Fatal("accepted unit without restart policy")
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

// The child process of this test runs the same test function with the output path in its environment.
func TestCaptureOutput(t *testing.T) {
	const pathKey = "COMPOZY_TEST_SERVICE_OUTPUT"
	if path := os.Getenv(pathKey); path != "" {
		if err := CaptureOutput(path); err != nil {
			t.Fatal(err)
		}
		panic("service crash")
	}
	t.Run("Should keep the crash trace that launchd discards", func(t *testing.T) {
		if runtime.GOOS != darwinPlatform {
			t.Skip("only launchd discards the output of the service")
		}
		executable, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "logs", "output.log")
		// Like launchd, a command without output files writes to the null device.
		child := exec.CommandContext(t.Context(), executable, "-test.run=^TestCaptureOutput$")
		child.Env = append(os.Environ(), pathKey+"="+path)
		err = child.Run()
		if _, crashed := errors.AsType[*exec.ExitError](err); !crashed {
			t.Fatalf("child error = %v, want a crash", err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), "panic: service crash") {
			t.Fatalf("service output = %q, want the crash trace", data)
		}
	})
}

func TestLaunchdSupervisor(t *testing.T) {
	t.Parallel()
	queryFailure := errors.New("launchd is unavailable")
	for _, test := range []struct {
		name        string
		pid         string
		serviceName string
		queryErr    error
		want        Supervisor
		wantErr     error
	}{
		{name: "Should match the running LaunchAgent", pid: "42", want: macManager},
		{name: "Should reject a different PID despite an inherited service name", pid: "148", serviceName: launchLabel},
		{name: "Should permit a standalone restart when the query fails", pid: "148", queryErr: queryFailure},
		{name: "Should report a query failure for a LaunchAgent", pid: "42", serviceName: launchLabel, queryErr: queryFailure, wantErr: queryFailure},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			output := "PID\tStatus\tLabel\n148\t0\tcom.example.other\n42\t0\tcom.compozy.daemon\n"
			got, err := launchdSupervisor(output, test.pid, test.serviceName, test.queryErr)
			if got != test.want || !errors.Is(err, test.wantErr) {
				t.Fatalf("launchdSupervisor(%q) = %q, %v, want %q, %v", test.pid, got, err, test.want, test.wantErr)
			}
		})
	}
}
