package store

import (
	"strings"
	"testing"
)

func TestSessionPromptAdmissionRequestAttachments(t *testing.T) {
	t.Parallel()

	t.Run("Should accept empty authored text when attachments are present", func(t *testing.T) {
		t.Parallel()

		req := validSessionPromptAdmissionRequest()
		req.AuthoredText = "  "
		attachment := validSessionInputAttachment()
		attachment.ID = " " + attachment.ID + " "
		attachment.Name = " " + attachment.Name + " "
		attachment.MIMEType = " " + attachment.MIMEType + " "
		attachment.SHA256 = " " + attachment.SHA256 + " "
		attachment.Kind = " " + attachment.Kind + " "
		req.Attachments = []SessionInputAttachment{attachment}
		if err := req.Validate(); err != nil {
			t.Fatalf("Validate() error = %v", err)
		}
		normalized := req.Normalize()
		if normalized.AuthoredText != "" {
			t.Fatalf("Normalize().AuthoredText = %q, want empty", normalized.AuthoredText)
		}
		wantAttachment := validSessionInputAttachment()
		if len(normalized.Attachments) != 1 || normalized.Attachments[0] != wantAttachment {
			t.Fatalf(
				"Normalize().Attachments = %#v, want %#v",
				normalized.Attachments,
				[]SessionInputAttachment{wantAttachment},
			)
		}
	})

	t.Run("Should reject empty authored text when attachments are absent", func(t *testing.T) {
		t.Parallel()

		req := validSessionPromptAdmissionRequest()
		req.AuthoredText = ""
		if err := req.Validate(); err == nil || !strings.Contains(err.Error(), "authored text is required") {
			t.Fatalf("Validate() error = %v, want authored text is required", err)
		}
	})

	t.Run("Should accept steer requests that carry attachments", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct {
			name         string
			authoredText string
		}{
			{name: "Should accept an empty-text steer attachment", authoredText: ""},
			{name: "Should accept a non-empty-text steer attachment", authoredText: "steer with text"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				req := validSessionPromptAdmissionRequest()
				req.Operation = SessionPromptOperationSteer
				req.AuthoredText = tc.authoredText
				req.Attachments = []SessionInputAttachment{validSessionInputAttachment()}
				if err := req.Validate(); err != nil {
					t.Fatalf("Validate(%q) error = %v", tc.authoredText, err)
				}
			})
		}
	})
}

func TestSessionPromptAdmissionRequestRuntime(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve defaults without a runtime override", func(t *testing.T) {
		t.Parallel()
		req := validSessionPromptAdmissionRequest()
		if err := req.Validate(); err != nil {
			t.Fatal(err)
		}
		normalized := req.Normalize()
		if normalized.Runtime == nil || normalized.Runtime.Provider != "" || normalized.Runtime.Model != "" {
			t.Fatalf("default runtime = %+v", normalized.Runtime)
		}
	})

	t.Run("Should isolate the admitted selection from later changes", func(t *testing.T) {
		t.Parallel()
		req := validSessionPromptAdmissionRequest()
		req.Runtime = &SessionInputRuntime{
			Provider:   " codex ",
			ACPOptions: []SessionACPOptionSelection{{ID: "mode", ValueID: "default"}},
		}
		normalized := req.Normalize()
		req.Runtime.Provider = "other"
		req.Runtime.ACPOptions[0].ValueID = "other"
		got := normalized.Runtime
		if got == nil || got.Provider != "codex" || len(got.ACPOptions) != 1 || got.ACPOptions[0].ValueID != "default" {
			t.Fatalf("admitted runtime = %+v", got)
		}
	})
}

func validSessionPromptAdmissionRequest() SessionPromptAdmissionRequest {
	return SessionPromptAdmissionRequest{
		ID:                 "pad-attachments",
		WorkspaceID:        "ws-attachments",
		SessionID:          "sess-attachments",
		MessageID:          "msg-attachments",
		IdempotencyKey:     "idem-attachments",
		Operation:          SessionPromptOperationPrompt,
		FingerprintVersion: "session-prompt/v3",
		RequestFingerprint: "sha256:attachments",
		AuthoredText:       "look at this",
		TurnID:             "turn-attachments",
		EventID:            "ev-attachments",
	}
}
