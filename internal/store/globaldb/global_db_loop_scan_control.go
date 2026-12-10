package globaldb

import (
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/actor"
	looppkg "github.com/compozy/compozy/internal/loop"
)

func applyLoopRunControlScan(run *looppkg.Run, values *loopRunScanValues) error {
	if !values.controlActorKind.Valid && !values.controlActorID.Valid && !values.controlRequested.Valid {
		return nil
	}
	if !values.controlActorKind.Valid || !values.controlActorID.Valid || !values.controlRequested.Valid {
		return fmt.Errorf("%w: loop control actor identity is incomplete", looppkg.ErrValidation)
	}
	run.ControlActor = actor.Identity{
		Kind: actor.Kind(strings.TrimSpace(values.controlActorKind.String)),
		Ref:  strings.TrimSpace(values.controlActorID.String),
	}
	requestedAt, err := parseLoopRunTimestamp(values.controlRequested.String)
	if err != nil {
		return fmt.Errorf("store: parse loop control requested_at: %w", err)
	}
	run.ControlRequestedAt = requestedAt
	return nil
}
