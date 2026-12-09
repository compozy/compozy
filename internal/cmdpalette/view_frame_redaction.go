package cmdpalette

import (
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"

	"github.com/compozy/compozy/internal/redact"
)

var (
	transcriptFrameTextFields = redact.NewJSONFieldSet([]string{"content", "message", "props", "url"})
	errTranscriptRedaction    = errors.New("transcript view: frame could not be redacted")
)

func redactTranscriptValue[T any](value *T, secrets *redact.SecretSnapshot) (bool, error) {
	wire, err := json.Marshal(value)
	if err != nil {
		return false, errTranscriptRedaction
	}
	safe, ok := redact.ProcessEngine().RedactJSONStringWithFieldSet(string(wire), transcriptFrameTextFields, nil, nil)
	if !ok {
		return false, errTranscriptRedaction
	}
	// The field-aware pass preserves identifier fields and object keys, which can also carry bound secrets.
	needsExact, err := secrets.NeedsBinaryJSONRedaction(json.RawMessage(safe))
	if err != nil {
		return false, errTranscriptRedaction
	}
	if needsExact {
		exact, err := secrets.ExactBinaryJSON(json.RawMessage(safe))
		if err != nil {
			return false, errTranscriptRedaction
		}
		safe = string(exact)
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
	effects := frame.Effects
	if _, err := redactTranscriptValue(&effects, secrets); err != nil {
		return err
	}
	for i := range effects {
		if effects[i].ID != frame.Effects[i].ID {
			return errTranscriptRedaction
		}
	}
	frame.Effects = effects
	return nil
}
