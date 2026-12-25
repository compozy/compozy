package contract

import (
	"errors"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/session"
)

// PromptInput is the canonical authored prompt extracted from one transport request.
type PromptInput struct {
	BrowserAnnotations []PromptBrowserAnnotation
	Message            string
	MessageID          string
	IdempotencyKey     string
	Attachments        []PromptAttachmentRef
}

// ExtractPromptInput validates explicit command identity and AI SDK message correlation.
func ExtractPromptInput(req SendPromptRequest) (PromptInput, error) {
	return ExtractPromptInputWithAttachmentLimit(req, DefaultPromptAttachmentLimit)
}

// ExtractPromptInputWithAttachmentLimit validates prompt input against the effective attachment limit.
func ExtractPromptInputWithAttachmentLimit(req SendPromptRequest, maxAttachments int) (PromptInput, error) {
	messageID := strings.TrimSpace(req.MessageID)
	if messageID == "" {
		return PromptInput{}, errors.New("message_id is required")
	}
	idempotencyKey := strings.TrimSpace(req.IdempotencyKey)
	if idempotencyKey == "" {
		return PromptInput{}, errors.New("idempotency_key is required")
	}
	if err := session.ValidateBrowserAnnotations(req.BrowserAnnotations); err != nil {
		return PromptInput{}, err
	}
	attachments := promptAnnotationRefs(req.BrowserAnnotations, req.Attachments)
	if err := ValidatePromptAttachments(attachments, maxAttachments); err != nil {
		return PromptInput{}, err
	}
	topLevelMessage := strings.TrimSpace(req.Message)
	if len(req.Messages) == 0 {
		if topLevelMessage == "" && len(attachments) == 0 && len(req.BrowserAnnotations) == 0 &&
			req.Mode != PromptModeInterrupt {
			return PromptInput{}, errors.New("message is required")
		}
		return PromptInput{
			Message:            topLevelMessage,
			MessageID:          messageID,
			IdempotencyKey:     idempotencyKey,
			Attachments:        attachments,
			BrowserAnnotations: req.BrowserAnnotations,
		}, nil
	}

	for _, message := range slices.Backward(req.Messages) {
		if strings.TrimSpace(message.Role) != "user" {
			continue
		}
		if strings.TrimSpace(message.ID) != messageID {
			return PromptInput{}, errors.New("latest user message id must equal message_id")
		}
		authored := promptUIMessageText(message)
		if authored == "" && len(attachments) == 0 && len(req.BrowserAnnotations) == 0 &&
			req.Mode != PromptModeInterrupt {
			return PromptInput{}, errors.New("message is required")
		}
		if topLevelMessage != "" && topLevelMessage != authored {
			return PromptInput{}, errors.New("message must equal the latest user message text")
		}
		return PromptInput{
			Message:            authored,
			MessageID:          messageID,
			IdempotencyKey:     idempotencyKey,
			Attachments:        attachments,
			BrowserAnnotations: req.BrowserAnnotations,
		}, nil
	}
	return PromptInput{}, errors.New("latest user message is required")
}

// Count implicit crops against the same limit as explicit attachments.
func promptAnnotationRefs(items []PromptBrowserAnnotation, refs []PromptAttachmentRef) []PromptAttachmentRef {
	if len(items) == 0 {
		return append([]PromptAttachmentRef(nil), refs...)
	}
	linked := session.LinkBrowserAttachments(items, AttachmentMetaFromRefs(refs))
	return PromptAttachmentRefsFromMeta(linked)
}

func (r SteerPromptRequest) PromptAttachments() []PromptAttachmentRef {
	return promptAnnotationRefs(r.BrowserAnnotations, r.Attachments)
}

func promptUIMessageText(message PromptUIMessage) string {
	if content := strings.TrimSpace(message.Content); content != "" {
		return content
	}
	parts := make([]string, 0, len(message.Parts))
	for _, part := range message.Parts {
		partType := strings.TrimSpace(part.Type)
		if partType != "" && !strings.EqualFold(partType, "text") {
			continue
		}
		if text := strings.TrimSpace(part.Text); text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, "\n")
}

// Validate checks the required identity and authored text for steering input.
func (r SteerPromptRequest) Validate() error {
	if err := session.ValidateBrowserAnnotations(r.BrowserAnnotations); err != nil {
		return err
	}
	if strings.TrimSpace(r.Text) == "" && len(r.Attachments) == 0 && len(r.BrowserAnnotations) == 0 {
		return errors.New("text is required")
	}
	if strings.TrimSpace(r.MessageID) == "" {
		return errors.New("message_id is required")
	}
	if strings.TrimSpace(r.IdempotencyKey) == "" {
		return errors.New("idempotency_key is required")
	}
	return nil
}

// Validate checks one atomic queued-input replacement.
func (r ReplaceSessionInputRequest) Validate() error {
	if strings.TrimSpace(r.Text) == "" {
		return errors.New("text is required")
	}
	return validateSessionInputMutationIdentity(r.MessageID, r.IdempotencyKey)
}

// Validate checks one atomic queue-to-steer replacement and its active-turn fence.
func (r PromoteSessionInputRequest) Validate() error {
	// The queue owns the attachment snapshot and validates that the replacement has content.
	return validateSessionInputMutationIdentity(r.MessageID, r.IdempotencyKey)
}

func validateSessionInputMutationIdentity(messageID string, idempotencyKey string) error {
	if strings.TrimSpace(messageID) == "" {
		return errors.New("message_id is required")
	}
	if strings.TrimSpace(idempotencyKey) == "" {
		return errors.New("idempotency_key is required")
	}
	return nil
}
