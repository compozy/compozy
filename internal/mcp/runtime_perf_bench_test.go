package mcp

import (
	"fmt"
	"testing"
)

// Force a full registry read even on refresh so the benchmark includes policy and availability.
func BenchmarkRuntimeHostedProjection(b *testing.B) {
	for _, count := range []int{1115, 1542} {
		b.Run(fmt.Sprintf("Tools%d", count), func(b *testing.B) {
			registry := benchmarkHostedRegistry(b, count)
			for _, mode := range []string{"ColdBind", "UnchangedRefresh"} {
				b.Run(mode, func(b *testing.B) {
					record := &hostedBindRecord{
						bindID: "bench-bind", sessionID: "bench-session", digestMemo: new(hostedProjectionDigestMemo),
					}
					initial, err := buildHostedProjection(b.Context(), registry, record)
					if err != nil || len(initial.Tools) != count || initial.Digest == "" {
						b.Fatalf(
							"initial projection tools=%d, digest=%q, err=%v",
							len(initial.Tools),
							initial.Digest,
							err,
						)
					}
					b.ReportAllocs()
					for b.Loop() {
						if mode == "ColdBind" {
							record.digestMemo = new(hostedProjectionDigestMemo)
						}
						response, err := buildHostedProjection(b.Context(), registry, record)
						if err != nil || len(response.Tools) != count || response.Digest != initial.Digest {
							b.Fatalf(
								"projection tools=%d, digest=%q, err=%v",
								len(response.Tools),
								response.Digest,
								err,
							)
						}
					}
				})
			}
		})
	}
}
