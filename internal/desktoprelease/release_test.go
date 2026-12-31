package desktoprelease

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestReleasePolicy(t *testing.T) {
	t.Parallel()

	t.Run("Should let stable releases serve the apps of the frozen beta channel", func(t *testing.T) {
		t.Parallel()
		if err := ValidateDesktopChannel(ChannelStable); err != nil {
			t.Fatalf("ValidateDesktopChannel(stable) error = %v", err)
		}
		stable, err := CompatibilityChannels(ChannelStable)
		if err != nil || !slices.Equal(stable, []string{ChannelStable, ChannelBeta}) {
			t.Fatalf("CompatibilityChannels(stable) = %v, %v", stable, err)
		}
		beta, err := CompatibilityChannels(ChannelBeta)
		if err != nil || !slices.Equal(beta, []string{ChannelBeta}) {
			t.Fatalf("CompatibilityChannels(beta) = %v, %v", beta, err)
		}
		_, err = CompatibilityChannels("nightly")
		assertErrorContains(t, err, "unsupported channel")
	})

	t.Run("Should keep serving the oldest live app across every compatibility channel", func(t *testing.T) {
		t.Parallel()
		minimum, err := MinAppVersion("0.4.0", []string{"", "0.3.0-beta.39"})
		if err != nil || minimum != "0.3.0-beta.39" {
			t.Fatalf("MinAppVersion(first stable after the bridge) = %q, %v", minimum, err)
		}
		minimum, err = MinAppVersion("0.4.1", []string{"0.4.0", "0.4.0"})
		if err != nil || minimum != "0.4.0" {
			t.Fatalf("MinAppVersion(steady) = %q, %v", minimum, err)
		}
		minimum, err = MinAppVersion("0.4.0", nil)
		if err != nil || minimum != "0.4.0" {
			t.Fatalf("MinAppVersion(first) = %q, %v", minimum, err)
		}
		_, err = MinAppVersion("0.4.0", []string{"latest"})
		assertErrorContains(t, err, "live feed version")
	})

	t.Run("Should require candidates to cross strict prerelease boundaries", func(t *testing.T) {
		t.Parallel()
		if err := AssertStrictlyGreater("0.4.0-beta.10", "0.4.0-beta.9"); err != nil {
			t.Fatalf("AssertStrictlyGreater(valid) error = %v", err)
		}
		for _, candidate := range []struct {
			name    string
			version string
		}{
			{name: "Should reject an equal version", version: "0.4.0-beta.9"},
			{name: "Should reject an older prerelease", version: "0.4.0-beta.8"},
			{name: "Should reject an older release", version: "0.3.99"},
		} {
			t.Run(candidate.name, func(t *testing.T) {
				t.Parallel()
				assertErrorContains(t, AssertStrictlyGreater(candidate.version, "0.4.0-beta.9"), "strictly greater")
			})
		}
	})

	t.Run("Should enforce the previous-generation compatibility ceiling", func(t *testing.T) {
		t.Parallel()
		if err := AssertCompatibleWithPrevious("0.4.0-beta.9", "0.4.0-beta.9"); err != nil {
			t.Fatalf("AssertCompatibleWithPrevious(equal) error = %v", err)
		}
		assertErrorContains(
			t,
			AssertCompatibleWithPrevious("0.4.0-beta.10", "0.4.0-beta.9"),
			"exceeds previous channel app version",
		)
	})
}

func TestDesktopArtifactInventory(t *testing.T) {
	t.Parallel()
	const version = "0.4.0-beta.2"
	want := []string{
		"CompozyOS-0.4.0-beta.2-linux-x64.AppImage",
		"CompozyOS-0.4.0-beta.2-linux-x64.deb",
		"CompozyOS-0.4.0-beta.2-linux-x64.pacman",
		"CompozyOS-0.4.0-beta.2-mac-arm64.dmg",
		"CompozyOS-0.4.0-beta.2-mac-arm64.zip",
		"CompozyOS-0.4.0-beta.2-mac-x64.dmg",
		"CompozyOS-0.4.0-beta.2-mac-x64.zip",
		"CompozyOS-0.4.0-beta.2-win-x64.exe",
		"CompozyOS-0.4.0-beta.2-win-x64.exe.blockmap",
	}
	got := DesktopArtifactNames(version, false)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("DesktopArtifactNames() = %v, want %v", got, want)
	}

	for _, test := range []struct {
		name        string
		wantMessage string
		mutate      func(*testing.T, string)
	}{
		{name: "Should reject a missing package", wantMessage: "artifact inventory", mutate: func(t *testing.T, dir string) {
			t.Helper()
			removeTestFile(t, filepath.Join(dir, want[0]))
		}},
		{name: "Should reject an extra package", wantMessage: "artifact inventory", mutate: func(t *testing.T, dir string) {
			t.Helper()
			writeTestFile(t, filepath.Join(dir, "unexpected.zip"), []byte("extra"))
		}},
		{name: "Should reject an empty package", wantMessage: "is not a non-empty regular file", mutate: func(t *testing.T, dir string) {
			t.Helper()
			writeTestFile(t, filepath.Join(dir, want[0]), nil)
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writeDesktopArtifacts(t, dir, version, false)
			test.mutate(t, dir)
			assertErrorContains(t, AssertExactDesktopInventory(t.Context(), dir, version, false), test.wantMessage)
		})
	}
}

func TestGitHubBackendSafety(t *testing.T) {
	t.Parallel()

	t.Run("Should reject a plaintext GitHub API URL", func(t *testing.T) {
		t.Parallel()
		_, err := NewGitHubBackend(httpDoerFunc(func(*http.Request) (*http.Response, error) {
			return nil, errors.New("request should not be sent")
		}), "http://api.github.test", "compozy/compozy", "secret")
		assertErrorContains(t, err, "must be an HTTPS origin")
	})

	t.Run("Should remove a retired channel feed from the Git tree", func(t *testing.T) {
		t.Parallel()
		removed := false
		backend := &GitHubBackend{
			client: httpDoerFunc(func(request *http.Request) (*http.Response, error) {
				response := `{"sha":"new-commit"}`
				switch {
				case strings.HasSuffix(request.URL.Path, "/git/commits/parent"):
					response = `{"tree":{"sha":"parent-tree"}}`
				case strings.HasSuffix(request.URL.Path, "/git/trees"):
					var payload struct {
						Tree []map[string]any `json:"tree"`
					}
					if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
						t.Fatalf("decode tree request: %v", err)
					}
					if len(payload.Tree) != 1 {
						t.Fatalf("tree entries = %v, want one feed removal", payload.Tree)
					}
					entry := payload.Tree[0]
					sha, present := entry[githubObjectSHAKey]
					removed = entry["path"] == "desktop/latest.yml" && present && sha == nil
				}
				return &http.Response{
					StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(response)),
				}, nil
			}),
			apiURL: "https://api.github.test", repository: "compozy/compozy", token: "secret",
		}
		_, err := backend.Commit(t.Context(), CommitRequest{
			ParentSHA: "parent", Files: map[string][]byte{"desktop/latest.yml": nil},
		})
		if err != nil || !removed {
			t.Fatalf("Commit(feed removal) error = %v, removed = %v", err, removed)
		}
	})

	t.Run("Should verify remote bytes against both release and channel digests", func(t *testing.T) {
		t.Parallel()
		contents := []byte("desktop-payload")
		digest := sha256.Sum256(contents)
		manifestDigest := sha512.Sum512(contents)
		backend := &GitHubBackend{
			client: httpDoerFunc(func(request *http.Request) (*http.Response, error) {
				if strings.Contains(request.URL.Path, "/releases/tags/") {
					payload := fmt.Sprintf(
						`{"assets":[{"id":42,"name":"CompozyOS.exe","size":%d,"digest":"sha256:%s"}]}`,
						len(contents),
						hex.EncodeToString(digest[:]),
					)
					return &http.Response{
						StatusCode: http.StatusOK,
						Body:       io.NopCloser(strings.NewReader(payload)),
					}, nil
				}
				if got := request.Header.Get("Accept"); got != "application/octet-stream" {
					t.Fatalf("Accept = %q, want application/octet-stream", got)
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(string(contents))),
				}, nil
			}),
			apiURL: "https://api.github.test", repository: "compozy/compozy", token: "secret",
		}
		artifact := Artifact{
			Name: "CompozyOS.exe", SHA256: hex.EncodeToString(digest[:]), Size: int64(len(contents)),
			expectedSHA512: base64.StdEncoding.EncodeToString(manifestDigest[:]),
		}
		// Invariant: hexadecimal case does not change integrity; owner: GitHub asset verification.
		for _, expected := range []string{artifact.SHA256, strings.ToUpper(artifact.SHA256)} {
			artifact.SHA256 = expected
			if err := backend.VerifyAsset(t.Context(), "1.0.0", artifact); err != nil {
				t.Fatalf("VerifyAsset(%q) error = %v", expected, err)
			}
		}
		artifact.expectedSHA512 = base64.StdEncoding.EncodeToString(make([]byte, sha512.Size))
		assertErrorContains(t, backend.VerifyAsset(t.Context(), "1.0.0", artifact), "channel manifest digest")
	})

	t.Run("Should scan every GitHub audit page", func(t *testing.T) {
		t.Parallel()
		pages := 0
		backend := &GitHubBackend{
			client: httpDoerFunc(func(request *http.Request) (*http.Response, error) {
				pages++
				page := request.URL.Query().Get("page")
				count := githubCommitPageSize
				if page == "2" {
					count = 1
				}
				commits := make([]githubAuditCommit, count)
				for index := range commits {
					commits[index].SHA = fmt.Sprintf("page-%s-commit-%d", page, index)
				}
				body, err := json.Marshal(commits)
				if err != nil {
					t.Fatalf("json.Marshal(commits) error = %v", err)
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(string(body))),
				}, nil
			}),
			apiURL: "https://api.github.test", repository: "compozy/compozy", token: "secret",
		}
		visited := 0
		err := backend.walkAuditCommits(t.Context(), "channel-beta", func(githubAuditCommit) (bool, error) {
			visited++
			return false, nil
		})
		if err != nil {
			t.Fatalf("walkAuditCommits() error = %v", err)
		}
		if pages != 2 || visited != githubCommitPageSize+1 {
			t.Fatalf("pages = %d, visited = %d, want 2 and %d", pages, visited, githubCommitPageSize+1)
		}
	})
}

func TestChannelAuthority(t *testing.T) {
	t.Parallel()

	t.Run("Should bootstrap an empty channel", func(t *testing.T) {
		t.Parallel()
		backend := newFakeAuthorityBackend(t, "")
		authority := mustAuthority(t, backend)
		assetDir, channelDir := writeReleaseFixture(t, "1.0.0-beta.1", "1.0.0-beta.1")
		result, err := authority.Publish(t.Context(), PublishRequest{
			OperationID: "publish-bootstrap", Channel: ChannelBeta, Version: "1.0.0-beta.1",
			AssetDir: assetDir, ChannelDir: channelDir, PublishedAt: testTime(),
		})
		if err != nil {
			t.Fatalf("Publish() error = %v", err)
		}
		if result.ChannelRefBefore != "" || result.ChannelRefAfter == "" {
			t.Fatalf("Publish() refs = %q -> %q, want empty -> commit", result.ChannelRefBefore, result.ChannelRefAfter)
		}
	})

	t.Run("Should publish both stable Mac feeds in the same verified generation", func(t *testing.T) {
		t.Parallel()
		backend := newFakeAuthorityBackend(t, "")
		authority := mustAuthority(t, backend)
		assets, channel := writeReleaseFixture(t, "1.0.0", "1.0.0")
		result, err := authority.Publish(t.Context(), PublishRequest{
			OperationID: "publish-bridge", Channel: ChannelStable, Version: "1.0.0",
			AssetDir: assets, ChannelDir: channel, PublishedAt: testTime(),
		})
		if err != nil {
			t.Fatal(err)
		}
		files := backend.commits[result.ChannelRefAfter].Files
		manifest := files["desktop/latest-mac.yml"]
		if len(manifest) == 0 || !bytes.Equal(manifest, files["desktop/mac/latest-mac.yml"]) {
			t.Fatal("the stable Mac feeds do not contain the same bridge manifest")
		}
		backend.assertAllVerificationPrecedesCAS(t)
	})

	t.Run("Should verify every payload before the channel ref CAS", func(t *testing.T) {
		t.Parallel()
		backend := newFakeAuthorityBackend(t, "1.0.0-beta.1")
		authority := mustAuthority(t, backend)
		assetDir, channelDir := writeReleaseFixture(t, "1.0.0-beta.2", "1.0.0-beta.1")
		result, err := authority.Publish(t.Context(), PublishRequest{
			OperationID: "publish-002", Channel: ChannelBeta, Version: "1.0.0-beta.2",
			AssetDir: assetDir, ChannelDir: channelDir, PublishedAt: testTime(),
		})
		if err != nil {
			t.Fatalf("Publish() error = %v", err)
		}
		if result.Outcome != "published" || result.AuditCommit != result.ChannelRefAfter {
			t.Fatalf("Publish() result = %#v", result)
		}
		if len(result.VerifiedInventory) != 10 {
			t.Fatalf("Publish() verified inventory = %v, want nine packages and compat.json", result.VerifiedInventory)
		}
		backend.mu.Lock()
		pacmanVerified := slices.Contains(backend.events, "verify:"+linuxPacmanArtifactName("1.0.0-beta.2"))
		backend.mu.Unlock()
		if !pacmanVerified {
			t.Fatal("Publish() did not verify the remote pacman package")
		}
		backend.assertAllVerificationPrecedesCAS(t)
	})

	t.Run("Should publish and retry a generation without Windows packages", func(t *testing.T) {
		t.Parallel()

		const version = "1.0.0-beta.2"
		const previous = "1.0.0-beta.1"
		backend := newFakeAuthorityBackend(t, previous)
		authority := mustAuthority(t, backend)
		assetDir, channelDir := writeReleaseFixtureForPlatforms(t, version, previous, true)
		request := PublishRequest{
			OperationID: "publish-without-windows", Channel: ChannelBeta, Version: version,
			AssetDir: assetDir, ChannelDir: channelDir, PublishedAt: testTime(), WithoutWindows: new(true),
		}

		result, err := authority.Publish(t.Context(), request)
		if err != nil || result.Outcome != "published" || len(result.VerifiedInventory) != 8 {
			t.Fatalf("Publish() = %#v, %v, want seven packages and compat.json", result, err)
		}
		files := backend.commits[result.ChannelRefAfter].Files
		if _, exists := files[path.Join(ChannelDirectory, ManifestWindows)]; exists {
			t.Fatal("publication retained the previous generation's Windows manifest")
		}
		for _, name := range []string{ManifestMac, ManifestLinux, GenerationFile} {
			if len(files[path.Join(ChannelDirectory, name)]) == 0 {
				t.Fatalf("publication omitted %s", name)
			}
		}
		backend.assertAllVerificationPrecedesCAS(t)

		retry, err := authority.Publish(t.Context(), request)
		if err != nil || retry.Outcome != "already_completed" || retry.ChannelRefAfter != result.ChannelRefAfter {
			t.Fatalf("Publish(retry) = %#v, %v, want already completed at %s", retry, err, result.ChannelRefAfter)
		}
		request.WithoutWindows = new(false)
		if _, err := authority.Publish(t.Context(), request); CodeOf(err) != ErrorVerificationFailed {
			t.Fatalf("Publish(retry with Windows) = %v, want verification failure", err)
		}
	})

	t.Run("Should refuse manifests from a different generation", func(t *testing.T) {
		t.Parallel()
		backend := newFakeAuthorityBackend(t, "1.0.0-beta.1")
		authority := mustAuthority(t, backend)
		assetDir, channelDir := writeReleaseFixture(t, "1.0.0-beta.2", "1.0.0-beta.1")
		writeTestFile(t, filepath.Join(channelDir, ManifestLinux), linuxManifestFixture("1.0.0-beta.1"))
		before := backend.head
		_, err := authority.Publish(t.Context(), PublishRequest{
			OperationID: "publish-wrong-manifest", Channel: ChannelBeta, Version: "1.0.0-beta.2",
			AssetDir: assetDir, ChannelDir: channelDir, PublishedAt: testTime(),
		})
		if CodeOf(err) != ErrorVerificationFailed || backend.head != before {
			t.Fatalf("Publish() error = %v, head = %s, want verification failure at %s", err, backend.head, before)
		}
		assertErrorContains(t, err, "does not match generation")
	})

	t.Run("Should refuse manifest integrity that does not match the payload", func(t *testing.T) {
		t.Parallel()
		backend := newFakeAuthorityBackend(t, "1.0.0-beta.1")
		authority := mustAuthority(t, backend)
		assetDir, channelDir := writeReleaseFixture(t, "1.0.0-beta.2", "1.0.0-beta.1")
		manifest := string(linuxManifestFixtureForAssets(t, assetDir, "1.0.0-beta.2"))
		manifest = strings.Replace(manifest, "sha512: ", "sha512: tampered", 1)
		writeTestFile(t, filepath.Join(channelDir, ManifestLinux), []byte(manifest))

		_, err := authority.Publish(t.Context(), PublishRequest{
			OperationID: "publish-wrong-integrity", Channel: ChannelBeta, Version: "1.0.0-beta.2",
			AssetDir: assetDir, ChannelDir: channelDir, PublishedAt: testTime(),
		})
		if CodeOf(err) != ErrorVerificationFailed {
			t.Fatalf("CodeOf(Publish error) = %q, want %q; error = %v", CodeOf(err), ErrorVerificationFailed, err)
		}
		assertErrorContains(t, err, "integrity does not match")
	})

	t.Run("Should refuse manifest assets from another repository", func(t *testing.T) {
		t.Parallel()
		backend := newFakeAuthorityBackend(t, "1.0.0-beta.1")
		authority := mustAuthority(t, backend)
		assetDir, channelDir := writeReleaseFixture(t, "1.0.0-beta.2", "1.0.0-beta.1")
		manifest := string(linuxManifestFixtureForAssets(t, assetDir, "1.0.0-beta.2"))
		manifest = strings.Replace(manifest, "github.com/compozy/compozy", "github.com/attacker/repository", 1)
		writeTestFile(t, filepath.Join(channelDir, ManifestLinux), []byte(manifest))

		_, err := authority.Publish(t.Context(), PublishRequest{
			OperationID: "publish-wrong-repository", Channel: ChannelBeta, Version: "1.0.0-beta.2",
			AssetDir: assetDir, ChannelDir: channelDir, PublishedAt: testTime(),
		})
		if CodeOf(err) != ErrorVerificationFailed {
			t.Fatalf("CodeOf(Publish error) = %q, want %q; error = %v", CodeOf(err), ErrorVerificationFailed, err)
		}
		assertErrorContains(t, err, "not an immutable GitHub release URL")
	})

	t.Run("Should refuse an empty desktop payload", func(t *testing.T) {
		t.Parallel()
		backend := newFakeAuthorityBackend(t, "1.0.0-beta.1")
		authority := mustAuthority(t, backend)
		assetDir, channelDir := writeReleaseFixture(t, "1.0.0-beta.2", "1.0.0-beta.1")
		emptyName := DesktopArtifactNames("1.0.0-beta.2", false)[0]
		writeTestFile(t, filepath.Join(assetDir, emptyName), nil)

		_, err := authority.Publish(t.Context(), PublishRequest{
			OperationID: "publish-empty-payload", Channel: ChannelBeta, Version: "1.0.0-beta.2",
			AssetDir: assetDir, ChannelDir: channelDir, PublishedAt: testTime(),
		})
		if CodeOf(err) != ErrorInventoryIncomplete {
			t.Fatalf("CodeOf(Publish error) = %q, want %q; error = %v", CodeOf(err), ErrorInventoryIncomplete, err)
		}
		assertErrorContains(t, err, "is empty")
	})

	t.Run("Should keep the provider on a complete generation across interruption and repair", func(t *testing.T) {
		t.Parallel()
		backend := newFakeAuthorityBackend(t, "1.0.0-beta.1")
		authority := mustAuthority(t, backend)
		provider := httptest.NewServer(http.HandlerFunc(backend.serveChannelFile))
		t.Cleanup(provider.Close)

		backend.failVerification = true
		assetDir, channelDir := writeReleaseFixture(t, "1.0.0-beta.2", "1.0.0-beta.1")
		_, err := authority.Publish(t.Context(), PublishRequest{
			OperationID: "publish-interrupted", Channel: ChannelBeta, Version: "1.0.0-beta.2",
			AssetDir: assetDir, ChannelDir: channelDir, PublishedAt: testTime(),
		})
		if CodeOf(err) != ErrorVerificationFailed {
			t.Fatalf(
				"CodeOf(interrupted Publish error) = %q, want %q; error = %v",
				CodeOf(err),
				ErrorVerificationFailed,
				err,
			)
		}
		assertProviderGeneration(t, provider.URL, "1.0.0-beta.1")

		backend.failVerification = false
		_, err = authority.Publish(t.Context(), PublishRequest{
			OperationID: "publish-complete", Channel: ChannelBeta, Version: "1.0.0-beta.2",
			AssetDir: assetDir, ChannelDir: channelDir, PublishedAt: testTime(),
		})
		if err != nil {
			t.Fatalf("Publish() error = %v", err)
		}
		assertProviderGeneration(t, provider.URL, "1.0.0-beta.2")

		result, err := authority.Repair(t.Context(), RepairRequest{
			OperationID: "repair-provider", Channel: ChannelBeta, Version: "1.0.0-beta.1", PublishedAt: testTime(),
		})
		if err != nil {
			t.Fatalf("Repair() error = %v", err)
		}
		if result.AuditCommit == "" || result.ChannelRefAfter != result.AuditCommit {
			t.Fatalf("Repair() result = %#v, want an audited channel commit", result)
		}
		assertProviderGeneration(t, provider.URL, "1.0.0-beta.1")
	})

	t.Run("Should return channel_cas_conflict after a lost race", func(t *testing.T) {
		t.Parallel()
		backend := newFakeAuthorityBackend(t, "1.0.0-beta.1")
		backend.casConflict = true
		authority := mustAuthority(t, backend)
		assetDir, channelDir := writeReleaseFixture(t, "1.0.0-beta.2", "1.0.0-beta.1")
		_, err := authority.Publish(t.Context(), PublishRequest{
			OperationID: "publish-race", Channel: ChannelBeta, Version: "1.0.0-beta.2",
			AssetDir: assetDir, ChannelDir: channelDir, PublishedAt: testTime(),
		})
		if CodeOf(err) != ErrorChannelCASConflict {
			t.Fatalf("CodeOf(Publish error) = %q, want %q; error = %v", CodeOf(err), ErrorChannelCASConflict, err)
		}
	})

	t.Run("Should converge when the same operation is rerun", func(t *testing.T) {
		t.Parallel()
		backend := newFakeAuthorityBackend(t, "1.0.0-beta.1")
		authority := mustAuthority(t, backend)
		assetDir, channelDir := writeReleaseFixture(t, "1.0.0-beta.2", "1.0.0-beta.1")
		request := PublishRequest{
			OperationID: "publish-idempotent", Channel: ChannelBeta, Version: "1.0.0-beta.2",
			AssetDir: assetDir, ChannelDir: channelDir, PublishedAt: testTime(),
		}
		if _, err := authority.Publish(t.Context(), request); err != nil {
			t.Fatalf("first Publish() error = %v", err)
		}
		commitsBefore := backend.commitCount()
		result, err := authority.Publish(t.Context(), request)
		if err != nil {
			t.Fatalf("second Publish() error = %v", err)
		}
		if result.Outcome != "already_completed" || backend.commitCount() != commitsBefore {
			t.Fatalf("idempotent result = %#v, commits = %d, want %d", result, backend.commitCount(), commitsBefore)
		}
	})

	for _, mismatch := range []struct {
		name      string
		operation string
		version   string
	}{
		{name: "Should reject an operation id reused for another version", operation: operationPublish, version: "1.0.0-beta.3"},
		{name: "Should reject an operation id reused for another action", operation: operationRepair, version: "1.0.0-beta.2"},
	} {
		t.Run(mismatch.name, func(t *testing.T) {
			t.Parallel()
			backend := newFakeAuthorityBackend(t, "1.0.0-beta.1")
			authority := mustAuthority(t, backend)
			assetDir, channelDir := writeReleaseFixture(t, "1.0.0-beta.2", "1.0.0-beta.1")
			operationID := "publish-reused"
			_, err := authority.Publish(t.Context(), PublishRequest{
				OperationID: operationID, Channel: ChannelBeta, Version: "1.0.0-beta.2",
				AssetDir: assetDir, ChannelDir: channelDir, PublishedAt: testTime(),
			})
			if err != nil {
				t.Fatalf("initial Publish() error = %v", err)
			}
			if mismatch.operation == operationPublish {
				assetDir, channelDir = writeReleaseFixture(t, mismatch.version, "1.0.0-beta.2")
				_, err = authority.Publish(t.Context(), PublishRequest{
					OperationID: operationID, Channel: ChannelBeta, Version: mismatch.version,
					AssetDir: assetDir, ChannelDir: channelDir, PublishedAt: testTime(),
				})
			} else {
				_, err = authority.Repair(t.Context(), RepairRequest{
					OperationID: operationID, Channel: ChannelBeta, Version: mismatch.version, PublishedAt: testTime(),
				})
			}
			if CodeOf(err) != ErrorVerificationFailed {
				t.Fatalf(
					"CodeOf(reused operation error) = %q, want %q; error = %v",
					CodeOf(err),
					ErrorVerificationFailed,
					err,
				)
			}
			assertErrorContains(t, err, "already belongs to publish 1.0.0-beta.2")
		})
	}

	t.Run("Should retry and restore a pre-Windows generation without keeping a newer Windows feed", func(t *testing.T) {
		t.Parallel()
		const version = "1.0.0-beta.1"
		backend := newFakeAuthorityBackend(t, version)
		legacy := backend.commits[backend.head]
		delete(legacy.Files, path.Join(ChannelDirectory, ManifestWindows))
		delete(backend.releases[version], "CompozyOS-"+version+"-win-x64.exe")
		delete(backend.releases[version], "CompozyOS-"+version+"-win-x64.exe.blockmap")
		authority := mustAuthority(t, backend)
		result, err := authority.Publish(t.Context(), PublishRequest{
			OperationID: legacy.Generation.OperationID, Channel: ChannelBeta, Version: version, PublishedAt: testTime(),
		})
		if err != nil || result.Outcome != "already_completed" || len(result.VerifiedInventory) != 8 {
			t.Fatalf("retry historical Publish() = %#v, %v", result, err)
		}
		backend.seedGeneration(t, "1.0.0-beta.2")
		request := RepairRequest{
			OperationID: "repair-pre-windows", Channel: ChannelBeta, Version: version, PublishedAt: testTime(),
		}
		result, err = authority.Repair(t.Context(), request)
		if err != nil {
			t.Fatalf("Repair(historical) error = %v", err)
		}
		files := backend.commits[result.AuditCommit].Files
		if _, present := files[path.Join(ChannelDirectory, ManifestWindows)]; present {
			t.Fatal("Repair(historical) retained a Windows feed from the replaced generation")
		}
		macPath := path.Join(ChannelDirectory, ManifestMac)
		if !bytes.Equal(files[macPath], legacy.Files[macPath]) {
			t.Fatal("Repair(historical) did not restore the original macOS feed")
		}
		result, err = authority.Repair(t.Context(), request)
		if err != nil || result.Outcome != "already_completed" {
			t.Fatalf("retry historical Repair() = %#v, %v", result, err)
		}
	})

	// Invariant: rollback cannot restore a Windows feed whose installer digest changed.
	// Owner: channel authority; canonical suite: TestChannelAuthority.
	t.Run("Should refuse a Windows repair whose manifest no longer matches remote bytes", func(t *testing.T) {
		t.Parallel()
		backend := newFakeAuthorityBackend(t, "1.0.0-beta.1")
		before := backend.head
		commit := backend.commits[before]
		name := path.Join(ChannelDirectory, ManifestWindows)
		manifest, err := decodeUpdateManifest(commit.Files[name], ManifestWindows)
		if err != nil {
			t.Fatal(err)
		}
		commit.Files[name] = bytes.ReplaceAll(
			commit.Files[name],
			[]byte(manifest.Files[0].SHA512),
			[]byte(base64.StdEncoding.EncodeToString(make([]byte, sha512.Size))),
		)
		_, err = mustAuthority(t, backend).Repair(t.Context(), RepairRequest{
			OperationID: "repair-tampered-windows",
			Channel:     ChannelBeta,
			Version:     "1.0.0-beta.1",
			PublishedAt: testTime(),
		})
		if CodeOf(err) != ErrorVerificationFailed {
			t.Fatalf("Repair() error = %v, want verification failure", err)
		}
		if backend.head != before {
			t.Fatal("failed repair changed the channel head")
		}
	})

	t.Run("Should repair from a known-good generation and refuse missing assets", func(t *testing.T) {
		t.Parallel()
		backend := newFakeAuthorityBackend(t, "1.0.0-beta.1")
		authority := mustAuthority(t, backend)
		knownGood := backend.head
		backend.seedGeneration(t, "1.0.0-beta.2")
		result, err := authority.Repair(t.Context(), RepairRequest{
			OperationID: "repair-001", Channel: ChannelBeta, Version: "1.0.0-beta.1", PublishedAt: testTime(),
		})
		if err != nil {
			t.Fatalf("Repair() error = %v", err)
		}
		if result.Outcome != "repaired" || backend.commits[result.AuditCommit].Generation.SourceCommit != knownGood {
			t.Fatalf("Repair() result = %#v", result)
		}

		backend = newFakeAuthorityBackend(t, "1.0.0-beta.1")
		delete(backend.releases["1.0.0-beta.1"], DesktopArtifactNames("1.0.0-beta.1", false)[0])
		authority = mustAuthority(t, backend)
		_, err = authority.Repair(t.Context(), RepairRequest{
			OperationID: "repair-missing", Channel: ChannelBeta, Version: "1.0.0-beta.1", PublishedAt: testTime(),
		})
		if CodeOf(err) != ErrorInventoryIncomplete {
			t.Fatalf("CodeOf(Repair error) = %q, want %q; error = %v", CodeOf(err), ErrorInventoryIncomplete, err)
		}

		backend = newFakeAuthorityBackend(t, "1.0.0-beta.1")
		delete(backend.releases["1.0.0-beta.1"], linuxPacmanArtifactName("1.0.0-beta.1"))
		backend.seedGeneration(t, "1.0.0-beta.2")
		authority = mustAuthority(t, backend)
		_, err = authority.Repair(t.Context(), RepairRequest{
			OperationID: "repair-missing-pacman",
			Channel:     ChannelBeta,
			Version:     "1.0.0-beta.1",
			PublishedAt: testTime(),
		})
		if CodeOf(err) != ErrorInventoryIncomplete {
			t.Fatalf(
				"CodeOf(Repair without pacman) = %q, want %q; error = %v",
				CodeOf(err),
				ErrorInventoryIncomplete,
				err,
			)
		}
	})

	t.Run("Should repair a release published before the Arch Linux package", func(t *testing.T) {
		t.Parallel()
		// v0.8.22 is the last published release without the pacman file, independent of the cutoff constant.
		const historical = "0.8.22"
		backend := newFakeAuthorityBackend(t, historical)
		delete(backend.releases[historical], linuxPacmanArtifactName(historical))
		backend.seedGeneration(t, "0.8.23")
		authority := mustAuthority(t, backend)
		result, err := authority.Repair(t.Context(), RepairRequest{
			OperationID: "repair-pre-pacman", Channel: ChannelBeta, Version: historical,
			PublishedAt: testTime(),
		})
		if err != nil || result.Outcome != "repaired" || len(result.VerifiedInventory) != 9 {
			t.Fatalf("Repair(pre-pacman) = %#v, %v", result, err)
		}
	})
}

func TestCompatibilityBumpProtocol(t *testing.T) {
	t.Parallel()
	backend := newFakeAuthorityBackend(t, "1.0.0-beta.1")
	authority := mustAuthority(t, backend)

	badAssets, badChannel := writeReleaseFixture(t, "1.0.0-beta.2", "1.0.0-beta.2")
	_, err := authority.Publish(t.Context(), PublishRequest{
		OperationID: "bad-bump", Channel: ChannelBeta, Version: "1.0.0-beta.2",
		AssetDir: badAssets, ChannelDir: badChannel, PublishedAt: testTime(),
	})
	if CodeOf(err) != ErrorVerificationFailed {
		t.Fatalf("incompatible Publish() code = %q, want %q; error = %v", CodeOf(err), ErrorVerificationFailed, err)
	}

	for _, release := range []struct {
		name    string
		version string
		minimum string
	}{
		{name: "Should publish the first compatible bump", version: "1.0.0-beta.2", minimum: "1.0.0-beta.1"},
		{name: "Should publish the next compatible bump", version: "1.0.0-beta.3", minimum: "1.0.0-beta.2"},
	} {
		t.Run(release.name, func(t *testing.T) {
			assetDir, channelDir := writeReleaseFixture(t, release.version, release.minimum)
			_, err := authority.Publish(t.Context(), PublishRequest{
				OperationID: "publish-" + release.version, Channel: ChannelBeta, Version: release.version,
				AssetDir: assetDir, ChannelDir: channelDir, PublishedAt: testTime(),
			})
			if err != nil {
				t.Fatalf("Publish(%s) error = %v", release.version, err)
			}
		})
	}
}

type fakeAuthorityBackend struct {
	mu               sync.Mutex
	head             string
	commits          map[string]ChannelCommit
	releases         map[string]map[string]Artifact
	events           []string
	nextCommit       int
	casConflict      bool
	failVerification bool
}

func (b *fakeAuthorityBackend) Repository() string {
	return "compozy/compozy"
}

func newFakeAuthorityBackend(t *testing.T, version string) *fakeAuthorityBackend {
	t.Helper()
	backend := &fakeAuthorityBackend{commits: map[string]ChannelCommit{}, releases: map[string]map[string]Artifact{}}
	if version != "" {
		backend.seedGeneration(t, version)
	}
	return backend
}

func (b *fakeAuthorityBackend) seedGeneration(t *testing.T, version string) {
	t.Helper()
	assetDir, channelDir := writeReleaseFixture(t, version, version)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.nextCommit++
	sha := fmt.Sprintf("commit-%d", b.nextCommit)
	generation := Generation{
		OperationID: "seed-" + version, Operation: operationPublish, Version: version,
		MinAppVersion: version, PublishedAt: testTime(),
	}
	files := map[string][]byte{}
	for _, name := range []string{ManifestMac, ManifestLinux, ManifestWindows} {
		contents, err := os.ReadFile(filepath.Join(channelDir, name))
		if err != nil {
			t.Fatal(err)
		}
		files[path.Join(ChannelDirectory, name)] = contents
	}
	bytes, err := canonicalJSON(generation)
	if err != nil {
		t.Fatalf("canonicalJSON(generation) error = %v", err)
	}
	files[path.Join(ChannelDirectory, GenerationFile)] = bytes
	b.commits[sha] = ChannelCommit{SHA: sha, Generation: generation, Files: files}
	b.head = sha
	assets := map[string]Artifact{}
	for _, name := range append(DesktopArtifactNames(version, false), CompatibilityFile) {
		artifact, err := inspectArtifact(filepath.Join(assetDir, name))
		if err != nil {
			t.Fatal(err)
		}
		artifact.expectedSHA512, _, err = inspectManifestIntegrity(filepath.Join(assetDir, name))
		if err != nil {
			t.Fatal(err)
		}
		assets[name] = artifact
	}
	b.releases[version] = assets
}

func (b *fakeAuthorityBackend) ChannelRef(context.Context, string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.head == "" {
		return "", ErrChannelRefNotFound
	}
	return b.head, nil
}

func (b *fakeAuthorityBackend) FindOperation(_ context.Context, _ string, operationID string) (*ChannelCommit, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for sha := b.head; sha != ""; {
		commit := b.commits[sha]
		if commit.Generation.OperationID == operationID {
			commitCopy := commit
			return &commitCopy, nil
		}
		sha = parentOf(commit)
	}
	return nil, nil
}

func (b *fakeAuthorityBackend) Commit(_ context.Context, request CommitRequest) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.events = append(b.events, "commit")
	b.nextCommit++
	sha := fmt.Sprintf("commit-%d", b.nextCommit)
	files := cloneFiles(b.commits[request.ParentSHA].Files)
	for name, contents := range request.Files {
		if contents == nil {
			delete(files, name)
		} else {
			files[name] = slices.Clone(contents)
		}
	}
	files[".parent"] = []byte(request.ParentSHA)
	b.commits[sha] = ChannelCommit{SHA: sha, Generation: request.Generation, Files: files}
	return sha, nil
}

func (b *fakeAuthorityBackend) CompareAndSwapRef(_ context.Context, _ string, expectedSHA, nextSHA string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.events = append(b.events, "cas")
	if b.casConflict || b.head != expectedSHA {
		return ErrCompareAndSwap
	}
	b.head = nextSHA
	return nil
}

func (b *fakeAuthorityBackend) ReleaseInventory(_ context.Context, version string) ([]Artifact, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	assets := b.releases[version]
	result := make([]Artifact, 0, len(assets))
	for _, artifact := range assets {
		result = append(result, artifact)
	}
	return result, nil
}

func (b *fakeAuthorityBackend) UploadAsset(_ context.Context, version, filePath string, artifact Artifact) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.events = append(b.events, "upload:"+artifact.Name)
	if b.releases[version] == nil {
		b.releases[version] = map[string]Artifact{}
	}
	digest, _, err := inspectManifestIntegrity(filePath)
	if err != nil {
		return err
	}
	artifact.expectedSHA512 = digest
	b.releases[version][artifact.Name] = artifact
	return nil
}

func (b *fakeAuthorityBackend) VerifyAsset(_ context.Context, version string, artifact Artifact) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.events = append(b.events, "verify:"+artifact.Name)
	if b.failVerification {
		return errors.New("injected remote verification failure")
	}
	remote, ok := b.releases[version][artifact.Name]
	if !ok || remote.Size != artifact.Size || remote.SHA256 != artifact.SHA256 ||
		(artifact.expectedSHA512 != "" && remote.expectedSHA512 != artifact.expectedSHA512) {
		return fmt.Errorf("remote artifact %s does not match", artifact.Name)
	}
	return nil
}

func (b *fakeAuthorityBackend) serveChannelFile(writer http.ResponseWriter, request *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	name := strings.TrimPrefix(request.URL.Path, "/"+ChannelBranchPrefix+ChannelBeta+"/")
	commit, ok := b.commits[b.head]
	if !ok {
		http.NotFound(writer, request)
		return
	}
	contents, ok := commit.Files[name]
	if !ok {
		http.NotFound(writer, request)
		return
	}
	writer.WriteHeader(http.StatusOK)
	if _, err := writer.Write(contents); err != nil {
		panic(fmt.Sprintf("write provider response: %v", err))
	}
}

func assertProviderGeneration(t *testing.T, providerURL, wantVersion string) {
	t.Helper()
	request, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodGet,
		providerURL+"/"+ChannelBranchPrefix+ChannelBeta+"/"+ChannelDirectory+"/"+GenerationFile,
		http.NoBody,
	)
	if err != nil {
		t.Fatalf("http.NewRequestWithContext() error = %v", err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("provider request error = %v", err)
	}
	contents, readErr := io.ReadAll(response.Body)
	closeErr := response.Body.Close()
	if readErr != nil {
		t.Fatalf("io.ReadAll(provider) error = %v", readErr)
	}
	if closeErr != nil {
		t.Fatalf("provider response close error = %v", closeErr)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("provider status = %d, body = %s", response.StatusCode, contents)
	}
	generation, err := DecodeGeneration(contents)
	if err != nil {
		t.Fatalf("DecodeGeneration(provider) error = %v", err)
	}
	if generation.Version != wantVersion {
		t.Fatalf("provider generation = %s, want %s", generation.Version, wantVersion)
	}
}

func (b *fakeAuthorityBackend) ReadCommit(_ context.Context, sha string) (ChannelCommit, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	commit, ok := b.commits[sha]
	if !ok {
		return ChannelCommit{}, errors.New("commit not found")
	}
	return commit, nil
}

func (b *fakeAuthorityBackend) KnownGood(_ context.Context, _ string, version string) (ChannelCommit, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, commit := range b.commits {
		if commit.Generation.Version == version {
			return commit, nil
		}
	}
	return ChannelCommit{}, errors.New("known-good generation not found")
}

func (b *fakeAuthorityBackend) commitCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.commits)
}

func (b *fakeAuthorityBackend) assertAllVerificationPrecedesCAS(t *testing.T) {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	commit := slices.Index(b.events, "commit")
	cas := slices.Index(b.events, "cas")
	if commit == -1 || cas == -1 || commit >= cas {
		t.Fatalf("authority events = %v, want commit before CAS", b.events)
	}
	for index, event := range b.events {
		if strings.HasPrefix(event, "verify:") && index > commit {
			t.Fatalf("authority events = %v, verification occurred after commit", b.events)
		}
	}
}

func parentOf(commit ChannelCommit) string {
	return string(commit.Files[".parent"])
}

func mustAuthority(t *testing.T, backend AuthorityBackend) *Authority {
	t.Helper()
	authority, err := NewAuthority(backend)
	if err != nil {
		t.Fatalf("NewAuthority() error = %v", err)
	}
	return authority
}

func writeReleaseFixture(t *testing.T, version, minAppVersion string) (string, string) {
	t.Helper()
	return writeReleaseFixtureForPlatforms(t, version, minAppVersion, false)
}

func writeReleaseFixtureForPlatforms(
	t *testing.T, version, minAppVersion string, withoutWindows bool,
) (string, string) {
	t.Helper()
	assetDir := t.TempDir()
	writeDesktopArtifacts(t, assetDir, version, withoutWindows)
	if err := WriteCompatibility(filepath.Join(assetDir, CompatibilityFile), Compatibility{
		RuntimeVersion: version, MinAppVersion: minAppVersion,
	}); err != nil {
		t.Fatalf("WriteCompatibility() error = %v", err)
	}
	artifacts, err := InspectDesktopInventory(t.Context(), assetDir, version, withoutWindows)
	if err != nil {
		t.Fatalf("InspectDesktopInventory() error = %v", err)
	}
	compatibility, err := inspectArtifact(filepath.Join(assetDir, CompatibilityFile))
	if err != nil {
		t.Fatalf("inspectArtifact(compat.json) error = %v", err)
	}
	artifacts = append(artifacts, compatibility)
	var catalog strings.Builder
	for _, artifact := range artifacts {
		if _, err := fmt.Fprintf(&catalog, "%s  %s\n", artifact.SHA256, artifact.Name); err != nil {
			t.Fatalf("fmt.Fprintf(checksums catalog) error = %v", err)
		}
	}
	writeTestFile(t, filepath.Join(assetDir, ChecksumsFile), []byte(catalog.String()))

	channelDir := t.TempDir()
	writeTestFile(t, filepath.Join(channelDir, ManifestMac), macManifestFixtureForAssets(t, assetDir, version))
	writeTestFile(t, filepath.Join(channelDir, ManifestLinux), linuxManifestFixtureForAssets(t, assetDir, version))
	if !withoutWindows {
		writeTestFile(
			t,
			filepath.Join(channelDir, ManifestWindows),
			windowsManifestFixtureForAssets(t, assetDir, version),
		)
	}
	return assetDir, channelDir
}

func writeDesktopArtifacts(t *testing.T, dir, version string, withoutWindows bool) {
	t.Helper()
	for _, name := range DesktopArtifactNames(version, withoutWindows) {
		writeTestFile(t, filepath.Join(dir, name), []byte("artifact:"+name))
	}
}

func macManifestFixtureForAssets(t *testing.T, assetDir, version string) []byte {
	t.Helper()
	arm64Name := "CompozyOS-" + version + "-mac-arm64.zip"
	x64Name := "CompozyOS-" + version + "-mac-x64.zip"
	arm64Digest, arm64Size := manifestIntegrityFixture(t, assetDir, arm64Name)
	x64Digest, x64Size := manifestIntegrityFixture(t, assetDir, x64Name)
	return fmt.Appendf(
		nil,
		"version: %s\nfiles:\n  - url: https://github.com/compozy/compozy/releases/download/v%s/%s\n    sha512: %s\n    size: %d\n  - url: https://github.com/compozy/compozy/releases/download/v%s/%s\n    sha512: %s\n    size: %d\nreleaseDate: '2026-08-16T12:00:00Z'\n",
		version,
		version,
		arm64Name,
		arm64Digest,
		arm64Size,
		version,
		x64Name,
		x64Digest,
		x64Size,
	)
}

func linuxManifestFixture(version string) []byte {
	return fmt.Appendf(
		nil,
		"version: %s\nfiles:\n  - url: https://github.com/compozy/compozy/releases/download/v%s/CompozyOS-%s-linux-x64.AppImage\n    sha512: linux\n    size: 10\nreleaseDate: '2026-08-16T12:00:00Z'\n",
		version,
		version,
		version,
	)
}

func linuxManifestFixtureForAssets(t *testing.T, assetDir, version string) []byte {
	t.Helper()
	name := "CompozyOS-" + version + "-linux-x64.AppImage"
	digest, size := manifestIntegrityFixture(t, assetDir, name)
	return fmt.Appendf(
		nil,
		"version: %s\nfiles:\n  - url: https://github.com/compozy/compozy/releases/download/v%s/%s\n    sha512: %s\n    size: %d\nreleaseDate: '2026-08-16T12:00:00Z'\n",
		version,
		version,
		name,
		digest,
		size,
	)
}

func windowsManifestFixtureForAssets(t *testing.T, assetDir, version string) []byte {
	t.Helper()
	name := "CompozyOS-" + version + "-win-x64.exe"
	digest, size := manifestIntegrityFixture(t, assetDir, name)
	return fmt.Appendf(
		nil,
		"version: %s\nfiles:\n  - url: https://github.com/compozy/compozy/releases/download/v%s/%s\n    sha512: %s\n    size: %d\nreleaseDate: '2026-08-16T12:00:00Z'\n",
		version,
		version,
		name,
		digest,
		size,
	)
}

func manifestIntegrityFixture(t *testing.T, assetDir, name string) (string, int64) {
	t.Helper()
	digest, size, err := inspectManifestIntegrity(filepath.Join(assetDir, name))
	if err != nil {
		t.Fatalf("inspectManifestIntegrity(%s) error = %v", name, err)
	}
	return digest, size
}

func writeTestFile(t *testing.T, path string, contents []byte) {
	t.Helper()
	if err := os.WriteFile(path, contents, 0o600); err != nil {
		t.Fatalf("os.WriteFile(%s) error = %v", path, err)
	}
}

func removeTestFile(t *testing.T, path string) {
	t.Helper()
	if err := os.Remove(path); err != nil {
		t.Fatalf("os.Remove(%s) error = %v", path, err)
	}
}

func testTime() time.Time {
	return time.Date(2026, time.August, 16, 12, 0, 0, 0, time.UTC)
}

type httpDoerFunc func(*http.Request) (*http.Response, error)

func (do httpDoerFunc) Do(request *http.Request) (*http.Response, error) {
	return do(request)
}

func assertErrorContains(t *testing.T, err error, expected string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), expected) {
		t.Fatalf("error = %v, want message containing %q", err, expected)
	}
}
