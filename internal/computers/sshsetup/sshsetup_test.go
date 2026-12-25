package sshsetup

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/compozy/compozy/internal/account"
	"github.com/compozy/compozy/internal/cloudclient"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/service"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil/remotetest"
)

const testVersion = "0.8.0"
const testArchive = "compozy_linux_x86_64.tar.gz"
const testAccountID = "acc_ssh"
const testComputerID = "cmp_ssh"

var testTarget = target{Alias: "devbox", Host: "10.0.0.42", User: "pedro", Port: 22}
var testRequest = Request{Host: "devbox"}

func TestSSHSetupReleaseAndArguments(t *testing.T) {
	t.Parallel()
	t.Run("Should wait for the SSH forward even when the local port accepts connections", func(t *testing.T) {
		t.Parallel()
		// RC-08. An unrelated listener is no evidence that OpenSSH bound its forward.
		port, err := new(net.ListenConfig).Listen(t.Context(), "tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := port.Close(); err != nil {
				t.Error(err)
			}
		})
		connection := &sshProcess{ready: make(chan struct{}), done: make(chan struct{})}
		ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
		defer cancel()
		if err := connection.awaitReady(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("unconfirmed forward at %s was accepted: %v", port.Addr(), err)
		}
		close(connection.ready)
		if err := connection.awaitReady(t.Context()); err != nil {
			t.Fatalf("confirmed forward was refused: %v", err)
		}
	})
	t.Run("Should not count the time of an answer in the budget of a command", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			limit := limitCommand(t.Context(), commandBudget)
			defer limit.stop()
			answer := limit.prompts(func(ctx context.Context, _ string, _ func(string) error) error {
				<-time.After(promptBudget - time.Second)
				return ctx.Err()
			})
			if err := answer(limit.ctx, "password", nil); err != nil {
				t.Fatalf("answer inside its own limit = %v", err)
			}
			<-time.After(commandBudget - time.Second)
			if err := limit.ctx.Err(); err != nil {
				t.Fatalf("command inside the budget after the answer = %v", err)
			}
			<-limit.ctx.Done()
			if cause := context.Cause(limit.ctx); !errors.Is(cause, context.DeadlineExceeded) {
				t.Fatalf("end of the budget = %v, want %v", cause, context.DeadlineExceeded)
			}
		})
	})
	t.Run("Should pin every command and disable SSH connection sharing (UT-040)", func(t *testing.T) {
		t.Parallel()
		// Safety Invariant 19.
		pins := filepath.Join(t.TempDir(), "ssh", "known_hosts")
		for _, args := range [][]string{
			commandArgs(testTarget, pins, "uname -sm"),
			forwardArgs(testTarget, pins, "127.0.0.1:40000", "127.0.0.1:47823", true),
		} {
			for _, want := range []string{
				"RemoteCommand=none", "RequestTTY=no", "ConnectTimeout=10", "StrictHostKeyChecking=yes",
				"UserKnownHostsFile=" + pins, "GlobalKnownHostsFile=none", "ControlMaster=no", "ControlPath=none",
				"ControlPersist=no",
			} {
				if !slices.Contains(args, want) {
					t.Fatalf("SSH arguments %v do not include %s", args, want)
				}
			}
		}
	})

	t.Run("Should install the named release with the controller digest (UT-041)", func(t *testing.T) {
		t.Parallel()
		manifest := releaseManifest{dir: t.TempDir(), url: releaseOrigin + "/v" + testVersion, version: testVersion}
		sum := strings.Repeat("ab12", 16)
		if err := os.WriteFile(filepath.Join(manifest.dir, checksumsName),
			[]byte(sum+"  "+testArchive+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		command, err := manifest.installCommand("linux_x86_64")
		if err != nil || !strings.Contains(command, releaseOrigin+"/v0.8.0/"+testArchive) ||
			!strings.Contains(command, sum) {
			t.Fatalf("remote install command = %q, %v", command, err)
		}
		if strings.Contains(installScript, checksumsName) || !strings.Contains(installScript, "$versions/$version") ||
			!strings.Contains(
				installScript,
				"runtime/versions",
			) || !strings.Contains(installScript, "$1\" = \"$digest") {
			t.Fatal("the installer must use the supplied digest and version directory")
		}
	})

	for _, tc := range []struct{ uname, platform, label string }{
		{"Linux aarch64", "linux_arm64", "Should detect Linux arm64 (UT-042)"},
		{"Darwin x86_64", "darwin_x86_64", "Should detect macOS x86_64 (UT-042)"},
		{"FreeBSD amd64", "", "Should refuse unsupported platforms (UT-045)"},
	} {
		t.Run(tc.label, func(t *testing.T) {
			t.Parallel()
			got, err := parseUname(tc.uname)
			if got != tc.platform || (tc.platform == "" && !errors.Is(err, errPlatform)) ||
				(tc.platform != "" && err != nil) {
				t.Fatalf("platform for %s = %q, %v", tc.uname, got, err)
			}
		})
	}

	t.Run("Should report a failed download with its safe last line (UT-046)", func(t *testing.T) {
		t.Parallel()
		err := describeFailure(installFailure(testTarget, commandResult{
			code: 22, stderr: []byte("previous line\ncurl: (22) 404\n"),
		}, errors.New("exit 22")))
		if err.Code != "ssh_install_download_failed" || err.Details["last_line"] != "curl: (22) 404" {
			t.Fatalf("download failure = %+v", err)
		}
	})

	t.Run("Should install after a killed install and stop while another install runs", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("the installer runs on Linux and macOS")
		}
		home, tools := t.TempDir(), t.TempDir()
		payload := []byte("#!/bin/sh\nexit 0\n")
		var archive bytes.Buffer
		zipper := gzip.NewWriter(&archive)
		files := tar.NewWriter(zipper)
		err := files.WriteHeader(&tar.Header{Name: "compozy", Mode: 0o755, Size: int64(len(payload))})
		if err == nil {
			_, err = files.Write(payload)
		}
		if err := errors.Join(err, files.Close(), zipper.Close()); err != nil {
			t.Fatal(err)
		}
		source := filepath.Join(tools, testArchive)
		for path, data := range map[string][]byte{
			source: archive.Bytes(),
			// The tools replace the network and the wait between two attempts.
			filepath.Join(tools, "curl"):  []byte("#!/bin/sh\ncp '" + source + "' \"$5\"\n"),
			filepath.Join(tools, "sleep"): []byte("#!/bin/sh\nexit 0\n"),
		} {
			if err := os.WriteFile(path, data, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		lock := filepath.Join(home, ".compozy", "runtime", ".ssh-setup-lock")
		if err := os.MkdirAll(lock, 0o700); err != nil {
			t.Fatal(err)
		}
		install := func() error {
			cmd := exec.CommandContext(t.Context(), "/bin/sh", "-s", "--",
				"https://example.test/"+testArchive, testVersion, fmt.Sprintf("%x", sha256.Sum256(archive.Bytes())))
			cmd.Env = []string{"HOME=" + home, "PATH=" + tools + ":/usr/bin:/bin:/usr/sbin:/sbin"}
			cmd.Stdin = strings.NewReader(installScript)
			var output bytes.Buffer
			cmd.Stderr = &output
			err := cmd.Run()
			code := -1
			if cmd.ProcessState != nil {
				code = cmd.ProcessState.ExitCode()
			}
			return installFailure(testTarget, commandResult{code: code, stderr: output.Bytes()}, err)
		}
		if err := install(); !errors.Is(err, errInstallBusy) {
			t.Fatalf("install beside a running install = %v, want %v", err, errInstallBusy)
		}
		killed := time.Now().Add(-20 * time.Minute)
		if err := os.Chtimes(lock, killed, killed); err != nil {
			t.Fatal(err)
		}
		if err := install(); err != nil {
			t.Fatalf("install after a killed install: %v", err)
		}
		installed, err := os.ReadFile(filepath.Join(home, ".compozy", "bin", "compozy"))
		if err != nil || !bytes.Equal(installed, payload) {
			t.Fatalf("installed program = %q, %v", installed, err)
		}
		if _, err := os.Stat(lock); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("install lock after the install = %v, want none", err)
		}
	})

	t.Run("Should refuse the wrong signing identity and a missing archive digest (UT-053)", func(t *testing.T) {
		t.Parallel()
		// Safety Invariant 19.
		fixture := remotetest.StartRelease(t, "another-platform.tar.gz", testVersion, []byte("archive"))
		source := releaseSource{fixture.Server.URL, fixture.Server.Client(), fixture.Verifier}
		fixture.BadSigner.Store(true)
		if _, err := source.verify(t.Context(), testVersion); !errors.Is(err, errProvenance) {
			t.Fatalf("wrong signer returned %v", err)
		}
		fixture.BadSigner.Store(false)
		manifest, err := source.verify(t.Context(), testVersion)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := os.RemoveAll(manifest.dir); err != nil {
				t.Error(err)
			}
		})
		if _, err := manifest.installCommand("linux_x86_64"); !errors.Is(err, errChecksum) {
			t.Fatalf("missing digest returned %v", err)
		}
	})

	t.Run("Should wrap remote SSH commands for login-shell independence", func(t *testing.T) {
		t.Parallel()
		pins := filepath.Join(t.TempDir(), "ssh", "known_hosts")
		args := commandArgs(testTarget, pins, findCompozy)
		got := args[len(args)-1]
		want := remoteShellCommand(findCompozy)
		if got != want || !strings.HasPrefix(got, "/bin/sh -c ") {
			t.Fatalf("wrapped command = %q, want %q", got, want)
		}

		shells := availableTestShells()
		requireFishInCI(t, shells)
		printfPath, printfErr := exec.LookPath("printf")
		quoteCases := []string{
			"",
			"uname -sm",
			"a'b",
			`a\b`,
			`a\\b`,
			`a\'b`,
			`a'\b`,
			"!bang",
			`$HOME $(id) && true || false`,
			findCompozy,
		}
		for _, shellPath := range shells {
			home := t.TempDir()
			env := []string{
				"PATH=/usr/bin:/bin:/opt/homebrew/bin",
				"HOME=" + home,
				"XDG_CONFIG_HOME=" + home,
				"XDG_DATA_HOME=" + home,
			}
			if printfErr == nil {
				for i, input := range quoteCases {
					name := fmt.Sprintf("Should decode quote case %d under %s", i, filepath.Base(shellPath))
					t.Run(name, func(t *testing.T) {
						cmd := exec.CommandContext(
							t.Context(),
							shellPath,
							"-c",
							printfPath+" '%s' "+remoteShellQuote(input),
						)
						cmd.Env = env
						out, err := cmd.Output()
						if err != nil || string(out) != input {
							t.Fatalf("shell %s decoded %q as %q, err=%v", shellPath, input, out, err)
						}
					})
				}
			}

			binDir := filepath.Join(home, ".compozy", "bin")
			if err := os.MkdirAll(binDir, 0o700); err != nil {
				t.Fatal(err)
			}
			binPath := filepath.Join(binDir, "compozy")
			if err := os.WriteFile(binPath, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
				t.Fatal(err)
			}
			findCmd := exec.CommandContext(t.Context(), shellPath, "-c", remoteShellCommand(findCompozy))
			findCmd.Env = env
			out, err := findCmd.Output()
			if err != nil || strings.TrimSpace(string(out)) != binPath {
				t.Fatalf("shell %s running findCompozy = %q, err=%v (want %q)", shellPath, out, err, binPath)
			}

			stdinCmd := exec.CommandContext(
				t.Context(),
				shellPath,
				"-c",
				remoteShellCommand("/bin/sh -s -- 'https://example.com/a.tar.gz' '0.8.0'"),
			)
			stdinCmd.Env = env
			stdinCmd.Stdin = strings.NewReader("printf '%s|%s' \"$1\" \"$2\"\n")
			out, err = stdinCmd.Output()
			if err != nil || string(out) != "https://example.com/a.tar.gz|0.8.0" {
				t.Fatalf("shell %s stdin passthrough = %q, err=%v", shellPath, out, err)
			}
		}

		f := newSetupFixture(t, true)
		var captured string
		f.ssh.runCommand = func(_ context.Context, args []string, _ io.Reader) (commandResult, error) {
			captured = args[len(args)-1]
			return commandResult{}, nil
		}
		if err := f.manager.Uninstall(t.Context(), testTarget.route()); err != nil {
			t.Fatalf("Uninstall returned %v", err)
		}
		if !strings.HasPrefix(captured, "/bin/sh -c ") {
			t.Fatalf("Uninstall command was not wrapped in /bin/sh -c: %q", captured)
		}
		for _, shellPath := range shells {
			home := t.TempDir()
			env := []string{
				"PATH=/usr/bin:/bin:/opt/homebrew/bin",
				"HOME=" + home,
				"XDG_CONFIG_HOME=" + home,
				"XDG_DATA_HOME=" + home,
			}
			binDir := filepath.Join(home, ".compozy", "bin")
			runtimeDir := filepath.Join(home, ".compozy", "runtime")
			if err := os.MkdirAll(binDir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(runtimeDir, 0o700); err != nil {
				t.Fatal(err)
			}
			binPath := filepath.Join(binDir, "compozy")
			if err := os.WriteFile(binPath, []byte("#!/bin/sh\nprintf '{}'\n"), 0o700); err != nil {
				t.Fatal(err)
			}
			cmd := exec.CommandContext(t.Context(), shellPath, "-c", captured)
			cmd.Env = env
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("shell %s failed running Uninstall command: %v\n%s", shellPath, err, out)
			}
			if _, err := os.Stat(binPath); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("shell %s did not remove %s: %v", shellPath, binPath, err)
			}
		}
	})

	t.Run("Should preserve failed step and cause for interrupted SSH commands", func(t *testing.T) {
		t.Parallel()
		fishStderr := "\x1b[31mfish: Missing end to balance this if statement\x1b[0m\n" +
			"if test -x \"$HOME/.compozy/bin/compozy\"; then echo ok; fi\n^^\n"
		fault := withSetupStep(StepInstall, describeFailure(sshFailure(
			testTarget,
			commandResult{code: 127, stderr: []byte(fishStderr)},
			errors.New("exit status 127"),
		)))
		if fault.Code != errInterrupted.Code || fault.Step != StepInstall ||
			fault.Details[detailStep] != StepInstall ||
			fault.Details[detailExitCode] != "127" ||
			fault.Details[detailLastLine] != "fish: Missing end to balance this if statement" ||
			!strings.Contains(fault.Message, StepInstall) ||
			!strings.Contains(fault.Message, "127") ||
			!strings.Contains(fault.Message, "fish: Missing end to balance this if statement") {
			t.Fatalf("unexpected fish failure diagnosis: %+v", fault)
		}

		timeout := withSetupStep(StepConnect, describeFailure(sshFailure(
			testTarget,
			commandResult{},
			context.DeadlineExceeded,
		)))
		if timeout.Code != errInterrupted.Code || timeout.Step != StepConnect ||
			!strings.Contains(timeout.Message, StepConnect) ||
			!strings.Contains(timeout.Message, "timed out") {
			t.Fatalf("unexpected timeout diagnosis: %+v", timeout)
		}
		if _, err := exec.LookPath("ssh"); err == nil {
			// OpenSSH waits on ProxyCommand. The deadline kills it, so the exit error alone hides the cause.
			config := filepath.Join(t.TempDir(), "ssh_config")
			if err := os.WriteFile(config, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
			defer cancel()
			result, runErr := openSSH{configPath: config}.run(ctx, []string{
				"-o", "ProxyCommand=sleep 30", "-o", "BatchMode=yes", "--", "compozy-timeout-probe",
			}, nil, nil)
			killed := withSetupStep(StepInstall, describeFailure(sshFailure(testTarget, result, runErr)))
			if !errors.Is(runErr, context.DeadlineExceeded) || killed.Step != StepInstall ||
				!strings.Contains(killed.Message, "timed out") || killed.Details[detailExitCode] != "" {
				t.Fatalf("killed SSH command = %v, diagnosis %+v", runErr, killed)
			}
		}

		dropped := withSetupStep(StepService, describeFailure(sshFailure(
			testTarget,
			commandResult{code: 255},
			errors.New("exit status 255"),
		)))
		if dropped.Code != errInterrupted.Code || dropped.Step != StepService ||
			dropped.Details[detailExitCode] != "255" ||
			!strings.Contains(dropped.Message, StepService) ||
			!strings.Contains(dropped.Message, "255") {
			t.Fatalf("unexpected disconnect diagnosis: %+v", dropped)
		}
	})
}

func TestSSHSetupLifecycle(t *testing.T) {
	t.Parallel()
	t.Run("Should quarantine the key exchange and reject a changed pin (UT-043)", func(t *testing.T) {
		t.Parallel()
		// Safety Invariant 19.
		f := newSetupFixture(t, false)
		key := newHostKey(t)
		calls := make(chan []string, 2)
		f.ssh.runCommand = func(_ context.Context, args []string, _ io.Reader) (commandResult, error) {
			calls <- slices.Clone(args)
			if !slices.Contains(args, "-N") {
				return commandResult{
					code:   255,
					stderr: []byte("REMOTE HOST IDENTIFICATION HAS CHANGED"),
				}, errors.New(
					"ssh",
				)
			}
			path := sshKnownHostFile(args)
			line := append([]byte(testTarget.knownHost()+" "), ssh.MarshalAuthorizedKey(key)...)
			return commandResult{}, os.WriteFile(path, line, 0o600)
		}
		id := f.start(t)
		status := awaitSetupState(t, f.manager, id, NeedsInput)
		args := <-calls
		for _, flag := range []string{
			"-N", "StrictHostKeyChecking=accept-new", "PreferredAuthentications=none", "BatchMode=yes",
			"ControlMaster=no", "ControlPath=none", "ControlPersist=no", testTarget.Alias,
		} {
			if !slices.Contains(args, flag) {
				t.Fatalf("missing %s in %v", flag, args)
			}
		}
		if status.Prompt == nil || status.Prompt.Fingerprint != ssh.FingerprintSHA256(key) || len(calls) != 0 {
			t.Fatalf("host trust prompt = %+v, extra calls = %d", status, len(calls))
		}
		if err := f.manager.Answer(t.Context(), id, Answer{Kind: TrustHost, Accept: true}, true); err != nil {
			t.Fatal(err)
		}
		mustFailSetup(t, f.manager, id, "ssh_host_key_changed", StepConnect)
		if _, err := os.Stat(sshKnownHostFile(args)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("quarantine file remains: %v", err)
		}
		pin, err := readHostKey(f.manager.pins, testTarget.knownHost())
		if err != nil || pin == nil || ssh.FingerprintSHA256(pin) != ssh.FingerprintSHA256(key) {
			t.Fatalf("pin = %v, %v", pin, err)
		}
	})

	t.Run("Should resume service without running install twice (UT-048)", func(t *testing.T) {
		t.Parallel()
		// Safety Invariant 12.
		f := newSetupFixture(t, true)
		f.seed(t, StepService, "")
		f.ssh.runCommand = func(_ context.Context, args []string, _ io.Reader) (commandResult, error) {
			command := args[len(args)-1]
			if strings.Contains(command, "service install") || strings.Contains(command, "remote status") {
				return successCommand(command), nil
			}
			return commandResult{}, fmt.Errorf("unexpected command %s", command)
		}
		if id := f.start(t); id != "setup_resume" {
			t.Fatalf("resume created another setup: %s", id)
		}
		awaitSetupState(t, f.manager, "setup_resume", StepDone)
	})

	t.Run("Should report an app daemon conflict before linking", func(t *testing.T) {
		t.Parallel()
		f := newSetupFixture(t, true)
		f.seed(t, StepService, "")
		f.ssh.runCommand = func(_ context.Context, args []string, _ io.Reader) (commandResult, error) {
			command := args[len(args)-1]
			if command != remoteShellCommand(installedCompozy+" service install --json --"+service.InstallOwnerFlag) {
				return commandResult{}, fmt.Errorf("unexpected command %s", command)
			}
			return commandResult{code: service.ConflictExitCode}, errors.New("service install failed")
		}
		id := f.start(t)
		mustFailSetup(t, f.manager, id, "service_daemon_conflict", StepService)
		status := awaitSetupState(t, f.manager, id, Failed)
		if status.ComputerID != "" || !strings.Contains(status.Error.Message, "compozy daemon stop") {
			t.Fatalf("unexpected setup diagnosis: %+v", status)
		}
	})

	t.Run("Should distinguish service installation errors from readiness failures", func(t *testing.T) {
		t.Parallel()
		for _, test := range []struct {
			name     string
			code     int
			want     string
			exitCode string
		}{
			{name: "Should report a manager error", code: 1, want: "service_install_failed", exitCode: "1"},
			{name: "Should report a daemon readiness timeout", code: service.NotReadyExitCode, want: "service_not_ready"},
		} {
			t.Run(test.name, func(t *testing.T) {
				t.Parallel()
				f := newSetupFixture(t, true)
				f.seed(t, StepService, "")
				f.ssh.runCommand = func(_ context.Context, _ []string, _ io.Reader) (commandResult, error) {
					return commandResult{code: test.code}, errors.New("service install failed")
				}
				id := f.start(t)
				mustFailSetup(t, f.manager, id, test.want, StepService)
				if test.exitCode != "" {
					status := awaitSetupState(t, f.manager, id, Failed)
					if status.Error.Details[detailExitCode] != test.exitCode {
						t.Fatalf("service failure details = %v, want exit code %s", status.Error.Details, test.exitCode)
					}
				}
			})
		}
	})

	t.Run(
		"Should install the verified release when a reused binary cannot verify service ownership",
		func(t *testing.T) {
			t.Parallel()
			f := newSetupFixture(t, true)
			f.seed(t, StepService, "")
			row, err := f.db.GetComputerSSHSetup(t.Context(), testAccountID, "setup_resume")
			if err != nil {
				t.Fatal(err)
			}
			row.BinaryPath = "/old/compozy"
			if err := f.db.WriteComputerSSHSetup(t.Context(), row); err != nil {
				t.Fatal(err)
			}
			f.ssh.runCommand = func(_ context.Context, args []string, _ io.Reader) (commandResult, error) {
				command := args[len(args)-1]
				if command == remoteShellCommand("'/old/compozy' service install --json --"+service.InstallOwnerFlag) {
					return commandResult{code: 1, stderr: []byte("error: unknown flag: --" + service.InstallOwnerFlag)},
						errors.New("old CLI refused the command")
				}
				return successCommand(command), nil
			}
			id := f.start(t)
			awaitSetupState(t, f.manager, id, StepDone)
			awaitCommand(
				t,
				f.ssh.commands,
				remoteShellCommand("'/old/compozy' service install --json --"+service.InstallOwnerFlag),
			)
			awaitCommand(t, f.ssh.commands, "/bin/sh -c '/bin/sh -s -- ")
			awaitCommand(
				t,
				f.ssh.commands,
				remoteShellCommand(installedCompozy+" service install --json --"+service.InstallOwnerFlag),
			)
		},
	)

	t.Run("Should refuse an existing SSH route (UT-049)", func(t *testing.T) {
		t.Parallel()
		// Safety Invariant 12.
		f := newSetupFixture(t, false)
		f.registry.added = true
		_, err := f.manager.Start(t.Context(), testRequest)
		if err == nil || describeFailure(err).Code != "computer_already_added" {
			t.Fatalf("duplicate route = %v", err)
		}
	})

	t.Run("Should reserve and verify release before contacting SSH (UT-052)", func(t *testing.T) {
		t.Parallel()
		// Safety Invariants 7 and 19.
		f := newSetupFixture(t, true)
		f.cloud.reserveErr = planLimitFailure()
		mustFailSetup(t, f.manager, f.start(t), "plan_limit_reached", StepAdmit)
		f.cloud.reserveErr = nil
		f.release.BadSigner.Store(true)
		mustFailSetup(t, f.manager, f.start(t), errProvenance.Code, StepVerify)
		if len(f.ssh.commands) != 0 {
			t.Fatalf("host contacted before admission and verification: %v", f.ssh.commands)
		}
		f.release.BadSigner.Store(false)
		awaitSetupState(t, f.manager, f.start(t), StepDone)
		if got := f.registry.steps(); !slices.Equal(got[len(got)-6:],
			[]string{StepVerify, StepConnect, StepInstall, StepService, StepLink, StepForward}) {
			t.Fatalf("unexpected setup order: %v", got)
		}
	})

	t.Run("Should wait for worker stop and release before cancel returns (UT-112)", func(t *testing.T) {
		t.Parallel()
		// Safety Invariants 7, 12 and 19.
		f := newSetupFixture(t, true)
		stopped := make(chan struct{})
		f.ssh.runCommand = func(ctx context.Context, args []string, _ io.Reader) (commandResult, error) {
			command := args[len(args)-1]
			if strings.HasPrefix(command, "/bin/sh -c '/bin/sh -s -- ") {
				<-ctx.Done()
				close(stopped)
				return commandResult{}, ctx.Err()
			}
			return successCommand(command), nil
		}
		f.cloud.releaseCheck = func() error {
			select {
			case <-stopped:
				return nil
			default:
				return errors.New("reservation was released before the worker stopped")
			}
		}
		id := f.start(t)
		awaitCommand(t, f.ssh.commands, "/bin/sh -c '/bin/sh -s -- ")
		if err := f.manager.Cancel(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		awaitSetupState(t, f.manager, id, Canceled)
		f.seed(t, StepLink, testComputerID)
		if err := f.manager.Cancel(t.Context(), "setup_resume"); !errors.Is(err, ErrLinked) {
			t.Fatalf("cancel after link = %v", err)
		}
	})

	t.Run("Should revalidate an unlinked checkpoint before resumed SSH (UT-112)", func(t *testing.T) {
		t.Parallel()
		// Safety Invariants 7, 12 and 19.
		f := newSetupFixture(t, true)
		f.seed(t, StepService, "")
		f.cloud.reserveErr = planLimitFailure()
		mustFailSetup(t, f.manager, f.start(t), "plan_limit_reached", StepAdmit)
		if f.cloud.previous != "rsv_previous" || len(f.ssh.commands) != 0 {
			t.Fatalf("resume previous = %s, SSH calls = %v", f.cloud.previous, f.ssh.commands)
		}
	})

	t.Run("Should report the failed step and stderr cause when a remote step fails", func(t *testing.T) {
		t.Parallel()
		f := newSetupFixture(t, true)
		f.ssh.runCommand = func(_ context.Context, args []string, _ io.Reader) (commandResult, error) {
			command := args[len(args)-1]
			if command == remoteShellCommand(findCompozy) {
				return commandResult{
					code:   127,
					stderr: []byte("fish: Missing end to balance this if statement\nif test -x ...; then\n^^\n"),
				}, errors.New("exit status 127")
			}
			return successCommand(command), nil
		}
		id := f.start(t)
		status := awaitSetupState(t, f.manager, id, Failed)
		if status.Step != StepInstall || status.Error == nil || status.Error.Code != errInterrupted.Code ||
			status.Error.Step != StepInstall ||
			status.Error.Details[detailStep] != StepInstall ||
			status.Error.Details[detailExitCode] != "127" ||
			status.Error.Details[detailLastLine] != "fish: Missing end to balance this if statement" ||
			!strings.Contains(status.Error.Message, StepInstall) ||
			!strings.Contains(status.Error.Message, "fish: Missing end to balance this if statement") {
			t.Fatalf("unexpected failed setup status: %+v", status)
		}
		row, err := f.db.GetComputerSSHSetup(t.Context(), testAccountID, id)
		if err != nil {
			t.Fatal(err)
		}
		persisted := storedStatus(row)
		if persisted.Step != StepInstall || persisted.Error == nil ||
			persisted.Error.Message != status.Error.Message ||
			persisted.Error.Details[detailExitCode] != "127" ||
			persisted.Error.Details[detailLastLine] != "fish: Missing end to balance this if statement" {
			t.Fatalf("persisted status lost failure cause: %+v", persisted)
		}
	})
}

func TestSSHAskpass(t *testing.T) {
	t.Parallel()
	t.Run("Should relay only operator answers and keep the value private (UT-044)", func(t *testing.T) {
		t.Parallel()
		// Safety Invariant 17.
		f := newSetupFixture(t, true)
		const secret = "distinct-test-password"
		received := make(chan string, 1)
		f.ssh.runWithEnv = func(ctx context.Context, env []string) error {
			value, err := readAskpassAnswer(ctx, env)
			if err == nil {
				received <- value
			}
			return errors.New("SSH authentication ended")
		}
		id := f.start(t)
		status := awaitSetupState(t, f.manager, id, NeedsOperatorSecret)
		if status.Prompt == nil || status.Prompt.Kind != "password" {
			t.Fatalf("askpass state = %+v", status)
		}
		input := Answer{Kind: Secret, Value: secret}
		if err := f.manager.Answer(t.Context(), id, input, false); !errors.Is(err, ErrSecretOperatorOnly) {
			t.Fatalf("agent answer = %v", err)
		}
		if err := f.manager.Answer(t.Context(), id, input, true); err != nil {
			t.Fatal(err)
		}
		if got := awaitResult(t, received); got != secret {
			t.Fatal("askpass pipe lost the operator answer")
		}
		awaitSetupState(t, f.manager, id, Failed)
		row, err := f.db.GetComputerSSHSetup(t.Context(), testAccountID, id)
		if err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal([]any{row, f.registry.events})
		if err != nil || bytes.Contains(data, []byte(secret)) || strings.Contains(f.log.String(), secret) {
			t.Fatal("an SSH answer escaped the relay")
		}
	})
}

func TestSSHConnectionReuse(t *testing.T) {
	t.Parallel()
	t.Run("Should sign in once for a setup and give the connection to the forward", func(t *testing.T) {
		t.Parallel()
		f := newSharingFixture(t)
		f.manager.forwards.ssh = f.ssh
		owner, removeRoute := context.WithCancel(t.Context())
		t.Cleanup(removeRoute)
		f.registry.register = func(ctx context.Context, route store.ComputerRoute) error {
			_, err := f.manager.Forward(ctx, owner, route)
			return err
		}
		awaitSetupState(t, f.manager, f.start(t), StepDone)
		connection := awaitResult(t, f.ssh.started)
		if extra, direct := len(f.ssh.started), f.ssh.direct.Load(); extra != 0 || direct != 0 {
			t.Fatalf("setup opened %d more connections and ran %d commands without its connection", extra, direct)
		}
		sockets, err := os.ReadDir(f.manager.controlSockets())
		if err != nil || len(sockets) != 0 {
			t.Fatalf("control sockets after the setup = %v, %v; want none", sockets, err)
		}
		select {
		case <-connection.done:
			t.Fatal("the forward lost its connection when the setup ended")
		default:
		}
		removeRoute()
		awaitResult(t, connection.done)
	})

	t.Run("Should close the connection when no forward takes it", func(t *testing.T) {
		t.Parallel()
		f := newSharingFixture(t)
		awaitSetupState(t, f.manager, f.start(t), StepDone)
		awaitResult(t, awaitResult(t, f.ssh.started).done)
	})

	t.Run("Should ask for a key or an agent when a reconnect cannot sign in", func(t *testing.T) {
		t.Parallel()
		f := newSetupFixture(t, true)
		f.manager.forwards.ssh = f.ssh
		f.ssh.refusal = &commandResult{code: 255, stderr: []byte("pedro@10.0.0.42: Permission denied (password).")}
		_, err := f.manager.Forward(t.Context(), t.Context(), testTarget.route())
		fault, ok := errors.AsType[*Failure](err)
		if !ok || fault.Code != CodeAuthFailed || fault.HTTPStatus != http.StatusServiceUnavailable ||
			!strings.Contains(fault.Message, "SSH key or agent") {
			t.Fatalf("reconnect without an operator = %+v, want %s with the next step", err, CodeAuthFailed)
		}
	})

	t.Run("Should only connect again when an updated computer already runs the release", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name, running string
			installs      bool
		}{
			{name: "the release", running: testVersion},
			{name: "an older release", running: "0.7.0", installs: true},
		} {
			f := newSetupFixture(t, true)
			var installed atomic.Bool
			f.ssh.runCommand = func(_ context.Context, args []string, _ io.Reader) (commandResult, error) {
				command := args[len(args)-1]
				switch {
				case command == remoteShellCommand(findCompozy):
					return commandResult{stdout: []byte("/opt/compozy")}, nil
				case strings.Contains(command, "version --json"):
					return commandResult{stdout: fmt.Appendf(nil, `{"remote_protocol":{"min":%d,"max":%d}}`,
						remoteproto.CurrentProtocol.Min, remoteproto.CurrentProtocol.Max)}, nil
				case strings.Contains(command, "service status --json"):
					return commandResult{stdout: []byte(`{"manager":"systemd --user","running":true}`)}, nil
				case strings.Contains(command, " status -o jsonl"):
					return commandResult{
						stdout: fmt.Appendf(nil, `{"daemon":{"version":%q},"section":"daemon"}`, tc.running),
					}, nil
				case strings.Contains(command, "service install"):
					installed.Store(true)
				}
				return successCommand(command), nil
			}
			id, err := f.manager.StartUpdate(t.Context(), testComputerID)
			if err != nil {
				t.Fatal(err)
			}
			awaitSetupState(t, f.manager, id, StepDone)
			if installed.Load() != tc.installs {
				t.Fatalf("update of a computer with %s installed the service: %t, want %t",
					tc.name, installed.Load(), tc.installs)
			}
		}
	})
}

func readAskpassAnswer(ctx context.Context, env []string) (string, error) {
	const prefix = promptEndpointEnv + "="
	index := slices.IndexFunc(env, func(entry string) bool { return strings.HasPrefix(entry, prefix) })
	if index < 0 {
		return "", errors.New("missing askpass environment")
	}
	addr, token, _ := strings.Cut(strings.TrimPrefix(env[index], prefix), "/")
	conn, err := new(net.Dialer).DialContext(ctx, "tcp4", addr)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	if _, err := fmt.Fprintf(conn, "%s %s\n", token, classifyPrompt("Password:")); err != nil {
		return "", err
	}
	line, err := bufio.NewReader(conn).ReadString('\n')
	return strings.TrimSpace(line), err
}

type setupFixture struct {
	manager  *Manager
	db       *globaldb.GlobalDB
	ssh      *fixtureSSH
	cloud    *fixtureCloud
	registry *fixtureRegistry
	release  *remotetest.Release
	log      *bytes.Buffer
}

func newSetupFixture(t *testing.T, pin bool) setupFixture {
	t.Helper()
	return newSetupFixtureAt(t, t.TempDir(), pin)
}

// newSharingFixture uses a home with a short path, because the path of a unix socket has a limit.
func newSharingFixture(t *testing.T) setupFixture {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("OpenSSH has no control sockets on Windows")
	}
	home, err := os.MkdirTemp("/tmp", "cz-ssh-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(home); err != nil {
			t.Error(err)
		}
	})
	return newSetupFixtureAt(t, home, true)
}

func newSetupFixtureAt(t *testing.T, home string, pin bool) setupFixture {
	t.Helper()
	db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(home, "compozy.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	release := remotetest.StartRelease(t, testArchive, testVersion, []byte("archive"))
	accounts := &fixtureAccounts{lifetime: t.Context(), secrets: make(map[string]string)}
	cloud, registry := &fixtureCloud{}, &fixtureRegistry{}
	var log bytes.Buffer
	manager := New(t.Context(), accounts, cloud, db, registry, Options{
		Home: home, OperatorHome: home, Version: testVersion, ReleaseBase: release.Server.URL,
		Verifier: release.Verifier, Logger: slog.New(slog.NewTextHandler(&log, nil)),
	})
	t.Cleanup(manager.Close)
	shell := &fixtureSSH{commands: make(chan string, 32), started: make(chan *sshProcess, 32)}
	manager.ssh = shell
	if pin {
		if err := manager.ensurePins(); err != nil {
			t.Fatal(err)
		}
		if err := manager.pinHostKey(testTarget, newHostKey(t)); err != nil {
			t.Fatal(err)
		}
	}
	return setupFixture{manager, db, shell, cloud, registry, release, &log}
}

func (f setupFixture) start(t *testing.T) string {
	t.Helper()
	id, err := f.manager.Start(t.Context(), testRequest)
	if err != nil || id == "" {
		t.Fatalf("start setup = %s, %v", id, err)
	}
	return id
}

func (f setupFixture) seed(t *testing.T, step, computer string) {
	t.Helper()
	row := store.ComputerSSHSetup{
		ID: "setup_resume", HostKey: testTarget.address(), AccountID: testAccountID, TargetAlias: testTarget.Alias,
		Kind: KindAdd, Step: step, Name: testTarget.Alias, ReleaseVersion: testVersion,
		Platform: "linux_x86_64", ReservationID: "rsv_previous", ComputerID: computer, UpdatedAt: setupTime(),
	}
	if err := f.db.CreateComputerSSHSetup(t.Context(), row); err != nil {
		t.Fatal(err)
	}
	if err := f.db.WriteComputerSSHSetup(t.Context(), row); err != nil {
		t.Fatal(err)
	}
}

func mustFailSetup(t *testing.T, manager *Manager, id, code, step string) {
	t.Helper()
	status := awaitSetupState(t, manager, id, Failed)
	if status.Error == nil || status.Error.Code != code || status.Step != step {
		t.Fatalf("setup returned %+v, want %s at %s", status, code, step)
	}
}

func awaitSetupState(t *testing.T, manager *Manager, id, state string) Status {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	for {
		status, err := manager.Status(ctx, id, 250*time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
		if status.State == state {
			return status
		}
		if status.State == Failed || status.State == Canceled || status.State == StepDone {
			t.Fatalf("setup returned %+v, want %s", status, state)
		}
	}
}

func awaitCommand(t *testing.T, calls <-chan string, expected string) {
	t.Helper()
	for {
		if strings.HasPrefix(awaitResult(t, calls), expected) {
			return
		}
	}
}

func awaitResult[T any](t *testing.T, results <-chan T) T {
	t.Helper()
	select {
	case entry := <-results:
		return entry
	case <-time.After(6 * time.Second):
		t.Fatal("fixture did not receive the expected command")
		var zero T
		return zero
	}
}

func newHostKey(t *testing.T) ssh.PublicKey {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func sshKnownHostFile(args []string) string {
	for _, arg := range args {
		if path, ok := strings.CutPrefix(arg, "UserKnownHostsFile="); ok {
			return path
		}
	}
	return ""
}

type fixtureSSH struct {
	commands   chan string
	runWithEnv func(context.Context, []string) error
	runCommand func(context.Context, []string, io.Reader) (commandResult, error)
	// started holds each opened connection, and direct counts the commands that did not use one of them.
	started chan *sshProcess
	direct  atomic.Int32
	open    sync.Map
	// refusal ends each connection before it signs in.
	refusal *commandResult
}

// controlPath returns the option that OpenSSH applies: the first one.
func controlPath(args []string) string {
	for _, arg := range args {
		if path, ok := strings.CutPrefix(arg, "ControlPath="); ok {
			return path
		}
	}
	return ""
}

func (f *fixtureSSH) start(ctx context.Context, args, env []string) *sshProcess {
	f.commands <- "connection"
	process := &sshProcess{ready: make(chan struct{}), done: make(chan struct{})}
	f.started <- process
	go func() {
		defer close(process.done)
		if f.refusal != nil {
			process.result, process.err = *f.refusal, errors.New("exit status 255")
			return
		}
		if f.runWithEnv != nil {
			if process.err = f.runWithEnv(ctx, env); process.err != nil {
				return
			}
		}
		f.open.Store(controlPath(args), true)
		defer f.open.Delete(controlPath(args))
		close(process.ready)
		<-ctx.Done()
		process.err = ctx.Err()
	}()
	return process
}

func (*fixtureSSH) resolve(context.Context, Request) (target, error) { return testTarget, nil }

func (f *fixtureSSH) run(ctx context.Context, args []string, stdin io.Reader, env []string) (commandResult, error) {
	cmd := args[len(args)-1]
	f.commands <- cmd
	if _, shared := f.open.Load(controlPath(args)); !shared {
		f.direct.Add(1)
	}
	if f.runWithEnv != nil {
		return commandResult{}, f.runWithEnv(ctx, env)
	}
	if f.runCommand != nil {
		return f.runCommand(ctx, args, stdin)
	}
	return successCommand(cmd), nil
}

// requireFishInCI fails when CI omits fish, the login shell that exposed the POSIX-only remote commands.
func requireFishInCI(t *testing.T, shells []string) {
	t.Helper()
	if runtime.GOOS != "linux" || os.Getenv("CI") != "true" {
		return
	}
	if !slices.ContainsFunc(shells, func(path string) bool { return filepath.Base(path) == "fish" }) {
		t.Fatal("CI must install fish for the login-shell regression test")
	}
}

func availableTestShells() []string {
	var shells []string
	if _, err := os.Stat("/bin/sh"); err == nil {
		shells = append(shells, "/bin/sh")
	}
	for _, candidate := range []string{"fish", "zsh", "bash", "csh", "tcsh"} {
		if path, err := exec.LookPath(candidate); err == nil {
			shells = append(shells, path)
		}
	}
	return shells
}

func successCommand(command string) commandResult {
	switch {
	case command == remoteShellCommand("uname -sm"):
		return commandResult{stdout: []byte("Linux x86_64")}
	case strings.Contains(command, "service install"):
		return commandResult{stdout: []byte("{\"manager\":\"systemd --user\",\"running\":true}")}
	case strings.Contains(command, "remote status"):
		return commandResult{stdout: []byte(
			"{\"computer_id\":\"cmp_ssh\",\"enabled\":true,\"listener\":\"127.0.0.1:47823\"}",
		)}
	default:
		return commandResult{}
	}
}

type fixtureAccounts struct {
	lifetime context.Context
	secrets  map[string]string
}

func (a *fixtureAccounts) IdentityLifetime() (context.Context, account.Installation) {
	return a.lifetime, account.Installation{AccountID: testAccountID, State: account.SignedIn}
}

func (*fixtureAccounts) UseDevice(
	ctx context.Context,
	call func(context.Context, cloudclient.Credentials) error,
) error {
	return call(ctx, cloudclient.Credentials{})
}

func (a *fixtureAccounts) GetHostSecret(key string) (string, bool, error) {
	value, found := a.secrets[key]
	return value, found, nil
}
func (a *fixtureAccounts) PutHostSecret(key, value string) error { a.secrets[key] = value; return nil }
func (a *fixtureAccounts) DeleteHostSecret(key string) error     { delete(a.secrets, key); return nil }

type fixtureCloud struct {
	reserveErr   error
	releaseCheck func() error
	previous     string
}

func (f *fixtureCloud) ReserveComputer(
	_ context.Context, _ cloudclient.Credentials, prev string,
) (cloudclient.ComputerReservation, error) {
	f.previous = prev
	return cloudclient.ComputerReservation{ID: "rsv_new", ExpiresAt: time.Now().Add(15 * time.Minute)}, f.reserveErr
}

func (f *fixtureCloud) ReleaseComputerReservation(context.Context, cloudclient.Credentials, string) error {
	if f.releaseCheck != nil {
		return f.releaseCheck()
	}
	return nil
}

func (*fixtureCloud) NewComputerLinkToken(
	context.Context, cloudclient.Credentials, string,
) (cloudclient.ComputerLinkToken, error) {
	return cloudclient.ComputerLinkToken{}, errors.New("unexpected link token request")
}

func (*fixtureCloud) Computers(context.Context, cloudclient.Credentials) ([]remoteproto.AccountComputer, error) {
	return []remoteproto.AccountComputer{{ID: testComputerID, AccountID: testAccountID}}, nil
}

func planLimitFailure() error {
	return &cloudclient.Failure{
		Status:  http.StatusPaymentRequired,
		Code:    "plan_limit_reached",
		Message: "Free slot in use",
	}
}

type fixtureRegistry struct {
	mu       sync.Mutex
	events   []Status
	added    bool
	register func(context.Context, store.ComputerRoute) error
}

func (f *fixtureRegistry) HasSSHRoute(context.Context, string, string) (bool, error) {
	return f.added, nil
}
func (*fixtureRegistry) SSHUpdateTarget(context.Context, string, remoteproto.ComputerID) (store.ComputerRoute, error) {
	return testTarget.route(), nil
}
func (f *fixtureRegistry) RegisterSSHComputer(
	ctx context.Context, _, _ string, _ remoteproto.ComputerID, route store.ComputerRoute,
) error {
	if f.register != nil {
		return f.register(ctx, route)
	}
	return nil
}
func (*fixtureRegistry) WaitForSSHComputer(context.Context, string, remoteproto.ComputerID) error {
	return nil
}
func (f *fixtureRegistry) PublishSSHSetup(_ string, _ int64, status Status) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, status)
}

func (f *fixtureRegistry) steps() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	steps := make([]string, 0, len(f.events))
	for _, event := range f.events {
		if event.State == Running && event.Step != StepDone {
			steps = append(steps, event.Step)
		}
	}
	return slices.Compact(steps)
}
