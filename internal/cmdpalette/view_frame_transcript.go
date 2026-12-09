package cmdpalette

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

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
	return validateFrameEnvelope(frame)
}

func applyTranscriptFrameLocked(v *viewSession, frame *ViewFrame) error {
	if _, used := v.liveRevisions[frame.Revision]; used {
		return ErrViewFrameStale
	}
	block := frame.Block
	if frame.Patch != nil {
		if frame.Patch.To != frame.Revision {
			return fmt.Errorf("transcript view: patch target %q differs from frame revision", frame.Patch.To)
		}
		decoded, err := applyViewBlockPatch(v.block, frame.Patch, v.footer)
		if err != nil {
			return err
		}
		block = decoded
	}
	v.block = block
	v.liveRevisions[frame.Revision] = struct{}{}
	return nil
}

func applyViewBlockPatch(base *transcriptblock.Block, patch *ViewPatch, footer string) (*transcriptblock.Block, error) {
	var block transcriptblock.Block
	err := applyViewPatchDocument(base, patch.Ops, func(wire []byte) error {
		var err error
		block, err = transcriptblock.Decode(json.RawMessage(wire), transcriptblock.Options{AllowHandlers: true})
		return err
	})
	if err != nil {
		return nil, err
	}
	block.Footer = footer
	return &block, nil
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
