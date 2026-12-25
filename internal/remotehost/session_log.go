package remotehost

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
)

// mintLogged creates a session for a verified grant and logs the result. A device that waits for an approval asks
// again every few seconds, so a refusal is logged only when it differs from the last result of the device.
func (s *Sessions) mintLogged(ctx context.Context, grant remoteproto.GrantClaims) (MintResult, error) {
	minted, err := s.mintWhenReady(ctx, grant)
	result := "ok"
	if err != nil {
		result = DescribeError(err).Code
	}
	s.mintMu.Lock()
	repeated := err != nil && s.mintResults[grant.Subject] == result
	if s.mintResults == nil {
		s.mintResults = make(map[remoteproto.DeviceID]string)
	}
	s.mintResults[grant.Subject] = result
	s.mintMu.Unlock()
	if !repeated {
		s.log().InfoContext(ctx, "remote.mint", "device_id", grant.Subject, "route", grant.Route, "result", result)
	}
	return minted, err
}

func (s *Sessions) logRevoked(ctx context.Context, revoked map[string]revokedSession) {
	if len(revoked) == 0 {
		return
	}
	devices := make(map[remoteproto.DeviceID]struct{}, len(revoked))
	reasons := make(map[string]struct{}, 1)
	for _, entry := range revoked {
		devices[entry.device] = struct{}{}
		reasons[DescribeError(entry.reason).Code] = struct{}{}
	}
	s.log().InfoContext(ctx, "remote.revoke", "sessions", len(revoked),
		"device_ids", slices.Sorted(maps.Keys(devices)), "reasons", slices.Sorted(maps.Keys(reasons)))
}

// logLease writes a visible line only for a lease that changes the access. A renewal comes every few minutes.
func (s *Sessions) logLease(ctx context.Context, before, after remoteproto.EntitlementLease) {
	level := slog.LevelInfo
	if before.Plan == after.Plan && before.PlanLimited == after.PlanLimited &&
		slices.Equal(before.AllowedRoutes, after.AllowedRoutes) && s.now().Unix() < before.ValidUntil {
		level = slog.LevelDebug
	}
	s.log().Log(ctx, level, "remote.lease", "valid_until", time.Unix(after.ValidUntil, 0).UTC(),
		"seq", after.Sequence, "plan", after.Plan, "routes", after.AllowedRoutes)
}

func (s *Sessions) log() *slog.Logger {
	if s.logger == nil {
		return slog.New(slog.DiscardHandler)
	}
	return s.logger
}
