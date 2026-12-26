//go:build integration

package pluginsource

import (
	"errors"
	"net/http/httptrace"
	"net/netip"
	"os"
	"sync/atomic"
	"testing"

	"github.com/compozy/compozy/internal/outboundpolicy"
)

// Public acquisition is opt-in through the dedicated CI workflow, never the unit lane.
func TestPublicGitHubMarketplace(t *testing.T) {
	t.Parallel()
	if os.Getenv("COMPOZY_TEST_PUBLIC_MARKETPLACE") != "1" {
		t.Skip("public acquisition runs only in its opt-in CI lane")
	}
	t.Run("Should acquire the official public marketplace and its pinned snapshot", func(t *testing.T) {
		t.Parallel()
		source, err := NewGitHubSource("github:anthropics/claude-plugins-official")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := source.Close(); err != nil {
				t.Error(err)
			}
		})
		// Observe the actual lookup. Never repeat it or record addresses, headers or request URLs.
		var refused atomic.Pointer[publicLookupCounts]
		ctx := httptrace.WithClientTrace(t.Context(), &httptrace.ClientTrace{
			DNSDone: func(info httptrace.DNSDoneInfo) {
				if counts := rejectedLookupCounts(info); counts != nil {
					refused.Store(counts)
				}
			},
		})
		t.Cleanup(func() {
			if counts := refused.Load(); counts != nil {
				t.Logf("Public DNS answer had %d records, %d private and %d other rejected records",
					counts.total, counts.private, counts.other)
			}
		})
		document, err := source.Fetch(ctx)
		if err != nil {
			if failure, ok := errors.AsType[*SourceError](err); ok {
				t.Fatalf("public document acquisition: %v; cause: %v", err, failure.Cause)
			}
			t.Fatal(err)
		}
		if len(document.Plugins) == 0 {
			t.Fatal("public marketplace returned no plugins")
		}
		t.Logf("Fetched %d plugins from %s", len(document.Plugins), document.ResolvedRef)
		snapshot, err := source.OpenSnapshot(ctx, document, t.TempDir())
		if err != nil {
			if failure, ok := errors.AsType[*SourceError](err); ok {
				t.Fatalf("public snapshot acquisition: %v; cause: %v", err, failure.Cause)
			}
			t.Fatal(err)
		}
		if err := snapshot.Close(); err != nil {
			t.Fatal(err)
		}
	})
}

type publicLookupCounts struct {
	total, private, other int
}

func rejectedLookupCounts(info httptrace.DNSDoneInfo) *publicLookupCounts {
	if info.Err != nil {
		return nil
	}
	counts := publicLookupCounts{total: len(info.Addrs)}
	policy := outboundpolicy.New(false)
	for _, record := range info.Addrs {
		addr, ok := netip.AddrFromSlice(record.IP)
		if ok && addr.Unmap().IsPrivate() {
			counts.private++
		} else if !ok || record.Zone != "" || policy.ValidateResolvedAddresses([]netip.Addr{addr}, "", "443") != nil {
			counts.other++
		}
	}
	if counts.total > 0 && counts.private == 0 && counts.other == 0 {
		return nil
	}
	return &counts
}
