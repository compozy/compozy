package toolcatalog

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"weak"

	"github.com/compozy/compozy/internal/redact"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestIntern(t *testing.T) {
	t.Parallel()

	t.Run("Should build one catalog for concurrent readers and ignore a late cleanup", func(t *testing.T) {
		t.Parallel()
		var store Store
		digest := sha256.Sum256([]byte("concurrent"))
		var builds atomic.Int32
		var readers sync.WaitGroup
		var listings [32]*Catalog
		for i := range listings {
			readers.Go(func() {
				listing, err := store.Intern(digest, func() (*Catalog, error) {
					builds.Add(1)
					return New(digest, []Tool{{RawName: "one"}})
				})
				if err != nil {
					t.Error(err)
				}
				listings[i] = listing
			})
		}
		readers.Wait()
		if builds.Load() != 1 || listings[0] == nil {
			t.Fatalf("builds = %d", builds.Load())
		}
		for _, listing := range listings {
			if listing != listings[0] || listing.Digest() != digest {
				t.Fatal("readers got different catalogs")
			}
		}
		if stats := store.Stats(); stats.Catalogs != 1 || stats.Bytes == 0 {
			t.Fatalf("stats = %+v", stats)
		}
		dead := registration[Digest, Catalog]{digest, weak.Make(listings[0])}
		store.catalogs.drop(dead)
		if stats := store.Stats(); stats != (Stats{}) {
			t.Fatalf("retained dead listing: %+v", stats)
		}
		next, err := store.Intern(digest, func() (*Catalog, error) { return New(digest, []Tool{{RawName: "two"}}) })
		if err != nil {
			t.Fatal(err)
		}
		store.catalogs.drop(dead)
		if store.catalogs.entries[digest].Value() != next {
			t.Fatal("old cleanup removed the replacement")
		}
		runtime.KeepAlive(listings)
	})

	t.Run("Should remove SDK variants while the originating catalog remains live", func(t *testing.T) {
		t.Parallel()
		catalog, err := New(Digest{1}, []Tool{{RawName: "search"}})
		if err != nil {
			t.Fatal(err)
		}
		var tools Interner[int, sdkmcp.Tool]
		build := func() (*sdkmcp.Tool, error) { return &sdkmcp.Tool{Name: catalog.Tools()[0].RawName}, nil }
		for i := range 1000 {
			tool, err := tools.Intern(i, build)
			if err != nil {
				t.Fatal(err)
			}
			dead := registration[int, sdkmcp.Tool]{i, weak.Make(tool)}
			tools.drop(dead)
			replacement, err := tools.Intern(i, build)
			if err != nil {
				t.Fatal(err)
			}
			tools.drop(dead)
			if kept, err := tools.Intern(i, build); err != nil || kept != replacement {
				t.Fatalf("stale cleanup removed variant %d: %v", i, err)
			}
			tools.drop(registration[int, sdkmcp.Tool]{i, weak.Make(replacement)})
			runtime.KeepAlive(tool)
			runtime.KeepAlive(replacement)
		}
		tools.mu.Lock()
		defer tools.mu.Unlock()
		if len(tools.entries) != 0 {
			t.Fatalf("retained %d keys", len(tools.entries))
		}
		if err := catalog.Verify(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("Should collect a short schema without dropping its replacement", func(t *testing.T) {
		t.Parallel()
		type schemaKey struct {
			digest [sha256.Size]byte
			limit  int
		}
		var variants Interner[schemaKey, json.RawMessage]
		key := schemaKey{sha256.Sum256([]byte(`{"type":"object","title":"full"}`)), 1000}
		intern := func() *json.RawMessage {
			t.Helper()
			value, err := variants.Intern(key, func() (*json.RawMessage, error) {
				raw := json.RawMessage(`{"type":"object"}`)
				return &raw, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			return value
		}
		first := intern()
		dead := registration[schemaKey, json.RawMessage]{key: key, ptr: weak.Make(first)}
		variants.drop(dead)
		replacement := intern()
		variants.drop(dead)
		if first == replacement || intern() != replacement {
			t.Fatal("schema cleanup retained the old value or lost the replacement")
		}
		variants.drop(registration[schemaKey, json.RawMessage]{key: key, ptr: weak.Make(replacement)})
		variants.mu.Lock()
		defer variants.mu.Unlock()
		if len(variants.entries) != 0 {
			t.Fatal("dead schema key retained")
		}
		runtime.KeepAlive(first)
		runtime.KeepAlive(replacement)
	})

	t.Run("Should leave no entry after a builder fails", func(t *testing.T) {
		t.Parallel()
		var store Store
		failure := errors.New("invalid schema")
		if _, err := store.Intern(
			Digest{},
			func() (*Catalog, error) { return nil, failure },
		); !errors.Is(
			err,
			failure,
		) {
			t.Fatalf("builder error = %v", err)
		}
		if _, err := store.Intern(Digest{}, func() (*Catalog, error) { return nil, nil }); err == nil {
			t.Fatal("accepted nil catalog")
		}
		if len(store.catalogs.entries) != 0 {
			t.Fatal("failed build left a key")
		}
	})
}

func TestSafeTools(t *testing.T) {
	t.Parallel()

	t.Run("Should share at most two safe views and recheck a stale snapshot", func(t *testing.T) {
		t.Parallel()
		const secret = "tok-123-shared-catalog-7e297"
		catalog, err := New(Digest{1}, []Tool{
			{
				RawName:     "search",
				Description: secret,
				InputSchema: json.RawMessage(`{"type":"object","description":"` + secret + `"}`),
			},
			{RawName: "other"},
		})
		if err != nil {
			t.Fatal(err)
		}
		before := redact.RegisteredSecretSnapshot()
		if len(catalog.SafeTools(before)) != 2 {
			t.Fatal("missing initial tools")
		}
		release := redact.RegisterRequiredSecret(secret)
		t.Cleanup(release)
		if old := catalog.SafeTools(before); len(old) != 1 || old[0].RawName != "other" {
			t.Fatalf("stale result = %v", old)
		}
		first := catalog.SafeTools(redact.RegisteredSecretSnapshot())
		if len(first) != 2 || first[0].Description != redact.Marker ||
			strings.Contains(string(first[0].InputSchema), secret) {
			t.Fatal("credential remained in the shared view")
		}
		for i := range 1000 {
			unregister := redact.RegisterRequiredSecret(fmt.Sprintf("rotating-catalog-marker-%d", i))
			view := catalog.SafeTools(redact.RegisteredSecretSnapshot())
			unregister()
			if len(view) != 2 || &view[0] != &first[0] || len(catalog.views) > 2 {
				t.Fatalf("revision %d retained a private view", i)
			}
		}
		if err := catalog.Verify(); err != nil {
			t.Fatal(err)
		}
		catalog.Tools()[0].InputSchema[1] = ' '
		if err := catalog.Verify(); err == nil {
			t.Fatal("sequential schema mutation went undetected")
		}
	})
}
