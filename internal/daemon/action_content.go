package daemon

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/actiongate"
	"github.com/compozy/compozy/internal/contentscan"
	"github.com/compozy/compozy/internal/session"
)

// An ACP result can reach the model before the daemon sees it. Retain the mark
// in memory if the database cannot commit the observation.
type actionContent struct {
	state   *bootState
	unsaved sync.Map
}

func (b *toolApprovalBridge) ObserveToolContent(ctx context.Context, id string, result contentscan.Result) {
	if b != nil && b.actions != nil && b.actions.observer != nil {
		b.actions.observer.observe(ctx, id, result)
	}
}

func (s *actionContent) observe(ctx context.Context, id string, result contentscan.Result) {
	if s == nil || id == "" || result.Rule == "" && len(result.Digests) == 0 {
		return
	}
	provider, ok := s.state.registry.(instanceRepositoryProvider)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	if err := provider.Instances().RecordToolContent(ctx, id, result); err != nil {
		if result.Rule != "" {
			s.unsaved.Store(id, true)
		}
		if s.state.logger != nil {
			s.state.logger.WarnContext(ctx, "Cannot store tool content facts", "session_id", id)
		}
	}
}

func (s *actionContent) clear(ctx context.Context, id string) {
	if s == nil || id == "" {
		return
	}
	provider, ok := s.state.registry.(instanceRepositoryProvider)
	if !ok {
		return
	}
	if err := provider.Instances().ClearContentMark(ctx, id); err != nil {
		if s.state.logger != nil {
			s.state.logger.WarnContext(ctx, "Cannot clear the session content mark", "session_id", id)
		}
		return
	}
	s.unsaved.Delete(id)
}

func ownerNamedURL(raw json.RawMessage, words []string) bool {
	var input struct {
		URL string `json:"url"`
	}
	return json.Unmarshal(raw, &input) == nil && contentscan.LiteralURL(input.URL, words)
}

func (s *actionContent) facts(
	ctx context.Context,
	info *session.Info,
	call actiongate.Call,
	class actiongate.Classification,
) (bool, bool, error) {
	web := call.Kind == "fetch" || call.Tool == "compozy__browser_open" || call.Tool == "compozy__browser_navigate"
	if !web && !class.External {
		return false, false, nil
	}
	_, pending := s.unsaved.Load(info.ID)
	provider, ok := s.state.registry.(instanceRepositoryProvider)
	if !ok {
		return pending, false, nil
	}
	var input struct {
		URL string `json:"url"`
	}
	var digest string
	if web && json.Unmarshal(call.Input, &input) == nil {
		digest = contentscan.URLDigest(input.URL)
	}
	marked, known, err := provider.Instances().ContentFacts(ctx, info.ID, digest)
	return pending || marked, known, err
}
