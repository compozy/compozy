package session

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	attachmentspkg "github.com/compozy/compozy/internal/attachments"
)

var (
	// ErrPromptImagesUnsupported reports an image prompt rejected by negotiated ACP capabilities.
	ErrPromptImagesUnsupported = errors.New("session: prompt images unsupported")
	// ErrPromptFilesUnsupported reports an embedded file prompt rejected by negotiated ACP capabilities.
	ErrPromptFilesUnsupported = errors.New("session: prompt files unsupported")
	// ErrPromptAttachmentDigestMismatch reports attachment bytes that differ from admitted metadata.
	ErrPromptAttachmentDigestMismatch = errors.New("session: prompt attachment digest mismatch")
)

const (
	// PromptAttachmentsTooLargeCode names the refusal of a prompt whose attachments exceed one ACP message.
	PromptAttachmentsTooLargeCode = "prompt_attachments_too_large"
	// maxPromptAttachmentsBytes bounds the files of one prompt. An adapter ends its input at a message of
	// 32 MiB. The files grow by one third in base64, and the text of the prompt needs the rest.
	maxPromptAttachmentsBytes int64 = 22 << 20
)

// PromptAttachmentsTooLargeError reports attachments that do not fit in one message to the coding agent.
type PromptAttachmentsTooLargeError struct {
	Bytes int64
	Limit int64
}

func (e *PromptAttachmentsTooLargeError) Error() string {
	const mebibyte = 1 << 20
	return fmt.Sprintf(
		"the attachments have %.1f MiB in total, and the limit of one prompt is %d MiB; "+
			"remove a file, or send the files in more than one prompt",
		float64(e.Bytes)/mebibyte,
		e.Limit/mebibyte,
	)
}

func validatePromptAttachmentsSize(metas []AttachmentMeta) error {
	var total int64
	for _, meta := range metas {
		total += meta.Bytes
	}
	if total > maxPromptAttachmentsBytes {
		return &PromptAttachmentsTooLargeError{Bytes: total, Limit: maxPromptAttachmentsBytes}
	}
	return nil
}

// AttachmentOpener is the attachment storage surface consumed during prompt dispatch.
type AttachmentOpener interface {
	Open(
		ctx context.Context,
		workspaceID string,
		sessionID string,
		id string,
	) (io.ReadCloser, attachmentspkg.AttachmentRef, error)
}

type attachmentScopeLease interface {
	AcquireScopeLease(
		ctx context.Context,
		workspaceID string,
		sessionID string,
	) (attachmentspkg.ScopeLeaseGuard, error)
}

func (m *Manager) resolvePromptAttachments(
	ctx context.Context,
	workspaceID string,
	sessionID string,
	metas []AttachmentMeta,
	caps acp.Caps,
) ([]acp.PromptAttachment, error) {
	if len(metas) == 0 {
		return nil, nil
	}
	if err := validatePromptAttachmentCaps(metas, caps); err != nil {
		return nil, err
	}
	if err := validatePromptAttachmentsSize(metas); err != nil {
		return nil, err
	}
	if m.attachmentOpener == nil {
		return nil, errors.New("session: attachment opener is required")
	}

	resolved := make([]acp.PromptAttachment, 0, len(metas))
	for _, meta := range metas {
		attachment, err := m.readPromptAttachment(ctx, workspaceID, sessionID, meta)
		if err != nil {
			return nil, err
		}
		resolved = append(resolved, attachment)
	}
	return resolved, nil
}

func (m *Manager) canonicalPromptAttachments(
	ctx context.Context,
	workspaceID string,
	sessionID string,
	metas []AttachmentMeta,
) ([]AttachmentMeta, error) {
	if len(metas) == 0 {
		return nil, nil
	}
	if m.attachmentOpener == nil {
		return nil, errors.New("session: attachment opener is required")
	}
	canonical := make([]AttachmentMeta, 0, len(metas))
	for _, meta := range metas {
		reader, ref, err := m.attachmentOpener.Open(ctx, workspaceID, sessionID, strings.TrimSpace(meta.ID))
		if err != nil {
			return nil, fmt.Errorf("session: open prompt attachment %q: %w", strings.TrimSpace(meta.Name), err)
		}
		if err := reader.Close(); err != nil {
			return nil, wrapPromptAttachmentCloseError(ref.Name, err)
		}
		canonical = append(canonical, AttachmentMetaFromRef(ref))
	}
	if err := validatePromptAttachmentsSize(canonical); err != nil {
		return nil, err
	}
	return canonical, nil
}

const (
	promptImagesUnsupportedMessage = "the selected agent does not accept image input; " +
		"choose a multimodal agent, remove the attachments, or send text only"
	promptFilesUnsupportedMessage = "the selected agent does not accept file input; " +
		"choose an agent with embedded context, remove the attachments, or send text only"
)

func validatePromptAttachmentCaps(metas []AttachmentMeta, caps acp.Caps) error {
	for _, meta := range metas {
		mimeType := strings.ToLower(strings.TrimSpace(meta.MIMEType))
		switch {
		case strings.HasPrefix(mimeType, "image/") && !caps.PromptImage:
			return fmt.Errorf("%s: %w", promptImagesUnsupportedMessage, ErrPromptImagesUnsupported)
		case mimeType == "application/pdf" && !caps.PromptEmbeddedContext:
			return fmt.Errorf("%s: %w", promptFilesUnsupportedMessage, ErrPromptFilesUnsupported)
		}
	}
	return nil
}

func (m *Manager) readPromptAttachment(
	ctx context.Context,
	workspaceID string,
	sessionID string,
	meta AttachmentMeta,
) (acp.PromptAttachment, error) {
	reader, ref, err := m.attachmentOpener.Open(ctx, workspaceID, sessionID, strings.TrimSpace(meta.ID))
	if err != nil {
		return acp.PromptAttachment{}, fmt.Errorf(
			"session: open prompt attachment %q: %w",
			strings.TrimSpace(meta.Name),
			err,
		)
	}
	data, readErr := io.ReadAll(reader)
	closeErr := reader.Close()
	if readErr != nil || closeErr != nil {
		return acp.PromptAttachment{}, errors.Join(
			wrapPromptAttachmentReadError(meta.Name, readErr),
			wrapPromptAttachmentCloseError(meta.Name, closeErr),
		)
	}

	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	if expected := strings.ToLower(strings.TrimSpace(ref.SHA256)); expected == "" || digest != expected {
		return acp.PromptAttachment{}, fmt.Errorf(
			"session: verify prompt attachment %q: %w",
			strings.TrimSpace(meta.Name),
			ErrPromptAttachmentDigestMismatch,
		)
	}

	name := strings.TrimSpace(ref.Name)
	mimeType := strings.TrimSpace(ref.MIMEType)
	return acp.PromptAttachment{Name: name, MIMEType: mimeType, Data: data}, nil
}

func wrapPromptAttachmentReadError(name string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("session: read prompt attachment %q: %w", strings.TrimSpace(name), err)
}

func wrapPromptAttachmentCloseError(name string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("session: close prompt attachment %q: %w", strings.TrimSpace(name), err)
}
