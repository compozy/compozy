package core

import (
	"github.com/compozy/compozy/internal/agentmemory"
	"github.com/compozy/compozy/internal/api/contract"
)

func agentMemoryDocumentPayload(doc agentmemory.Document) contract.AgentMemoryDocument {
	entries := make([]contract.AgentMemoryEntry, len(doc.Entries))
	for i, entry := range doc.Entries {
		entries[i] = contract.AgentMemoryEntry{
			EntryDigest: entry.EntryDigest, Text: entry.Text, Learned: entry.Learned,
			SessionID: entry.SessionID, TurnID: entry.TurnID,
		}
		for _, link := range entry.Sources {
			entries[i].Sources = append(entries[i].Sources, contract.AgentMemorySource(link))
		}
	}
	return contract.AgentMemoryDocument{
		Entries: entries,
		Content: doc.Content,
		Digest:  doc.Digest,
		Budget: contract.AgentMemoryBudget{
			Lines:    doc.Budget.Lines,
			MaxLines: doc.Budget.MaxLines,
			Bytes:    doc.Budget.Bytes,
			MaxBytes: doc.Budget.MaxBytes,
		},
	}
}
func agentMemoryHistoryPayload(revisions []agentmemory.Revision) contract.AgentMemoryHistoryResponse {
	result := contract.AgentMemoryHistoryResponse{Revisions: make([]contract.AgentMemoryRevision, 0, len(revisions))}
	for _, revision := range revisions {
		result.Revisions = append(
			result.Revisions,
			contract.AgentMemoryRevision{ID: revision.ID, Digest: revision.Digest},
		)
	}
	return result
}
func agentMemorySearchPayload(results []agentmemory.SearchResult) contract.AgentMemorySearchResponse {
	response := contract.AgentMemorySearchResponse{Results: make([]contract.AgentMemorySearchResult, 0, len(results))}
	for _, result := range results {
		response.Results = append(
			response.Results,
			contract.AgentMemorySearchResult{
				SessionID: result.SessionID,
				Source:    result.Source,
				Text:      result.Text,
				File:      result.File,
				Line:      result.Line,
				Score:     result.Score,
			},
		)
	}
	return response
}

func agentMemoryValidationPayload(content string) contract.AgentMemoryValidateResponse {
	_, _, err := agentmemory.Overflow(content)
	diagnostics := []string{}
	if err != nil {
		diagnostics = append(diagnostics, err.Error())
	}
	return contract.AgentMemoryValidateResponse{Valid: err == nil, Diagnostics: diagnostics}
}

func agentMemoryChangesPayload(changes []agentmemory.Change) contract.AgentMemoryChangesResponse {
	result := contract.AgentMemoryChangesResponse{Changes: make([]contract.AgentMemoryChange, len(changes))}
	for i := range changes {
		result.Changes[i] = contract.AgentMemoryChange(changes[i])
	}
	return result
}
