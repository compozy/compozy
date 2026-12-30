package actiongate

import (
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

type Reviewer interface {
	Review(context.Context, ReviewRequest) (ReviewResult, error)
}

type ReviewDecision string

const (
	ReviewAllow   ReviewDecision = "allow"
	ReviewAsk     ReviewDecision = "ask"
	ReviewDeny    ReviewDecision = "deny"
	ReviewTimeout                = 30 * time.Second
)

type OwnerWords struct {
	Text    string    `json:"text"`
	At      time.Time `json:"at"`
	Current bool      `json:"current"`
}

type ActionView struct {
	Tool      string          `json:"tool"`
	Target    string          `json:"target"`
	Arguments json.RawMessage `json:"arguments"`
}

type ReviewRequest struct {
	SessionID, InstanceID, TurnID string
	OwnerWords                    []OwnerWords
	TargetSource, AgentRole       string
	Action                        ActionView
	Class                         Class
	InputDigest                   string
	OperatorTurn                  bool
	ModelSelected                 func(string) `json:"-"`
}

type ReviewResult struct {
	Decision    ReviewDecision `json:"decision"`
	Risk        string         `json:"risk"`
	Reason      string         `json:"reason"`
	Model       string         `json:"-"`
	InputDigest string         `json:"-"`
}

type ReviewCall func(context.Context, ReviewRequest, string, json.RawMessage) (json.RawMessage, string, error)

type reviewSession struct {
	lastMessage        int64
	consecutive, total int
}

func (s reviewSession) open() bool { return s.consecutive >= 3 || s.total >= 20 }

// ModelReviewer retains only denial counts and the latest operator event sequence.
type ModelReviewer struct {
	call     ReviewCall
	mu       sync.Mutex
	sessions map[string]reviewSession
}

var _ Reviewer = (*ModelReviewer)(nil)

func NewReviewer(call ReviewCall) *ModelReviewer {
	return &ModelReviewer{call: call, sessions: make(map[string]reviewSession)}
}

// OperatorMessage resets both counters once for each new operator message.
func (r *ModelReviewer) OperatorMessage(id string, sequence int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if sequence > r.sessions[id].lastMessage {
		r.sessions[id] = reviewSession{lastMessage: sequence}
	}
}

func (r *ModelReviewer) Ready(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return id != "" && r.call != nil && !r.sessions[id].open()
}

func (r *ModelReviewer) Review(ctx context.Context, req ReviewRequest) (ReviewResult, error) {
	r.mu.Lock()
	start := r.sessions[req.SessionID]
	r.mu.Unlock()
	ask := ReviewResult{Decision: ReviewAsk, Risk: "high", InputDigest: req.InputDigest}
	if start.open() || r.call == nil || req.SessionID == "" || req.InputDigest == "" || req.Class == ClassPersonOnly {
		ask.Reason = "This action requires a person."
		return ask, nil
	}
	prompt, err := reviewPrompt(req)
	if err != nil {
		ask.Reason = "The reviewer could not read the action."
		return ask, err
	}
	ctx, cancel := context.WithTimeout(ctx, ReviewTimeout)
	defer cancel()
	type answer struct {
		raw   json.RawMessage
		model string
		err   error
	}
	// A provider can outlive the review deadline. Publish its route before it runs.
	var selected atomic.Pointer[string]
	req.ModelSelected = func(model string) { selected.Store(&model) }
	complete := make(chan answer, 1)
	go func() {
		raw, model, err := r.call(ctx, req, prompt, json.RawMessage(reviewSchema))
		complete <- answer{raw, model, err}
	}()
	var reply answer
	select {
	case <-ctx.Done():
		if model := selected.Load(); model != nil {
			ask.Model = *model
		}
		ask.Reason = "The review did not finish in time."
		return ask, ctx.Err()
	case reply = <-complete:
	}
	ask.Model = reply.model
	if reply.err != nil || ctx.Err() != nil || strings.TrimSpace(reply.model) == "" {
		ask.Reason = "The reviewer could not complete the review."
		return ask, errors.New("action review failed")
	}
	result, err := decodeReview(reply.raw)
	if err != nil {
		ask.Reason = "The reviewer returned an invalid decision."
		return ask, err
	}
	result.Model, result.InputDigest = reply.model, req.InputDigest
	r.mu.Lock()
	defer r.mu.Unlock()
	current := r.sessions[req.SessionID]
	if current.open() || current.lastMessage != start.lastMessage {
		ask.Reason = "The request changed during the review."
		return ask, nil
	}
	if result.Decision == ReviewDeny {
		current.total++
		current.consecutive++
	} else {
		current.consecutive = 0
	}
	r.sessions[req.SessionID] = current
	return result, nil
}

func decodeReview(raw json.RawMessage) (ReviewResult, error) {
	var result ReviewResult
	if !raw.IsValid() || jsonv2.Unmarshal(raw, &result, jsonv2.RejectUnknownMembers(true)) != nil ||
		(result.Decision != ReviewAllow && result.Decision != ReviewAsk && result.Decision != ReviewDeny) ||
		(result.Risk != "low" && result.Risk != "medium" && result.Risk != "high") ||
		strings.TrimSpace(result.Reason) == "" || utf8.RuneCountInString(result.Reason) > 240 {
		return ReviewResult{}, errors.New("invalid action review response")
	}
	reason := []rune(RedactText(result.Reason))
	result.Reason = string(reason[:min(len(reason), 240)])
	return result, nil
}
