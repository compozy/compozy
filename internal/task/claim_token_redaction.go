package task

import (
	"encoding/json"

	actorpkg "github.com/compozy/compozy/internal/actor"
)

// RedactClaimTokenJSON removes raw claim-token fields and values from a JSON payload.
// Phase 1-2 bridge: deleted with internal/task in Phase 3.
func RedactClaimTokenJSON(raw json.RawMessage) json.RawMessage {
	return actorpkg.RedactClaimTokenJSON(raw)
}
