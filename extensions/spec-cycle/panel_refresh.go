package speccycle

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"time"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

const (
	snapshotInterval = 4 * time.Second
	localRefresh     = 15 * time.Second
)

type panelRun struct {
	key     runKey
	host    hostAPI
	cancel  context.CancelFunc
	stopped chan struct{}
	wake    chan struct{}

	// The provider mutex owns scheduling and membership.
	views      map[*panelView]bool
	watched    map[string]sessionFacts
	loading    attachment
	discovered map[string]bool
	dirty      map[string]bool
	binding    attachment
	git        integrationFacts
}

type snapshotCache struct {
	run     *panelRun
	binding attachment
	git     integrationCache
	facts   map[string]sessionFacts
	dirty   map[string]bool
}

func (run *panelRun) schedule() {
	select {
	case run.wake <- struct{}{}:
	default:
	}
}

func (p *provider) sessionChanged(ctx context.Context, host hostAPI, frame *sdk.SessionChangedNotification) {
	if frame.Annotation.Namespace != Name {
		return
	}
	key := runKey{frame.WorkspaceID, frame.SessionID}
	if frame.Annotation.Kind == conductorRole {
		p.wakeRuns(key, attachment{})
		p.refreshBadge(ctx, host, key)
		return
	}
	if frame.Annotation.Kind != builderRole && frame.Annotation.Kind != reviewerRole {
		return
	}
	binding, err := p.loadAttachment(ctx, key.workspace, key.session)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return
	}
	p.wakeRuns(key, binding)
}

func (p *provider) wakeRuns(key runKey, binding attachment) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for scope, run := range p.runs {
		if scope.workspace != key.workspace {
			continue
		}
		_, watched := run.watched[key.session]
		if scope == key || (watched && matchesRunDirectory(binding, run.binding)) ||
			(run.discovered[key.session] && matchesRunDirectory(binding, run.loading)) {
			run.dirty[key.session] = true
			run.schedule()
		}
	}
}

func matchesRunDirectory(child, run attachment) bool {
	return child.SpecDir == "" || (child.SpecDir == run.SpecDir && child.Root == run.Root)
}

func (p *provider) beginDiscovery(run *panelRun, binding attachment) {
	if run == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	run.loading, run.discovered = binding, make(map[string]bool)
}

func (p *provider) watchDiscoveredSession(run *panelRun, id string) {
	if run == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	run.discovered[id] = true
}

func (p *provider) bindingChanged(binding attachment) {
	// Reconciliation drops the old run's cached facts before they can be reused.
	p.wakeRuns(runKey{binding.Workspace, binding.Session}, attachment{})
}

func (p *provider) refreshRun(ctx context.Context, run *panelRun) {
	defer close(run.stopped)
	timer := time.NewTimer(0)
	defer timer.Stop()
	var nextAllowed time.Time
	cache := snapshotCache{run: run}
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-run.wake:
		}
		timer.Stop()
		if !p.runVisible(run) {
			continue
		}

		if delay := time.Until(nextAllowed); delay > 0 {
			timer.Reset(delay)
			continue
		}
		if ctx.Err() != nil {
			return
		}
		cache.dirty = p.takeDirtySessions(run)
		data := p.loadSnapshot(ctx, run.host, run.key, &cache)
		cache.facts = data.Sessions
		// Keep one source snapshot across languages and render only visible locales.
		rendered := make(map[panelLanguage]*contracts.Panel)
		retry := false
		for _, view := range p.snapshotViews(run, &data) {
			tree := rendered[view.locale]
			if tree == nil {
				model := view.locale.derive(&data)
				next, _ := model.tree("", 0, nil)
				tree = &next
				rendered[view.locale] = tree
			}
			if !view.apply(ctx, tree) {
				retry = true
			}
		}
		p.refreshBadge(ctx, run.host, run.key)
		nextAllowed = time.Now().Add(snapshotInterval)
		nextLocal := time.Now().Add(localRefresh)
		if retry {
			nextLocal = nextAllowed
		}
		if data.PR.State == forgeOpen && data.ForgeUntil.Before(nextLocal) {
			nextLocal = data.ForgeUntil
		}
		timer.Reset(max(time.Until(nextAllowed), time.Until(nextLocal)))
	}
}

func (p *provider) runVisible(run *panelRun) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, visible := range run.views {
		if visible {
			return true
		}
	}
	return false
}

func (p *provider) takeDirtySessions(run *panelRun) map[string]bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	dirty := run.dirty
	run.dirty = make(map[string]bool)
	return dirty
}

func (p *provider) snapshotViews(run *panelRun, data *snapshot) []*panelView {
	p.mu.Lock()
	defer p.mu.Unlock()
	run.watched, run.binding, run.git = data.Sessions, data.Attachment, data.Git
	run.loading, run.discovered = attachment{}, nil
	views := make([]*panelView, 0, len(run.views))
	for view, visible := range run.views {
		if visible {
			views = append(views, view)
		}
	}
	return views
}

func (p *provider) refreshBadge(ctx context.Context, host hostAPI, key runKey) {
	// Serialize the read and publication for one run. A slow gh command must not
	// delay badges for unrelated sessions.
	p.badgeMu.Lock()
	for p.badgeFlights[key] != nil {
		done := p.badgeFlights[key]
		p.badgeMu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-done:
		}
		p.badgeMu.Lock()
	}
	if p.badgeFlights == nil {
		p.badgeFlights = make(map[runKey]chan struct{})
	}
	done := make(chan struct{})
	p.badgeFlights[key] = done
	p.badgeMu.Unlock()
	defer func() {
		p.badgeMu.Lock()
		delete(p.badgeFlights, key)
		close(done)
		p.badgeMu.Unlock()
	}()
	if ctx.Err() != nil {
		return
	}
	binding, err := p.loadAttachment(ctx, key.workspace, key.session)
	if err != nil {
		binding = attachment{}
	}
	data := snapshotFromCheckpoints(ctx, binding)
	count := p.badgeCount(ctx, &data)
	if ctx.Err() != nil {
		return
	}
	p.badgeMu.Lock()
	p.scheduleBadgeRefresh(host, key, nextBadgeRefresh(&data))
	previous, exists := p.badges[key]
	p.badgeMu.Unlock()
	if exists && previous == count {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	params := contracts.PanelsBadgeParams{
		WorkspaceID: key.workspace, SessionID: key.session, Panel: Name, Count: count, Tone: neutralTone,
	}
	if count > 0 {
		params.Tone = attention
	}
	err = host.Request(ctx, sdk.HostAPIMethod(contracts.HostAPIMethodPanelsBadge), params, &contracts.EmptyResult{})
	p.badgeMu.Lock()
	defer p.badgeMu.Unlock()
	if err != nil {
		if nextBadgeRefresh(&data).IsZero() {
			p.scheduleBadgeRefresh(host, key, time.Now().Add(localRefresh))
		}
		slog.DebugContext(ctx, "Could not publish Spec Cycle badge", "session_id", key.session, "error", err)
		return
	}
	if p.badges == nil {
		p.badges = make(map[runKey]int)
	}
	p.badges[key] = count
}

// nextBadgeRefresh returns when the badge must read the forge again. An open pull request and a
// failed forge read both retry when the cached entry expires. Only a terminal state stops polling.
func nextBadgeRefresh(data *snapshot) time.Time {
	switch {
	case data.PR.State == forgeOpen || !data.ForgeStaleSince.IsZero():
		return data.ForgeUntil
	case data.PR.State == "" && data.Run.Delivery == forgeDeliveryReady && data.Run.PR > 0:
		if data.ForgeUntil.IsZero() {
			return time.Now().Add(localRefresh)
		}
		return data.ForgeUntil
	default:
		return time.Time{}
	}
}

type badgeRefresh struct {
	timer *time.Timer
	at    time.Time
}

func (p *provider) startBadgeRefreshes(ctx context.Context) {
	p.badgeCtx, p.badgeCancel = context.WithCancel(ctx)
	p.badgeTimers = make(map[runKey]*badgeRefresh)
}

// scheduleBadgeRefresh is called with badgeMu held.
func (p *provider) scheduleBadgeRefresh(host hostAPI, key runKey, at time.Time) {
	if p.badgeTimers == nil {
		return
	}
	if pending := p.badgeTimers[key]; pending != nil {
		if pending.at.Equal(at) {
			return
		}
		pending.timer.Stop()
		delete(p.badgeTimers, key)
	}
	if at.IsZero() {
		return
	}
	pending := &badgeRefresh{at: at}
	p.badgeTimers[key] = pending
	pending.timer = time.AfterFunc(time.Until(at), func() {
		p.badgeMu.Lock()
		if p.badgeTimers[key] != pending {
			p.badgeMu.Unlock()
			return
		}
		delete(p.badgeTimers, key)
		// Shutdown closes admission under the same lock before it waits.
		p.badgeActive.Add(1)
		p.badgeMu.Unlock()
		defer p.badgeActive.Done()
		p.refreshBadge(p.badgeCtx, host, key)
	})
}

func (p *provider) stopBadgeRefreshes() {
	p.badgeMu.Lock()
	for _, pending := range p.badgeTimers {
		pending.timer.Stop()
	}
	p.badgeTimers = nil
	p.badgeMu.Unlock()
	p.badgeCancel()
	p.badgeActive.Wait()
}

func (p *provider) badgeCount(ctx context.Context, data *snapshot) int {
	if data.Run.Plan == planProposed {
		return 1
	}
	var blockers int
	for _, part := range data.Run.Parts {
		if part.State == partBlocked {
			blockers++
		}
	}
	if blockers > 0 {
		return blockers
	}
	head := data.Run.DeliveryHead
	if head == "" || (data.Run.Delivery != forgeDeliveryReady && data.Run.Delivery != localDeliveryReady) {
		return 0
	}
	var observed bool
	data.Git, data.Sessions, observed = p.lastLiveFacts(data.Attachment)
	if observed {
		// A hidden view stops refreshing Git, and the branch can move or conflict after
		// that. Read the current facts before merge readiness, and keep a failed read unavailable.
		var current integrationCache
		data.Git = current.read(ctx, data.Attachment.Root, data.Attachment.SpecDir, &data.Run)
	}
	if data.Run.Delivery == forgeDeliveryReady && data.Run.PR > 0 {
		entry := p.forge.read(ctx, data.forgeKey(), cmp.Or(data.Git.Path, data.Attachment.Root))
		data.setForge(entry)
		if entry.failures > 0 {
			return 0
		}
	}
	// The conductor's ready checkpoint is the local observation when no view has resolved Git yet.
	if !observed {
		data.Git = integrationFacts{Head: head, Available: true}
		for id, part := range data.Run.Parts {
			if part.Integrated != "" {
				data.Git.Landed = append(data.Git.Landed, landedPart{ID: id, SHA: part.Integrated})
			}
		}
	}
	model := derivePanel(data)
	if model.delivery.ready {
		return 1
	}
	return 0
}

func (p *provider) lastLiveFacts(binding attachment) (integrationFacts, map[string]sessionFacts, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	key := runKey{binding.Workspace, binding.Session}
	run := p.runs[key]
	if run == nil || run.binding != binding {
		return integrationFacts{}, nil, false
	}
	return run.git, run.watched, true
}
