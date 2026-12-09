package cmdpalette

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"slices"

	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/transcriptblock"
)

func validateFrameForSession(v *viewSession, frame *ViewFrame) (ViewFrame, error) {
	if !v.isTranscript() {
		return validateViewFrame(v.kind, *frame)
	}
	if frame.Payload != nil || (frame.Block == nil) == (frame.Patch == nil) {
		return ViewFrame{}, errors.New("transcript view: frame requires exactly one of block or patch")
	}
	for _, effect := range frame.Effects {
		if effect.OpenApp != nil || effect.PickFiles != nil {
			return ViewFrame{}, errors.New("transcript view: unsupported effect")
		}
	}
	if frame.Block != nil {
		block := *frame.Block
		block.Footer = v.footer
		block, err := transcriptblock.Validate(block, transcriptblock.Options{AllowHandlers: true})
		if err != nil {
			return ViewFrame{}, err
		}
		frame.Block = &block
	}
	if frame.Handlers == nil {
		frame.Handlers = []string{}
	}
	frame.transcriptExtension = v.extension
	return validateFrameEnvelope(frame)
}

func applyTranscriptFrameLocked(v *viewSession, frame *ViewFrame) error {
	if _, used := v.liveRevisions[frame.Revision]; used {
		return ErrViewFrameStale
	}
	block := frame.Block
	full := frame.Patch == nil
	if frame.Patch != nil {
		if frame.Patch.To != frame.Revision {
			return fmt.Errorf("transcript view: patch target %q differs from frame revision", frame.Patch.To)
		}
		decoded, normalized, err := applyViewBlockPatch(v.providerBlock, frame.Patch, v.footer)
		if err != nil {
			return err
		}
		block = decoded
		full = normalized || v.blockRedacted
	}
	secrets := redact.RegisteredSecretSnapshot()
	published := *block
	blockRedacted, err := redactTranscriptValue(
		&published, secrets, transcriptblock.ProtectProtocolString, transcriptblock.ClearSensitiveArray,
	)
	if err != nil {
		return err
	}
	if err := redactTranscriptFrameEnvelope(frame, secrets); err != nil {
		return err
	}
	if !full && !blockRedacted {
		full, err = transcriptPatchNeedsRedaction(frame.Patch, secrets)
		if err != nil {
			return err
		}
	}
	// A patch is valid on the client only when both documents match the extension's patch base and result.
	if full || blockRedacted {
		frame.Block, frame.Patch = &published, nil
	} else {
		frame.patchedBlock = &published
	}
	v.providerBlock = block
	v.blockRedacted = blockRedacted
	v.liveRevisions[frame.Revision] = struct{}{}
	return nil
}

func applyViewBlockPatch(
	base *transcriptblock.Block, patch *ViewPatch, footer string,
) (*transcriptblock.Block, bool, error) {
	var block transcriptblock.Block
	var patched jsontext.Value
	err := applyViewPatchDocument(base, patch.Ops, func(wire []byte) error {
		patched = jsontext.Value(wire)
		var err error
		block, err = transcriptblock.Decode(json.RawMessage(wire), transcriptblock.Options{AllowHandlers: true})
		return err
	})
	if err != nil {
		return nil, false, err
	}
	block.Footer = footer
	wire, err := json.Marshal(block)
	if err != nil {
		return nil, false, err
	}
	canonical := jsontext.Value(wire)
	if err := patched.Format(jsontext.ReorderRawObjects(true)); err != nil {
		return nil, false, err
	}
	if err := canonical.Format(jsontext.ReorderRawObjects(true)); err != nil {
		return nil, false, err
	}
	return &block, !bytes.Equal(patched, canonical), nil
}

// TranscriptActionSource keeps each queued patch paired with the document at its own revision.
func (f *ViewFrame) TranscriptActionSource() (string, map[string]transcriptblock.Action) {
	block := f.transcriptBlock()
	if block == nil {
		return f.transcriptExtension, nil
	}
	return f.transcriptExtension, transcriptblock.Actions(*block)
}

func (f *ViewFrame) transcriptBlock() *transcriptblock.Block {
	if f.Block != nil {
		return f.Block
	}
	return f.patchedBlock
}

func cloneTranscriptBlock(block *transcriptblock.Block) *transcriptblock.Block {
	if block == nil {
		return nil
	}
	clone := *block
	cloneTranscriptNode(&clone.Root)
	return &clone
}

func cloneTranscriptNode(node *transcriptblock.Node) {
	node.Props = slices.Clone(node.Props)
	node.Children = slices.Clone(node.Children)
	for index := range node.Children {
		cloneTranscriptNode(&node.Children[index])
	}
}
