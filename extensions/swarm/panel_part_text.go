package swarm

import (
	"context"
	"database/sql"
	jsonv1 "encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"

	"github.com/compozy/compozy/sdk/go/contracts"
)

// The sources of a text part.
const (
	partSourceMessage = "message" // With the message number.
	partSourceBrief   = "brief"   // With the member name.
	partSourceSummary = "summary" // The final summary, without an ID.
	partSourceLeft    = "left"    // The detail of an open item, with the item ID.
)

// partEnvelope is the space for the reference, the cursors and the JSON fields of a part.
const partEnvelope = 1 << 10

// textPart answers the rest of a cut text. Ref: text:<swarm>:<source>:<id>.
func textPart(ctx context.Context, c call, req *panelPartRequest) (contracts.PanelPart, error) {
	text, media, err := partText(ctx, c.db, req)
	if err != nil {
		return contracts.PanelPart{}, err
	}
	part := contracts.PanelPart{Total: int64(len(text))}
	budget := req.budget - partEnvelope
	if req.cursor == "" && len(media) > 0 {
		wire, err := jsonv1.Marshal(media)
		if err != nil {
			return contracts.PanelPart{}, err
		}
		part.Media, budget = media, budget-len(wire)
	}
	part.Text, part.Next, err = textChunk(text, req.cursor, budget)
	return part, err
}

func partText(ctx context.Context, q rowQuery, req *panelPartRequest) (string, []contracts.PanelMedia, error) {
	r := &req.status
	if len(req.args) == 1 && req.args[0] == partSourceSummary && r.finalSummary != "" {
		return r.finalSummary, nil, nil
	}
	if len(req.args) != 2 {
		return "", nil, unknownPart()
	}
	switch source, id := req.args[0], req.args[1]; source {
	case partSourceMessage:
		if seq := messageNumber(id); seq > 0 {
			return messageText(ctx, q, r, seq)
		}
	case partSourceBrief:
		for i := range r.Members {
			if m := &r.Members[i]; m.Name == id && m.briefSeq > 0 {
				return messageText(ctx, q, r, m.briefSeq)
			}
		}
	case partSourceLeft:
		if detail := r.Result.leftDetail(id); detail != "" {
			return detail, nil, nil
		}
	}
	return "", nil, unknownPart()
}

func messageText(
	ctx context.Context, q rowQuery, r *statusResult, seq int64,
) (text string, media []contracts.PanelMedia, err error) {
	var message feedMessage
	var captures string
	err = q.QueryRowContext(ctx, `SELECT m.author_name, m.kind, m.text,
		`+messageMediaSQL+`
		FROM messages m WHERE m.swarm_id = ? AND m.seq = ?`, r.SwarmID, seq).
		Scan(&message.Author.Name, &message.Kind, &message.Text, &captures)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, unknownPart()
	}
	if err != nil {
		return "", nil, fmt.Errorf("swarm %s: read message %d: %w", r.SwarmID, seq, err)
	}
	if err := jsonv2.Unmarshal([]byte(captures), &media); err != nil {
		return "", nil, err
	}
	return visibleMessageText(&message, r.locale), media, nil
}
