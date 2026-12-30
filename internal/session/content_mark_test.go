package session

import (
	"context"
	"testing"

	"github.com/compozy/compozy/internal/acp"
)

func TestContentMarkOperatorMessage(t *testing.T) {
	t.Parallel()
	var got []string
	var m Manager
	WithOperatorMessageObserver(func(_ context.Context, id string) { got = append(got, id) })(&m)
	for _, req := range []promptRequest{
		{target: "agent"},
		{target: "app", appIngress: true, humanIngress: true},
		{target: "wake", turnSource: TurnSourceSynthetic, humanIngress: true},
		{target: "person", humanIngress: true, turnSource: TurnSourceUser},
	} {
		m.observeOperatorMessage(t.Context(), &req)
	}
	req := promptRequest{target: "operator", humanIngress: true, turnSource: TurnSourceUser}
	req.meta.Origin = &acp.PromptOriginMeta{Kind: acp.PromptOriginKindOperator}
	m.observeOperatorMessage(t.Context(), &req)
	if len(got) != 2 || got[0] != "person" || got[1] != "operator" {
		t.Fatalf("clear marks for %v", got)
	}
}
