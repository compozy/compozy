package automation

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/automation/model"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/heartbeat/source"
	"github.com/compozy/compozy/internal/store"
)

const (
	jobOwnerKind     = "job"
	triggerOwnerKind = "trigger"
	precheckChanged  = "changed"
	precheckFailed   = "check_failed"
	nullJSON         = "null"
)

type PositionStore interface {
	AutomationPosition(context.Context, string, string) (model.Position, error)
	SaveAutomationPosition(context.Context, *model.PositionUpdate) error
	AutomationContinuation(context.Context, string, string) (string, error)
	GetRun(context.Context, string) (Run, error)
}

type SourceReader func(context.Context, PrecheckOwner, jsontext.Value, bool) (source.Result, error)

type SourceChecks struct {
	mu        sync.Mutex
	results   map[string]int64
	Templates func(context.Context, source.CatalogScope) ([]TriggerTemplate, error)
	Store     PositionStore
	Read      SourceReader
	Settings  func() config.AutomationPrechecks
	Now       func() time.Time
	Slots     chan struct{}
}

var _ Prechecker = (*SourceChecks)(nil)

func jobOwner(j *Job) PrecheckOwner {
	return PrecheckOwner{
		Kind:        jobOwnerKind,
		ID:          j.ID,
		WorkspaceID: j.WorkspaceID,
		ProfileID:   j.ProfileID,
		Agent:       j.AgentName,
		Precheck:    *j.Precheck,
	}
}

func (m *Manager) TestPrecheck(ctx context.Context, id string) (PrecheckTestResult, error) {
	job, err := m.GetJob(ctx, id)
	if err != nil {
		return PrecheckTestResult{}, err
	}
	if job.Precheck == nil || m.dispatcher.checks == nil {
		return PrecheckTestResult{}, errors.New("automation: no precheck is available")
	}
	result, err := m.dispatcher.checks.Poll(ctx, jobOwner(&job), "")
	return result.PrecheckTestResult, precheckError(err)
}

func (s *SourceChecks) Poll(ctx context.Context, o PrecheckOwner, runID string) (PrecheckResult, error) {
	result, err := s.poll(ctx, o, runID)
	if runID != "" && result.Result != "" {
		s.mu.Lock()
		if s.results == nil {
			s.results = make(map[string]int64)
		}
		s.results[result.Result]++
		s.mu.Unlock()
	}
	return result, err
}

func (s *SourceChecks) counts() map[string]int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.results)
}

func (s *SourceChecks) poll(ctx context.Context, o PrecheckOwner, runID string) (PrecheckResult, error) {
	cfg := s.Settings()
	if !cfg.Enabled {
		return PrecheckResult{}, errors.New("automation: prechecks are disabled")
	}
	timeout, err := time.ParseDuration(cfg.Timeout)
	if err != nil {
		return PrecheckResult{}, err
	}
	readCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	select {
	case s.Slots <- struct{}{}:
		defer func() { <-s.Slots }()
	case <-readCtx.Done():
		return PrecheckResult{}, readCtx.Err()
	}
	update, err := s.pollPosition(ctx, o)
	if err != nil {
		return PrecheckResult{}, err
	}
	p := &update.After
	if runID != "" && o.Kind == jobOwnerKind && p.PendingItems != "" {
		return s.pending(ctx, &update, runID)
	}
	now := s.Now().UTC()
	// Compare scheduled fires on the same clock, independent of admission delay.
	fire := now
	if o.Kind == jobOwnerKind && o.ScheduledAt != nil {
		fire = o.ScheduledAt.UTC()
	}
	if runID != "" && p.NextCheckAt != "" && p.NextCheckAt > store.FormatTimestamp(fire) {
		if p.PendingItems != "" {
			return PrecheckResult{Result: "pending"}, nil
		}
		return PrecheckResult{Result: "no_change"}, nil
	}
	interval, err := time.ParseDuration(cfg.MinInterval)
	if err != nil {
		return PrecheckResult{}, err
	}
	interval = max(interval, o.Interval)
	p.NextCheckAt = store.FormatTimestamp(fire.Add(interval))
	if runID != "" && o.Kind == triggerOwnerKind && p.PendingItems != "" {
		// Reserve the retry window before dispatch. A restart must observe it too.
		if err := s.Store.SaveAutomationPosition(ctx, &update); err != nil {
			return PrecheckResult{}, err
		}
		return s.pending(ctx, &update, runID)
	}
	return s.readPosition(ctx, readCtx, o, runID, &update, now, interval, cfg.FailureThreshold)
}

func (s *SourceChecks) readPosition(
	ctx, readCtx context.Context, o PrecheckOwner, runID string, update *model.PositionUpdate,
	now time.Time, interval time.Duration, failureThreshold int,
) (PrecheckResult, error) {
	p := &update.After
	p.LastCheckedAt = store.FormatTimestamp(now)
	reading, err := s.Read(readCtx, o, jsontext.Value(p.State), runID == "")
	if e, ok := errors.AsType[*source.Error](err); ok && e.DiagnosticCode() == "source_starting" {
		return PrecheckResult{}, err
	}
	if o.Current != nil && !o.Current() {
		return PrecheckResult{}, model.ErrPositionChanged
	}
	if err != nil {
		return s.failure(ctx, update, runID, failureThreshold, err)
	}
	p.FailureStreak, p.LastErrorCode = 0, ""
	result, err := evaluateReading(update, o, runID, reading, now)
	if err != nil || runID == "" {
		return result, err
	}
	if o.Current != nil && !o.Current() {
		return PrecheckResult{}, model.ErrPositionChanged
	}
	if o.Kind == triggerOwnerKind && result.Result == precheckChanged {
		p.NextCheckAt = store.FormatTimestamp(s.Now().UTC().Add(interval))
	}
	return result, s.Store.SaveAutomationPosition(ctx, update)
}

func (s *SourceChecks) pollPosition(ctx context.Context, o PrecheckOwner) (model.PositionUpdate, error) {
	before, err := s.Store.AutomationPosition(ctx, o.Kind, o.ID)
	if err != nil {
		return model.PositionUpdate{}, err
	}
	raw, err := json.Marshal(o.Precheck, json.Deterministic(true))
	if err != nil {
		return model.PositionUpdate{}, err
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(raw))
	update := model.PositionUpdate{Before: before, After: before, ProfileID: o.ProfileID, WorkspaceID: o.WorkspaceID}
	p := &update.After
	if p.RefDigest != digest {
		*p = model.Position{OwnerKind: o.Kind, OwnerID: o.ID, RefDigest: digest, Generation: before.Generation}
	}
	return update, nil
}

func (s *SourceChecks) failure(
	ctx context.Context,
	u *model.PositionUpdate,
	id string,
	threshold int,
	cause error,
) (PrecheckResult, error) {
	result := PrecheckResult{Result: precheckFailed}
	if id == "" {
		return result, cause
	}
	p := &u.After
	p.FailureStreak++
	p.LastErrorCode = precheckFailed
	if e, ok := errors.AsType[*source.Error](cause); ok {
		p.LastErrorCode = e.DiagnosticCode()
	}
	if p.FailureStreak == int64(threshold) {
		noticeID, err := store.NewID("notice")
		if err != nil {
			return result, errors.Join(cause, err)
		}
		u.NoticeID = noticeID
	}
	return result, errors.Join(cause, s.Store.SaveAutomationPosition(ctx, u))
}

func (s *SourceChecks) pending(ctx context.Context, u *model.PositionUpdate, id string) (PrecheckResult, error) {
	p := &u.After
	var r PrecheckResult
	if p.OwnerKind == jobOwnerKind && p.PendingRunID != id {
		prior, err := s.Store.GetRun(ctx, p.PendingRunID)
		if err != nil && !errors.Is(err, ErrRunNotFound) {
			return r, err
		}
		if prior.Status == RunRunning || prior.Status == RunScheduled || prior.Status == RunDelegated {
			r.Result = "pending"
			return r, nil
		}
		p.PendingRunID = id
		if err := s.Store.SaveAutomationPosition(ctx, u); err != nil {
			return r, err
		}
	}
	if err := json.Unmarshal([]byte(p.PendingItems), &r.Items); err != nil {
		return r, err
	}
	r.Result, r.Generation, r.ChangeCount = precheckChanged, p.Generation, len(r.Items)
	if p.OwnerKind == jobOwnerKind {
		continuation, err := s.Store.AutomationContinuation(ctx, p.OwnerID, p.ChangeKey)
		if err != nil {
			return r, err
		}
		r.Continuation = continuation
	}
	return r, nil
}

func evaluateReading(
	u *model.PositionUpdate,
	o PrecheckOwner,
	id string,
	reading source.Result,
	now time.Time,
) (PrecheckResult, error) {
	p := &u.After
	var result PrecheckResult
	result.Checked = o.Precheck.Kind
	if o.Precheck.Kind == "http" && reading.Checked != "" {
		result.Checked = reading.Checked
	}
	baseline := p.State == "" && !o.Precheck.RunOnFirst
	if baseline && reading.More && o.Precheck.Kind == "file" {
		state, err := source.FileBaseline(reading.State)
		if err != nil {
			return result, err
		}
		reading.State = state
	}
	next := cmp.Or(string(reading.State), p.State, nullJSON)
	p.Generation++
	result.Generation = p.Generation
	result.Result = "no_change"
	switch {
	case baseline:
		result.Result = "baseline"
	case len(reading.Items) > 0:
		result.More = reading.More
		result.Result = "filtered"
		for _, item := range reading.Items {
			data, err := itemData(item)
			if err != nil {
				return result, err
			}
			index := failedRule(o.Precheck.Filter, ActivationEnvelope{Data: data})
			if index < 0 {
				result.Items = append(result.Items, item)
				continue
			}
			result.FilteredCount++
			if id != "" {
				event, err := discardItem(o, id, item, index, now)
				if err != nil {
					return result, err
				}
				u.Discards = append(u.Discards, event)
			}
		}
	}
	result.ChangeCount = len(result.Items)
	if result.ChangeCount == 0 {
		p.State = next
		return result, nil
	}
	raw, err := json.Marshal(result.Items)
	if err != nil {
		return result, err
	}
	result.Result = precheckChanged
	p.PendingItems, p.PendingState, p.PendingRunID = string(raw), next, id
	p.ChangeKey = fmt.Sprintf("%s:%d", p.RefDigest, p.Generation)
	p.LastChangedAt = p.LastCheckedAt
	return result, nil
}

func itemData(item source.Item) (map[string]any, error) {
	data := map[string]any{}
	if len(item.Attributes) > 0 && string(item.Attributes) != nullJSON {
		if err := json.Unmarshal(item.Attributes, &data); err != nil {
			return nil, err
		}
	}
	data["key"], data["title"] = item.Key, item.Title
	if item.Summary != "" {
		data["summary"] = item.Summary
	}
	if item.URL != "" {
		data["url"] = item.URL
	}
	return data, nil
}

// RetryContinuation reads the latest receipts without polling the source or claiming another fire.
func (s *SourceChecks) RetryContinuation(ctx context.Context, jobID, runID string, generation int64) (string, error) {
	p, err := s.Store.AutomationPosition(ctx, jobOwnerKind, jobID)
	if err != nil {
		return "", err
	}
	if p.PendingRunID != runID || p.Generation != generation || p.ChangeKey == "" {
		return "", model.ErrPositionChanged
	}
	return s.Store.AutomationContinuation(ctx, jobID, p.ChangeKey)
}

func (s *SourceChecks) Commit(ctx context.Context, o PrecheckOwner, id string) error {
	p, err := s.Store.AutomationPosition(ctx, o.Kind, o.ID)
	if err != nil || p.PendingRunID != id {
		return err
	}
	if o.Kind == jobOwnerKind {
		return model.ErrPositionChanged
	}
	u := model.PositionUpdate{Before: p, After: p}
	u.After.State = p.PendingState
	u.After.PendingState, u.After.PendingItems, u.After.ChangeKey, u.After.PendingRunID = "", "", "", ""
	return s.Store.SaveAutomationPosition(ctx, &u)
}

func (s *SourceChecks) Drop(ctx context.Context, o PrecheckOwner, id string) error {
	p, err := s.Store.AutomationPosition(ctx, o.Kind, o.ID)
	if err != nil || p.PendingRunID != id {
		return err
	}
	return s.Store.SaveAutomationPosition(ctx, &model.PositionUpdate{Before: p, After: model.Position{
		OwnerKind: o.Kind, OwnerID: o.ID, Generation: p.Generation,
	}})
}
