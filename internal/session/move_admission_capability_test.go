package session

import (
	"testing"

	"github.com/compozy/compozy/internal/store"
)

// An admission produced by an older coordinator omits the target token-capability
// assertion. The upgraded source must fail closed for a token-bearing policy so the
// move can never reach a target that cannot resolve add-dir tokens, even when the
// coordinator binary is older than the source. Root-only moves stay on session_move/1.
func TestCheckMoveAdmissionInspectionAddDirTokensRequireTargetCapability(t *testing.T) {
	t.Parallel()

	tokenPolicy := store.SessionPermissionPolicy{WorkspacePaths: []string{".", "add-dir:docs"}}
	tokenSummary := MoveSessionSummary{PermissionPolicy: tokenPolicy}
	tokenDigest, err := MovePolicyDigest(tokenSummary)
	if err != nil {
		t.Fatalf("MovePolicyDigest(token): %v", err)
	}

	rootPolicy := store.SessionPermissionPolicy{WorkspacePaths: []string{"."}}
	rootSummary := MoveSessionSummary{PermissionPolicy: rootPolicy}
	rootDigest, err := MovePolicyDigest(rootSummary)
	if err != nil {
		t.Fatalf("MovePolicyDigest(root): %v", err)
	}

	tests := []struct {
		name        string
		summary     MoveSessionSummary
		digest      string
		supports2   bool
		wantErrCode string
	}{
		{
			name:        "Should reject token policy when capability assertion is absent",
			summary:     tokenSummary,
			digest:      tokenDigest,
			supports2:   false,
			wantErrCode: "move_unsupported_version",
		},
		{
			name:      "Should accept token policy when target advertises session_move/2",
			summary:   tokenSummary,
			digest:    tokenDigest,
			supports2: true,
		},
		{
			name:      "Should keep root-only moves compatible without the capability assertion",
			summary:   rootSummary,
			digest:    rootDigest,
			supports2: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			inspection := &MoveSourceInspection{Session: tt.summary}
			admission := &MoveAdmission{
				PolicyDigest:                tt.digest,
				TargetAddDirTokensSupported: tt.supports2,
			}
			err := checkMoveAdmissionInspection(inspection, admission)
			if tt.wantErrCode == "" {
				if err != nil {
					t.Fatalf("expected no error, got %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected %s refusal, got nil", tt.wantErrCode)
			}
			if code := MoveErrorCode(err); code != tt.wantErrCode {
				t.Fatalf("expected error code %q, got %q (%v)", tt.wantErrCode, code, err)
			}
		})
	}
}
