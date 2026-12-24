package core

import (
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/searchtext"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/sessionsearch"
)

func sessionSearchResponse(
	result *sessionsearch.Result, rows []contract.SessionPayload,
) contract.SessionSearchResponse {
	byID := make(map[string]*contract.SessionPayload, len(rows))
	for index := range rows {
		byID[rows[index].ID] = &rows[index]
	}
	response := contract.SessionSearchResponse{
		Query:     sessionSearchQuery(result),
		Sessions:  make([]contract.SessionSearchSessionResult, 0, len(result.Sessions)),
		Messages:  make([]contract.SessionSearchMessageResult, 0, len(result.Messages)),
		Targets:   make([]contract.SessionSearchTargetResult, 0, len(result.Targets)),
		Truncated: sessionSearchTruncated(result),
		Index:     sessionSearchIndexSummary(result),
	}
	for index := range result.Sessions {
		hit := &result.Sessions[index]
		row := byID[hit.SessionID]
		if row == nil {
			continue
		}
		item := contract.SessionSearchSessionResult{
			Session: *row, TitleSegments: sessionSearchSegments(hit.TitleSegments),
			MatchCount: hit.MatchCount, Score: hit.Score,
		}
		if hit.Match != nil {
			item.Match = new(sessionSearchMatch(hit.Match))
		}
		if hit.Child != nil {
			item.Child = &contract.SessionSearchChild{
				SessionID: hit.Child.SessionID, AgentName: hit.Child.AgentName,
				TitleSegments: sessionSearchSegments(hit.Child.TitleSegments),
			}
		}
		response.Sessions = append(response.Sessions, item)
	}
	for index := range result.Messages {
		hit := &result.Messages[index]
		row := byID[hit.SessionID]
		if row == nil {
			continue
		}
		response.Messages = append(response.Messages, contract.SessionSearchMessageResult{
			Session: *row, MatchCount: hit.MatchCount, Score: hit.Score,
			Match: sessionSearchMatch(&hit.Match),
		})
	}
	for index := range result.Targets {
		hit := &result.Targets[index]
		if row := byID[hit.SessionID]; row != nil {
			response.Targets = append(response.Targets, contract.SessionSearchTargetResult{
				Session: *row, Match: sessionSearchTargetMatch(&hit.Match),
				MatchCount: hit.MatchCount, Score: hit.Score,
			})
		}
	}
	return response
}

func sessionSearchMatch(match *sessionsearch.Match) contract.SessionSearchMatch {
	return contract.SessionSearchMatch{
		SessionID: match.SessionID, SessionTitle: match.SessionTitle, AgentName: match.AgentName,
		Sequence: match.Sequence, Author: contract.SessionSearchAuthor(match.Author),
		SenderTitle: match.SenderTitle, At: match.At, Snippet: match.Snippet,
		Segments: sessionSearchSegments(match.Segments),
	}
}

func sessionSearchToolMatch(match *sessionsearch.Match) contract.SessionSearchToolMatch {
	return contract.SessionSearchToolMatch{
		SessionID: match.SessionID, SessionTitle: match.SessionTitle, AgentName: match.AgentName,
		Sequence: match.Sequence, Author: contract.SessionSearchAuthor(match.Author),
		SenderTitle: match.SenderTitle, At: match.At, Snippet: match.Snippet,
	}
}

func sessionSearchTargetMatch(match *sessionsearch.TargetMatch) contract.SessionSearchTargetMatch {
	return contract.SessionSearchTargetMatch{
		SessionID: match.SessionID, SessionTitle: match.SessionTitle, AgentName: match.AgentName,
		Kind: contract.SessionSearchTargetKind(match.Kind), Action: contract.SessionSearchTargetAction(match.Action),
		Target: match.Target, Uses: int(match.Uses), Sequence: match.Sequence, At: match.At,
	}
}

// SessionSearchToolPayload keeps the groups of the answer and makes each row compact.
func SessionSearchToolPayload(answer *SessionSearchAnswer) contract.SessionSearchToolResponse {
	result := &answer.Result
	infos := make(map[string]*session.Info, len(answer.Page.Sessions))
	for _, info := range answer.Page.Sessions {
		infos[info.ID] = info
	}
	response := contract.SessionSearchToolResponse{
		Query:     sessionSearchQuery(result),
		Sessions:  make([]contract.SessionSearchToolTitle, 0, len(result.Sessions)),
		Messages:  make([]contract.SessionSearchToolMessage, 0, len(result.Messages)),
		Targets:   make([]contract.SessionSearchToolTarget, 0, len(result.Targets)),
		Truncated: sessionSearchTruncated(result),
		Index:     sessionSearchIndexSummary(result),
	}
	for index := range result.Sessions {
		hit := &result.Sessions[index]
		info := infos[hit.SessionID]
		if info == nil {
			continue
		}
		item := contract.SessionSearchToolTitle{
			SessionSearchToolSession: sessionSearchToolSession(info, hit.Title, hit.MatchCount),
		}
		if hit.Match != nil {
			item.Match = new(sessionSearchToolMatch(hit.Match))
		}
		response.Sessions = append(response.Sessions, item)
	}
	for index := range result.Messages {
		hit := &result.Messages[index]
		info := infos[hit.SessionID]
		if info == nil {
			continue
		}
		response.Messages = append(response.Messages, contract.SessionSearchToolMessage{
			SessionSearchToolSession: sessionSearchToolSession(info, hit.Title, hit.MatchCount),
			Match:                    sessionSearchToolMatch(&hit.Match),
		})
	}
	for index := range result.Targets {
		hit := &result.Targets[index]
		if info := infos[hit.SessionID]; info != nil {
			response.Targets = append(response.Targets, contract.SessionSearchToolTarget{
				SessionSearchToolSession: sessionSearchToolSession(info, hit.Title, hit.MatchCount),
				Match:                    sessionSearchTargetMatch(&hit.Match),
			})
		}
	}
	return response
}

func sessionSearchToolSession(info *session.Info, title string, matches int) contract.SessionSearchToolSession {
	return contract.SessionSearchToolSession{
		SessionID: info.ID, Title: title, AgentName: info.AgentName, WorkspaceID: info.WorkspaceID,
		Archived: info.ArchivedAt != nil, MatchCount: matches,
	}
}

func sessionSearchQuery(result *sessionsearch.Result) contract.SessionSearchQuery {
	query := contract.SessionSearchQuery{
		Terms:   make([]contract.SessionSearchTerm, 0, len(result.Terms)),
		Filters: make([]contract.SessionSearchFilter, 0, len(result.Filters)),
	}
	for _, term := range result.Terms {
		query.Terms = append(query.Terms, contract.SessionSearchTerm{Text: term.Text})
	}
	for _, filter := range result.Filters {
		query.Filters = append(query.Filters, contract.SessionSearchFilter{
			Key: filter.Key, Value: filter.Value, Status: contract.SessionSearchFilterStatus(filter.Status),
		})
	}
	return query
}

func sessionSearchTruncated(result *sessionsearch.Result) contract.SessionSearchTruncated {
	return contract.SessionSearchTruncated{
		Sessions: result.SessionsTruncated, Messages: result.MessagesTruncated, Targets: result.TargetsTruncated,
	}
}

func sessionSearchIndexSummary(result *sessionsearch.Result) contract.SessionSearchIndexSummary {
	return contract.SessionSearchIndexSummary{
		State:           contract.SessionSearchIndexState(result.Index.State),
		IndexedSessions: result.Index.IndexedSessions,
		TotalSessions:   result.Index.TotalSessions,
	}
}

func sessionSearchPreviewMessages(messages []sessionsearch.PreviewMessage) []contract.SessionSearchPreviewMessage {
	rows := make([]contract.SessionSearchPreviewMessage, 0, len(messages))
	for index := range messages {
		message := &messages[index]
		rows = append(rows, contract.SessionSearchPreviewMessage{
			Sequence: message.Sequence, Author: contract.SessionSearchAuthor(message.Author),
			SenderTitle: message.SenderTitle, At: message.At, Selected: message.Selected,
			Segments: sessionSearchSegments(message.Segments),
		})
	}
	return rows
}

// sessionSearchSegments copies marked text to its wire shape.
func sessionSearchSegments(segments []searchtext.Segment) []contract.SessionSearchSegment {
	rows := make([]contract.SessionSearchSegment, 0, len(segments))
	for _, segment := range segments {
		rows = append(rows, contract.SessionSearchSegment(segment))
	}
	return rows
}
