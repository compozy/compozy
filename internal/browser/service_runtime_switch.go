package browser

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"slices"
	"time"
)

const switchProfileScope = "profile"

type runtimeSwitch struct {
	requested      string
	manager        *Manager
	actor          Actor
	profile        ProfileRecord
	source, target []*liveTab
	unmuted        []*liveTab
	paused         []*liveTab
	retiring       []*liveTab
	discarded      []*liveTab
	dormant        map[string]dormantTab
	whole          bool
}

var _ RuntimeSwitch = (*runtimeSwitch)(nil)

func (m *Manager) SwitchRuntime(
	ctx context.Context,
	a Actor,
	id string,
	r SwitchRuntimeRequest,
) (SwitchRuntimeResult, error) {
	var empty SwitchRuntimeResult
	if a.Kind != ActorHuman && a.Kind != ActorAgent {
		return empty, denied()
	}
	if r.Scope != "" && r.Scope != switchProfileScope && r.Scope != "tab" {
		return empty, invalidAction()
	}
	s := m.cfg.Runtime.state
	if err := s.gate.Lock(ctx); err != nil {
		return empty, err
	}
	defer s.gate.Unlock()
	tab, err := m.lookup(ctx, a, id)
	if err != nil {
		return empty, err
	}
	if r.Runtime == RuntimeDesktop && (a.Kind != ActorHuman || tab.profile.BrowserProfile == profileAgents) {
		return empty, DesktopUnavailable("background_unsupported")
	}
	if tab.lease == nil {
		return empty, failure(
			ErrorCodeIncognitoPersistenceDenied,
			"Select a persistent profile before you change the runtime.",
		)
	}
	if s.profiles.Purges == nil {
		return empty, denied()
	}
	profile, err := s.profiles.OpenProfile(ctx, a, OpenRequest{BrowserProfile: tab.profile.BrowserProfile})
	if err != nil {
		return empty, err
	}
	op := &runtimeSwitch{requested: id, manager: m, actor: a, profile: profile, whole: r.Scope == switchProfileScope}
	defer func() {
		if op.source != nil {
			m.cleanup.Done()
		}
	}()
	result, err := tab.lease.SwitchRuntime(ctx, tab.pageKey(), r, s.cookies, op)
	// Finish holds the lease. Only now can the selected driver save its final cookies and release it.
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), runtimeSwitchCleanupTimeout)
	defer cancel()
	err = errors.Join(err, op.stopDiscarded(cleanup))
	for _, t := range op.retiring {
		m.mu.Lock()
		err = errors.Join(err, m.closeTabLocked(cleanup, t, t.loopClose))
	}
	if len(result.MigratedTabs) == 0 {
		return result, err
	}
	err = errors.Join(err, op.saveRuntimes(cleanup, &result))
	// A popup worker can wait in Acquire. Join it after the lease unlocks.
	// The replacements retain the lease, so stop only the old drivers.
	for _, old := range op.source {
		if slices.Contains(op.discarded, old) {
			continue
		}
		err = errors.Join(err, old.stopDriver(cleanup))
	}
	return result, err
}

// A close can commit after Finish releases the Manager lock. Only the
// requested page must survive for the switch to succeed.
func (op *runtimeSwitch) saveRuntimes(ctx context.Context, result *SwitchRuntimeResult) error {
	m := op.manager
	result.MigratedTabs = result.MigratedTabs[:0]
	var issues error
	save := func(a Actor, id string, life int64) {
		err := m.storeTabRuntime(ctx, a, id, op.profile.BrowserProfile, string(result.Runtime), life)
		if errors.Is(err, sql.ErrNoRows) {
			if id == op.requested {
				issues = errors.Join(issues, missingTab())
			}
			return
		}
		issues = errors.Join(issues, err)
		result.MigratedTabs = append(result.MigratedTabs, id)
	}
	for _, t := range op.target {
		m.mu.Lock()
		current := m.tabs[t.id] == t
		m.mu.Unlock()
		if current {
			save(t.owner, t.id, t.info.Life)
		} else if t.id == op.requested && !slices.Contains(op.retiring, t) && !slices.Contains(op.discarded, t) {
			issues = errors.Join(issues, missingTab())
		}
	}
	for id, d := range op.dormant {
		save(d.systemActor(), id, d.request.placement.life)
	}
	slices.Sort(result.MigratedTabs)
	return issues
}

func (op *runtimeSwitch) reserve(ids []string) error {
	m := op.manager
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.removing[op.actor.WorkspaceID] != "" {
		return denied()
	}
	op.dormant = make(map[string]dormantTab)
	for id, d := range m.dormant {
		if d.profile != op.actor.ProfileID || d.request.BrowserProfile != op.profile.BrowserProfile {
			continue
		}
		if !op.whole || d.closing || m.removing[d.workspace] != "" || m.tabs[id] != nil || !op.canSwitch(d.workspace) {
			return failure(ErrorCodeProfileRuntimeConflict, "The browser profile has another saved tab.")
		}
		op.dormant[id] = d
	}
	tabs := make([]*liveTab, 0, len(ids))
	for _, id := range ids {
		t := m.tabs[id]
		if !op.canReserveLocked(t) {
			return missingTab()
		}
		if !op.canSwitch(t.owner.WorkspaceID) {
			return failure(
				ErrorCodeProfileRuntimeConflict,
				"Ask the operator to switch a profile that has tabs in other projects.",
			)
		}
		tabs = append(tabs, t)
	}
	for _, t := range tabs {
		t.switchFromHome = new(t.info.HomeSessionID)
		t.ready = false
	}
	// Shutdown must also wait for cleanup scheduled when the switch finishes.
	m.cleanup.Add(1)
	op.source = tabs
	return nil
}

func (op *runtimeSwitch) canReserveLocked(t *liveTab) bool {
	m := op.manager
	return t != nil && t.ready && m.unloads[t.pageKey()] == nil && t.loopClose == "" &&
		t.owner.ProfileID == op.actor.ProfileID && m.removing[t.owner.WorkspaceID] == "" &&
		t.profile.BrowserProfile == op.profile.BrowserProfile
}

func stoppedSwitchTab() error {
	return failure(ErrorCodeProfileRuntimeConflict, "The browser tab stopped during the runtime switch.")
}

func runtimeSwitchAllowed(t *liveTab) error {
	if t.driverStopped() {
		return stoppedSwitchTab()
	}
	if t.watches.pinned() {
		return failure(ErrorCodeProfileRuntimeConflict, "Stop the monitor before you change the browser runtime.")
	}
	if t.loginPinned() {
		return failure(ErrorCodeLoginRequestPending, "Complete the login before you change the browser runtime.")
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.info.PendingDialog != nil || len(t.info.PendingFileChoosers) > 0 || t.media.authRequest != "" ||
		t.media.chooser != nil {
		return failure(ErrorCodeProfileRuntimeConflict, "Close the dialog before you change the browser runtime.")
	}
	return nil
}

func (op *runtimeSwitch) Quiesce(ctx context.Context, ids []string) error {
	if err := op.reserve(ids); err != nil {
		return err
	}
	for _, t := range op.source {
		if err := runtimeSwitchAllowed(t); err != nil {
			return err
		}
		actor := op.actor
		actor.WorkspaceID = t.owner.WorkspaceID
		c := t.control
		c.mu.Lock()
		if c.state.Annotating {
			c.mu.Unlock()
			return failure(ErrorCodeAnnotating, "Complete the annotation before you change the browser runtime.")
		}
		if c.state.LoginReqID != "" || c.state.Draining || c.state.DevTools || len(c.queue) > 0 ||
			c.state.Owner != Unclaimed && !c.owns(actor) {
			c.mu.Unlock()
			return controlLost()
		}
		c.stopIdle()
		c.state.Draining = true
		c.state.Epoch++
		epoch := c.state.Epoch
		c.refs.takeover(epoch)
		c.mu.Unlock()
		if err := t.driver.FenceTakeover(ctx, epoch); err != nil {
			c.mu.Lock()
			if c.state.Epoch == epoch {
				c.failedFenceLocked(err, nil)
			} else {
				cancelFence(err)
			}
			c.mu.Unlock()
			return err
		}
		op.paused = append(op.paused, t)
		if err := t.callPage(
			ctx,
			"",
			epoch,
			"Page.setWebLifecycleState",
			map[string]string{"state": "frozen"},
			nil,
		); err != nil {
			return err
		}
	}
	return nil
}

func (op *runtimeSwitch) ExportCookies(ctx context.Context) ([]Cookie, error) {
	return op.source[0].driver.ExportCookies(ctx)
}

func (op *runtimeSwitch) Launch(ctx context.Context, target RuntimeKind, _ []string) error {
	m := op.manager
	for _, old := range op.source {
		info := old.snapshotForRestore()
		info.RuntimeReason = runtimeSwitched
		info.LoadError = nil
		info.PendingFileChoosers = []FileChooser{}
		info.PendingDialog = nil
		t := &liveTab{
			incarnation: m.nextPage.Add(1), switchSource: old.incarnation,
			anchor: old.anchor, homeKnown: true,
			requestedRuntime:  target,
			profileGeneration: old.profileGeneration + 1,
			createdAfter:      old.createdAfter,
			id:                old.id,
			owner:             old.owner,
			profile:           old.profile,
			info:              info,
			activity:          time.Now(),
			frames:            map[string]string{"": ""},
			requests:          make(map[string]pendingRequest),
		}
		t.manager = m
		t.media.manager = m
		t.values, t.vault = old.values, old.vault
		op.target = append(op.target, t)
		if err := m.launchPage(ctx, t, op.profile, target); err != nil {
			return driverError(err)
		}
		if !t.restoreMute(ctx) {
			op.unmuted = append(op.unmuted, t)
		}
		t.control = NewSessionControl(t.driver)
		old.control.mu.Lock()
		t.control.owner = old.control.owner
		t.control.state.Owner = old.control.state.Owner
		old.control.mu.Unlock()
		t.hub = t.newHub()
		t.logs = NewLogBuffers(t.id, t.values)
		if target == RuntimeDesktop {
			if err := t.reloadLogin(ctx); err != nil {
				return err
			}
		}
		if err := t.start(ctx, &m.cfg); err != nil {
			return err
		}
		if err := t.initializeDisplay(ctx, info.Viewport, info.ColorScheme); err != nil {
			return err
		}
	}
	return nil
}

func (op *runtimeSwitch) ClearTargetCookies(ctx context.Context) error {
	// Both drivers clear the jar inside ImportCookies, under the driver's cookie lock.
	return ctx.Err()
}

func (op *runtimeSwitch) ImportCookies(ctx context.Context, cookies []Cookie) (CookieImportReport, error) {
	report, err := op.target[0].driver.ImportCookies(ctx, cookies)
	if err != nil || report.SkippedCount != 0 {
		return report, err
	}
	if report.ImportedCount != len(cookies) {
		return report, failure(ErrorCodeProfileRuntimeConflict, "The browser did not import all cookies.")
	}
	for i, t := range op.target {
		url := op.source[i].snapshotForRestore().URL
		if url == "" || url == blankURL {
			continue
		}
		result, err := t.navigate(ctx, 1, NavigateRequest{URL: url, Readiness: readinessNone}, op.manager.cfg.Guard)
		if err != nil {
			return report, err
		}
		if result.LoadError != "" {
			return report, failure(ErrorCodeProfileRuntimeConflict, "The new browser could not load the page.")
		}
	}
	for _, t := range op.target {
		if err := runtimeSwitchAllowed(t); err != nil {
			return report, err
		}
	}
	return report, nil
}

func (op *runtimeSwitch) Finish(ctx context.Context, commit bool) error {
	m := op.manager
	if !commit {
		return op.rollback(ctx)
	}
	// A failed import must leave the source's mute setting intact. The switch is complete here, and a
	// tab can close during it, so a mute that stays saved does not fail the switch.
	for _, t := range op.unmuted {
		if err := m.clearSavedMute(ctx, t); err != nil {
			slog.WarnContext(ctx, "Cannot clear the saved browser mute.", fieldTabID, t.id, "error", err)
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var err error
	for id, saved := range op.dormant {
		if d, ok := m.dormant[id]; ok && !d.closing && d.request.placement.life == saved.request.placement.life {
			d.request.Runtime = op.target[0].info.Runtime
			d.relayLost = false
			m.dormant[id] = d
		}
	}
	for i, t := range op.target {
		old := op.source[i]
		if m.tabs[old.id] != old || old.closing {
			op.discarded = append(op.discarded, old, t)
			if old.id == op.requested {
				err = errors.Join(err, missingTab())
			}
			continue
		}
		old.hub.retire()
		t.lease = old.lease
		// SwitchRuntime holds the lease lock until Finish returns.
		delete(t.lease.tabs, old.pageKey())
		t.lease.tabs[t.pageKey()] = struct{}{}
		m.tabs[t.id] = t
		m.replaceLogin(t)
		if old.loopClose != "" {
			t.loopClose = old.loopClose
			t.closing = true
			op.retiring = append(op.retiring, t)
			continue
		}
		// A worker can stop while the final cookie checkpoint commits.
		if t.driverStopped() {
			m.retireFailedTabLocked(ctx, t)
			err = errors.Join(err, stoppedSwitchTab())
			continue
		}
		op.publishLocked(old, t)
		t.control.mu.Lock()
		t.control.startIdle()
		t.control.mu.Unlock()
	}
	return err
}

// Session changes update the reserved source under Manager.mu. An archive or
// deletion removes it from the map, so neither driver can publish that tab.
func (op *runtimeSwitch) publishLocked(source, current *liveTab) {
	previous := *source.switchFromHome
	source.switchFromHome = nil
	if current != source {
		source.mu.Lock()
		home, group, position := source.info.HomeSessionID, source.info.Group, source.info.Position
		source.mu.Unlock()
		current.setHomeLocked(home, group, position)
	}
	current.ready = true
	event := catalogUpsert(current.owner, current.id, current.info.HomeSessionID)
	if previous != event.HomeSessionID {
		event.PreviousHomeSessionID = previous
		op.manager.publishCatalogMove(event)
		return
	}
	op.manager.publishCatalog(event)
}

func (op *runtimeSwitch) canSwitch(workspace string) bool {
	if op.actor.Kind == ActorHuman && op.actor.IsOperator {
		return true
	}
	return op.actor.WorkspaceID != "" && op.actor.WorkspaceID == workspace
}

func (m *Manager) storeTabRuntime(ctx context.Context, a Actor, id, slug, runtime string, life int64) error {
	db, _, err := m.storage(ctx, a)
	if err != nil {
		return err
	}
	return db.SetBrowserRuntime(ctx, a.ProfileID, slug, id, runtime, life)
}

func (op *runtimeSwitch) stopDiscarded(cleanup context.Context) error {
	var err error
	for _, t := range op.discarded {
		err = errors.Join(err, t.stop(cleanup))
	}
	return err
}

func (op *runtimeSwitch) rollback(ctx context.Context) error {
	m := op.manager

	var err error
	for _, t := range op.target {
		err = errors.Join(err, t.stop(ctx))
	}
	for _, t := range op.paused {
		if t.driverStopped() {
			continue
		}
		c := t.control
		e := t.callPage(
			ctx,
			"",
			c.Observe().Epoch,
			"Page.setWebLifecycleState",
			map[string]string{"state": "active"},
			nil,
		)
		err = errors.Join(err, e)
		c.mu.Lock()
		c.state.Draining = c.invalid || e != nil
		if !c.state.Draining {
			c.startIdle()
		}
		c.mu.Unlock()
	}
	m.mu.Lock()
	for _, t := range op.source {
		if m.tabs[t.id] != t || t.closing {
			op.discarded = append(op.discarded, t)
			continue
		}
		t.attaching = nil
		switch {
		case t.loopClose != "":
			t.switchFromHome = nil
			t.closing = true
			op.retiring = append(op.retiring, t)
		case t.driverStopped():
			t.switchFromHome = nil
			m.retireFailedTabLocked(ctx, t)
		default:
			op.publishLocked(t, t)
		}
	}
	m.mu.Unlock()
	return err
}
