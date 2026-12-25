package core

import (
	"errors"
	"net/http"

	"github.com/compozy/compozy/internal/session"
)

const sideCodeDeletePartial = "session_delete_partial"

func sideErrorCode(err error) string {
	for _, item := range []struct {
		err  error
		code string
	}{
		{session.ErrSideMessageRequired, "side_message_required"},
		{session.ErrSideAttachmentsUnsupported, "side_attachments_unsupported"},
		{session.ErrSideSourceEmpty, "session_side_source_empty"},
		{session.ErrSideNested, "session_side_nested"},
		{session.ErrSideUnsupported, "session_side_unsupported"},
		{session.ErrSideParentArchived, "session_side_parent_archived"},
		{session.ErrSideNotDerivable, "session_side_not_derivable"},
		{session.ErrSideFixedParent, "session_side_fixed_parent"},
		{session.ErrSideWorktreeFixed, "session_side_worktree_fixed"},
		{session.ErrSideLaterUnsupported, "session_side_later_unsupported"},
		{session.ErrSideGoalUnsupported, "session_side_goal_unsupported"},
		{session.ErrSideLoopUnsupported, "session_side_loop_unsupported"},
		{session.ErrNotSide, "session_not_side"},
		{session.ErrSideFamilyChanged, "session_side_family_changed"},
		{session.ErrSideDeletePartial, sideCodeDeletePartial},
		{session.ErrSideSpawnUnsupported, "session_side_spawn_unsupported"},
	} {
		if errors.Is(err, item.err) {
			return item.code
		}
	}
	return ""
}

func statusForSideError(err error) (int, bool) {
	code := sideErrorCode(err)
	if code == "" {
		return 0, false
	}
	if code == sideCodeDeletePartial {
		return http.StatusInternalServerError, true
	}
	if code == "side_attachments_unsupported" {
		return http.StatusServiceUnavailable, true
	}
	if code == "side_message_required" {
		return http.StatusBadRequest, true
	}
	return http.StatusConflict, true
}
