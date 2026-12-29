package mcp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/tools"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func openTestSavedCatalogs(t *testing.T, home string, logs *bytes.Buffer) *SavedCatalogs {
	t.Helper()
	cache, err := NewSavedCatalogs(home, slog.New(slog.NewJSONHandler(logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := cache.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	return cache
}

func savedTestBinding() catalogBinding {
	return catalogBinding{
		identity: catalogIdentity{
			Profile:   "first",
			Workspace: "one",
			Server:    "fixture",
			Target:    userMCPExecutorTarget("fixture"),
		},
		definition: "server-digest",
		material:   []byte("resolved-value-12345"),
	}
}

func savedTestTools(description string) []*sdk.Tool {
	return []*sdk.Tool{{Name: "echo", Description: description, InputSchema: json.RawMessage(`{"type":"object"}`)}}
}

func savedTestRead(cache *SavedCatalogs, binding catalogBinding) bool {
	return cache.load(
		binding,
		mcpauth.CredentialEpoch{},
		func(entry *savedCatalog) bool { return len(entry.Tools) == 1 },
	)
}

// The executor can restore only private files for the same installation, definition, and secret values.
func testSavedCatalogIdentity(t *testing.T) {
	cases := []string{"invalid_json", "format", "identity", "definition_digest", "material_digest"}
	if runtime.GOOS != "windows" {
		cases = append(cases, "permissions")
	}
	for _, reason := range cases {
		t.Run("Should ignore "+reason, func(t *testing.T) {
			t.Parallel()
			var logs bytes.Buffer
			c := openTestSavedCatalogs(t, t.TempDir(), &logs)
			binding := savedTestBinding()
			c.save(binding, "2025-06-18", savedTestTools("first"))
			path := c.path(binding.identity)
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(data, binding.material) ||
				bytes.Contains(data, fmt.Appendf(nil, "%x", sha256.Sum256(binding.material))) {
				t.Fatal("saved listing contains credential material")
			}
			if !savedTestRead(c, binding) {
				t.Fatalf("valid listing rejected: %s", logs.String())
			}
			other := binding
			other.identity.Profile = "second"
			if savedTestRead(c, other) {
				t.Fatal("other profile read this listing")
			}
			var entry savedCatalog
			if err := json.Unmarshal(data, &entry); err != nil {
				t.Fatal(err)
			}
			switch reason {
			case "invalid_json":
				data = []byte("{")
			case "format":
				entry.Format++
			case "identity":
				entry.Identity.Workspace = "other"
			case "definition_digest":
				binding.definition = "new"
			case "material_digest":
				binding.material = []byte("new")
			case "permissions":
				if err := os.Chmod(path, 0644); err != nil {
					t.Fatal(err)
				}
			}
			if reason == "format" || reason == "identity" {
				data, err = json.Marshal(entry)
				if err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			if savedTestRead(c, binding) || strings.Count(logs.String(), "mcp_catalog.cache_ignored") != 1 ||
				!strings.Contains(logs.String(), `"reason":"`+reason+`"`) {
				t.Fatalf("unexpected cache result for %s: %s", reason, logs.String())
			}
		})
	}
}

// A short registration survives release until a sweep examines each file, including failed deletions.
func testSavedCatalogSecrets(t *testing.T) {
	binding := savedTestBinding()
	absent := func(t *testing.T, path string) {
		t.Helper()
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%q exists or stat failed: %v", path, err)
		}
	}
	t.Run("Should refuse a secret before and during publication", func(t *testing.T) {
		var logs bytes.Buffer
		c := openTestSavedCatalogs(t, t.TempDir(), &logs)
		release := redact.RegisterRequiredSecret("tok-123")
		c.save(binding, "v1", savedTestTools("tok-123"))
		release()
		absent(t, c.path(binding.identity))
		renamed := false
		c.rename = func(old, path string) error {
			renamed = true
			redact.RegisterRequiredSecret("tok-456")()
			return os.Rename(old, path)
		}
		c.save(binding, "v1", savedTestTools("tok-456"))
		if !renamed {
			t.Fatal("save never reached the rename")
		}
		absent(t, c.path(binding.identity))
	})
	t.Run("Should retain a refusal until deletion succeeds after restart", func(t *testing.T) {
		var logs bytes.Buffer
		home := t.TempDir()
		c := openTestSavedCatalogs(t, home, &logs)
		c.save(binding, "v1", savedTestTools("tok-567"))
		if !savedTestRead(c, binding) {
			t.Fatal("initial listing is absent")
		}
		redact.RegisterRequiredSecret("tok-567")()
		if savedTestRead(c, binding) {
			t.Fatal("released secret escaped before sweep")
		}
		c.mu.Lock()
		c.remove = func(string) error { return os.ErrPermission }
		c.sweep(false, false)
		c.mu.Unlock()
		if savedTestRead(c, binding) {
			t.Fatal("failed deletion made a file readable")
		}
		if err := c.Close(t.Context()); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(logs.String(), "delete_failed") {
			t.Fatal("missing deletion diagnostic")
		}
		absent(t, filepath.Join(c.dir, "clean"))
		c = openTestSavedCatalogs(t, home, &logs)
		absent(t, c.path(binding.identity))
	})
	t.Run("Should inspect an earlier process listing and discard every file on unclean startup", func(t *testing.T) {
		var logs bytes.Buffer
		home := t.TempDir()
		c := openTestSavedCatalogs(t, home, &logs)
		c.save(binding, "v1", savedTestTools("tok-789"))
		if err := c.Close(t.Context()); err != nil {
			t.Fatal(err)
		}
		c = openTestSavedCatalogs(t, home, &logs)
		absent(t, filepath.Join(c.dir, "clean"))
		if !savedTestRead(c, binding) {
			t.Fatal("clean restart lost a safe listing")
		}
		redact.RegisterRequiredSecret("tok-789")()
		if savedTestRead(c, binding) {
			t.Fatal("previous listing exposed a new secret")
		}
		c.mu.Lock()
		c.sweep(false, false)
		c.mu.Unlock()
		absent(t, c.path(binding.identity))
		c.save(binding, "v1", savedTestTools("safe"))
		if err := c.Close(t.Context()); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(filepath.Join(c.dir, "clean")); err != nil {
			t.Fatal(err)
		}
		c = openTestSavedCatalogs(t, home, &logs)
		absent(t, c.path(binding.identity))
	})
}

func testSavedCatalogCredentialRace(t *testing.T) {
	t.Parallel()
	binding := savedTestBinding()
	var logs bytes.Buffer
	home := t.TempDir()
	c := openTestSavedCatalogs(t, home, &logs)
	c.save(binding, "v1", savedTestTools("first account"))
	if !savedTestRead(c, binding) {
		t.Fatalf("cannot prepare account listing: %s", logs.String())
	}
	generations := mcpauth.NewMutationGeneration()
	generations.SetCredentialHooks(c.deleteTarget, nil)
	epoch, err := generations.CredentialEpoch(binding.identity.Target)
	if err != nil {
		t.Fatal(err)
	}
	decoded, resume := make(chan struct{}), make(chan struct{})
	c.decode = func(data []byte, binding catalogBinding) (*savedCatalog, string) {
		entry, reason := decodeCatalog(data, binding)
		close(decoded)
		<-resume
		return entry, reason
	}
	result := make(chan bool, 1)
	go func() { result <- c.load(binding, epoch, func(*savedCatalog) bool { return true }) }()
	select {
	case <-decoded:
	case <-result:
		t.Fatal("the catalog read did not reach credential verification")
	}
	changed, err := generations.CommitAndAdvanceIfCurrent(binding.identity.Target, 0, func() error {
		if _, err := os.Stat(c.path(binding.identity)); !errors.Is(err, os.ErrNotExist) {
			return errors.New("credential committed before file removal")
		}
		return nil
	})
	close(resume)
	if <-result || !changed || err != nil {
		t.Fatalf("credential race published stale data or failed: %v", err)
	}
	if err := c.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	c = openTestSavedCatalogs(t, home, &logs)
	if savedTestRead(c, binding) {
		t.Fatal("restarted with a previous account listing")
	}
}

func testSavedCatalogStdioRestart(t *testing.T) {
	t.Parallel()
	f := newStdioPoolFixture(t, StdioPoolConfig{}, nil)
	home := t.TempDir()
	var logs bytes.Buffer
	open := func(pool *StdioSessionPool) (*SavedCatalogs, *tools.MCPProvider) {
		t.Helper()
		c := openTestSavedCatalogs(t, home, &logs)
		e := newTestMCPExecutor(t, f.server, WithStdioSessionPool(pool), WithSecretLookup(stdioPoolSecretLookup),
			WithAuthMutationGeneration(mcpauth.NewMutationGeneration()), WithSavedCatalogs(c))
		provider, err := tools.NewMCPProvider(
			tools.MCPSourceListerFunc(func(context.Context) ([]tools.SourceRef, error) {
				return []tools.SourceRef{f.source()}, nil
			}),
			e,
			nil,
			tools.WithMCPBackgroundDiscovery(nil, nil),
		)
		if err != nil {
			t.Fatal(err)
		}
		e.WatchCredentials(provider)
		return c, provider
	}
	list := func(provider *tools.MCPProvider) {
		t.Helper()
		list, err := provider.List(t.Context(), tools.Scope{})
		if err != nil || len(list) != 1 || list[0].ID != "mcp__pooled__echo" || f.launches() != 1 {
			t.Fatalf("list = %v, err = %v, starts = %d, logs = %s", list, err, f.launches(), logs.String())
		}
	}
	cache, provider := open(f.pool)
	list(provider)
	if err := f.pool.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := cache.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	pool, err := NewStdioSessionPool(StdioPoolConfig{Root: f.root})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := pool.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	_, provider = open(pool)
	inputs := tools.DefaultPolicyInputs()
	inputs.ExternalDefault = tools.ExternalDefaultEnabled
	inputs.SystemPermissionMode = tools.PermissionModeApproveAll
	registry, err := tools.NewRegistry(
		tools.WithProviders(provider),
		tools.WithPolicyInputs(inputs, tools.ToolsetCatalog{}),
	)
	if err != nil {
		t.Fatal(err)
	}
	scope := tools.Scope{SessionID: "sess-1"}
	if !registry.RestoreHostedCatalog(t.Context(), scope) {
		t.Fatalf("boot did not restore the listing: %s", logs.String())
	}
	hosted, _ := registry.HostedProjectionContext(t.Context())
	views, err := registry.BootstrapSessionProjection(hosted, scope)
	if err != nil || len(views) != 1 || views[0].Descriptor.ID != "mcp__pooled__echo" || f.launches() != 1 {
		t.Fatalf("bootstrap = %v, err = %v, starts = %d", views, err, f.launches())
	}
	list(provider)
	_, err = registry.Call(t.Context(), scope, tools.CallRequest{
		ToolID: "mcp__pooled__echo", Input: json.RawMessage(`{"message":"hello"}`),
	})
	if err != nil || f.launches() != 2 {
		t.Fatalf("first call = %v, starts = %d", err, f.launches())
	}
}
