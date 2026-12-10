package transcriptblock

import jsonv2 "encoding/json/v2"

const ActiveDraftContent = "$active_draft"

func PromptContent(block Block, content, variant string) (string, bool) {
	if content != ActiveDraftContent {
		return content, variant == ""
	}
	node := firstDraft(&block.Root)
	if node == nil {
		return "", false
	}
	var draft struct {
		Body     string `json:"body"`
		Variants []struct {
			ID   string `json:"id"`
			Body string `json:"body"`
		} `json:"variants"`
	}
	if err := jsonv2.Unmarshal(node.Props, &draft); err != nil {
		return "", false
	}
	if variant == "" {
		if len(draft.Variants) > 0 {
			return draft.Variants[0].Body, true
		}
		return draft.Body, true
	}
	for _, candidate := range draft.Variants {
		if candidate.ID == variant {
			return candidate.Body, true
		}
	}
	return "", false
}

func firstDraft(node *Node) *Node {
	if node.Type == NodeDraft {
		return node
	}
	for i := range node.Children {
		if draft := firstDraft(&node.Children[i]); draft != nil {
			return draft
		}
	}
	return nil
}
