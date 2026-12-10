package situation

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/api/contract"
)

func sectionMeta(total int, limit int) contract.AgentContextSectionMetaPayload {
	normalizedLimit := limit
	if normalizedLimit <= 0 {
		normalizedLimit = DefaultSectionLimit
	}
	return contract.AgentContextSectionMetaPayload{
		Limit:     normalizedLimit,
		Returned:  min(total, normalizedLimit),
		Truncated: total > normalizedLimit,
	}
}

func boundedCapabilities(
	values []contract.AgentCapabilityPayload,
	limit int,
) []contract.AgentCapabilityPayload {
	if len(values) == 0 {
		return []contract.AgentCapabilityPayload{}
	}
	if limit <= 0 || len(values) <= limit {
		return values
	}
	return values[:limit]
}

func actorIdentityFromRef(value actor.Ref) *actor.Identity {
	kind := value.Kind.Normalize()
	ref := strings.TrimSpace(value.Ref)
	if kind == "" && ref == "" {
		return nil
	}
	return &actor.Identity{Kind: kind, Ref: ref}
}

func latestTime(values ...time.Time) time.Time {
	var latest time.Time
	for _, value := range values {
		if value.IsZero() {
			continue
		}
		value = value.UTC()
		if latest.IsZero() || value.After(latest) {
			latest = value
		}
	}
	return latest
}

func optionalTimePtr(value time.Time) *time.Time {
	if value.IsZero() {
		return nil
	}
	return new(value.UTC())
}

func firstTrimmed(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func checkContext(ctx context.Context) error {
	if ctx == nil {
		return errors.New("situation: context is required")
	}
	return ctx.Err()
}

func isContextError(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

func singleLine(value string) string {
	fields := strings.Fields(strings.TrimSpace(value))
	return strings.Join(fields, " ")
}
