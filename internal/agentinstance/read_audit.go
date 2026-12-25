package agentinstance

import "github.com/compozy/compozy/internal/automation/model"

type ReadEvidence struct {
	ReadID      string `json:"read_id"`
	ToolID      string `json:"tool_id"`
	CallSeq     int64  `json:"call_seq"`
	ResourceRef string `json:"resource_ref"`
	BaselineRef string `json:"baseline_ref,omitempty"`
	Summary     string `json:"summary"`
	Complete    bool   `json:"complete"`
}

type ReadAudit struct {
	ReadStatus       string                  `json:"read_status,omitempty"`
	UnsatisfiedReads []model.UnsatisfiedRead `json:"unsatisfied_reads"`
	ReadEvidence     []ReadEvidence          `json:"read_evidence"`
}

type PreviewProposal struct {
	Title    string   `json:"title"`
	Body     string   `json:"body"`
	ItemKeys []string `json:"item_keys,omitempty"`
}

type CheckSummary struct {
	Title    string   `json:"title"`
	Body     string   `json:"body"`
	ItemKeys []string `json:"item_keys,omitempty"`
}
