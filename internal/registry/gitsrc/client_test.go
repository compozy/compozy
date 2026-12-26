package gitsrc

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/outboundpolicy"
	"github.com/compozy/compozy/internal/registry"
)

func TestClientCheckout(t *testing.T) {
	t.Parallel()
	t.Run("Should retain a pinned tree until its owner closes it", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		client := newFixtureGitClient(t, t.TempDir(), 1)
		WithCheckoutTempDir(root)(client)
		commit := strings.Repeat("a", 40)
		client.output = func(_ context.Context, _ string, args ...string) (string, error) {
			if len(args) != 5 || args[0] != "-C" || args[2] != "rev-parse" || args[4] != "HEAD^{commit}" {
				t.Errorf("commit inspection arguments = %v", args)
			}
			return commit + "\n", nil
		}
		checkout, err := client.Checkout(t.Context(), "https://example.com/acme/repo", "main")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := checkout.Close(); err != nil {
				t.Error(err)
			}
		})
		if checkout.Commit != commit || checkout.Repository != "https://example.com/acme/repo" {
			t.Fatalf("checkout = %+v", checkout)
		}
		if _, err := os.Stat(filepath.Join(checkout.Path, "fixture-0.txt")); err != nil {
			t.Fatalf("tree was removed before consumption: %v", err)
		}
		if err := checkout.Close(); err != nil {
			t.Fatal(err)
		}
		if err := checkout.Close(); err != nil {
			t.Fatal(err)
		}
		assertEmptyDirectory(t, root)
	})
	t.Run("Should fetch an exact commit without interpreting it as a branch", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		client := newFixtureGitClient(t, t.TempDir(), 1)
		WithCheckoutTempDir(root)(client)
		commit := strings.Repeat("b", 40)
		var commands [][]string
		client.run = func(_ context.Context, _ string, args ...string) error {
			commands = append(commands, slices.Clone(args))
			if slices.Contains(args, "worktree") {
				return os.MkdirAll(args[len(args)-2], 0o700)
			}
			return nil
		}
		client.output = func(context.Context, string, ...string) (string, error) { return commit, nil }
		checkout, err := client.Checkout(t.Context(), "https://example.com/acme/repo", " "+commit+" ")
		if err != nil {
			t.Fatal(err)
		}
		if err := checkout.Close(); err != nil {
			t.Fatal(err)
		}
		if len(commands) != 3 || !slices.Contains(commands[0], "init") || !slices.Contains(commands[1], "fetch") ||
			commands[1][len(commands[1])-1] != commit || !slices.Contains(commands[2], "worktree") {
			t.Fatalf("pinned checkout operations = %v", commands)
		}
		for _, command := range commands {
			if !slices.Contains(command, "credential.helper=") || !slices.Contains(command, "protocol.allow=never") ||
				!slices.Contains(command, "http.curloptResolve=+example.com:443:8.8.8.8") {
				t.Fatalf("checkout operation lost network/credential isolation: %v", command)
			}
		}
		assertEmptyDirectory(t, root)
	})
	for _, objectFormat := range []string{"sha1", "sha256"} {
		t.Run("Should materialize a pinned "+objectFormat+" repository", func(t *testing.T) {
			t.Parallel()
			executable, err := exec.LookPath("git")
			if err != nil {
				t.Fatal(err)
			}
			source := filepath.Join(t.TempDir(), "source")
			runFixture := func(args ...string) string {
				t.Helper()
				command := exec.CommandContext(t.Context(), executable, args...)
				command.Env = isolatedGitEnvironment()
				output, err := command.CombinedOutput()
				if err != nil {
					t.Fatalf("git fixture: %v: %s", err, output)
				}
				return strings.TrimSpace(string(output))
			}
			runFixture("init", "--object-format="+objectFormat, "--", source)
			if err := os.WriteFile(filepath.Join(source, "fixture.txt"), []byte("pinned contents"), 0o600); err != nil {
				t.Fatal(err)
			}
			runFixture("-C", source, "add", "fixture.txt")
			runFixture("-C", source, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid",
				"-c", "commit.gpgsign=false", "commit", "-m", "fixture")
			commit := runFixture("-C", source, "rev-parse", "HEAD")
			const repository = "https://example.com/acme/repo"
			fixtureArgs := func(args []string) []string {
				t.Helper()
				args = slices.Clone(args)
				for i, arg := range args {
					if arg == repository {
						args[i] = source
					}
				}
				return append([]string{"-c", "protocol.file.allow=always"}, args...)
			}
			client := NewClient(
				WithCheckoutTempDir(t.TempDir()),
				withRepositoryResolver(&staticRepositoryResolver{addresses: publicRepositoryAddresses()}),
				WithRunner(func(ctx context.Context, executable string, args ...string) error {
					localArgs := fixtureArgs(args)
					return runGitCommand(ctx, executable, localArgs...)
				}),
			)
			client.output = func(ctx context.Context, executable string, args ...string) (string, error) {
				localArgs := fixtureArgs(args)
				return runGitOutput(ctx, executable, localArgs...)
			}
			const version = "v1.1.0"
			runFixture("-C", source, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid",
				"tag", "-a", version, "-m", "release")
			runFixture("-C", source, "branch", "deadbee")
			runFixture("-C", source, "tag", "cafe123")
			if err := os.WriteFile(filepath.Join(source, "fixture.txt"), []byte("new contents"), 0o600); err != nil {
				t.Fatal(err)
			}
			runFixture("-C", source, "add", "fixture.txt")
			runFixture(
				"-C",
				source,
				"-c",
				"user.name=Fixture",
				"-c",
				"user.email=fixture@example.invalid",
				"-c",
				"commit.gpgsign=false",
				"commit",
				"-m",
				"advance",
			)
			runFixture("-C", source, "branch", version)
			multi := registry.NewMultiRegistry(nil, client)
			update, err := multi.CheckUpdate(t.Context(), repository, "1.0.0")
			if err != nil || !update.HasUpdate || update.LatestVersion != version || update.GitCommit != commit {
				t.Fatalf("release with a same-named branch = %+v, %v", update, err)
			}
			for _, tc := range []struct{ name, pin, want string }{
				{"Should download the pinned tag commit", update.GitCommit, "pinned contents"},
				{"Should download the branch when no commit is pinned", "", "new contents"},
			} {
				t.Run(tc.name, func(t *testing.T) {
					download, err := multi.Download(t.Context(), repository, registry.DownloadOpts{
						Version: update.LatestVersion, GitCommit: tc.pin,
					})
					if err != nil {
						t.Fatal(err)
					}
					archive, readErr := io.ReadAll(download.Reader)
					if err := errors.Join(readErr, download.Reader.Close()); err != nil {
						t.Fatal(err)
					}
					body := readArchiveFile(t, archive, "fixture.txt")
					if download.Version != version || string(body) != tc.want {
						t.Fatalf(
							"archive for pin %q = %q, %q, want %q, %q",
							tc.pin,
							download.Version,
							body,
							version,
							tc.want,
						)
					}
				})
			}
			for _, ref := range []string{commit, commit[:8], "deadbee", "cafe123"} {
				checkout, err := client.Checkout(t.Context(), repository, ref)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if err := checkout.Close(); err != nil {
						t.Error(err)
					}
				})
				content, err := os.ReadFile(filepath.Join(checkout.Path, "fixture.txt"))
				if err != nil || string(content) != "pinned contents" || checkout.Commit != commit {
					t.Fatalf("pinned checkout: commit=%s content=%q error=%v", checkout.Commit, content, err)
				}
			}
		})
	}
	t.Run("Should remove failed and unverifiable checkouts", func(t *testing.T) {
		t.Parallel()
		injected := errors.New("commit inspection failed")
		for _, failure := range []string{"clone", "resolve", "invalid_commit", "wrong_commit", "cancel"} {
			t.Run("Should clean up "+failure, func(t *testing.T) {
				t.Parallel()
				root := t.TempDir()
				client := newFixtureGitClient(t, t.TempDir(), 1)
				WithCheckoutTempDir(root)(client)
				ref := "main"
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				client.output = func(context.Context, string, ...string) (string, error) {
					if failure == "resolve" {
						return "", injected
					}
					if failure == "wrong_commit" {
						return strings.Repeat("b", 40), nil
					}
					return "not-a-commit", nil
				}
				if failure == "clone" || failure == "cancel" {
					client.run = func(context.Context, string, ...string) error {
						if failure == "cancel" {
							cancel()
						}
						return injected
					}
				}
				if failure == "wrong_commit" {
					ref = strings.Repeat("a", 40)
					client.run = func(context.Context, string, ...string) error { return nil }
				}
				checkout, err := client.Checkout(ctx, "https://example.com/acme/repo", ref)
				cancel()
				if err == nil || checkout != nil {
					t.Fatalf("%s returned checkout %+v, %v", failure, checkout, err)
				}
				if (failure == "resolve" || failure == "clone") && !errors.Is(err, injected) {
					t.Fatalf("%s lost original failure: %v", failure, err)
				}
				if failure == "cancel" && !errors.Is(err, context.Canceled) {
					t.Fatalf("cancellation lost context error: %v", err)
				}
				assertEmptyDirectory(t, root)
			})
		}
	})
}

func TestGitCommandStop(t *testing.T) {
	t.Parallel()

	// The background process stands for a transport helper, which keeps the output pipes of Git open.
	const script = `sleep 60 & echo started; echo started >&2; wait`
	stop := func(ctx context.Context, t *testing.T, command gitCommand, args ...string) error {
		t.Helper()
		if runtime.GOOS == "windows" {
			t.Skip("the fake Git command needs a POSIX shell")
		}
		command.executable = "/bin/sh"
		started := time.Now()
		err := command.run(ctx, append([]string{"-c", script}, args...)...)
		if elapsed := time.Since(started); elapsed > 30*time.Second {
			t.Fatalf("run() returned after %s, want an end soon after the stop", elapsed)
		}
		return err
	}

	t.Run("Should reject oversized Git output without returning a partial result", func(t *testing.T) {
		t.Parallel()
		git, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		ctx := t.Context()
		full, err := NewClient().output(ctx, git, "--version")
		if err != nil || len(full) < 2 {
			t.Fatalf("Git version = %q, %v", full, err)
		}
		for _, limit := range []int{len(full), 0, -1} {
			client := NewClient(WithMaxOutputBytes(1), WithMaxOutputBytes(limit))
			if got, err := client.output(ctx, git, "--version"); err != nil || got != full {
				t.Fatalf("limit %d returned %q, %v, want %q", limit, got, err, full)
			}
		}
		limit := len(full) - 1
		got, err := NewClient(WithMaxOutputBytes(limit)).output(ctx, git, "--version")
		if got != "" || err == nil || !strings.Contains(err.Error(), fmt.Sprintf("exceeds %d bytes", limit)) {
			t.Fatalf("overflow returned %q, %v, want only the output limit error", got, err)
		}
	})

	t.Run("Should end the helper of a canceled command", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		err := stop(ctx, t, gitCommand{stdout: writerFunc(cancel)})
		if err == nil || ctx.Err() == nil {
			t.Fatalf("run() = %v with context %v, want a stopped command", err, ctx.Err())
		}
	})

	t.Run("Should end a transfer without progress", func(t *testing.T) {
		t.Parallel()
		err := stop(t.Context(), t, gitCommand{stall: 100 * time.Millisecond}, gitProgressFlag)
		if !errors.Is(err, ErrHostUnreachable) || !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("run() = %v, want ErrHostUnreachable after the stall limit", err)
		}
	})

	t.Run("Should accept a slow transfer while it reports progress", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			var stalled atomic.Bool
			silence := time.AfterFunc(gitStallLimit, func() { stalled.Store(true) })
			watch := &progressWatch{messages: io.Discard, silence: silence, limit: gitStallLimit}
			for range 10 {
				<-time.After(gitStallLimit / 2)
				if _, err := watch.Write([]byte("Receiving objects:  1%\r")); err != nil {
					t.Fatal(err)
				}
			}
			synctest.Wait()
			if stalled.Load() {
				t.Fatal("the transfer stopped while it reported progress")
			}
			<-time.After(gitStallLimit + time.Second)
			synctest.Wait()
			if !stalled.Load() {
				t.Fatal("the silent transfer did not stop")
			}
		})
	})
}

type writerFunc func()

func (f writerFunc) Write(content []byte) (int, error) {
	f()
	return len(content), nil
}

func TestGitFailure(t *testing.T) {
	t.Parallel()

	cause := errors.New("exit status 128")
	for _, tc := range []struct {
		name     string
		messages string
		want     error
		text     string
	}{
		{
			name:     "Should report a repository that asks for a sign-in",
			messages: "fatal: could not read Username for 'https://github.com': terminal prompts disabled\n",
			want:     ErrAuthenticationRequired,
			text:     "terminal prompts disabled",
		},
		{
			name:     "Should report a missing repository without the text of the server",
			messages: "remote: server text\nfatal: repository 'https://example.com/acme/none/' not found\n",
			want:     ErrRepositoryNotFound,
			text:     "acme/none",
		},
		{
			name:     "Should report a missing branch after the progress",
			messages: "Receiving objects:  50% (1/2)\rfatal: Remote branch nope not found in upstream origin\n",
			want:     ErrRefNotFound,
			text:     "nope",
		},
		{
			name:     "Should report a missing commit",
			messages: "fatal: remote error: upload-pack: not our ref 1111111111111111111111111111111111111111\n",
			want:     ErrRefNotFound,
			text:     "not our ref",
		},
		{
			name: "Should report a host that refuses the connection",
			messages: "fatal: unable to access 'https://example.com/x/': " +
				"Failed to connect to example.com port 443 after 0 ms: Couldn't connect to server\n",
			want: ErrHostUnreachable,
			text: "port 443",
		},
		{
			name:     "Should keep the message of an unknown failure",
			messages: "fatal: early EOF\n",
			want:     cause,
			text:     "early EOF",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := newGitFailure(tc.messages, cause)
			if !errors.Is(err, tc.want) || !errors.Is(err, cause) || !strings.Contains(err.Error(), tc.text) {
				t.Fatalf("newGitFailure() = %v, want %v with %q", err, tc.want, tc.text)
			}
			if strings.Contains(err.Error(), "server text") || strings.Contains(err.Error(), "Receiving") {
				t.Fatalf("newGitFailure() = %v, want only the messages of Git", err)
			}
		})
	}

	t.Run("Should classify the messages of the installed Git", func(t *testing.T) {
		t.Parallel()
		executable, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		source := filepath.Join(t.TempDir(), "source")
		if err := runGitCommand(t.Context(), executable, "init", "--", source); err != nil {
			t.Fatal(err)
		}
		err = runGitCommand(
			t.Context(),
			executable,
			"-c",
			"user.name=Fixture",
			"-c",
			"user.email=fixture@example.invalid",
			"-c",
			"commit.gpgsign=false",
			"-C",
			source,
			"commit",
			"--allow-empty",
			"-m",
			"fixture",
		)
		if err != nil {
			t.Fatal(err)
		}
		err = runGitCommand(t.Context(), executable, "-c", "protocol.file.allow=always", "clone", gitProgressFlag,
			"--branch", "missing", "--", source, filepath.Join(t.TempDir(), "checkout"))
		if !errors.Is(err, ErrRefNotFound) {
			t.Fatalf("clone of a missing branch = %v, want ErrRefNotFound", err)
		}
	})
}

func TestClientDownload(t *testing.T) {
	t.Parallel()

	t.Run("Should shallow clone the requested ref and return an archive", func(t *testing.T) {
		t.Parallel()

		var gotExecutable string
		var gotArgs []string
		archiveTempDir := t.TempDir()
		client := NewClient(
			WithLookPath(func(file string) (string, error) {
				if file != "git" {
					t.Fatalf("lookPath(%q), want git", file)
				}
				return "/usr/bin/git", nil
			}),
			WithRunner(func(_ context.Context, executable string, args ...string) error {
				gotExecutable = executable
				gotArgs = append([]string(nil), args...)
				checkoutDir := args[len(args)-1]
				if err := os.MkdirAll(checkoutDir, 0o755); err != nil {
					return err
				}
				return os.WriteFile(
					filepath.Join(checkoutDir, "extension.toml"),
					[]byte("[extension]\nname = \"fixture\"\nversion = \"1.0.0\"\n"),
					0o600,
				)
			}),
			withGitVersionProbe(supportedGitVersion),
			withRepositoryResolver(&staticRepositoryResolver{addresses: publicRepositoryAddresses()}),
		)
		client.archiveTempDir = archiveTempDir

		result, err := client.Download(t.Context(), "https://EXAMPLE.COM/acme/fixture.git", registry.DownloadOpts{
			Version: "v1.2.3",
		})
		if err != nil {
			t.Fatalf("Download() error = %v", err)
		}
		if result == nil || result.Reader == nil {
			t.Fatal("Download() returned no archive reader")
		}
		owned, ok := result.Reader.(*ownedArchiveFile)
		if !ok {
			t.Fatalf("Download() reader type = %T, want *ownedArchiveFile", result.Reader)
		}
		archivePath := owned.path
		archive, err := io.ReadAll(result.Reader)
		if err != nil {
			t.Fatalf("io.ReadAll() error = %v", err)
		}
		if err := result.Reader.Close(); err != nil {
			t.Fatalf("Reader.Close() error = %v", err)
		}
		if _, err := os.Stat(archivePath); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("os.Stat(%q) error = %v, want os.ErrNotExist after Close", archivePath, err)
		}
		if len(archive) == 0 || result.ContentType != "application/gzip" {
			t.Fatalf("Download() = %#v, archive bytes = %d", result, len(archive))
		}
		if result.ContentSize != int64(len(archive)) {
			t.Fatalf("ContentSize = %d, archive bytes = %d", result.ContentSize, len(archive))
		}
		readArchiveFile(t, archive, "extension.toml")
		if gotExecutable != "/usr/bin/git" {
			t.Fatalf("executable = %q, want /usr/bin/git", gotExecutable)
		}
		wantArgs := []string{
			"-c", "protocol.allow=never",
			"-c", "protocol.https.allow=always",
			"-c", "http.followRedirects=false",
			"-c", "http.proxy=",
			"-c", "http.curloptResolve=",
			"-c", "http.curloptResolve=+example.com:443:8.8.8.8",
			"-c", "credential.helper=",
			"-c", "credential.interactive=false",
			"-c", "core.hooksPath=" + os.DevNull,
			"clone", "--progress", "--depth", "1", "--single-branch", "--branch", "v1.2.3", "--",
			"https://example.com/acme/fixture.git", gotArgs[len(gotArgs)-1],
		}
		if !reflect.DeepEqual(gotArgs, wantArgs) {
			t.Fatalf("git args = %#v, want %#v", gotArgs, wantArgs)
		}
	})

	t.Run("Should reject non HTTPS and private literal repository destinations", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name string
			ref  string
			want error
		}{
			{name: "Should reject HTTP", ref: "http://example.com/acme/fixture.git"},
			{name: "Should reject SSH URLs", ref: "ssh://git@example.com/acme/fixture.git"},
			{name: "Should reject SCP syntax", ref: "git@example.com:acme/fixture.git"},
			{name: "Should reject local paths", ref: "../fixture"},
			{name: "Should reject empty credentials", ref: "https://@example.com/acme/fixture.git"},
			{name: "Should reject an empty query", ref: "https://example.com/acme/fixture.git?"},
			{name: "Should reject an empty fragment", ref: "https://example.com/acme/fixture.git#"},
			{name: "Should reject a trailing-dot host", ref: "https://example.com./acme/fixture.git"},
			{name: "Should reject a Unicode host", ref: "https://éxample.com/acme/fixture.git"},
			{
				name: "Should reject metadata IPs",
				ref:  "https://169.254.169.254/acme/fixture.git",
				want: outboundpolicy.ErrBlockedDestination,
			},
		}
		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				t.Parallel()
				_, err := NewClient().Download(t.Context(), test.ref, registry.DownloadOpts{})
				if err == nil {
					t.Fatal("Download() error = nil, want destination rejection")
				}
				if !errors.Is(err, ErrInvalidRepositoryRef) {
					t.Fatalf("Download() error = %v, want ErrInvalidRepositoryRef", err)
				}
				if test.want != nil && !errors.Is(err, test.want) {
					t.Fatalf("Download() error = %v, want %v", err, test.want)
				}
			})
		}
	})

	t.Run("Should reject mixed public and private DNS before running git", func(t *testing.T) {
		t.Parallel()

		run := false
		client := NewClient(
			WithLookPath(func(string) (string, error) { return "/usr/bin/git", nil }),
			WithRunner(func(context.Context, string, ...string) error {
				run = true
				return nil
			}),
			withGitVersionProbe(supportedGitVersion),
			withRepositoryResolver(&staticRepositoryResolver{addresses: []netip.Addr{
				netip.MustParseAddr("8.8.8.8"),
				netip.MustParseAddr("10.0.0.8"),
			}}),
		)
		_, err := client.Download(t.Context(), "https://example.com/acme/fixture.git", registry.DownloadOpts{})
		if !errors.Is(err, outboundpolicy.ErrBlockedDestination) {
			t.Fatalf("Download() error = %v, want ErrBlockedDestination", err)
		}
		if !errors.Is(err, ErrRepositoryDestinationBlocked) {
			t.Fatalf("Download() error = %v, want ErrRepositoryDestinationBlocked", err)
		}
		if run {
			t.Fatal("git runner executed after a blocked DNS answer")
		}
	})

	t.Run("Should require Git 2.37 before resolving or cloning", func(t *testing.T) {
		t.Parallel()

		resolver := &staticRepositoryResolver{addresses: publicRepositoryAddresses()}
		run := false
		client := NewClient(
			WithLookPath(func(string) (string, error) { return "/usr/bin/git", nil }),
			WithRunner(func(context.Context, string, ...string) error {
				run = true
				return nil
			}),
			withGitVersionProbe(func(context.Context, string) (string, error) {
				return "git version 2.36.6", nil
			}),
			withRepositoryResolver(resolver),
		)
		_, err := client.Download(t.Context(), "https://example.com/acme/fixture.git", registry.DownloadOpts{})
		if !errors.Is(err, ErrGitVersionUnsupported) {
			t.Fatalf("Download() error = %v, want ErrGitVersionUnsupported", err)
		}
		if resolver.calls != 0 || run {
			t.Fatalf("resolver calls = %d, runner called = %v, want zero and false", resolver.calls, run)
		}
	})

	t.Run("Should reject compressed archives at the producer boundary and remove temp state", func(t *testing.T) {
		t.Parallel()

		archiveTempDir := t.TempDir()
		client := newFixtureGitClient(t, archiveTempDir, 1)
		_, err := client.Download(t.Context(), "https://example.com/acme/fixture.git", registry.DownloadOpts{
			MaxArchiveSize: 16,
		})
		if !errors.Is(err, registry.ErrArchiveTooLargeCompressed) {
			t.Fatalf("Download() error = %v, want ErrArchiveTooLargeCompressed", err)
		}
		assertEmptyDirectory(t, archiveTempDir)
	})

	t.Run("Should reject repository trees above the file count budget", func(t *testing.T) {
		t.Parallel()

		archiveTempDir := t.TempDir()
		client := newFixtureGitClient(t, archiveTempDir, 2)
		client.maxFileCount = 1
		_, err := client.Download(t.Context(), "https://example.com/acme/fixture.git", registry.DownloadOpts{})
		if !errors.Is(err, ErrRepositoryTooManyFiles) {
			t.Fatalf("Download() error = %v, want ErrRepositoryTooManyFiles", err)
		}
		assertEmptyDirectory(t, archiveTempDir)
	})

	t.Run("Should reject repository trees above the uncompressed byte budget", func(t *testing.T) {
		t.Parallel()

		archiveTempDir := t.TempDir()
		client := newFixtureGitClient(t, archiveTempDir, 1)
		client.maxUncompressedSize = 128
		_, err := client.Download(t.Context(), "https://example.com/acme/fixture.git", registry.DownloadOpts{})
		if !errors.Is(err, ErrRepositoryTooLarge) {
			t.Fatalf("Download() error = %v, want ErrRepositoryTooLarge", err)
		}
		assertEmptyDirectory(t, archiveTempDir)
	})

	t.Run("Should return a deterministic diagnostic when git is unavailable", func(t *testing.T) {
		t.Parallel()

		client := NewClient(WithLookPath(func(string) (string, error) {
			return "", exec.ErrNotFound
		}))
		_, err := client.Download(t.Context(), "https://example.com/acme/fixture.git", registry.DownloadOpts{})
		if !errors.Is(err, ErrGitUnavailable) {
			t.Fatalf("Download() error = %v, want ErrGitUnavailable", err)
		}
		if !strings.Contains(err.Error(), "install Git") {
			t.Fatalf("Download() error = %q, want install diagnostic", err)
		}
	})
}

func readArchiveFile(t *testing.T, archive []byte, wantName string) []byte {
	t.Helper()

	gzipReader, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		t.Fatalf("gzip.NewReader() error = %v", err)
	}
	t.Cleanup(func() {
		if err := gzipReader.Close(); err != nil {
			t.Errorf("gzip.Reader.Close() error = %v", err)
		}
	})
	tarReader := tar.NewReader(gzipReader)
	for {
		header, err := tarReader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("tar.Reader.Next() error = %v", err)
		}
		if header.Name == wantName {
			content, err := io.ReadAll(tarReader)
			if err != nil {
				t.Fatal(err)
			}
			return content
		}
	}
	t.Fatalf("archive does not contain %q", wantName)
	return nil
}

func newFixtureGitClient(t *testing.T, archiveTempDir string, fileCount int) *Client {
	t.Helper()

	client := NewClient(
		WithLookPath(func(string) (string, error) { return "/usr/bin/git", nil }),
		WithRunner(func(_ context.Context, _ string, args ...string) error {
			checkoutDir := args[len(args)-1]
			if err := os.MkdirAll(checkoutDir, 0o755); err != nil {
				return err
			}
			for index := range fileCount {
				name := filepath.Join(checkoutDir, fmt.Sprintf("fixture-%d.txt", index))
				if err := os.WriteFile(name, []byte(strings.Repeat("x", 256)), 0o600); err != nil {
					return err
				}
			}
			return nil
		}),
		withGitVersionProbe(supportedGitVersion),
		withRepositoryResolver(&staticRepositoryResolver{addresses: publicRepositoryAddresses()}),
	)
	client.archiveTempDir = archiveTempDir
	return client
}

type staticRepositoryResolver struct {
	addresses []netip.Addr
	err       error
	calls     int
}

func (r *staticRepositoryResolver) LookupNetIP(context.Context, string, string) ([]netip.Addr, error) {
	r.calls++
	return append([]netip.Addr(nil), r.addresses...), r.err
}

func supportedGitVersion(context.Context, string) (string, error) {
	return "git version 2.37.0", nil
}

func publicRepositoryAddresses() []netip.Addr {
	return []netip.Addr{netip.MustParseAddr("8.8.8.8")}
}

func assertEmptyDirectory(t *testing.T, path string) {
	t.Helper()

	entries, err := os.ReadDir(path)
	if err != nil {
		t.Fatalf("os.ReadDir(%q) error = %v", path, err)
	}
	if len(entries) != 0 {
		t.Fatalf("os.ReadDir(%q) returned %d entries, want empty", path, len(entries))
	}
}

func TestClientSearch(t *testing.T) {
	t.Parallel()

	t.Run("Should compare only semantic Git tags through the pinned endpoint", func(t *testing.T) {
		t.Parallel()
		const repository = "https://example.com/acme/demo"
		client := newFixtureGitClient(t, t.TempDir(), 0)
		calls := 0
		commit := strings.Repeat("c", 40)
		client.output = func(_ context.Context, executable string, args ...string) (string, error) {
			calls++
			command := strings.Join(args, " ")
			if executable != "/usr/bin/git" || !strings.HasSuffix(command, "ls-remote --tags -- "+repository) ||
				!strings.Contains(
					command,
					"http.curloptResolve=+example.com:443:",
				) || !strings.Contains(command, "http.followRedirects=false") {
				t.Fatalf("tag lookup = %q %s", executable, command)
			}
			return "a\trefs/tags/v1.9.9\nb\trefs/tags/main\n" + commit + "\trefs/tags/1.10.0\nd\trefs/heads/v4.0.0\n", nil
		}
		multi := registry.NewMultiRegistry(nil, client)
		update, err := multi.CheckUpdate(t.Context(), repository, "v1.9.9")
		if err != nil || !update.HasUpdate || update.LatestVersion != "1.10.0" ||
			update.GitCommit != commit || calls != 1 {
			t.Fatalf("update = %#v, %v, calls = %d", update, err, calls)
		}
		branch, err := multi.CheckUpdate(t.Context(), repository, "main")
		if err != nil || branch.HasUpdate || branch.LatestVersion != "" || calls != 1 {
			t.Fatalf("branch = %#v, %v, calls = %d", branch, err, calls)
		}
	})

	t.Run("Should refuse a malformed tag commit without a branch fallback", func(t *testing.T) {
		t.Parallel()
		client := newFixtureGitClient(t, t.TempDir(), 0)
		client.output = func(context.Context, string, ...string) (string, error) {
			return "bad\trefs/tags/v2.0.0\n", nil
		}
		multi := registry.NewMultiRegistry(nil, client)
		if update, err := multi.CheckUpdate(
			t.Context(),
			"https://example.com/acme/demo",
			"1.0.0",
		); err == nil || !strings.Contains(err.Error(), "gitsrc: invalid release tag commit") || update != nil {
			t.Fatalf("malformed tag = %+v, %v", update, err)
		}
	})

	t.Run("Should report search as unsupported", func(t *testing.T) {
		t.Parallel()

		client := NewClient()
		_, err := client.Search(t.Context(), "fixture", registry.SearchOpts{})
		if !errors.Is(err, registry.ErrNotSupported) {
			t.Fatalf("Search() error = %v, want ErrNotSupported", err)
		}
	})
}

func TestHexadecimalNamedRefs(t *testing.T) {
	t.Parallel()

	for _, namespace := range []string{"heads", "tags"} {
		t.Run("Should preserve hexadecimal "+namespace+" refs", func(t *testing.T) {
			t.Parallel()
			client := newFixtureGitClient(t, t.TempDir(), 1)
			WithCheckoutTempDir(t.TempDir())(client)
			client.run = func(context.Context, string, ...string) error { return nil }
			commit := strings.Repeat("b", 40)
			client.output = func(_ context.Context, _ string, args ...string) (string, error) {
				if slices.Contains(args, "for-each-ref") {
					return "refs/" + namespace + "/deadbee\n", nil
				}
				return commit, nil
			}
			checkout, err := client.Checkout(t.Context(), "https://example.com/acme/repo", "deadbee")
			if err != nil {
				t.Fatal(err)
			}
			if err := checkout.Close(); err != nil {
				t.Fatal(err)
			}
			if checkout.Commit != commit {
				t.Fatal("named ref changed commit")
			}
		})
	}
}
