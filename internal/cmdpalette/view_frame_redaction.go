package cmdpalette

import (
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"

	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/transcriptblock"
)

var (
	transcriptFrameTextFields = redact.NewJSONFieldSet([]string{"content", "message", "props", "url"})
	errTranscriptRedaction    = errors.New("transcript view: frame could not be redacted")
)

// RedactTranscriptBlock removes registered secrets from a transcript block.
// Previews, saved cards, and live frames leave the daemon, so they share this redaction.
// It keeps keys, protocol strings, and ordinary numbers so that the block stays valid.
// The flag is true when the returned block differs from the input block.
func RedactTranscriptBlock(
	block transcriptblock.Block, secrets *redact.SecretSnapshot,
) (transcriptblock.Block, bool, error) {
	changed, err := redactTranscriptValue(
		&block, secrets, transcriptblock.ProtectProtocolString, transcriptblock.ClearSensitiveArray,
	)
	if err != nil {
		return transcriptblock.Block{}, false, err
	}
	return block, changed, nil
}

func redactTranscriptValue[T any](
	value *T,
	secrets *redact.SecretSnapshot,
	protectString func([]string, string) bool,
	clearSensitiveArray func([]string) bool,
) (bool, error) {
	wire, err := json.Marshal(value)
	if err != nil {
		return false, errTranscriptRedaction
	}
	safe, ok := redact.ProcessEngine().RedactJSONText(
		string(wire), transcriptFrameTextFields, secrets, protectString, clearSensitiveArray,
	)
	if !ok {
		return false, errTranscriptRedaction
	}
	if safe == string(wire) {
		return false, nil
	}
	var redacted T
	if err := jsonv2.Unmarshal(
		[]byte(safe),
		&redacted,
		json.DefaultOptionsV1(),
		jsonv2.RejectUnknownMembers(true),
	); err != nil {
		return false, errTranscriptRedaction
	}
	*value = redacted
	return true, nil
}

func transcriptPatchNeedsRedaction(patch *ViewPatch, secrets *redact.SecretSnapshot) (bool, error) {
	for _, op := range patch.Ops {
		if len(op.Value) == 0 {
			continue
		}
		content := string(op.Value)
		safe, ok := redact.ProcessEngine().RedactJSONText(content, transcriptFrameTextFields, secrets, nil, nil)
		if !ok {
			return false, errTranscriptRedaction
		}
		if safe != content {
			return true, nil
		}
	}
	return false, nil
}

func redactTranscriptFrameEnvelope(frame *ViewFrame, secrets *redact.SecretSnapshot) error {
	// Revision, handler, and effect IDs must still identify the same events on both sides.
	if secrets.ExactBinaryString(frame.Revision) != frame.Revision {
		return errTranscriptRedaction
	}
	for _, handler := range frame.Handlers {
		if secrets.ExactBinaryString(handler) != handler {
			return errTranscriptRedaction
		}
	}
	if len(frame.Effects) == 0 {
		return nil
	}
	for _, effect := range frame.Effects {
		if secrets.ExactBinaryString(effect.ID) != effect.ID {
			return errTranscriptRedaction
		}
	}
	_, err := redactTranscriptValue(&frame.Effects, secrets, func(path []string, _ string) bool {
		return path[0] == "id" || path[len(path)-1] == "tone"
	}, nil)
	return err
}
