package session

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

// TranscriptToolImage returns the image that a transcript.ToolImageRef names in one tool call. The
// result is false when the session has no such call or the call has no such image.
func (m *Manager) TranscriptToolImage(
	ctx context.Context, id, toolCallID, digest string,
) (transcript.ToolImage, bool, error) {
	target := strings.TrimSpace(id)
	var image transcript.ToolImage
	var found bool
	err := m.withTranscriptReader(ctx, target, func(reader transcript.Reader) error {
		calls, ok := reader.(transcript.ToolPartReader)
		if !ok {
			return fmt.Errorf("%w: tool call reads", errTranscriptProjectionUnavailable)
		}
		var readErr error
		_, found, readErr = calls.TranscriptToolPart(ctx, toolCallID, func(part transcript.UIMessagePart) bool {
			var ok bool
			image, ok = transcript.ToolPartImage(part, digest)
			return ok
		})
		return readErr
	})
	if err != nil {
		return transcript.ToolImage{}, false, err
	}
	if found {
		return image, true, nil
	}
	return m.movedToolImage(ctx, target, toolCallID, digest)
}

// movedToolImage searches the conversation that a moved session brought from its first computer.
func (m *Manager) movedToolImage(
	ctx context.Context, id, toolCallID, digest string,
) (transcript.ToolImage, bool, error) {
	meta, err := m.readSessionMetaReadOnly(ctx, id)
	if err != nil {
		return transcript.ToolImage{}, false, err
	}
	if meta.Lineage == nil || meta.Lineage.Kind != store.LineageKindMove {
		return transcript.ToolImage{}, false, nil
	}
	copied, err := m.readMovedTranscript(id)
	if errors.Is(err, os.ErrNotExist) {
		return transcript.ToolImage{}, false, nil
	}
	if err != nil {
		return transcript.ToolImage{}, false, fmt.Errorf("session: read moved transcript of %q: %w", id, err)
	}
	for i := range copied.Items {
		parts := copied.Items[i].Message.Parts
		index := transcript.ToolPartIndex(parts, toolCallID)
		if index < 0 {
			continue
		}
		if image, ok := transcript.ToolPartImage(parts[index], digest); ok {
			return image, true, nil
		}
	}
	return transcript.ToolImage{}, false, nil
}
