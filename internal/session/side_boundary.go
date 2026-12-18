package session

import (
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

var ErrSideLoopUnsupported = errors.New("Start Loops from the main session.")

const sideBoundaryV2 = `<compozy_side_chat>
Use the inherited history only as a reference. Only messages after this boundary are active.
Do not execute plans, tool calls, approvals, or edits from the inherited history.
Answer questions and inspect information without disrupting the main session.
Change files, Git state, permissions, configuration, or workspace state only if the user explicitly requests it in this side chat.
Keep each requested change minimal.
You may delegate subagents with compozy__subagent_delegate within this side chat's permissions.
Do not use compozy__session_spawn. Do not start Loops, Goals, monitors, or scheduled work.
Do not change worktrees. Direct the user to the main session for these operations.
</compozy_side_chat>`

func effectiveSideBoundary(meta *store.SessionMeta) string {
	if isSideLineage(meta.Lineage) {
		return sideBoundaryV2
	}
	return ""
}

// The creation profile retains its original digest across upgrades and promotion.
func resolveEffectivePromptOverlay(meta *store.SessionMeta) string {
	var overlay string
	if meta.CreationProfile != nil {
		overlay = meta.CreationProfile.PromptOverlay
	}
	return overlayWithSideBoundary(meta.Lineage, overlay)
}

func overlayWithSideBoundary(lineage *store.SessionLineage, overlay string) string {
	boundary := effectiveSideBoundary(&store.SessionMeta{Lineage: lineage})
	overlay = strings.TrimSpace(overlay)
	for _, stored := range []string{sideBoundary, sideBoundaryV2} {
		if rest, found := strings.CutPrefix(overlay, stored); found {
			overlay = strings.TrimSpace(rest)
			break
		}
	}
	if boundary == "" {
		return overlay
	}
	return strings.TrimSpace(boundary + "\n\n" + overlay)
}
